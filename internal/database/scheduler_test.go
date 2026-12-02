package database

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/scheduler"
)

func TestSchedulerConcurrentReservationsAndStaleDraft(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	w, err := s.SchedulerWeek(ctx, "2030-01-07", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	session := scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{Title: "Work"}, Plan: &scheduler.Plan{Start: now.Add(9 * time.Hour), End: now.Add(10 * time.Hour)}}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			_, e := s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: &session}, now, nil)
			results <- e
		})
	}
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for e := range results {
		switch {
		case e == nil:
			success++
		case errors.Is(e, ErrConflict):
			conflicts++
		default:
			t.Fatal(e)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflicts=%d", success, conflicts)
	}
	fresh, err := s.SchedulerWeek(ctx, w.Week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.Sessions) != 1 {
		t.Fatalf("sessions=%d", len(fresh.Sessions))
	}
	_, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: fresh.Revision, Week: w.Week, Action: "session", Session: &session}, now, nil)
	if _, ok := errors.AsType[*scheduler.ConflictError](err); !ok {
		t.Fatalf("overlapping fresh save: %v", err)
	}
}
func TestSchedulerIdleTickDoesNotRotateRevisionOrDirtyOutbox(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	w, err := s.SchedulerWeek(ctx, "2030-01-07", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	var generationBefore int64
	if err = s.DB.QueryRowContext(ctx, "SELECT generation FROM scheduler_google_outbox WHERE id=1").Scan(&generationBefore); err != nil {
		t.Fatal(err)
	}
	// An idle worker tick a minute later, with nothing else having changed,
	// must not rotate the revision (open scheduler tabs would spuriously
	// conflict) or dirty the Google export outbox (a full resync every tick).
	if err = s.SchedulerTick(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var generationAfter int64
	if err = s.DB.QueryRowContext(ctx, "SELECT generation FROM scheduler_google_outbox WHERE id=1").Scan(&generationAfter); err != nil {
		t.Fatal(err)
	}
	if generationAfter != generationBefore {
		t.Fatalf("idle tick dirtied the Google outbox: %d -> %d", generationBefore, generationAfter)
	}
	session := scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{Title: "Work"}, Plan: &scheduler.Plan{Start: now.Add(9 * time.Hour), End: now.Add(10 * time.Hour)}}
	if _, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: &session}, now.Add(time.Minute), nil); err != nil {
		t.Fatalf("idle tick stale-revisioned an open draft: %v", err)
	}
}

func TestRuleChecksKnownReservationBeyondGenerationWindow(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	week := "2026-01-05"
	reservationWeek := "2026-07-06"
	w, err := s.SchedulerWeek(ctx, reservationWeek, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	reservation := scheduler.Session{Date: reservationWeek, Assignment: scheduler.Assignment{Title: "One-off"}, Plan: &scheduler.Plan{Start: time.Date(2026, 7, 6, 9, 0, 0, 0, time.UTC), End: time.Date(2026, 7, 6, 10, 0, 0, 0, time.UTC)}}
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: reservationWeek, Action: "session", Session: &reservation}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	w, err = s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	makeRule := func(start string) scheduler.Mutation {
		return scheduler.Mutation{Revision: w.Revision, Week: week, Action: "rule", Rule: &scheduler.Rule{Weekday: 1, LocalStart: start, DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "Weekly"}}}
	}
	_, err = s.SchedulerMutate(ctx, makeRule("09:00"), now, nil)
	var conflict *scheduler.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), reservationWeek) {
		t.Fatalf("overlapping recurrence should name future date %s; got %v", reservationWeek, err)
	}
	_, err = s.SchedulerMutate(ctx, makeRule("10:00"), now, nil)
	if err != nil {
		t.Fatalf("adjacent future reservation should allow recurrence: %v", err)
	}
}

func TestRuleChecksDatedBoundaryBeyondGenerationWindow(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	week := "2026-01-05"
	w, err := s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := scheduler.New().Settings
	settings.Dates["2026-07-06"] = scheduler.DayInterval{Start: "12:00", End: "20:30"}
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "settings", Settings: &settings}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "rule", Rule: &scheduler.Rule{Weekday: 1, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "Weekly"}}}, now, nil)
	if err == nil || !strings.Contains(err.Error(), "2026-07-06") {
		t.Fatalf("recurrence outside a dated day boundary should name 2026-07-06; got %v", err)
	}
	doc, err := s.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Rules) != 0 || len(doc.Sessions) != 0 {
		t.Fatalf("rejected rule changed saved schedule: rules=%d sessions=%d", len(doc.Rules), len(doc.Sessions))
	}
}

