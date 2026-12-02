package grader

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/llm"
	"github.com/michael-duren/career-strategy/internal/llm/llmtest"
	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

func testStore(t *testing.T) *database.Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	base, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { base.Close() })
	schema := "napkin_grader_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = base.DB.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, dropErr := base.DB.Exec("DROP SCHEMA " + schema + " CASCADE"); dropErr != nil {
			t.Error(dropErr)
		}
	})
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := database.Open(dsn + sep + "search_path=" + schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}

// pendingDesign stores a URL-shortener round whose design step is answered and pending, with the
// other steps skipped, and returns the round id and design step.
func pendingDesign(t *testing.T, db *database.Store, text string) (int64, int) {
	t.Helper()
	ctx := context.Background()
	tmpl, err := play.ParseTemplate("scenario", "shortener")
	if err != nil {
		t.Fatal(err)
	}
	round, err := play.Build(tmpl, 3, napkin.SheetVersion, play.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.CreateNapkinRound(ctx, "scenario", "shortener", 3, napkin.SheetVersion, len(round.Steps), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range round.Steps {
		sub := play.Submission{Skip: true}
		if s.Design != nil {
			sub = play.Submission{Raw: &text}
		}
		a, gradeErr := s.Grade(sub)
		if gradeErr != nil {
			t.Fatal(gradeErr)
		}
		if err = db.SaveNapkinAnswer(ctx, saved.ID, i, a.Route(play.FallbackNone)); err != nil {
			t.Fatal(err)
		}
	}
	return saved.ID, len(round.Steps) - 1
}

func designAnswer(t *testing.T, db *database.Store, id int64, n int) play.Answer {
	t.Helper()
	r, err := db.NapkinRound(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r.Answers[n]
}

const shortenerReply = `{"points":[{"id":"read_path","verdict":"hit","quote":"cache the reads"}],"flags":[],"numbers":[],"strengths":[],"gaps":[]}`

func newWorker(db *database.Store, api *llmtest.API, now *time.Time) *Worker {
	return &Worker{Store: db, Key: llmtest.Key, Model: "claude-sonnet-5", DailyLimit: 50, BaseURL: api.URL, Now: func() time.Time { return *now }}
}

func step(t *testing.T, w *Worker) {
	t.Helper()
	if err := w.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerGradesOldestFirstAndResumes(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	first, n := pendingDesign(t, db, "I cache the reads first.")
	second, _ := pendingDesign(t, db, "Then I cache the reads again.")

	// A worker without a key sends nothing.
	noKey := newWorker(db, api, &now)
	noKey.Key = ""
	step(t, noKey)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("keyless worker sent %d requests", got)
	}
	// A restart is a new worker: it finds both pending answers, oldest first.
	w := newWorker(db, api, &now)
	step(t, w)
	reqs := api.Take()
	if len(reqs) != 2 || !strings.Contains(string(mustJSON(t, reqs[0].Body["messages"])), "I cache the reads first.") {
		t.Fatalf("%d requests, oldest first expected", len(reqs))
	}
	for _, id := range []int64{first, second} {
		a := designAnswer(t, db, id, n)
		if a.Status != play.StatusFinal || a.Score == nil || *a.Score != 25 || a.Points != 8 || a.Feedback == nil || a.Feedback.Grade == nil {
			t.Fatalf("round %d: %+v", id, a)
		}
	}
	date, err := UsageDate(context.Background(), db, now)
	if err != nil {
		t.Fatal(err)
	}
	if used, _ := db.NapkinGradingUsage(context.Background(), date); used != 2 {
		t.Fatalf("usage %d, want 2", used)
	}
}

func TestWorkerDailyLimitSwitchAndLock(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	pendingDesign(t, db, "cache the reads")
	pendingDesign(t, db, "cache the reads")
	w := newWorker(db, api, &now)
	w.DailyLimit = 1

	// Off in settings: nothing is sent.
	if err := db.SetNapkinGradingEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	step(t, w)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("sent %d while off", got)
	}
	if err := db.SetNapkinGradingEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	// Another replica holding the lock: nothing is sent.
	locked, err := db.WithNapkinGradingLock(ctx, func(ctx context.Context) error {
		return w.Step(ctx)
	})
	if err != nil || !locked {
		t.Fatalf("lock %v %v", locked, err)
	}
	if got := len(api.Take()); got != 0 {
		t.Fatalf("sent %d while another worker held the lock", got)
	}
	// The limit lets one request through today and the next tomorrow.
	step(t, w)
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d with a limit of 1", got)
	}
	// The answer the limit held back is not left leased.
	var leased int
	if err = db.DB.QueryRow("SELECT count(*) FROM napkin_answers WHERE grade_lease IS NOT NULL").Scan(&leased); err != nil || leased != 0 {
		t.Fatalf("%d leased answers, %v", leased, err)
	}
	now = now.Add(24 * time.Hour)
	step(t, w)
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d the next day", got)
	}
	// A released lease is not a lost request: each answer used one try.
	var maxTries int
	if err = db.DB.QueryRow("SELECT max(grade_tries) FROM napkin_answers WHERE grade_source='ai'").Scan(&maxTries); err != nil || maxTries != 1 {
		t.Fatalf("max tries %d, %v", maxTries, err)
	}
}

