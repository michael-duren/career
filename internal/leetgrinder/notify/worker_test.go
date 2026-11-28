package notify

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
	"github.com/michael-duren/career-strategy/internal/modules"
)

var testKey = bytes.Repeat([]byte{9}, 32)

const testToken = "tk_worker_secret"

type sent struct {
	Path   string
	Header http.Header
	Body   string
}

// ntfyServer records requests and answers with status.
type ntfyServer struct {
	*httptest.Server

	mu       sync.Mutex
	requests []sent
	status   int
	// echo returns the Authorization header in the error body, to prove it is redacted.
	echo bool
}

func newNtfyServer(t *testing.T) *ntfyServer {
	t.Helper()
	n := &ntfyServer{status: 200}
	n.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		n.mu.Lock()
		n.requests = append(n.requests, sent{r.URL.Path, r.Header.Clone(), string(body)})
		status, echo := n.status, n.echo
		n.mu.Unlock()
		w.WriteHeader(status)
		if echo {
			_, _ = w.Write([]byte(`{"error":"denied for ` + r.Header.Get("Authorization") + `"}`))
		}
	}))
	t.Cleanup(n.Close)
	return n
}

func (n *ntfyServer) respond(status int, echo bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.status, n.echo = status, echo
}

func (n *ntfyServer) take() []sent {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.requests
	n.requests = nil
	return out
}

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
	schema := "leetgrinder_notify_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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

var chicago, _ = time.LoadLocation("America/Chicago")

// at is a wall-clock time on 2026-09-<day> in Chicago.
func at(day int, clock string) time.Time {
	c, _ := time.Parse("15:04", clock)
	return time.Date(2026, 9, day, c.Hour(), c.Minute(), 0, 0, chicago)
}

type fixture struct {
	db     *database.Store
	ntfy   *ntfyServer
	now    time.Time
	worker *Worker
}

func (f *fixture) newWorker() *Worker {
	return &Worker{Store: f.db, SecretKey: testKey, Origin: "https://app.example", HTTP: NewHTTPClient(), Now: func() time.Time { return f.now }}
}

func (f *fixture) step(t *testing.T, now time.Time) []sent {
	t.Helper()
	f.now = now
	if err := f.worker.Step(context.Background()); err != nil {
		t.Fatalf("step at %v: %v", now, err)
	}
	return f.ntfy.take()
}

func (f *fixture) configure(t *testing.T, change func(*leetgrinder.Settings)) {
	t.Helper()
	ctx := context.Background()
	current, err := f.db.LeetgrinderSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.UpdateLeetgrinderSettings(ctx, current.Revision, func(s *leetgrinder.Settings) error { change(s); return nil }); err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{db: testStore(t), ntfy: newNtfyServer(t)}
	f.worker = f.newWorker()
	box, _ := leetgrinder.NewSecretBox(testKey)
	sealed, _ := box.Seal([]byte(testToken))
	f.configure(t, func(s *leetgrinder.Settings) {
		s.NtfyURL, s.NtfyTopic, s.NtfyTokenCiphertext = f.ntfy.URL, "grind", sealed
	})
	return f
}