func TestRuleChecksOvernightReservationOnSchedulingDate(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	week := "2026-01-05"
	reservationDate := "2026-07-06"
	w, err := s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := scheduler.New().Settings
	settings.DefaultDay = scheduler.DayInterval{Start: "09:00", End: "02:00", NextDay: true}
	if _, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "settings", Settings: &settings}, now, nil); err != nil {
		t.Fatal(err)
	}
	w, err = s.SchedulerWeek(ctx, reservationDate, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	reservation := scheduler.Session{Date: reservationDate, Assignment: scheduler.Assignment{Title: "Overnight one-off"}, Plan: &scheduler.Plan{Start: time.Date(2026, 7, 7, 0, 30, 0, 0, time.UTC), End: time.Date(2026, 7, 7, 1, 30, 0, 0, time.UTC)}}
	if _, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: reservationDate, Action: "session", Session: &reservation}, now, nil); err != nil {
		t.Fatal(err)
	}
	w, err = s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "rule", Rule: &scheduler.Rule{Weekday: 1, LocalStart: "23:45", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "Overnight weekly"}}}, now, nil)
	var conflict *scheduler.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), reservationDate) {
		t.Fatalf("Monday overnight recurrence should collide with Tuesday 00:30 one-off on scheduling date %s; got %v", reservationDate, err)
	}
}

func TestRuleChecksMatchingOccurrenceInsideDistantBusySpan(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	week := "2026-01-05"
	w, err := s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	busy := []scheduler.Busy{{ID: "multi-day", Start: time.Date(2026, 7, 6, 8, 0, 0, 0, time.UTC), End: time.Date(2026, 7, 10, 17, 0, 0, 0, time.UTC)}}
	_, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "rule", Rule: &scheduler.Rule{Weekday: 3, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "Weekly"}}}, now, busy)
	var conflict *scheduler.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "2026-07-08") {
		t.Fatalf("recurrence inside a distant multi-day busy reservation should name 2026-07-08; got %v", err)
	}
}

func TestRuleChecksKnownFutureRuleWhenProbeOrdersItAfterNewRule(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	week := "2026-01-05"
	farDate := "2026-07-06"
	doc := scheduler.New()
	doc.Settings.Dates[farDate] = scheduler.DayInterval{Start: "08:00", End: "20:30"}
	doc.Rules["z-existing"] = scheduler.Rule{ID: "z-existing", Weekday: 1, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: farDate, Assignment: scheduler.Assignment{Title: "Existing future weekly"}}
	doc.Sessions["one-off"] = scheduler.Session{ID: "one-off", Date: farDate, Assignment: scheduler.Assignment{Title: "Adjacent one-off"}, State: "accepted", Plan: &scheduler.Plan{Start: time.Date(2026, 7, 6, 12, 0, 0, 0, time.UTC), End: time.Date(2026, 7, 6, 13, 0, 0, 0, time.UTC)}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.ExecContext(ctx, "INSERT INTO scheduler_state(id,document,reconciled_at) VALUES(1,$1::jsonb,$2)", raw, now); err != nil {
		t.Fatal(err)
	}
	w, err := s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "rule", Rule: &scheduler.Rule{Weekday: 1, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "New weekly"}}}, now, nil)
	var conflict *scheduler.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), farDate) {
		t.Fatalf("new recurrence should detect an existing unmaterialized future rule on %s; got %v", farDate, err)
	}
}

func TestRuleChecksPreservedFutureDateException(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)
	week := "2026-01-05"
	doc := scheduler.New()
	doc.Rules["existing"] = scheduler.Rule{ID: "existing", Weekday: 1, LocalStart: "08:00", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "Existing weekly"}}
	plan := &scheduler.Plan{Start: time.Date(2026, 7, 6, 9, 0, 0, 0, time.UTC), End: time.Date(2026, 7, 6, 10, 0, 0, 0, time.UTC)}
	doc.Sessions["existing:2026-07-06"] = scheduler.Session{ID: "existing:2026-07-06", RuleID: "existing", OccurrenceDate: "2026-07-06", Date: "2026-07-06", Exception: true, Assignment: scheduler.Assignment{Title: "Preserved exception"}, State: "accepted", Plan: plan}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.ExecContext(ctx, "INSERT INTO scheduler_state(id,document,reconciled_at) VALUES(1,$1::jsonb,$2)", raw, now); err != nil {
		t.Fatal(err)
	}
	w, err := s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SchedulerMutate(ctx, scheduler.Mutation{Revision: w.Revision, Week: week, Action: "rule", Rule: &scheduler.Rule{Weekday: 1, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{Title: "New weekly"}}}, now, nil)
	var conflict *scheduler.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "2026-07-06") {
		t.Fatalf("recurrence should conflict with preserved exception occurrence; got %v", err)
	}
	after, err := s.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := after.Sessions["existing:2026-07-06"]
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeJSON, afterJSON) || !got.Exception || got.RuleID != "existing" || !got.Plan.Start.Equal(plan.Start) || !got.Plan.End.Equal(plan.End) {
		t.Fatalf("rejected recurrence rewrote future exception/history: rules=%d sessions=%d exception=%+v", len(after.Rules), len(after.Sessions), got)
	}
	for id, session := range after.Sessions {
		if session.Date > scheduler.DateAdd(week, 62) && id != "existing:2026-07-06" {
			t.Fatalf("validation materialized intervening future occurrence %s", id)
		}
	}
}

