package database

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func TestLeetgrinderComplexityMigrationKeepsAttempts(t *testing.T) {
	s := emptyStore(t)
	ctx := context.Background()
	migrateThrough(t, s, 12)
	var err error
	const id = "11111111-1111-4111-8111-111111111111"
	if _, err = s.DB.Exec(`INSERT INTO leetgrinder_attempts(id,problem_slug,outcome,minutes,assisted,notes,revision,source) VALUES($1,'two-sum','solved',23,false,'Keep this history','22222222-2222-4222-8222-222222222222','extension')`, id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.LeetgrinderState(ctx)
	if err != nil || len(state.Attempts) != 1 {
		t.Fatalf("state: %+v %v", state, err)
	}
	a := state.Attempts[0]
	if a.Notes != "Keep this history" || a.Minutes != 23 || a.Source != "extension" || a.TimeComplexity != "" || a.SpaceComplexity != "" || a.Code != "" || a.CodeLanguage != "" {
		t.Fatalf("migration changed the attempt: %+v", a)
	}
	for _, update := range []string{
		"time_complexity=repeat('x',41)",
		"space_complexity=repeat('x',41)",
		"code=repeat('x',65537)",
		"code_language=repeat('x',33)",
		// 21,846 three-byte characters are 65,538 bytes.
		"code=repeat('界',21846)",
	} {
		if _, err = s.DB.Exec("UPDATE leetgrinder_attempts SET "+update+" WHERE id=$1", id); err == nil {
			t.Errorf("constraint allowed %s", update)
		}
	}
	// Limits count characters for complexity and bytes for code.
	if _, err = s.DB.Exec("UPDATE leetgrinder_attempts SET time_complexity=repeat('界',40),code=repeat('x',65536),code_language=repeat('x',32) WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
}

func TestLeetgrinderAttemptDetails(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	input := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 12, Source: "extension", TimeComplexity: "O(nlogn)", SpaceComplexity: " O(n) ", Code: "class Solution:\n    pass\n", CodeLanguage: "python3"}
	saved, err := s.SaveLeetgrinderAttempt(ctx, input, "")
	if err != nil || saved.TimeComplexity != "O(n log n)" || saved.SpaceComplexity != "O(n)" || saved.Code != input.Code || saved.CodeLanguage != "python3" {
		t.Fatalf("saved %+v %v", saved, err)
	}
	checkAttemptRetries(t, s, input, saved)
	corrected := checkAttemptMarks(t, s, input, saved)
	checkAttemptValidation(t, s, input, corrected)
}

// checkAttemptRetries checks a retry of input returns saved and a retry that
// changes any detail conflicts.
func checkAttemptRetries(t *testing.T, s *Store, input, saved leetgrinder.Attempt) {
	t.Helper()
	ctx := context.Background()
	// Retries compare normalised values, so the same raw input is idempotent.
	retry, err := s.SaveLeetgrinderAttempt(ctx, input, "")
	if err != nil || !reflect.DeepEqual(retry, saved) {
		t.Fatalf("retry = %+v, %v", retry, err)
	}
	for name, change := range map[string]func(*leetgrinder.Attempt){
		"time":     func(a *leetgrinder.Attempt) { a.TimeComplexity = "O(n)" },
		"space":    func(a *leetgrinder.Attempt) { a.SpaceComplexity = "O(1)" },
		"code":     func(a *leetgrinder.Attempt) { a.Code += "#" },
		"language": func(a *leetgrinder.Attempt) { a.CodeLanguage = "python" },
		"review":   func(a *leetgrinder.Attempt) { a.WantsReview = true },
		"approach": func(a *leetgrinder.Attempt) { a.Approach = leetgrinder.ApproachOptimal },
	} {
		changed := input
		change(&changed)
		if _, err = s.SaveLeetgrinderAttempt(ctx, changed, ""); !errors.Is(err, ErrConflict) {
			t.Errorf("retry with different %s: %v", name, err)
		}
	}
}

// checkAttemptMarks corrects saved and checks captured code stays and
// marked_at moves only when a correction raises a mark. It returns the last
// correction.
func checkAttemptMarks(t *testing.T, s *Store, input, saved leetgrinder.Attempt) leetgrinder.Attempt {
	t.Helper()
	ctx := context.Background()
	// A web correction carries no code; the captured code stays.
	correction := saved
	correction.Code, correction.CodeLanguage, correction.TimeComplexity = "", "", "O(n^2)"
	corrected, err := s.SaveLeetgrinderAttempt(ctx, correction, saved.Revision)
	if err != nil || corrected.TimeComplexity != "O(n²)" || corrected.Code != input.Code || corrected.CodeLanguage != "python3" {
		t.Fatalf("corrected %+v %v", corrected, err)
	}
	// Corrections change the learner's own assessment.
	correction = corrected
	correction.WantsReview, correction.Approach = true, leetgrinder.ApproachSuboptimal
	if saved.MarkedAt.IsZero() {
		t.Fatal("marked_at not set on insert")
	}
	if corrected, err = s.SaveLeetgrinderAttempt(ctx, correction, corrected.Revision); err != nil || !corrected.WantsReview || corrected.Approach != leetgrinder.ApproachSuboptimal {
		t.Fatalf("assessment correction %+v %v", corrected, err)
	}
	// Raising a mark moves marked_at; keeping one raised does not.
	if !corrected.MarkedAt.After(saved.MarkedAt) {
		t.Fatalf("raised mark kept marked_at %s (was %s)", corrected.MarkedAt, saved.MarkedAt)
	}
	correction = corrected
	correction.Approach = leetgrinder.ApproachOptimal
	kept, err := s.SaveLeetgrinderAttempt(ctx, correction, corrected.Revision)
	if err != nil || !kept.MarkedAt.Equal(corrected.MarkedAt) {
		t.Fatalf("kept mark moved marked_at: %+v %v", kept, err)
	}
	correction = kept
	correction.Approach = leetgrinder.ApproachSuboptimal
	if corrected, err = s.SaveLeetgrinderAttempt(ctx, correction, kept.Revision); err != nil || !corrected.MarkedAt.Equal(kept.MarkedAt) {
		t.Fatalf("second mark moved marked_at: %+v %v", corrected, err)
	}
	return checkStruggleRaisesMark(t, s, corrected)
}

// checkStruggleRaisesMark clears every flag of corrected, then corrects it
// to a struggle, which raises the mark again. It returns the last correction.
func checkStruggleRaisesMark(t *testing.T, s *Store, corrected leetgrinder.Attempt) leetgrinder.Attempt {
	t.Helper()
	ctx := context.Background()
	correction := corrected
	correction.WantsReview, correction.Approach = false, ""
	cleared, err := s.SaveLeetgrinderAttempt(ctx, correction, corrected.Revision)
	if err != nil || cleared.SelfFlagged() || !cleared.MarkedAt.Equal(corrected.MarkedAt) {
		t.Fatalf("cleared: %+v %v", cleared, err)
	}
	correction = cleared
	correction.Outcome = "struggled"
	corrected, err = s.SaveLeetgrinderAttempt(ctx, correction, cleared.Revision)
	if err != nil || !corrected.MarkedAt.After(cleared.MarkedAt) {
		t.Fatalf("struggle correction kept marked_at: %+v %v", corrected, err)
	}
	if state, err := s.LeetgrinderState(ctx); err != nil || state.Attempts[0].Outcome != "struggled" || !state.Attempts[0].MarkedAt.Equal(corrected.MarkedAt) {
		t.Fatalf("state %+v %v", state.Attempts, err)
	}
	return corrected
}

// checkAttemptValidation checks invalid corrections and attempts are refused.
func checkAttemptValidation(t *testing.T, s *Store, input, corrected leetgrinder.Attempt) {
	t.Helper()
	ctx := context.Background()
	// Corrections of solved or struggled attempts need both complexities.
	correction := corrected
	correction.SpaceComplexity = ""
	if _, err := s.SaveLeetgrinderAttempt(ctx, correction, corrected.Revision); !errors.Is(err, ErrInvalid) {
		t.Fatalf("correction without space: %v", err)
	}
	correction.Outcome = "unfinished"
	if unfinished, err := s.SaveLeetgrinderAttempt(ctx, correction, corrected.Revision); err != nil || unfinished.SpaceComplexity != "" {
		t.Fatalf("unfinished correction: %+v %v", unfinished, err)
	}
	for name, change := range map[string]func(*leetgrinder.Attempt){
		"missing time":  func(a *leetgrinder.Attempt) { a.TimeComplexity = "" },
		"missing space": func(a *leetgrinder.Attempt) { a.Outcome, a.SpaceComplexity = "struggled", "" },
		"bad notation":  func(a *leetgrinder.Attempt) { a.TimeComplexity = "fast" },
		"long code":     func(a *leetgrinder.Attempt) { a.Code = strings.Repeat("x", leetgrinder.MaxCodeBytes+1) },
		"no language":   func(a *leetgrinder.Attempt) { a.CodeLanguage = "" },
		"bad approach":  func(a *leetgrinder.Attempt) { a.Approach = "fast" },
	} {
		bad := input
		bad.ID = uuid.NewString()
		change(&bad)
		if _, err := s.SaveLeetgrinderAttempt(ctx, bad, ""); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	unfinished := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "unfinished", Minutes: 25, Code: strings.Repeat("x", leetgrinder.MaxCodeBytes), CodeLanguage: "cpp"}
	if _, err := s.SaveLeetgrinderAttempt(ctx, unfinished, ""); err != nil {
		t.Fatalf("unfinished without complexity: %v", err)
	}
}

func TestLeetgrinderInterviewFlag(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	input := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 31, Source: "extension", Interview: true, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}
	saved, err := s.SaveLeetgrinderAttempt(ctx, input, "")
	if err != nil || !saved.Interview {
		t.Fatalf("saved %+v %v", saved, err)
	}
	again, err := s.SaveLeetgrinderAttempt(ctx, input, "")
	if err != nil || again.Revision != saved.Revision {
		t.Fatalf("retry %+v %v", again, err)
	}
	changed := input
	changed.Interview = false
	if _, err = s.SaveLeetgrinderAttempt(ctx, changed, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry with another interview flag: %v", err)
	}
	// A web correction never carries the flag; the attempt keeps it.
	correction := saved
	correction.Interview, correction.Minutes = false, 35
	corrected, err := s.SaveLeetgrinderAttempt(ctx, correction, saved.Revision)
	if err != nil || corrected.Minutes != 35 || !corrected.Interview {
		t.Fatalf("corrected %+v %v", corrected, err)
	}
}
