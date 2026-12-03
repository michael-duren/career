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
	job, found, err := s.NextLeetgrinderAnalysis(ctx, time.Now())
	if err != nil || !found {
		t.Fatalf("job %v %v", found, err)
	}
	result := leetgrinder.AnalysisResult{ActualTime: "O(n²)", ActualSpace: "O(1)", TimeMatches: new(false), SpaceMatches: new(false), Optimal: false, Explanation: "Nested loops."}
	if err = s.FinishLeetgrinderAnalysis(ctx, job, leetgrinder.AnalysisDone, 1, result, "test", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if card := leetgrinderCard(t, s, "two-sum"); card.Flag == nil || !card.Flag.TimeWrong {
		t.Fatalf("analysis flag %+v", card.Flag)
	}

	for name, tc := range map[string]struct {
		slug, id, revision, time, space string
		want                            error
	}{
		"stale revision":   {"two-sum", saved.ID, uuid.NewString(), "O(n²)", "O(1)", ErrConflict},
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
	if card := leetgrinderCard(t, s, "two-sum"); card.Flag == nil || card.Flag.TimeWrong || card.Flag.SpaceWrong || !card.Flag.NotOptimal {
		t.Fatalf("flag after revision %+v", card.Flag)
	}
	// A revision to the optimum answers the not-optimal verdict too.
	if revised, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, revised.Revision, "O(n)", "O(n)"); err != nil {
		t.Fatal(err)
	}
	if card := leetgrinderCard(t, s, "two-sum"); card.Flag != nil || card.Reviewable() {
		t.Fatalf("flag after revision to the optimum %+v", card.Flag)
	}

	// A correction that keeps the analysed inputs keeps the revision.
	notes := revised
	notes.Notes = "Two pointers"
	corrected, err := s.SaveLeetgrinderAttempt(ctx, notes, revised.Revision)
	if err != nil || corrected.RevisedTime != "O(n)" || corrected.RevisedAt.IsZero() {
		t.Fatalf("notes correction %+v %v", corrected, err)
	}
	// One that changes a stated value queues a fresh analysis and retires it.
	stated := corrected
	stated.TimeComplexity = "O(n log n)"
	corrected, err = s.SaveLeetgrinderAttempt(ctx, stated, corrected.Revision)
	if err != nil || corrected.RevisedTime != "" || corrected.RevisedSpace != "" || !corrected.RevisedAt.IsZero() {
		t.Fatalf("stated correction %+v %v", corrected, err)
	}
	// Changing it back restores the inputs the stored revision answered.
	stated = corrected
	stated.TimeComplexity = "O(n)"
	if corrected, err = s.SaveLeetgrinderAttempt(ctx, stated, corrected.Revision); err != nil || corrected.RevisedTime != "O(n)" {
		t.Fatalf("restored inputs %+v %v", corrected, err)
	}

	// Only the problem's latest attempt can be revised.
	if _, err = s.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 10, Source: "web", TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviseLeetgrinderComplexity(ctx, "two-sum", saved.ID, corrected.Revision, "O(n)", "O(n)"); !errors.Is(err, ErrConflict) {
		t.Fatalf("revise an older attempt: %v", err)
	}
}

// leetgrinderCard builds slug's review card from the stored state.
func leetgrinderCard(t *testing.T, s *Store, slug string) leetgrinder.Card {
	t.Helper()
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