func TestImportDoesNotFabricateAlreadySkippedOccurrence(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	// A document snapshot as it would look right after the anti-fabrication
	// guard skipped a newly-eligible-but-already-past occurrence: the rule
	// and an eligible goal exist, but no session was ever generated for the
	// Monday the rule matches, and the document is reconciled through that
	// same date. 2020-01-06 is a Monday, far enough in the past that this
	// doesn't depend on wall-clock time at test-run time.
	hours := 1.0
	doc := scheduler.Document{
		Revision:    uuid.NewString(),
		Settings:    scheduler.Settings{TimeZone: "UTC", Initialized: true, DefaultDay: scheduler.DayInterval{Start: "05:00", End: "20:30"}, Weekdays: map[string]scheduler.DayInterval{}, Dates: map[string]scheduler.DayInterval{}},
		Goals:       map[string]scheduler.Goal{"g": {ID: "g", Title: "G", StartDate: "2020-01-01", EndDate: "2030-01-01", DailyHours: &hours, Status: "planned"}},
		Sessions:    map[string]scheduler.Session{},
		Rules:       map[string]scheduler.Rule{"r": {ID: "r", Weekday: 1, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: "2020-01-06", Assignment: scheduler.Assignment{GoalID: "g"}}},
		ClosedWeeks: map[string][]scheduler.Goal{},
		LastDate:    "2020-01-06",
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.ExecContext(ctx, "INSERT INTO scheduler_state(id,document,reconciled_at) VALUES(1,$1::jsonb,$2)", raw, time.Date(2020, 1, 6, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err = s.Export(ctx, &archive); err != nil {
		t.Fatal(err)
	}
	dest := testStore(t)
	if _, err = dest.Import(ctx, bytes.NewReader(archive.Bytes()), Source{}, false); err != nil {
		t.Fatal(err)
	}
	restored, err := dest.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := restored.Sessions["r:2020-01-06"]; ok {
		t.Fatal("import fabricated an occurrence the export had already skipped")
	}
}
func TestSchedulerBackupRoundtripAndInitialTimeZone(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	if err := s.SchedulerInitializeTimeZone(ctx, "America/Chicago"); err != nil {
		t.Fatal(err)
	}
	if err := s.SchedulerInitializeTimeZone(ctx, "Asia/Tokyo"); err != nil {
		t.Fatal(err)
	}
	doc, err := s.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Settings.TimeZone != "America/Chicago" {
		t.Fatal("browser changed persisted zone")
	}
	var archive bytes.Buffer
	if err = s.Export(ctx, &archive); err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err = json.Unmarshal(archive.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if raw["scheduler"] == nil {
		t.Fatal("schedule missing from export")
	}
	dest := testStore(t)
	if _, err = dest.Import(ctx, bytes.NewReader(archive.Bytes()), Source{}, false); err != nil {
		t.Fatal(err)
	}
	restored, err := dest.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Settings.TimeZone != "America/Chicago" {
		t.Fatal("schedule not restored")
	}
}

func TestSchedulerAcceptedActualsSurviveExportImport(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	week := "2026-09-14"
	goalID := "22222222-2222-4222-8222-222222222222"
	before := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	w, err := s.SchedulerWeek(ctx, week, before, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan := scheduler.Session{Date: week, Assignment: scheduler.Assignment{GoalID: goalID}, Plan: &scheduler.Plan{Start: before.Add(time.Hour), End: before.Add(2 * time.Hour)}}
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Action: "session", Week: week, Revision: w.Revision, Session: &plan}, before, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Sessions) != 1 {
		t.Fatalf("planned sessions: %+v", w.Sessions)
	}
	plannedID := w.Sessions[0].ID
	now := time.Date(2026, 9, 15, 12, 0, 0, 0, time.UTC)
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Action: "actual", Week: week, Revision: w.Revision, ID: plannedID, Actual: &scheduler.Actual{Status: "skipped", Date: "wrong-date"}}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	forged := scheduler.Session{RuleID: "missing", OccurrenceDate: "bad", Date: "bad", Exception: true, Attention: "stale", ConflictIDs: []string{"other"}, Assignment: scheduler.Assignment{GoalID: goalID}}
	explicit := scheduler.Actual{Status: "explicit", Date: week, Start: before.Add(3 * time.Hour), End: before.Add(4 * time.Hour)}
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Action: "actual", Week: week, Revision: w.Revision, Session: &forged, Actual: &explicit}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Sessions) != 2 {
		t.Fatalf("actual sessions: %+v", w.Sessions)
	}
	var archive bytes.Buffer
	if err = s.Export(ctx, &archive); err != nil {
		t.Fatal(err)
	}
	dest := testStore(t)
	if _, err = dest.Import(ctx, bytes.NewReader(archive.Bytes()), Source{}, false); err != nil {
		t.Fatalf("accepted actuals rejected on import: %v", err)
	}
	checkRestoredActuals(t, dest, week, plannedID)
}

