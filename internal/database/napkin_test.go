package database

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// TestNapkinConcurrentAnswers races answers to one step: exactly one is stored and the rest get
// ErrNapkinAnswered; on the last step, the round finishes once.
func TestNapkinConcurrentAnswers(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	const racers = 8
	r, err := s.CreateNapkinRound(ctx, "drill", "tier:1", 7, "2026", 2, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	race := func(index int) []error {
		errs := make([]error, racers)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range racers {
			wg.Go(func() {
				<-start
				errs[i] = s.SaveNapkinAnswer(ctx, r.ID, index, play.Answer{Skill: "nic", Tier: 1, Score: new(i), Points: i, Source: play.SourceAuto, Status: play.StatusFinal})
			})
		}
		close(start)
		wg.Wait()
		return errs
	}
	for index := range 2 {
		stored := 0
		for _, err := range race(index) {
			switch {
			case err == nil:
				stored++
			case !errors.Is(err, ErrNapkinAnswered):
				t.Fatalf("step %d: %v", index, err)
			}
		}
		if stored != 1 {
			t.Fatalf("step %d stored %d times", index, stored)
		}
	}
	got, err := s.NapkinRound(ctx, r.ID)
	if err != nil || len(got.Answers) != 2 || got.FinishedAt == nil {
		t.Fatal(got, err)
	}
	// The round finished in the winning answer's transaction: no later racer moved the time.
	var answeredAt time.Time
	if err = s.DB.QueryRowContext(ctx, "SELECT answered_at FROM napkin_answers WHERE round_id=$1 AND step_index=1", r.ID).Scan(&answeredAt); err != nil || !answeredAt.Equal(*got.FinishedAt) {
		t.Fatal("finished_at", got.FinishedAt, "answered_at", answeredAt, err)
	}
}

func TestNapkinRoundLifecycle(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.CurrentNapkinRound(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal("current round with none stored:", err)
	}
	r, err := s.CreateNapkinRound(ctx, "drill", "tier:1", -42, "2026", 2, time.Now())
	if err != nil || r.ID == 0 || r.Seed != -42 || r.StepCount != 2 || r.FinishedAt != nil || r.StartedAt.IsZero() || r.Answers == nil {
		t.Fatal(r, err)
	}
	raw, value := "1.2k", 1200.0
	first := play.Answer{Skill: "per_sec", Tier: 1, Raw: &raw, Value: &value, Score: new(100), Points: 10, Source: play.SourceAuto, Status: play.StatusFinal, OpenBook: true}
	for _, c := range []struct {
		index int
		want  error
	}{{1, ErrNapkinOutOfOrder}, {2, ErrNotFound}, {-1, ErrNotFound}} {
		if err = s.SaveNapkinAnswer(ctx, r.ID, c.index, first); !errors.Is(err, c.want) {
			t.Fatalf("step %d: %v", c.index, err)
		}
	}
	if err = s.SaveNapkinAnswer(ctx, r.ID+100, 0, first); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing round:", err)
	}
	if err = s.SaveNapkinAnswer(ctx, r.ID, 0, first); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveNapkinAnswer(ctx, r.ID, 0, first); !errors.Is(err, ErrNapkinAnswered) {
		t.Fatal("answered twice:", err)
	}
	current, err := s.CurrentNapkinRound(ctx)
	if err != nil || current.ID != r.ID || len(current.Answers) != 1 || *current.Answers[0].Raw != raw || *current.Answers[0].Value != value || !current.Answers[0].OpenBook || current.Answers[0].Feedback != nil {
		t.Fatal(current, err)
	}
	skipped := play.Answer{Skill: "nic", Tier: 1, Skipped: true, Source: play.SourceAuto, Status: play.StatusFinal}
	if err = s.SaveNapkinAnswer(ctx, r.ID, 1, skipped); err != nil {
		t.Fatal(err)
	}
	done, err := s.NapkinRound(ctx, r.ID)
	if err != nil || done.FinishedAt == nil || len(done.Answers) != 2 || !done.Answers[1].Skipped || done.Answers[1].Score != nil || done.Answers[1].Raw != nil {
		t.Fatal(done, err)
	}
	if _, err = s.CurrentNapkinRound(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal("a finished round is current:", err)
	}
	if _, err = s.NapkinRound(ctx, r.ID+100); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing round:", err)
	}
}