func TestWorkerShutdownMidRequestIsNotRecorded(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	w := newWorker(db, api, &now)
	ctx, cancel := context.WithCancel(context.Background())
	api.OnRequest(cancel)
	if err := w.Step(ctx); err != nil && ctx.Err() == nil {
		t.Fatal(err)
	}
	if a := designAnswer(t, db, id, n); a.Status != play.StatusPending || a.Error != "" {
		t.Fatalf("a cut-short request was recorded: %+v", a)
	}
	if lease, _ := leaseOf(t, db, id, n); lease != nil {
		t.Fatalf("lease %v kept after shutdown", *lease)
	}
	api.OnRequest(nil)
	step(t, w)
	if a := designAnswer(t, db, id, n); a.Status != play.StatusFinal {
		t.Fatalf("not graded after the restart: %+v", a)
	}
	if g := readGrade(t, db, id, n); g.tries != 1 {
		t.Fatalf("the cut-short request counted as a try: %+v", g)
	}
}

func TestBackoff(t *testing.T) {
	for tries, want := range map[int]time.Duration{0: 0, 1: time.Minute, 2: 4 * time.Minute, 3: 9 * time.Minute} {
		if got := Backoff(tries); got != want {
			t.Errorf("Backoff(%d) = %v, want %v", tries, got, want)
		}
	}
}

// gradeRow is the stored grading state of one answer.
type gradeRow struct {
	status       string
	tries        int
	configErrors int
	err          string
	next         *time.Time
}

func readGrade(t *testing.T, db *database.Store, id int64, n int) gradeRow {
	t.Helper()
	var g gradeRow
	var msg *string
	err := db.DB.QueryRow("SELECT grade_status, grade_tries, grade_config_errors, grade_error, grade_next_at FROM napkin_answers WHERE round_id=$1 AND step_index=$2", id, n).
		Scan(&g.status, &g.tries, &g.configErrors, &msg, &g.next)
	if err != nil {
		t.Fatal(err)
	}
	if msg != nil {
		g.err = *msg
	}
	return g
}

// failWrites makes every write to table fail until the returned func runs.
func failWrites(t *testing.T, db *database.Store, table string) func() {
	t.Helper()
	exec := func(q string) {
		t.Helper()
		if _, err := db.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE OR REPLACE FUNCTION fail_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'write refused'; END $$`)
	exec("CREATE TRIGGER fail_write BEFORE INSERT OR UPDATE ON " + table + " FOR EACH ROW EXECUTE FUNCTION fail_write()")
	return func() { exec("DROP TRIGGER fail_write ON " + table) }
}

// failOutcomeWrites makes every write to a leased answer fail until the returned func runs, so a
// worker can claim an answer and send its request but cannot store the outcome.
func failOutcomeWrites(t *testing.T, db *database.Store) func() {
	t.Helper()
	exec := func(q string) {
		t.Helper()
		if _, err := db.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE OR REPLACE FUNCTION fail_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'write refused'; END $$`)
	exec("CREATE TRIGGER fail_outcome BEFORE UPDATE ON napkin_answers FOR EACH ROW WHEN (OLD.grade_lease IS NOT NULL) EXECUTE FUNCTION fail_write()")
	return func() { exec("DROP TRIGGER fail_outcome ON napkin_answers") }
}