// checkRestoredActuals checks the imported schedule kept the skipped actual
// of plannedID and the explicit actual without its forged identity.
func checkRestoredActuals(t *testing.T, dest *Store, week, plannedID string) {
	t.Helper()
	restored, err := dest.SchedulerDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Sessions) != 2 || restored.Sessions[plannedID].Actual == nil || restored.Sessions[plannedID].Actual.Status != "skipped" || restored.Sessions[plannedID].Actual.Date != week {
		t.Fatalf("skipped actual lost: %+v", restored.Sessions)
	}
	var foundExplicit bool
	for _, session := range restored.Sessions {
		if session.Actual != nil && session.Actual.Status == "explicit" {
			foundExplicit = true
			if session.Date != week || session.RuleID != "" || session.OccurrenceDate != "" || session.Exception || session.Attention != "" || len(session.ConflictIDs) != 0 {
				t.Fatalf("forged identity survived roundtrip: %+v", session)
			}
		}
	}
	if !foundExplicit {
		t.Fatal("explicit actual lost")
	}
}

func TestFutureRuleValidationPreservesRecordedActualException(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	raw := bytes.Replace(fixture(t), []byte(`"endDate": "2026-09-14"`), []byte(`"endDate": "2026-12-31"`), 1)
	if _, err := s.Import(ctx, bytes.NewReader(raw), Source{}, false); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	week := "2026-09-14"
	w, err := s.SchedulerWeek(ctx, week, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	rule := scheduler.Rule{Weekday: 1, LocalStart: "09:00", DurationMinutes: 60, EffectiveFrom: week, Assignment: scheduler.Assignment{GoalID: "22222222-2222-4222-8222-222222222222"}}
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Week: week, Revision: w.Revision, Action: "rule", Rule: &rule}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Sessions) != 1 {
		t.Fatalf("initial occurrences=%+v", w.Sessions)
	}
	original := w.Sessions[0]
	actual := scheduler.Actual{Status: "explicit", Date: week, Start: now.Add(-2 * time.Hour), End: now.Add(-time.Hour)}
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Week: week, Revision: w.Revision, Action: "actual", ID: original.ID, Actual: &actual}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	rule.LocalStart = "10:00"
	w, err = s.SchedulerMutate(ctx, scheduler.Mutation{Week: week, Revision: w.Revision, Action: "rule", ID: original.RuleID, EffectiveFrom: week, Rule: &rule}, now, nil)
	if err != nil {
		t.Fatalf("future template edit rejected preserved actual exception: %v", err)
	}
	checkPreservedException(t, s, w, original, actual, now)
}

