package leetgrinder

import (
	"testing"
	"time"
)

func TestReviewRemoval(t *testing.T) {
	loc := time.UTC
	start := time.Date(2026, 10, 1, 9, 0, 0, 0, loc)
	removedAt := start.AddDate(0, 0, 3)
	struggle := attempt("two-sum", "struggled", 30, false, start)
	for _, test := range []struct {
		name        string
		attempts    []Attempt
		removals    map[string]time.Time
		wantRemoved bool
	}{
		{"not removed", []Attempt{struggle}, nil, false},
		{"removed", []Attempt{struggle}, map[string]time.Time{"two-sum": removedAt}, true},
		{
			"clean solve after removal keeps it out",
			[]Attempt{attempt("two-sum", "solved", 10, false, removedAt.Add(time.Hour)), struggle},
			map[string]time.Time{"two-sum": removedAt},
			true,
		},
		{
			"struggle after removal puts it back",
			[]Attempt{attempt("two-sum", "struggled", 40, false, removedAt.Add(time.Hour)), struggle},
			map[string]time.Time{"two-sum": removedAt},
			false,
		},
		{
			"flag raised and cleared after removal stays back",
			[]Attempt{
				attempt("two-sum", "solved", 10, false, removedAt.AddDate(0, 0, 2)),
				attempt("two-sum", "struggled", 40, false, removedAt.Add(time.Hour)),
				struggle,
			},
			map[string]time.Time{"two-sum": removedAt},
			false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := State{Attempts: test.attempts, Problems: testProblems, Removals: test.removals}
			got := BuildCards(state, loc)
			if len(got) != 1 {
				t.Fatalf("cards: %+v", got)
			}
			card := got[0]
			if card.Removed != test.wantRemoved || card.Reviewable() == test.wantRemoved || card.Removable() == test.wantRemoved {
				t.Fatalf("removed %v, reviewable %v, removable %v", card.Removed, card.Reviewable(), card.Removable())
			}
			later := removedAt.AddDate(0, 1, 0)
			if due := DueCards(got, Date(later, loc), loc, nil); (len(due) == 0) != test.wantRemoved {
				t.Fatalf("due: %+v", due)
			}
			today := NewToday(Settings{Timezone: "UTC", Goal: DailyGoal{Review: 1}}, state, later)
			if removed := today.RemovedCards(); (len(removed) == 1) != test.wantRemoved {
				t.Fatalf("removed cards: %+v", removed)
			}
		})
	}
}

func TestRemovalHidesSpotCheck(t *testing.T) {
	loc := time.UTC
	start := time.Date(2026, 10, 1, 9, 0, 0, 0, loc)
	check := Attempt{ID: "q", ProblemSlug: "two-sum", Mode: ModeQuick, Outcome: QuickRecalled, SpotCheck: true, CreatedAt: start.AddDate(0, 0, 1)}
	attempts := []Attempt{check, attempt("two-sum", "solved", 10, false, start)}
	if c := BuildCards(State{Attempts: attempts, Problems: testProblems}, loc)[0]; !c.SpotCheck() || !c.Removable() {
		t.Fatal("spot check not removable")
	}
	removed := State{Attempts: attempts, Problems: testProblems, Removals: map[string]time.Time{"two-sum": start.AddDate(0, 0, 2)}}
	c := BuildCards(removed, loc)[0]
	if c.SpotCheck() || c.DueBefore(start.AddDate(1, 0, 0)) {
		t.Fatal("removed spot check still due")
	}
}

func TestRemovedProblemLeavesFlaggedFilter(t *testing.T) {
	loc := time.UTC
	start := time.Date(2026, 10, 1, 9, 0, 0, 0, loc)
	attempts := []Attempt{attempt("two-sum", "struggled", 30, false, start), attempt("binary-search", "struggled", 30, false, start)}
	state := State{Attempts: attempts, Problems: testProblems, Removals: map[string]time.Time{"two-sum": start.Add(time.Hour)}}
	rows := ProblemRows(state, BuildCards(state, loc), start.AddDate(0, 0, 1), loc)
	got := FilterProblems(rows, ProblemFilter{Status: "flagged"})
	if len(got) != 1 || got[0].Problem.Slug != "binary-search" {
		t.Fatalf("flagged: %+v", got)
	}
}