// seedDue logs a struggled attempt on each slug 20 days before 2026-09-10,
// so all of them are due for review then.
func (f *fixture) seedDue(t *testing.T, slugs ...string) {
	t.Helper()
	ctx := context.Background()
	for _, slug := range slugs {
		a, err := f.db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: slug, Outcome: "struggled", Minutes: 30, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1 WHERE id=$2", at(10, "12:00").AddDate(0, 0, -20), a.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// review logs a solve of slug at now.
func (f *fixture) review(t *testing.T, slug string, now time.Time) {
	t.Helper()
	a, err := f.db.SaveLeetgrinderAttempt(context.Background(), leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: slug, Outcome: "solved", Minutes: 10, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1 WHERE id=$2", now, a.ID); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) logEntry(t *testing.T, kind string, date time.Time) leetgrinder.NotificationLogEntry {
	t.Helper()
	e, err := f.db.LeetgrinderNotification(context.Background(), kind, leetgrinder.Date(date, chicago))
	if err != nil {
		t.Fatalf("%s log: %v", kind, err)
	}
	return e
}

func titles(requests []sent) map[string]sent {
	out := map[string]sent{}
	for _, r := range requests {
		out[r.Header.Get("Title")] = r
	}
	return out
}

// quiet turns off the morning plan, which otherwise sends whenever its time
// has passed, and sets the daily goal.
func (f *fixture) quiet(t *testing.T, goal leetgrinder.DailyGoal) {
	t.Helper()
	f.configure(t, func(s *leetgrinder.Settings) {
		s.Goal = goal
		s.Notifications = map[string]leetgrinder.NotificationPref{leetgrinder.NotifyMorningPlan: {Enabled: false, Time: "08:00", Priority: "default"}}
	})
}

func TestWorkerSendsEachKindOnceAtItsTime(t *testing.T) {
	f := newFixture(t)
	// Six problems struggled 20 days ago are all due, more than today's pick.
	f.seedDue(t, "two-sum", "contains-duplicate", "valid-anagram", "ransom-note", "majority-element", "group-anagrams")
	f.configure(t, func(s *leetgrinder.Settings) {
		s.Notifications = map[string]leetgrinder.NotificationPref{
			leetgrinder.NotifyMorningPlan:   {Enabled: true, Time: "08:00", Priority: "low"},
			leetgrinder.NotifyReviewBacklog: {Enabled: true, Time: "18:00", Threshold: 1, Priority: "default"},
			// No streak yet, so a threshold of 0 is needed for it to send.
			leetgrinder.NotifyStreakAtRisk: {Enabled: true, Time: "21:00", Priority: "high"},
			// goal_incomplete uses its default: on at 18:00.
		}
	})

	if early := f.step(t, at(10, "07:59")); len(early) != 0 {
		t.Fatalf("sent before 08:00: %v", early)
	}
	got := f.step(t, at(10, "08:00"))
	if len(got) != 1 || got[0].Header.Get("Title") != "Leetgrinder: today's plan" {
		t.Fatalf("morning: %+v", got)
	}
	checkMorningPlan(t, got[0])
	if early := f.step(t, at(10, "17:59")); len(early) != 0 {
		t.Fatalf("sent early: %v", early)
	}
	checkSixPMSends(t, f)

	// A restarted worker reads the log and sends nothing twice.
	f.worker = f.newWorker()
	if again := f.step(t, at(10, "20:59")); len(again) != 0 {
		t.Fatalf("resent after restart: %v", again)
	}
	got = f.step(t, at(10, "21:00"))
	if len(got) != 1 || got[0].Header.Get("Priority") != "high" || got[0].Header.Get("Title") != "Leetgrinder: today's goal is still open" {
		t.Fatalf("streak at risk: %+v", got)
	}
	if again := f.step(t, at(10, "23:59")); len(again) != 0 {
		t.Fatalf("resent: %v", again)
	}
	e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00"))
	if e.Status != leetgrinder.NotifySent || e.Attempts != 1 || !strings.Contains(e.Detail, "Left: ") {
		t.Fatalf("log: %+v", e)
	}
	// The next local day starts fresh.
	if next := f.step(t, at(11, "08:00")); len(next) != 1 {
		t.Fatalf("next day morning: %v", next)
	}
}

// checkMorningPlan checks the headers and body of the 08:00 morning plan.
func checkMorningPlan(t *testing.T, morning sent) {
	t.Helper()
	if morning.Path != "/grind" || morning.Header.Get("Priority") != "low" || morning.Header.Get("Tags") != "sunrise" ||
		morning.Header.Get("Click") != "https://app.example/leetgrinder" || morning.Header.Get("Authorization") != "Bearer "+testToken {
		t.Fatalf("morning headers: %v %v", morning.Path, morning.Header)
	}
	for _, want := range []string{"Goal: 2 new + 1 review", "Review: ", "Also due: 5", "Streak: 0 days"} {
		if !strings.Contains(morning.Body, want) {
			t.Fatalf("morning body lacks %q: %q", want, morning.Body)
		}
	}
}

// checkSixPMSends checks that the goal and backlog reminders both send at 18:00.
func checkSixPMSends(t *testing.T, f *fixture) {
	t.Helper()
	byTitle := titles(f.step(t, at(10, "18:00")))
	incomplete, ok := byTitle["Leetgrinder: goal not met yet"]
	if !ok || len(byTitle) != 2 {
		t.Fatalf("18:00 sends: %v", byTitle)
	}
	if !strings.HasPrefix(incomplete.Body, "Left: 2 new, review: ") || incomplete.Header.Get("Tags") != "hourglass" {
		t.Fatalf("incomplete body: %q", incomplete.Body)
	}
	backlog, ok := byTitle["Leetgrinder: 5 reviews waiting"]
	if !ok || backlog.Header.Get("Click") != "https://app.example/leetgrinder/reviews" {
		t.Fatalf("backlog: %v", byTitle)
	}
}

func TestWorkerSkipsWhenGoalIsMet(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DailyGoal{New: 1})
	f.review(t, "two-sum", at(10, "09:00"))
	// Step inside each window so the goal-met path is what skips.
	for _, clock := range []string{"18:00", "21:00"} {
		if got := f.step(t, at(10, clock)); len(got) != 0 {
			t.Fatalf("sent with the goal met at %s: %v", clock, got)
		}
	}
	for _, kind := range []string{leetgrinder.NotifyGoalIncomplete, leetgrinder.NotifyStreakAtRisk} {
		if e := f.logEntry(t, kind, at(10, "18:00")); e.Status != leetgrinder.NotifySkipped || e.Detail != "Nothing to report" {
			t.Fatalf("%s: %+v", kind, e)
		}
	}
}

func TestWorkerRetriesFailuresUpToTheCap(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DefaultGoal)
	f.ntfy.respond(500, true)
	sends := 0
	for minute := range 41 {
		sends += len(f.step(t, at(10, "18:00").Add(time.Duration(minute)*time.Minute)))
	}
	if sends != leetgrinder.NotifyMaxAttempts {
		t.Fatalf("sends: %d", sends)
	}
	e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00"))
	if e.Status != leetgrinder.NotifyFailed || e.Attempts != leetgrinder.NotifyMaxAttempts || !strings.Contains(e.Detail, "ntfy returned 500") || strings.Contains(e.Detail, testToken) {
		t.Fatalf("log: %+v", e)
	}

	// A retry that succeeds is recorded as sent.
	f.ntfy.respond(200, false)
	if _, err := f.db.DB.Exec("UPDATE leetgrinder_notification_log SET attempts=2"); err != nil {
		t.Fatal(err)
	}
	if got := f.step(t, at(10, "19:00")); len(got) != 1 {
		t.Fatalf("retry: %v", got)
	}
	if e = f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00")); e.Status != leetgrinder.NotifySent || e.Attempts != 3 {
		t.Fatalf("after retry: %+v", e)
	}
}

