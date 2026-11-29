package database

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func stepGoal(titles ...string) Entity {
	g := dependencyGoal(uuid.NewString())
	steps := make([]any, 0, len(titles))
	for _, t := range titles {
		steps = append(steps, map[string]any{"id": uuid.NewString(), "title": t, "done": false})
	}
	g["steps"] = steps
	return g
}

func stepTitles(t *testing.T, e Entity) []string {
	t.Helper()
	steps := as[[]any](t, e["steps"])
	titles := make([]string, 0, len(steps))
	for _, v := range steps {
		titles = append(titles, as[string](t, as[map[string]any](t, v)["title"]))
	}
	return titles
}

func stepID(t *testing.T, e Entity, i int) string {
	t.Helper()
	return as[string](t, as[map[string]any](t, as[[]any](t, e["steps"])[i])["id"])
}

func TestMoveGoalStep(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	a, err := s.Save(ctx, "goal", stepGoal("a1", "a2", "a3"), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Save(ctx, "goal", stepGoal("b1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	a = moveWithinGoal(t, s, a)
	a, b = moveBetweenGoals(t, s, a, b)
	checkFailedMoves(t, s, a, b)
}

// moveWithinGoal moves a3 to the front of a, checks stale revisions are
// rejected and returns the saved goal.
func moveWithinGoal(t *testing.T, s *Store, a Result) Result {
	t.Helper()
	ctx := context.Background()
	aID := as[string](t, a.Entry["id"])
	// Reorder within one goal: a3 to the front.
	saved, err := s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 2), From: aID, FromRevision: a.Revision, To: aID, ToRevision: a.Revision, Index: 0})
	if err != nil || len(saved) != 1 {
		t.Fatal(saved, err)
	}
	if got := stepTitles(t, saved[0].Entry); len(got) != 3 || got[0] != "a3" || got[1] != "a1" || got[2] != "a2" {
		t.Fatal(got)
	}
	return saved[0]
}

// moveBetweenGoals moves steps from a to b and returns both saved goals.
func moveBetweenGoals(t *testing.T, s *Store, a, b Result) (Result, Result) {
	t.Helper()
	ctx := context.Background()
	aID, bID := as[string](t, a.Entry["id"]), as[string](t, b.Entry["id"])
	// A stale revision is rejected and changes nothing.
	if _, err := s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 0), From: aID, FromRevision: "stale", To: bID, ToRevision: b.Revision}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale source: %v", err)
	}
	if _, err := s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 0), From: aID, FromRevision: a.Revision, To: bID, ToRevision: "stale"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale destination: %v", err)
	}

	// Move a1 (done) to goal b between nothing and b1; ID and done state survive.
	moving := as[map[string]any](t, as[[]any](t, a.Entry["steps"])[1])
	moving["done"] = true
	a, err := s.Save(ctx, "goal", a.Entry, &a.Revision)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.MoveGoalStep(ctx, StepMove{StepID: as[string](t, moving["id"]), From: aID, FromRevision: a.Revision, To: bID, ToRevision: b.Revision, Index: 0})
	if err != nil || len(saved) != 2 {
		t.Fatal(saved, err)
	}
	if got := stepTitles(t, saved[0].Entry); len(got) != 2 || got[0] != "a3" || got[1] != "a2" {
		t.Fatal("source", got)
	}
	moved := as[map[string]any](t, as[[]any](t, saved[1].Entry["steps"])[0])
	if got := stepTitles(t, saved[1].Entry); len(got) != 2 || got[0] != "a1" || moved["id"] != moving["id"] || moved["done"] != true {
		t.Fatal("destination", saved[1].Entry["steps"])
	}
	a, b = saved[0], saved[1]
	if detail, _ := s.Detail(ctx, "goal", bID); detail.Revision != b.Revision {
		t.Fatal("returned revision is not the saved one")
	}

	// An index past the end appends.
	if saved, err = s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 0), From: aID, FromRevision: a.Revision, To: bID, ToRevision: b.Revision, Index: 99}); err != nil {
		t.Fatal(err)
	}
	if got := stepTitles(t, saved[1].Entry); len(got) != 3 || got[2] != "a3" {
		t.Fatal(got)
	}
	return saved[0], saved[1]
}

// checkFailedMoves checks invalid moves fail and leave a and b untouched.
func checkFailedMoves(t *testing.T, s *Store, a, b Result) {
	t.Helper()
	ctx := context.Background()
	aID, bID := as[string](t, a.Entry["id"]), as[string](t, b.Entry["id"])
	if _, err := s.MoveGoalStep(ctx, StepMove{StepID: uuid.NewString(), From: aID, FromRevision: a.Revision, To: bID, ToRevision: b.Revision}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing step: %v", err)
	}
	if _, err := s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 0), From: aID, FromRevision: a.Revision, To: uuid.NewString(), ToRevision: b.Revision}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing destination: %v", err)
	}
	if _, err := s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 0), From: aID, FromRevision: a.Revision, To: bID, ToRevision: b.Revision, Index: -1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative index: %v", err)
	}
	if _, err := s.MoveGoalStep(ctx, StepMove{StepID: stepID(t, a.Entry, 0), From: aID, FromRevision: a.Revision, To: aID, ToRevision: b.Revision}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("same goal, differing revisions: %v", err)
	}
	// Failed moves leave both goals untouched.
	if detail, _ := s.Detail(ctx, "goal", aID); detail.Revision != a.Revision || len(stepTitles(t, detail.Entry)) != 1 {
		t.Fatal("failed move changed source", detail)
	}
	if detail, _ := s.Detail(ctx, "goal", bID); detail.Revision != b.Revision || len(stepTitles(t, detail.Entry)) != 3 {
		t.Fatal("failed move changed destination", detail)
	}
}