// checkPreservedException checks a template edit kept the recorded actual of
// original as an exception and generates future plans from the new template.
func checkPreservedException(t *testing.T, s *Store, w scheduler.Week, original scheduler.Session, actual scheduler.Actual, now time.Time) {
	t.Helper()
	ctx := context.Background()
	doc, err := s.SchedulerDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved, ok := doc.Sessions[original.ID]
	if !ok || saved.Actual == nil || *saved.Actual != actual || saved.Plan == nil || *saved.Plan != *original.Plan || !saved.Exception || saved.State != "attention" || saved.RuleID == original.RuleID {
		t.Fatalf("template edit changed recorded history: %+v", saved)
	}
	if len(w.Sessions) != 1 || len(w.Goals) != 1 || w.Goals[0].ActualHours != 1 {
		t.Fatalf("actual duplicated or hidden: sessions=%+v goals=%+v", w.Sessions, w.Goals)
	}
	future, err := s.SchedulerWeek(ctx, "2026-09-21", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(future.Sessions) != 1 || future.Sessions[0].Plan.Start.Hour() != 10 || future.Sessions[0].Actual != nil || future.Sessions[0].RuleID != saved.RuleID {
		t.Fatalf("new template did not generate future plan: %+v", future.Sessions)
	}
}

func TestSchedulerNewStepIsCreatedOnlyWithTheSave(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	goal := dependencyGoal(uuid.NewString())
	goal["startDate"], goal["endDate"], goal["title"] = "2030-01-01", "2030-12-31", "Job search"
	saved, err := s.Save(ctx, "goal", goal, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	f := &newStepFixture{t: t, s: s, goalID: as[string](t, saved.Entry["id"]), now: now, later: now.Add(20 * time.Hour)}
	w, err := s.SchedulerWeek(ctx, "2030-01-07", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.checkRejectedSaves(w)
	w = f.checkSessionStep(w)
	f.checkReservationConflict(w)
	w = f.checkActualSteps()
	w = f.checkRuleStep(w)
	w = f.checkOccurrenceStep(w)
	f.checkRuleClashAndEdit(w)
	f.checkClosedGoals()
	f.checkStepLimit()
	f.checkStaleGoalEdit()
}

// newStepFixture is the goal and clock TestSchedulerNewStepIsCreatedOnlyWithTheSave
// builds on: sessions are planned from now and actuals recorded at later.
type newStepFixture struct {
	t          *testing.T
	s          *Store
	goalID     string
	now, later time.Time
}

// stepTitles returns the titles of the goal's steps.
func (f *newStepFixture) stepTitles() []string {
	f.t.Helper()
	r, e := f.s.Detail(context.Background(), "goal", f.goalID)
	if e != nil {
		f.t.Fatal(e)
	}
	steps := as[[]any](f.t, r.Entry["steps"])
	titles := make([]string, 0, len(steps))
	for _, v := range steps {
		titles = append(titles, as[string](f.t, as[map[string]any](f.t, v)["title"]))
	}
	return titles
}

// session plans an hour on the goal starting hour hours after now.
func (f *newStepFixture) session(hour int) *scheduler.Session {
	return &scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{GoalID: f.goalID}, Plan: &scheduler.Plan{Start: f.now.Add(time.Duration(hour) * time.Hour), End: f.now.Add(time.Duration(hour+1) * time.Hour)}}
}

// week returns the week as seen at later.
func (f *newStepFixture) week() scheduler.Week {
	f.t.Helper()
	w, err := f.s.SchedulerWeek(context.Background(), "2030-01-07", f.later, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return w
}

// mutate applies m at the given time.
func (f *newStepFixture) mutate(m scheduler.Mutation, at time.Time) (scheduler.Week, error) {
	return f.s.SchedulerMutate(context.Background(), m, at, nil)
}

// unplannedOn records an unplanned hour on goal with a new step title.
func (f *newStepFixture) unplannedOn(goal string, hour int, title string) error {
	f.t.Helper()
	w := f.week()
	session := scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{GoalID: goal}}
	_, e := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "actual", Session: &session, Actual: &scheduler.Actual{Status: "explicit", Date: "2030-01-07", Start: f.now.Add(time.Duration(hour) * time.Hour), End: f.now.Add(time.Duration(hour+1) * time.Hour)}, NewStep: &scheduler.NewStep{Title: title}}, f.later)
	return e
}

// checkRejectedSaves checks rejected saves leave the goal's steps unchanged.
// "invalid plan" writes the step and then rolls it back.
func (f *newStepFixture) checkRejectedSaves(w scheduler.Week) {
	t := f.t
	t.Helper()
	for name, c := range map[string]struct {
		m    scheduler.Mutation
		want string
	}{
		"stale revision": {scheduler.Mutation{Revision: "stale", Week: w.Week, Action: "session", Session: f.session(15), NewStep: &scheduler.NewStep{Title: "Stale"}}, "content changed"},
		"blank title":    {scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: f.session(15), NewStep: &scheduler.NewStep{Title: "  "}}, "enter a subgoal title"},
		"no goal":        {scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: &scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{Title: "Lunch"}, Plan: f.session(15).Plan}, NewStep: &scheduler.NewStep{Title: "Orphan"}}, "needs a goal assignment"},
		"invalid plan":   {scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: &scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{GoalID: f.goalID}}, NewStep: &scheduler.NewStep{Title: "Orphan"}}, "plans must start in the future"},
	} {
		if _, err := f.mutate(c.m, f.now); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %v", name, err)
		}
		if got := f.stepTitles(); len(got) != 0 {
			t.Fatalf("%s: steps %v", name, got)
		}
	}
}

