package scheduler

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func notesDocument(now time.Time) Document {
	d := testDocument()
	d.Goals["goal"] = Goal{ID: "goal", Title: "Goal", StartDate: "2026-09-28", EndDate: "2026-12-31"}
	d.Rules["r"] = Rule{ID: "r", Weekday: 1, LocalStart: "06:00", DurationMinutes: 60, EffectiveFrom: "2026-09-28", Assignment: Assignment{GoalID: "goal"}}
	d.Generate("2026-09-28", "2026-10-19", now, nil, time.Time{})
	return d
}

func mustApply(t *testing.T, d *Document, m Mutation, now time.Time) {
	t.Helper()
	if err := d.Apply(m, now, nil); err != nil {
		t.Fatal(err)
	}
}

func onDate(t *testing.T, d *Document, date string) Session {
	t.Helper()
	var found []Session
	for _, s := range d.Sessions {
		if s.Date == date {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one session on %s, got %+v", date, found)
	}
	return found[0]
}

func TestSessionNotesKeepReplaceAndClear(t *testing.T) {
	d := testDocument()
	now := instant("2026-09-28T00:00:00Z")
	s := Session{Date: "2026-09-29", Assignment: Assignment{GoalID: "goal"}, Notes: "ignored", Plan: &Plan{Start: instant("2026-09-29T09:00:00Z"), End: instant("2026-09-29T10:00:00Z")}}
	mustApply(t, &d, Mutation{Action: "session", Session: &s, Notes: new("  line one\r\nline two\n")}, now)
	saved := onDate(t, &d, "2026-09-29")
	if saved.Notes != "line one\nline two" {
		t.Fatalf("created notes %q", saved.Notes)
	}
	s.Plan = &Plan{Start: instant("2026-09-29T11:00:00Z"), End: instant("2026-09-29T12:00:00Z")}
	mustApply(t, &d, Mutation{Action: "session", ID: saved.ID, Session: &s}, now)
	if got := d.Sessions[saved.ID].Notes; got != "line one\nline two" {
		t.Fatalf("a move without notes changed them to %q", got)
	}
	later := instant("2026-09-29T13:00:00Z")
	mustApply(t, &d, Mutation{Action: "actual", ID: saved.ID, Actual: &Actual{Status: "assumed"}, Notes: new("went well")}, later)
	if got := d.Sessions[saved.ID].Notes; got != "went well" {
		t.Fatalf("check-off notes %q", got)
	}
	mustApply(t, &d, Mutation{Action: "clearActual", ID: saved.ID, Notes: new("again")}, later)
	if got := d.Sessions[saved.ID].Notes; got != "again" {
		t.Fatalf("undo notes %q", got)
	}
	mustApply(t, &d, Mutation{Action: "session", ID: saved.ID, Session: &s, Notes: new("")}, later)
	if got := d.Sessions[saved.ID].Notes; got != "" {
		t.Fatalf("notes not cleared: %q", got)
	}
}

func TestSessionNotesOnUnplannedWork(t *testing.T) {
	d := testDocument()
	a := Actual{Status: "explicit", Date: "2026-09-28", Start: instant("2026-09-28T09:00:00Z"), End: instant("2026-09-28T10:00:00Z")}
	mustApply(t, &d, Mutation{Action: "actual", Session: &Session{Assignment: Assignment{GoalID: "goal"}}, Actual: &a, Notes: new("read chapter 3")}, instant("2026-09-28T12:00:00Z"))
	if got := onDate(t, &d, "2026-09-28").Notes; got != "read chapter 3" {
		t.Fatalf("notes %q", got)
	}
}

func TestSessionNotesLength(t *testing.T) {
	now := instant("2026-09-28T00:00:00Z")
	d := testDocument()
	s := Session{Date: "2026-09-29", Assignment: Assignment{GoalID: "goal"}, Plan: &Plan{Start: instant("2026-09-29T09:00:00Z"), End: instant("2026-09-29T10:00:00Z")}}
	err := d.Apply(Mutation{Action: "session", Session: &s, Notes: new(strings.Repeat("é", maxNotesLength+1))}, now, nil)
	if !errors.Is(err, errNotesLength) || len(d.Sessions) != 0 {
		t.Fatalf("long notes: %v %+v", err, d.Sessions)
	}
	mustApply(t, &d, Mutation{Action: "session", Session: &s, Notes: new(strings.Repeat("é", maxNotesLength))}, now)
	if err = d.Validate(); err != nil {
		t.Fatal(err)
	}
	saved := onDate(t, &d, "2026-09-29")
	saved.Notes += "x"
	d.Sessions[saved.ID] = saved
	if err = d.Validate(); !errors.Is(err, errNotesLength) {
		t.Fatalf("import accepted long notes: %v", err)
	}
}

func TestNotesDoNotDetachOccurrenceFromRule(t *testing.T) {
	now := instant("2026-09-28T00:00:00Z")
	d := notesDocument(now)
	s := d.Sessions["r:2026-10-05"]
	mustApply(t, &d, Mutation{Action: "session", ID: s.ID, Session: &s, Notes: new("bring laptop")}, now)
	d.Generate("2026-09-28", "2026-10-19", now, nil, time.Time{})
	if got := d.Sessions[s.ID]; got.Exception || got.Notes != "bring laptop" {
		t.Fatalf("noted occurrence %+v", got)
	}
	if other := d.Sessions["r:2026-10-12"]; other.Notes != "" {
		t.Fatalf("notes spread to %+v", other)
	}

	// Moving the rule to another time and weekday takes the notes along.
	r := d.Rules["r"]
	r.LocalStart, r.Weekday = "10:00", 3
	mustApply(t, &d, Mutation{Action: "rule", ID: "r", EffectiveFrom: "2026-10-05", Rule: &r}, now)
	d.Generate("2026-09-28", "2026-10-19", now, nil, time.Time{})
	moved := onDate(t, &d, "2026-10-07")
	if moved.Notes != "bring laptop" || moved.Exception || !moved.Plan.Start.Equal(instant("2026-10-07T10:00:00Z")) {
		t.Fatalf("notes after rule change %+v", moved)
	}

	// Changing the time as well as the notes is still a one-date exception.
	moved.Plan = &Plan{Start: moved.Plan.Start.Add(time.Hour), End: moved.Plan.End.Add(time.Hour)}
	mustApply(t, &d, Mutation{Action: "session", ID: moved.ID, Session: &moved, Notes: new("later")}, now)
	if got := d.Sessions[moved.ID]; !got.Exception || got.Notes != "later" {
		t.Fatalf("moved occurrence %+v", got)
	}
}

func TestRuleNotesGoToFirstOccurrence(t *testing.T) {
	now := instant("2026-09-28T00:00:00Z")
	d := testDocument()
	r := Rule{Weekday: 2, LocalStart: "06:00", DurationMinutes: 60, EffectiveFrom: "2026-09-30", Assignment: Assignment{GoalID: "goal"}}
	mustApply(t, &d, Mutation{Action: "rule", Rule: &r, Notes: new("kickoff")}, now)
	d.Generate("2026-09-28", "2026-10-19", now, nil, time.Time{})
	if first := onDate(t, &d, "2026-10-06"); first.Notes != "kickoff" || first.Exception {
		t.Fatalf("first occurrence %+v", first)
	}
	if second := onDate(t, &d, "2026-10-13"); second.Notes != "" {
		t.Fatalf("second occurrence %+v", second)
	}
	r.EffectiveTo = "2026-10-01"
	if err := d.Apply(Mutation{Action: "rule", Rule: &r, Notes: new("lost")}, now, nil); !errors.Is(err, errNotesOccurrence) {
		t.Fatalf("notes without an occurrence: %v", err)
	}
}

func TestNotesOnlySaveLeavesPlanAlone(t *testing.T) {
	ahead, started := instant("2026-09-28T00:00:00Z"), instant("2026-09-29T09:30:00Z")
	plan := &Plan{Start: instant("2026-09-29T09:00:00Z"), End: instant("2026-09-29T10:00:00Z")}
	base := Session{ID: "s", Date: "2026-09-29", Assignment: Assignment{GoalID: "goal", StepID: "step", Title: "Old title"}, State: stateAccepted, Plan: plan}
	// Reconcile cancels future sessions of a finished goal or subgoal, so those cases have started.
	times := map[string]time.Time{"skipped ahead": ahead, "completed subgoal": started, "finished goal": started, "conflict": ahead}
	cases := map[string]func(*Document, *Session){
		"skipped ahead": func(_ *Document, s *Session) {
			s.Actual = &Actual{Status: actualSkipped, Date: s.Date, Start: plan.Start, End: plan.End}
		},
		"completed subgoal": func(d *Document, _ *Session) {
			g := d.Goals["goal"]
			g.Steps = []Step{{ID: "step", Title: "Step", Completed: true}}
			d.Goals["goal"] = g
		},
		"finished goal": func(d *Document, _ *Session) {
			g := d.Goals["goal"]
			g.Status = goalDone
			d.Goals["goal"] = g
		},
		"conflict": func(d *Document, s *Session) {
			s.State, s.Attention, s.ConflictIDs = stateAttention, "overlaps", []string{"other"}
			d.Sessions["other"] = Session{ID: "other", Date: s.Date, Assignment: Assignment{Title: "Lunch"}, State: stateAccepted, Plan: plan}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			d := testDocument()
			want := base
			setup(&d, &want)
			d.Sessions["s"] = want
			sent := base
			sent.Assignment.Title = "New title"
			mustApply(t, &d, Mutation{Action: "session", ID: "s", Session: &sent, Notes: new("why")}, times[name])
			want.Notes = "why"
			if got := d.Sessions["s"]; !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestRuleChangeNotesWithoutOccurrenceOrAlreadyNoted(t *testing.T) {
	now := instant("2026-09-28T00:00:00Z")
	d := notesDocument(now)
	r := d.Rules["r"]
	r.Weekday = 5
	mustApply(t, &d, Mutation{Action: "rule", Rule: &r, Notes: new("friday")}, now)
	var id string
	for ruleID := range d.Rules {
		if ruleID != "r" {
			id = ruleID
		}
	}
	// Friday moves to Monday from Wednesday on: that week has no occurrence left.
	r.Weekday, r.LocalStart = 1, "10:00"
	mustApply(t, &d, Mutation{Action: "rule", ID: id, EffectiveFrom: "2026-09-30", Rule: &r}, now)
	d.Generate("2026-09-28", "2026-10-19", now, nil, time.Time{})
	for _, s := range d.Sessions {
		if s.Notes != "" {
			t.Fatalf("notes landed on another week: %+v", s)
		}
	}

	d = notesDocument(now)
	r = d.Rules["r"]
	own := d.Sessions["r:2026-10-05"]
	own.Exception, own.Notes = true, "own"
	d.Sessions[own.ID] = own
	if err := d.applyRuleNotes(r, map[string]string{"2026-10-07": "carried"}, nil, now, nil); err != nil {
		t.Fatal(err)
	}
	if got := d.Sessions[own.ID].Notes; got != "own" {
		t.Fatalf("carried notes replaced %q", got)
	}
}
