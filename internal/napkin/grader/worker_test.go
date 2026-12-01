package grader

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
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
	saved, err := db.CreateNapkinRound(ctx, "scenario", "shortener", 3, napkin.SheetVersion, len(round.Steps))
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
	now = now.Add(24 * time.Hour)
	step(t, w)
	if got := len(api.Take()); got != 1 {
		t.Fatalf("sent %d the next day", got)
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
	api.OnRequest(nil)
	step(t, w)
	if a := designAnswer(t, db, id, n); a.Status != play.StatusFinal {
		t.Fatalf("not graded after the restart: %+v", a)
	}
}

func TestBackoff(t *testing.T) {
	for tries, want := range map[int]time.Duration{0: 0, 1: time.Minute, 2: 4 * time.Minute, 3: 9 * time.Minute} {
		if got := Backoff(tries); got != want {
			t.Errorf("Backoff(%d) = %v, want %v", tries, got, want)
		}
	}
}