// checkSessionStep saves a session with a new step and checks the step and
// its assignment, and that an editor holding the older revision conflicts.
func (f *newStepFixture) checkSessionStep(w scheduler.Week) scheduler.Week {
	t := f.t
	t.Helper()
	beforeSave := w.Revision
	w, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: f.session(15), NewStep: &scheduler.NewStep{Title: " Write cover letter "}}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.stepTitles(); len(got) != 1 || got[0] != "Write cover letter" {
		t.Fatalf("steps %v", got)
	}
	if len(w.Sessions) != 1 || w.Sessions[0].Assignment.StepID == "" || w.Sessions[0].Assignment.Title != "Write cover letter" || w.Sessions[0].Assignment.GoalTitle != "Job search" {
		t.Fatalf("session %+v", w.Sessions)
	}
	if len(w.Goals) != 1 || len(w.Goals[0].Goal.Steps) != 1 || w.Goals[0].Goal.Steps[0].ID != w.Sessions[0].Assignment.StepID {
		t.Fatalf("week goals %+v", w.Goals)
	}

	// An editor still holding the revision from before that save gets a retryable conflict and creates no step.
	if _, err = f.mutate(scheduler.Mutation{Revision: beforeSave, Week: w.Week, Action: "session", Session: f.session(17), NewStep: &scheduler.NewStep{Title: "Stale editor"}}, f.now); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale editor: %v", err)
	}
	if got := f.stepTitles(); len(got) != 1 {
		t.Fatalf("steps after stale editor %v", got)
	}
	return w
}

// checkReservationConflict checks a reservation conflict rejects the save
// after writing the step, and the step rolls back.
func (f *newStepFixture) checkReservationConflict(w scheduler.Week) {
	t := f.t
	t.Helper()
	rejected, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", Session: f.session(15), NewStep: &scheduler.NewStep{Title: "Overlap"}}, f.now)
	if _, ok := errors.AsType[*scheduler.ConflictError](err); !ok {
		t.Fatalf("overlap: %v", err)
	}
	if len(rejected.Goals) != 1 || len(rejected.Goals[0].Goal.Steps) != 1 {
		t.Fatalf("rejected week shows rolled-back step: %+v", rejected.Goals)
	}
	if got := f.stepTitles(); len(got) != 1 {
		t.Fatalf("steps after conflict %v", got)
	}
}

// checkActualSteps checks recording work on a planned session can't add a
// step, while unplanned actual work can.
func (f *newStepFixture) checkActualSteps() scheduler.Week {
	t := f.t
	t.Helper()
	// Recording work on that planned session can't add a step: it keeps its assignment.
	w := f.week()
	planned := w.Sessions[0]
	_, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "actual", ID: planned.ID, Session: &planned, Actual: &scheduler.Actual{Status: "explicit", Date: "2030-01-07", Start: planned.Plan.Start, End: planned.Plan.End}, NewStep: &scheduler.NewStep{Title: "Orphan"}}, f.later)
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "existing session") {
		t.Fatalf("planned actual: %v", err)
	}
	if got := f.stepTitles(); len(got) != 1 {
		t.Fatalf("steps after planned actual %v", got)
	}

	// Unplanned actual work can take a new step.
	unplanned := scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{GoalID: f.goalID}}
	w, err = f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "actual", Session: &unplanned, Actual: &scheduler.Actual{Status: "explicit", Date: "2030-01-07", Start: f.now.Add(17 * time.Hour), End: f.now.Add(18 * time.Hour)}, NewStep: &scheduler.NewStep{Title: "Log unplanned"}}, f.later)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.stepTitles(); len(got) != 2 || got[1] != "Log unplanned" {
		t.Fatalf("steps %v", got)
	}
	logged := false
	for _, ses := range w.Sessions {
		logged = logged || ses.Actual != nil && ses.Assignment.Title == "Log unplanned" && ses.Assignment.StepID != ""
	}
	if !logged {
		t.Fatalf("unplanned actual not linked: %+v", w.Sessions)
	}
	return w
}

// checkRuleStep checks recurring rules get the new step too.
func (f *newStepFixture) checkRuleStep(w scheduler.Week) scheduler.Week {
	t := f.t
	t.Helper()
	rule := &scheduler.Rule{Weekday: 2, LocalStart: "11:00", DurationMinutes: 60, EffectiveFrom: "2030-01-08", Assignment: scheduler.Assignment{GoalID: f.goalID}}
	w, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "rule", EffectiveFrom: "2030-01-08", Rule: rule, NewStep: &scheduler.NewStep{Title: "Practice interviews"}}, f.later)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.stepTitles(); len(got) != 3 || got[2] != "Practice interviews" {
		t.Fatalf("steps %v", got)
	}
	if len(w.Rules) != 1 || w.Rules[0].Assignment.Title != "Practice interviews" || w.Rules[0].Assignment.StepID != w.Goals[0].Goal.Steps[2].ID {
		t.Fatalf("rules %+v", w.Rules)
	}
	return w
}