func TestWorkerReclaimsAbandonedSends(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DefaultGoal)
	ctx := context.Background()
	date := leetgrinder.Date(at(10, "18:00"), chicago)
	// A crash after claiming leaves a "sending" row behind.
	if _, ok, err := f.db.ClaimLeetgrinderNotification(ctx, leetgrinder.NotifyGoalIncomplete, date, at(10, "18:00")); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := f.step(t, at(10, "18:01")); len(got) != 0 {
		t.Fatalf("nothing should send while the claim is fresh: %v", got)
	}
	if got := f.step(t, at(10, "18:05")); len(got) != 1 || got[0].Header.Get("Title") != "Leetgrinder: goal not met yet" {
		t.Fatalf("abandoned send not retried: %v", got)
	}
}

func TestWorkerSkipsAbandonedSendWhoseConditionCleared(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DailyGoal{New: 1})
	ctx := context.Background()
	date := leetgrinder.Date(at(10, "18:00"), chicago)
	if _, ok, err := f.db.ClaimLeetgrinderNotification(ctx, leetgrinder.NotifyGoalIncomplete, date, at(10, "18:00")); !ok || err != nil {
		t.Fatal(ok, err)
	}
	f.review(t, "two-sum", at(10, "17:00"))
	f.step(t, at(10, "18:01"))
	if e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00")); e.Status != leetgrinder.NotifySending {
		t.Fatalf("fresh claim overwritten: %+v", e)
	}
	f.step(t, at(10, "18:05"))
	if e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00")); e.Status != leetgrinder.NotifySkipped {
		t.Fatalf("abandoned send not skipped: %+v", e)
	}
}