func TestNapkinTicks(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	r, err := s.CreateNapkinRound(ctx, "scenario", "shortener", 1, "2026", 2, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveNapkinAnswer(ctx, r.ID, 0, play.Answer{Skill: "peak_rate", Tier: 5, Score: new(80), Points: 24, Source: play.SourceAuto, Status: play.StatusFinal}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveNapkinTicks(ctx, r.ID, 0, play.Ticks{}, false, 0); !errors.Is(err, play.ErrTicksLocked) {
		t.Fatal("ticks on an auto-graded step:", err)
	}
	text := "scale reads"
	if err = s.SaveNapkinAnswer(ctx, r.ID, 1, play.Answer{Skill: "design", Tier: 5, Raw: &text, Source: play.SourceSelf, Status: play.StatusFinal}); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveNapkinTicks(ctx, r.ID, 1, play.Ticks{Points: []string{"read_path"}, Flags: []string{}}, false, 25); err != nil {
		t.Fatal(err)
	}
	got, _ := s.NapkinRound(ctx, r.ID)
	if a := got.Answers[1]; a.Feedback == nil || a.Feedback.Saved || a.Feedback.Ticks.Points[0] != "read_path" || a.Score != nil {
		t.Fatal("unsaved ticks:", a)
	}
	if err = s.SaveNapkinTicks(ctx, r.ID, 1, play.Ticks{Points: []string{"read_path", "one_primary"}, Flags: []string{}}, true, 45); err != nil {
		t.Fatal(err)
	}
	got, _ = s.NapkinRound(ctx, r.ID)
	if a := got.Answers[1]; !a.Feedback.Saved || len(a.Feedback.Ticks.Points) != 2 || a.Score == nil || *a.Score != 45 {
		t.Fatal("saved ticks:", a)
	}
	if err = s.SaveNapkinTicks(ctx, r.ID, 1, play.Ticks{}, true, 0); !errors.Is(err, play.ErrTicksLocked) {
		t.Fatal("ticks after saving:", err)
	}
}

func TestNapkinAnswersAndHistory(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	ids := make([]int64, 0, 3)
	for i := range 3 {
		r, err := s.CreateNapkinRound(ctx, "drill", "mixed", int64(i), "2026", 1, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err = s.SaveNapkinAnswer(ctx, r.ID, 0, play.Answer{Skill: "nic", Tier: 1, Score: new(10 * i), Points: i, Source: play.SourceAuto, Status: play.StatusFinal}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
	}
	open, err := s.CreateNapkinRound(ctx, "drill", "tier:1", 9, "2026", 8, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.NapkinAnswers(ctx, nil)
	if err != nil || len(all) != 3 || *all[0].Score != 0 || *all[2].Score != 20 {
		t.Fatal(all, err)
	}
	before, err := s.NapkinAnswers(ctx, &open.StartedAt)
	if err != nil || len(before) != 3 {
		t.Fatal(before, err)
	}
	past := open.StartedAt.Add(-time.Hour)
	none, err := s.NapkinAnswers(ctx, &past)
	if err != nil || len(none) != 0 {
		t.Fatal(none, err)
	}

	page, more, err := s.NapkinHistory(ctx, 2, 0)
	if err != nil || !more || len(page) != 2 || page[0].ID != ids[2] || page[1].ID != ids[1] || len(page[0].Answers) != 1 || *page[0].Answers[0].Score != 20 {
		t.Fatal(page, more, err)
	}
	page, more, err = s.NapkinHistory(ctx, 2, 2)
	if err != nil || more || len(page) != 1 || page[0].ID != ids[0] {
		t.Fatal(page, more, err)
	}
}

// TestNapkinProgressCutoff checks that a cutoff splits the answers for good: it waits for an
// answer being written, which lands before it, and the round stores it.
func TestNapkinProgressCutoff(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	r, err := s.CreateNapkinRound(ctx, "drill", "tier:1", 1, "2026", 2, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx)
	if _, err = tx.ExecContext(ctx, "INSERT INTO napkin_answers(round_id, step_index, skill, tier, score) VALUES($1, 0, 'nic', 1, 90)", r.ID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		cutoff time.Time
		err    error
	}
	done := make(chan result, 1)
	go func() {
		cutoff, cutoffErr := s.NapkinProgressCutoff(ctx)
		done <- result{cutoff, cutoffErr}
	}()
	select {
	case got := <-done:
		t.Fatal("cutoff read while an answer was being written:", got)
	case <-time.After(200 * time.Millisecond):
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	before, err := s.NapkinAnswers(ctx, &got.cutoff)
	if err != nil || len(before) != 1 {
		t.Fatal("the answer written during the cutoff must be before it:", before, err)
	}
	if err = s.SaveNapkinAnswer(ctx, r.ID, 1, play.Answer{Skill: "nic", Tier: 1, Score: new(10), Source: play.SourceAuto, Status: play.StatusFinal}); err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateNapkinRound(ctx, "drill", "tier:1", 3, "2026", 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if before, err = s.NapkinAnswers(ctx, &got.cutoff); err != nil || len(before) != 1 {
		t.Fatal("an answer stored after the cutoff must be after it:", before, err)
	}

	// An answer whose transaction began before the cutoff but inserts after it is timed after it:
	// answers take clock_timestamp(), not the transaction start.
	early, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(early)
	var began time.Time
	if err = early.QueryRowContext(ctx, "SELECT now()").Scan(&began); err != nil {
		t.Fatal(err)
	}
	late, err := s.NapkinProgressCutoff(ctx)
	if err != nil || !began.Before(late) {
		t.Fatal("cutoff", late, "transaction began", began, err)
	}
	if _, err = early.ExecContext(ctx, "INSERT INTO napkin_answers(round_id, step_index, skill, tier, score) VALUES($1, 0, 'nic', 1, 50)", other.ID); err != nil {
		t.Fatal(err)
	}
	if err = early.Commit(); err != nil {
		t.Fatal(err)
	}
	if before, err = s.NapkinAnswers(ctx, &late); err != nil || len(before) != 2 {
		t.Fatal("an answer inserted after the cutoff must be after it, whenever its transaction began:", before, err)
	}

	round, err := s.CreateNapkinRound(ctx, "drill", "tier:1", 2, "2026", 8, got.cutoff)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.NapkinRound(ctx, round.ID)
	if err != nil || !stored.ProgressCutoff.Equal(got.cutoff) || !round.ProgressCutoff.Equal(got.cutoff) {
		t.Fatal("progress cutoff not stored:", stored.ProgressCutoff, round.ProgressCutoff, got.cutoff, err)
	}
}