// checkOccurrenceStep checks a "This date" edit of a rule occurrence saves
// as an exception and can take a new step.
func (f *newStepFixture) checkOccurrenceStep(w scheduler.Week) scheduler.Week {
	t := f.t
	t.Helper()
	var occurrence scheduler.Session
	for _, ses := range w.Sessions {
		if ses.RuleID != "" && ses.Date == "2030-01-08" {
			occurrence = ses
		}
	}
	if occurrence.ID == "" {
		t.Fatalf("no rule occurrence: %+v", w.Sessions)
	}
	occurrence.Exception = true // as the editor's draftMutation sends a "This date" edit
	ruleStep := w.Rules[0].Assignment.StepID
	w, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "session", ID: occurrence.ID, Session: &occurrence, NewStep: &scheduler.NewStep{Title: "Mock interview"}}, f.later)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.stepTitles(); len(got) != 4 || got[3] != "Mock interview" {
		t.Fatalf("steps %v", got)
	}
	found := false
	for _, ses := range w.Sessions {
		if ses.ID == occurrence.ID {
			found = true
			if !ses.Exception || ses.Assignment.Title != "Mock interview" || ses.Assignment.StepID == "" || ses.Assignment.StepID == ruleStep {
				t.Fatalf("exception %+v", ses)
			}
		}
	}
	if !found || w.Rules[0].Assignment.StepID != ruleStep {
		t.Fatalf("occurrence found=%v rules %+v", found, w.Rules)
	}
	return w
}

// checkRuleClashAndEdit checks a clashing recurring plan adds no step, and a
// "This and future" edit of an existing rule can take one.
func (f *newStepFixture) checkRuleClashAndEdit(w scheduler.Week) {
	t := f.t
	t.Helper()
	// A recurring plan that collides with the first rule's occurrence is rejected and adds no step.
	clash := &scheduler.Rule{Weekday: 2, LocalStart: "11:30", DurationMinutes: 60, EffectiveFrom: "2030-01-08", Assignment: scheduler.Assignment{GoalID: f.goalID}}
	if _, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "rule", EffectiveFrom: "2030-01-08", Rule: clash, NewStep: &scheduler.NewStep{Title: "Clash"}}, f.later); err == nil || !strings.Contains(err.Error(), "Recurring plan needs placement") {
		t.Fatalf("clashing rule: %v", err)
	}
	if got := f.stepTitles(); len(got) != 4 {
		t.Fatalf("steps after rule clash %v", got)
	}

	// "This and future" edits an existing rule and can take a new step.
	w = f.week()
	existing := w.Rules[0]
	existing.LocalStart = "13:00"
	w, err := f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "rule", ID: existing.ID, EffectiveFrom: "2030-01-08", Rule: &existing, NewStep: &scheduler.NewStep{Title: "Weekly retro"}}, f.later)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.stepTitles(); len(got) != 5 || got[4] != "Weekly retro" {
		t.Fatalf("steps %v", got)
	}
	retro := false
	for _, r := range w.Rules {
		retro = retro || r.LocalStart == "13:00" && r.Assignment.Title == "Weekly retro" && r.Assignment.StepID == w.Goals[0].Goal.Steps[4].ID
	}
	if !retro {
		t.Fatalf("rules %+v", w.Rules)
	}
}

// checkClosedGoals checks a done or dropped goal takes no new step, even
// through unplanned actual work.
func (f *newStepFixture) checkClosedGoals() {
	t := f.t
	t.Helper()
	ctx := context.Background()
	for _, status := range []string{"done", "dropped"} {
		finished := dependencyGoal(uuid.NewString())
		finished["startDate"], finished["endDate"], finished["status"] = "2030-01-01", "2030-12-31", status
		if _, err := f.s.Save(ctx, "goal", finished, nil); err != nil {
			t.Fatal(err)
		}
		if e := f.unplannedOn(as[string](t, finished["id"]), 18, "Too late"); !errors.Is(e, ErrInvalid) || !strings.Contains(e.Error(), status+" goal") {
			t.Fatalf("%s goal: %v", status, e)
		}
		if r, e := f.s.Detail(ctx, "goal", as[string](t, finished["id"])); e != nil || len(as[[]any](t, r.Entry["steps"])) != 0 {
			t.Fatalf("%s goal steps: %v %v", status, r.Entry["steps"], e)
		}
	}
}