func TestWorkerSkipsStaleReminders(t *testing.T) {
	f := newFixture(t)
	f.seedDue(t, "two-sum")
	f.configure(t, func(s *leetgrinder.Settings) {
		s.Notifications = map[string]leetgrinder.NotificationPref{
			leetgrinder.NotifyMorningPlan:  {Enabled: true, Time: "08:00", Priority: "default"},
			leetgrinder.NotifyStreakAtRisk: {Enabled: true, Time: "18:00", Priority: "high"},
		}
	})
	// The server was down until 22:00.
	if got := f.step(t, at(10, "22:00")); len(got) != 0 {
		t.Fatalf("stale reminders sent: %v", got)
	}
	for kind, when := range map[string]string{leetgrinder.NotifyMorningPlan: "08:00", leetgrinder.NotifyStreakAtRisk: "18:00", leetgrinder.NotifyGoalIncomplete: "18:00"} {
		if e := f.logEntry(t, kind, at(10, when)); e.Status != leetgrinder.NotifySkipped || e.Detail != "Too late to send (past its window)" {
			t.Fatalf("%s: %+v", kind, e)
		}
	}
	// Inside the window a late reminder still sends, once.
	f.configure(t, func(s *leetgrinder.Settings) {
		s.Notifications = map[string]leetgrinder.NotificationPref{
			leetgrinder.NotifyMorningPlan: {Enabled: true, Time: "08:00", Priority: "default"},
		}
	})
	if got := f.step(t, at(11, "11:30")); len(got) != 1 || got[0].Header.Get("Title") != "Leetgrinder: today's plan" {
		t.Fatalf("late but in window: %v", got)
	}
}

func TestWorkerSkipsRetriesPastTheWindow(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DefaultGoal)
	ctx := context.Background()
	date := leetgrinder.Date(at(10, "18:00"), chicago)
	// A failed send keeps its error in the log.
	f.ntfy.respond(500, false)
	if got := f.step(t, at(10, "18:00")); len(got) != 1 {
		t.Fatalf("first send: %v", got)
	}
	failed := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00"))
	if failed.Status != leetgrinder.NotifyFailed {
		t.Fatalf("setup: %+v", failed)
	}
	f.ntfy.respond(200, false)
	if got := f.step(t, at(10, "20:30")); len(got) != 0 {
		t.Fatalf("retry past the window sent: %v", got)
	}
	e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00"))
	if e.Status != leetgrinder.NotifySkipped || e.Detail != "Too late to send (last error: "+failed.Detail+")" {
		t.Fatalf("failed retry: %+v", e)
	}

	// An abandoned send is skipped the same way.
	if _, ok, err := f.db.ClaimLeetgrinderNotification(ctx, leetgrinder.NotifyStreakAtRisk, date, at(10, "21:00")); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := f.step(t, at(10, "23:30")); len(got) != 0 {
		t.Fatalf("abandoned send past the window sent: %v", got)
	}
	if e = f.logEntry(t, leetgrinder.NotifyStreakAtRisk, at(10, "21:00")); e.Status != leetgrinder.NotifySkipped || !strings.HasPrefix(e.Detail, "Too late to send") {
		t.Fatalf("abandoned: %+v", e)
	}
}