func mustStepFail(t *testing.T, w *Worker, want string) {
	t.Helper()
	if err := w.Step(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("step error %v, want %q", err, want)
	}
}

func TestWorkerNonRetryableFailsAtOnce(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	api.Answer(shortenerReply, "refusal")
	step(t, newWorker(db, api, &now))
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d", got)
	}
	if g := readGrade(t, db, id, n); g.status != "failed" || g.tries != 1 || g.err != "the model declined to grade this answer" {
		t.Fatalf("%+v", g)
	}
}

func TestWorkerOutageRetriesThenFails(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	pendingDesign(t, db, "cache the reads too")
	api.Reply(529, `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`)
	w := newWorker(db, api, &now)
	for try, wait := range []time.Duration{time.Minute, 4 * time.Minute, 9 * time.Minute} {
		step(t, w)
		// A failure ends the step, so an outage costs one request per step.
		if got := len(api.Take()); got != 1 {
			t.Fatalf("try %d sent %d", try+1, got)
		}
		g := readGrade(t, db, id, n)
		if g.status != "pending" || g.tries != try+1 || g.next == nil || !g.next.Equal(now.Add(wait)) || !strings.Contains(g.err, "529") {
			t.Fatalf("try %d: %+v", try+1, g)
		}
		now = now.Add(wait)
	}
	step(t, w)
	if got := len(api.Take()); got != 1 {
		t.Fatalf("last try sent %d", got)
	}
	if g := readGrade(t, db, id, n); g.status != "failed" || g.tries != MaxTries {
		t.Fatalf("after %d tries: %+v", MaxTries, g)
	}
}

func TestWorkerBadRequestPausesAndCountsATry(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	api.Reply(400, `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`)
	w := newWorker(db, api, &now)
	step(t, w)
	g := readGrade(t, db, id, n)
	if g.status != "pending" || g.tries != 1 || g.configErrors != 0 || g.next == nil || !g.next.Equal(now.Add(time.Minute)) {
		t.Fatalf("%+v", g)
	}
	settings, err := db.NapkinGradingSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.PausedUntil.Equal(now.Add(llm.ConfigPause)) || !strings.Contains(settings.PauseReason, "400") {
		t.Fatalf("pause %+v", settings)
	}
	// The pause holds after the retry is due.
	api.Take()
	now = now.Add(5 * time.Minute)
	step(t, w)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("sent %d while paused", got)
	}
}

func TestWorkerConfigErrorsAreCapped(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	api.Reply(401, `{"type":"error","error":{"type":"authentication_error","message":"bad `+llmtest.Key+`"}}`)
	w := newWorker(db, api, &now)
	for i := 1; i < MaxConfigErrors; i++ {
		step(t, w)
		// A configuration error is not a try, and the retry waits at least a minute.
		g := readGrade(t, db, id, n)
		if g.status != "pending" || g.tries != 0 || g.configErrors != i || g.next == nil || !g.next.Equal(now.Add(time.Minute)) {
			t.Fatalf("config error %d: %+v", i, g)
		}
		now = now.Add(llm.ConfigPause)
	}
	step(t, w)
	if got := len(api.Take()); got != MaxConfigErrors {
		t.Fatalf("sent %d", got)
	}
	g := readGrade(t, db, id, n)
	if g.status != "failed" || g.tries != 0 || g.configErrors != MaxConfigErrors || !strings.Contains(g.err, "check ANTHROPIC_API_KEY") || strings.Contains(g.err, llmtest.Key) {
		t.Fatalf("after %d config errors: %+v", MaxConfigErrors, g)
	}
	// Re-grade starts the count again.
	if err := db.RegradeNapkinAnswer(context.Background(), id, n); err != nil {
		t.Fatal(err)
	}
	if g := readGrade(t, db, id, n); g.status != "pending" || g.configErrors != 0 {
		t.Fatalf("after Re-grade: %+v", g)
	}
}

