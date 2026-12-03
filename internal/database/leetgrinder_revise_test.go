package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func TestReviseLeetgrinderComplexity(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	saved, err := s.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 10, Source: "extension", TimeComplexity: "O(n)", SpaceComplexity: "O(n)", Code: "return []", CodeLanguage: "python3"}, "")
	if err != nil {
		t.Fatal(err)
	}
	// Before an analysis there is nothing to answer.
	if _, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, saved.Revision, "O(n²)", "O(1)"); !errors.Is(err, ErrConflict) {
		t.Fatalf("revise before analysis: %v", err)
	}
	// A clean analysis has nothing to answer either.
	finishLeetgrinderAnalysis(t, s, leetgrinder.AnalysisResult{ActualTime: "O(n)", ActualSpace: "O(n)", TimeMatches: new(true), SpaceMatches: new(true), Optimal: true})
	if _, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, saved.Revision, "O(n)", "O(n)"); !errors.Is(err, ErrConflict) {
		t.Fatalf("revise a clean analysis: %v", err)
	}
	if err = s.RequeueLeetgrinderAnalysis(ctx, "two-sum", saved.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Re-analyse gives the attempt a new revision, so forms opened before it are stale.
	stale := saved.Revision
	saved = leetgrinderCard(t, s).Last
	if saved.Revision == stale {
		t.Fatal("re-analyse kept the attempt revision")
	}

	result := leetgrinder.AnalysisResult{ActualTime: "O(n²)", ActualSpace: "O(1)", TimeMatches: new(false), SpaceMatches: new(false), Optimal: false, Explanation: "Nested loops."}
	finishLeetgrinderAnalysis(t, s, result)
	if card := leetgrinderCard(t, s); card.Flag == nil || !card.Flag.TimeWrong {
		t.Fatalf("analysis flag %+v", card.Flag)
	}

	for name, tc := range map[string]struct {
		slug, id, revision, time, space string
		want                            error
	}{
		"stale revision":   {"two-sum", saved.ID, uuid.NewString(), "O(n²)", "O(1)", ErrConflict},
		"garbage revision": {"two-sum", saved.ID, "nope", "O(n²)", "O(1)", ErrConflict},
		"no revision":      {"two-sum", saved.ID, "", "O(n²)", "O(1)", ErrConflict},
		"unknown attempt":  {"two-sum", uuid.NewString(), saved.Revision, "O(n²)", "O(1)", ErrNotFound},
		"other problem":    {"valid-anagram", saved.ID, saved.Revision, "O(n²)", "O(1)", ErrNotFound},
		"bad id":           {"two-sum", "nope", saved.Revision, "O(n²)", "O(1)", ErrNotFound},
		"not normalised":   {"two-sum", saved.ID, saved.Revision, "O(n^2)", "O(1)", ErrInvalid},
		"missing space":    {"two-sum", saved.ID, saved.Revision, "O(n²)", "", ErrInvalid},
		"not a complexity": {"two-sum", saved.ID, saved.Revision, "n", "O(1)", ErrInvalid},
	} {
		if _, err = s.ReviseLeetgrinderComplexity(ctx, tc.slug, tc.id, tc.revision, tc.time, tc.space); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}

	revised, err := s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, saved.Revision, "O(n²)", "O(1)")
	if err != nil {
		t.Fatal(err)
	}
	if revised.RevisedTime != "O(n²)" || revised.RevisedSpace != "O(1)" || revised.RevisedAt.IsZero() || revised.Revision == saved.Revision || revised.TimeComplexity != "O(n)" || revised.SpaceComplexity != "O(n)" {
		t.Fatalf("revised %+v", revised)
	}
	state, err := s.LeetgrinderState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The analysis stays current: a revision is not an analysed input, so
	// nothing is queued and the original verdicts still count for accuracy.
	if an := state.Analyses[saved.ID]; !an.Done() || an.TimeMatches == nil || *an.TimeMatches {
		t.Fatalf("analysis after revision %+v", an)
	}
	// Still not optimal: O(n²) is not two-sum's O(n) optimum.
	if card := leetgrinderCard(t, s); card.Flag == nil || card.Flag.TimeWrong || card.Flag.SpaceWrong || !card.Flag.NotOptimal {
		t.Fatalf("flag after revision %+v", card.Flag)
	}
	// A revision to the optimum answers the not-optimal verdict too.
	if revised, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, revised.Revision, "O(n)", "O(n)"); err != nil {
		t.Fatal(err)
	}
	if card := leetgrinderCard(t, s); card.Flag != nil || card.Reviewable() {
		t.Fatalf("flag after revision to the optimum %+v", card.Flag)
	}

	// A correction that keeps the analysed inputs keeps the revision.
	notes := revised
	notes.Notes = "Two pointers"
	corrected, err := s.SaveLeetgrinderAttempt(ctx, notes, revised.Revision)
	if err != nil || corrected.RevisedTime != "O(n)" || corrected.RevisedAt.IsZero() {
		t.Fatalf("notes correction %+v %v", corrected, err)
	}
	// Re-analyse replaces the assessment the revision answered, so it clears it.
	if err = s.RequeueLeetgrinderAnalysis(ctx, "two-sum", saved.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	finishLeetgrinderAnalysis(t, s, result)
	if card := leetgrinderCard(t, s); card.Flag == nil || !card.Flag.TimeWrong || card.Last.Revised() {
		t.Fatalf("flag after re-analyse %+v revised %v", card.Flag, card.Last.Revised())
	}
	if _, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, corrected.Revision, "O(n)", "O(n)"); !errors.Is(err, ErrConflict) {
		t.Fatalf("revise from a form opened before re-analyse: %v", err)
	}
	if corrected, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, leetgrinderCard(t, s).Last.Revision, "O(n)", "O(n)"); err != nil {
		t.Fatal(err)
	}
	// One that changes a stated value queues a fresh analysis and retires it.
	stated := corrected
	stated.TimeComplexity = "O(n log n)"
	corrected, err = s.SaveLeetgrinderAttempt(ctx, stated, corrected.Revision)
	if err != nil || corrected.RevisedTime != "" || corrected.RevisedSpace != "" || !corrected.RevisedAt.IsZero() {
		t.Fatalf("stated correction %+v %v", corrected, err)
	}
	// Changing it back brings the old assessment back, but not the revision.
	stated = corrected
	stated.TimeComplexity = "O(n)"
	if corrected, err = s.SaveLeetgrinderAttempt(ctx, stated, corrected.Revision); err != nil || corrected.Revised() {
		t.Fatalf("restored inputs %+v %v", corrected, err)
	}
	if card := leetgrinderCard(t, s); card.Flag == nil || !card.Flag.TimeWrong {
		t.Fatalf("flag after restoring the inputs %+v", card.Flag)
	}
	// A quick review is not revised, and as the latest attempt it blocks the older one.
	quick, err := s.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: leetgrinder.QuickPartial, Mode: leetgrinder.ModeQuick, Missed: leetgrinder.MissedTime, Minutes: 3, Source: "web", TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{quick.ID, saved.ID} {
		rev := quick.Revision
		if id == saved.ID {
			rev = corrected.Revision
		}
		if _, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", id, rev, "O(n)", "O(n)"); !errors.Is(err, ErrConflict) {
			t.Fatalf("revise with a newer quick review (%s): %v", id, err)
		}
	}

	if _, err = s.DB.ExecContext(ctx, "DELETE FROM leetgrinder_attempts WHERE id=$1", quick.ID); err != nil {
		t.Fatal(err)
	}
	// Only the problem's latest attempt can be revised.
	if _, err = s.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 10, Source: "web", TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, corrected.Revision, "O(n)", "O(n)"); !errors.Is(err, ErrConflict) {
		t.Fatalf("revise an older attempt: %v", err)
	}
}

// finishLeetgrinderAnalysis finishes the next queued analysis with result.
func finishLeetgrinderAnalysis(t *testing.T, s *Store, result leetgrinder.AnalysisResult) {
	t.Helper()
	ctx := context.Background()
	job, found, err := s.NextLeetgrinderAnalysis(ctx, time.Now())
	if err != nil || !found {
		t.Fatalf("job %v %v", found, err)
	}
	if err = s.FinishLeetgrinderAnalysis(ctx, job, leetgrinder.AnalysisDone, 1, result, "test", "", time.Now()); err != nil {
		t.Fatal(err)
	}
}

// leetgrinderCard builds two-sum's review card from the stored state.
func leetgrinderCard(t *testing.T, s *Store) leetgrinder.Card {
	t.Helper()
	const slug = "two-sum"
	state, err := s.LeetgrinderState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range leetgrinder.BuildCards(state, time.UTC) {
		if card.Problem.Slug == slug {
			return card
		}
	}
	t.Fatalf("no card for %s", slug)
	return leetgrinder.Card{}
}