func TestWorkerWindowEdge(t *testing.T) {
	f := newFixture(t)
	f.configure(t, func(s *leetgrinder.Settings) {
		off := func(time string) leetgrinder.NotificationPref {
			return leetgrinder.NotificationPref{Enabled: false, Time: time, Priority: "default"}
		}
		s.Notifications = map[string]leetgrinder.NotificationPref{
			leetgrinder.NotifyMorningPlan:    {Enabled: true, Time: "08:00", Priority: "default"},
			leetgrinder.NotifyGoalIncomplete: {Enabled: true, Time: "18:00", Priority: "default"},
			leetgrinder.NotifyStreakAtRisk:   off("21:00"),
			leetgrinder.NotifyReviewBacklog:  {Enabled: false, Time: "18:00", Threshold: 1, Priority: "default"},
		}
	})
	// Exactly at the edge still sends; a minute later is skipped.
	if got := f.step(t, at(12, "12:00")); len(got) != 1 {
		t.Fatalf("morning plan at its window edge: %v", got)
	}
	if got := f.step(t, at(13, "12:01")); len(got) != 0 {
		t.Fatalf("morning plan just past its window: %v", got)
	}
	if e := f.logEntry(t, leetgrinder.NotifyMorningPlan, at(13, "08:00")); e.Status != leetgrinder.NotifySkipped {
		t.Fatalf("morning plan: %+v", e)
	}
	if got := f.step(t, at(14, "20:00")); len(got) != 1 {
		t.Fatalf("goal reminder at its window edge: %v", got)
	}
	if got := f.step(t, at(15, "20:01")); len(got) != 0 {
		t.Fatalf("goal reminder just past its window: %v", got)
	}
	if e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(15, "18:00")); e.Status != leetgrinder.NotifySkipped {
		t.Fatalf("goal reminder: %+v", e)
	}
}

func TestEveryKindHasAWindow(t *testing.T) {
	for _, kind := range leetgrinder.NotificationKinds {
		if kind.Window <= 0 {
			t.Errorf("%s has no lateness window, so it would never send", kind.Key)
		}
	}
}

func TestWorkerNeedsATopic(t *testing.T) {
	f := newFixture(t)
	f.configure(t, func(s *leetgrinder.Settings) { s.NtfyTopic = "" })
	if got := f.step(t, at(12, "22:00")); len(got) != 0 {
		t.Fatalf("sent without topic: %v", got)
	}
}

func TestWorkerLogsUnreadableToken(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DefaultGoal)
	f.worker.SecretKey = bytes.Repeat([]byte{1}, 32)
	if got := f.step(t, at(10, "18:00")); len(got) != 0 {
		t.Fatalf("sent without a readable token: %v", got)
	}
	if e := f.logEntry(t, leetgrinder.NotifyGoalIncomplete, at(10, "18:00")); e.Status != leetgrinder.NotifyFailed || !strings.Contains(e.Detail, "re-enter it") {
		t.Fatalf("log: %+v", e)
	}
}

func TestWorkerSkipsWhileModuleIsOff(t *testing.T) {
	f := newFixture(t)
	f.quiet(t, leetgrinder.DefaultGoal)
	ctx := context.Background()
	if _, err := f.db.UpdateAppSettings(ctx, modules.Patch{Modules: map[string]bool{"leetgrinder": false}}); err != nil {
		t.Fatal(err)
	}
	if got := f.step(t, at(10, "18:00")); len(got) != 0 {
		t.Fatalf("sent while Leetgrinder is off: %v", got)
	}
	if _, err := f.db.LeetgrinderNotification(ctx, leetgrinder.NotifyGoalIncomplete, leetgrinder.Date(at(10, "18:00"), chicago)); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("logged while Leetgrinder is off: %v", err)
	}
	// Turning it back on resumes reminders.
	if _, err := f.db.UpdateAppSettings(ctx, modules.Patch{Modules: map[string]bool{"leetgrinder": true}}); err != nil {
		t.Fatal(err)
	}
	if got := f.step(t, at(10, "18:01")); len(got) != 1 {
		t.Fatalf("after turning on: %v", got)
	}
}