func TestWorkerUnbuildableRoundFailsWithoutARequest(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	if _, err := db.DB.Exec("UPDATE napkin_rounds SET template='gone' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	step(t, newWorker(db, api, &now))
	if got := len(api.Take()); got != 0 {
		t.Fatalf("sent %d", got)
	}
	if g := readGrade(t, db, id, n); g.status != "failed" || g.tries != 1 || g.err != "the round can no longer be generated" {
		t.Fatalf("%+v", g)
	}
}

func TestWorkerUnstoredPauseStillWaits(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "cache the reads")
	api.Reply(401, `{"type":"error","error":{"type":"authentication_error","message":"bad"}}`)
	w := newWorker(db, api, &now)
	restore := failWrites(t, db, "napkin_settings")
	mustStepFail(t, w, "record the grading pause")
	restore()
	// Without the stored pause, the answer waits the pause out itself rather than resending on
	// the next tick.
	if g := readGrade(t, db, id, n); g.status != "pending" || g.configErrors != 1 || g.next == nil || !g.next.Equal(now.Add(llm.ConfigPause)) {
		t.Fatalf("%+v", g)
	}
	api.Take()
	now = now.Add(llm.ConfigPause - time.Second)
	step(t, w)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("resent before the pause passed: %d", got)
	}
	now = now.Add(time.Second)
	step(t, w)
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d once due", got)
	}
}

func TestWorkerRetriesAFailedWriteNotTheRequest(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "I cache the reads.")
	w := newWorker(db, api, &now)
	restore := failOutcomeWrites(t, db)
	mustStepFail(t, w, "store the grading outcome")
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d", got)
	}
	// While the write keeps failing, the request is not sent again.
	mustStepFail(t, w, "store an earlier grading outcome")
	if got := len(api.Take()); got != 0 {
		t.Fatalf("paid again: sent %d", got)
	}
	restore()
	step(t, w)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("paid again after the write recovered: sent %d", got)
	}
	if a := designAnswer(t, db, id, n); a.Status != play.StatusFinal || a.Score == nil || *a.Score != 25 {
		t.Fatalf("the stored grade %+v", a)
	}
}

// leaseOf returns the answer's grading lease and its expiry, nil when it has none.
func leaseOf(t *testing.T, db *database.Store, id int64, n int) (*string, *time.Time) {
	t.Helper()
	var lease *string
	var until *time.Time
	if err := db.DB.QueryRow("SELECT grade_lease::text, grade_lease_until FROM napkin_answers WHERE round_id=$1 AND step_index=$2", id, n).Scan(&lease, &until); err != nil {
		t.Fatal(err)
	}
	return lease, until
}

func TestWorkerReplicaDoesNotResendALeasedAnswer(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "I cache the reads.")
	paid := newWorker(db, api, &now)
	restore := failOutcomeWrites(t, db)
	mustStepFail(t, paid, "store the grading outcome")
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d", got)
	}
	restore()
	if lease, until := leaseOf(t, db, id, n); lease == nil || until == nil || !until.Equal(now.Add(leaseFor)) {
		t.Fatalf("lease %v until %v", lease, until)
	}
	// Another replica sees the lease and sends nothing, even once writes work again.
	replica := newWorker(db, api, &now)
	now = now.Add(leaseFor - time.Second)
	step(t, replica)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("the replica paid again: sent %d", got)
	}
	// The worker that paid stores its result and releases the lease.
	step(t, paid)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("paid again: sent %d", got)
	}
	if a := designAnswer(t, db, id, n); a.Status != play.StatusFinal || a.Score == nil || *a.Score != 25 {
		t.Fatalf("the stored grade %+v", a)
	}
	if g := readGrade(t, db, id, n); g.tries != 1 {
		t.Fatalf("%+v", g)
	}
	if lease, _ := leaseOf(t, db, id, n); lease != nil {
		t.Fatalf("lease %v kept after the grade landed", *lease)
	}
}