// checkStepLimit checks the 200-step limit allows the 200th subgoal and
// refuses the 201st, and a deleted goal explains itself.
func (f *newStepFixture) checkStepLimit() {
	t := f.t
	t.Helper()
	full := dependencyGoal(uuid.NewString())
	full["startDate"], full["endDate"] = "2030-01-01", "2030-12-31"
	steps := make([]any, 0, 199)
	for range 199 {
		steps = append(steps, map[string]any{"id": uuid.NewString(), "title": "Step", "done": false})
	}
	full["steps"] = steps
	if _, err := f.s.Save(context.Background(), "goal", full, nil); err != nil {
		t.Fatal(err)
	}
	if e := f.unplannedOn(as[string](t, full["id"]), 12, "200th"); e != nil {
		t.Fatalf("200th: %v", e)
	}
	if e := f.unplannedOn(as[string](t, full["id"]), 13, "201st"); !errors.Is(e, ErrInvalid) || !strings.Contains(e.Error(), "200 subgoals") {
		t.Fatalf("limit: %v", e)
	}
	if r, e := f.s.Detail(context.Background(), "goal", as[string](t, full["id"])); e != nil || len(as[[]any](t, r.Entry["steps"])) != 200 {
		t.Fatalf("limit steps: %d %v", len(as[[]any](t, r.Entry["steps"])), e)
	}

	// A goal deleted after the editor opened explains itself instead of a bare not-found.
	if e := f.unplannedOn(uuid.NewString(), 14, "Ghost"); !errors.Is(e, ErrInvalid) || !strings.Contains(e.Error(), "no longer exists") {
		t.Fatalf("missing goal: %v", e)
	}
}

// checkStaleGoalEdit checks a goal edited elsewhere (here: a step added on
// the timeline) makes an open editor stale, the save is refused and the edit
// survives, and that actions without an assignment refuse a new subgoal.
func (f *newStepFixture) checkStaleGoalEdit() {
	t := f.t
	t.Helper()
	ctx := context.Background()
	w := f.week()
	staleWeek := w.Revision
	current, err := f.s.Detail(ctx, "goal", f.goalID)
	if err != nil {
		t.Fatal(err)
	}
	current.Entry["steps"] = append(as[[]any](t, current.Entry["steps"]), map[string]any{"id": uuid.NewString(), "title": "From timeline", "done": false})
	if _, err = f.s.Save(ctx, "goal", current.Entry, &current.Revision); err != nil {
		t.Fatal(err)
	}
	unplanned2 := scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{GoalID: f.goalID}}
	if _, err = f.mutate(scheduler.Mutation{Revision: staleWeek, Week: w.Week, Action: "actual", Session: &unplanned2, Actual: &scheduler.Actual{Status: "explicit", Date: "2030-01-07", Start: f.now.Add(10 * time.Hour), End: f.now.Add(11 * time.Hour)}, NewStep: &scheduler.NewStep{Title: "Stale"}}, f.later); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale after goal edit: %v", err)
	}
	if got := f.stepTitles(); got[len(got)-1] != "From timeline" || slices.Contains(got, "Stale") {
		t.Fatalf("steps after goal edit %v", got)
	}

	// Actions that carry no assignment refuse a new subgoal with their own message.
	w = f.week()
	if _, err = f.mutate(scheduler.Mutation{Revision: w.Revision, Week: w.Week, Action: "cancel", ID: "x", NewStep: &scheduler.NewStep{Title: "Nope"}}, f.later); err == nil || !strings.Contains(err.Error(), "only be added when saving") {
		t.Fatalf("cancel: %v", err)
	}
}

func TestSchedulerFailedApplyRestoresDocument(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	goal := dependencyGoal(uuid.NewString())
	goal["startDate"], goal["endDate"] = "2030-01-01", "2030-12-31"
	saved, err := s.Save(ctx, "goal", goal, nil)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx)
	d := scheduler.New()
	baseline, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	// The new step makes Reconcile add the goal to d before Apply rejects the
	// session for having no plan.
	m := scheduler.Mutation{Week: "2030-01-07", Action: "session", Session: &scheduler.Session{Date: "2030-01-07", Assignment: scheduler.Assignment{GoalID: as[string](t, saved.Entry["id"])}}, NewStep: &scheduler.NewStep{Title: "Orphan"}}
	if _, err = schedulerApply(ctx, tx, &d, &m, "2030-01-07", now, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("apply: %v", err)
	}
	after, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, baseline) {
		t.Fatalf("document changed by failed apply:\n got %s\nwant %s", after, baseline)
	}
}