func TestWorkerLostOutcomeCountsATry(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "I cache the reads.")
	restore := failOutcomeWrites(t, db)
	mustStepFail(t, newWorker(db, api, &now), "store the grading outcome")
	restore()
	api.Take()
	// The worker that paid is gone. A restart waits out its lease before sending again.
	restarted := newWorker(db, api, &now)
	now = now.Add(leaseFor - time.Second)
	step(t, restarted)
	if got := len(api.Take()); got != 0 {
		t.Fatalf("resent within the lease: %d", got)
	}
	now = now.Add(time.Second)
	step(t, restarted)
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d once the lease expired", got)
	}
	// The lost request counts as a try.
	if g := readGrade(t, db, id, n); g.status != "final" || g.tries != 2 {
		t.Fatalf("%+v", g)
	}
}

func TestWorkerLostOutcomesAreCapped(t *testing.T) {
	db := testStore(t)
	api := llmtest.New(t, shortenerReply)
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "I cache the reads.")
	// The last allowed try was sent and its worker died before storing the outcome.
	if _, err := db.DB.Exec("UPDATE napkin_answers SET grade_tries=$3, grade_lease=gen_random_uuid(), grade_lease_until=$4 WHERE round_id=$1 AND step_index=$2",
		id, n, MaxTries-1, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	step(t, newWorker(db, api, &now))
	if got := len(api.Take()); got != 0 {
		t.Fatalf("sent %d past %d tries", got, MaxTries)
	}
	if g := readGrade(t, db, id, n); g.status != "failed" || g.tries != MaxTries || g.err != lostDetail {
		t.Fatalf("%+v", g)
	}
	if lease, _ := leaseOf(t, db, id, n); lease != nil {
		t.Fatalf("lease %v kept after failing", *lease)
	}
}

func TestStaleLeaseCannotRecordAFailure(t *testing.T) {
	db := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	id, n := pendingDesign(t, db, "I cache the reads.")
	job, ok, err := db.NextNapkinGrading(ctx, now)
	if err != nil || !ok {
		t.Fatalf("next %v %v", ok, err)
	}
	stale, ok, err := db.ClaimNapkinGrade(ctx, job, uuid.NewString(), now, now.Add(leaseFor))
	if err != nil || !ok || stale.Lost {
		t.Fatalf("claim %+v %v %v", stale, ok, err)
	}
	// An unexpired lease cannot be claimed again.
	if _, ok, err = db.ClaimNapkinGrade(ctx, job, uuid.NewString(), now, now.Add(leaseFor)); err != nil || ok {
		t.Fatalf("claimed a held lease: %v %v", ok, err)
	}
	now = now.Add(leaseFor)
	fresh, ok, err := db.ClaimNapkinGrade(ctx, job, uuid.NewString(), now, now.Add(leaseFor))
	if err != nil || !ok || !fresh.Lost || fresh.Tries != 1 {
		t.Fatalf("reclaim %+v %v %v", fresh, ok, err)
	}
	// The worker whose lease expired records nothing over the newer claim.
	if err = db.FailNapkinGrade(ctx, stale, database.NapkinGradeFailure{Tries: 1, Detail: "stale"}); err != nil {
		t.Fatal(err)
	}
	if err = db.RetryNapkinGrade(ctx, stale, database.NapkinGradeFailure{Tries: 1, Detail: "stale"}, now); err != nil {
		t.Fatal(err)
	}
	if err = db.ReleaseNapkinGrade(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if g := readGrade(t, db, id, n); g.status != "pending" || g.err != "" || g.next != nil {
		t.Fatalf("a stale lease overwrote the grade: %+v", g)
	}
	if lease, _ := leaseOf(t, db, id, n); lease == nil || *lease != fresh.Lease {
		t.Fatalf("lease %v, want %s", lease, fresh.Lease)
	}
	// A paid grade still lands after its lease expired.
	design, err := designOf(stale)
	if err != nil {
		t.Fatal(err)
	}
	graded := play.Answer{Tier: stale.Tier}.Graded(design, play.AIGrade{Model: "claude-sonnet-5"})
	if err = db.FinishNapkinGrade(ctx, stale, graded, 2); err != nil {
		t.Fatal(err)
	}
	if g := readGrade(t, db, id, n); g.status != "final" || g.tries != 2 {
		t.Fatalf("the late grade did not land: %+v", g)
	}
	if lease, _ := leaseOf(t, db, id, n); lease != nil {
		t.Fatalf("lease %v kept after the grade landed", *lease)
	}
}
