package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/scheduler"
)

func schedulerLoad(ctx context.Context, q queryer) (scheduler.Document, error) {
	d := scheduler.New()
	var raw []byte
	e := q.QueryRowContext(ctx, "SELECT document FROM scheduler_state WHERE id=1").Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return d, nil
	}
	if e != nil {
		return d, e
	}
	e = json.Unmarshal(raw, &d)
	return d, e
}
func schedulerGoals(ctx context.Context, q queryer) ([]scheduler.Goal, error) {
	ids, e := schedulerGoalIDs(ctx, q)
	if e != nil {
		return nil, e
	}
	goals := []scheduler.Goal{}
	for _, id := range ids {
		r, e := readOne(ctx, q, kindGoal, id)
		if e != nil {
			return nil, e
		}
		raw, e := json.Marshal(r.Entry)
		if e != nil {
			return nil, e
		}
		var g scheduler.Goal
		if e = json.Unmarshal(raw, &g); e != nil {
			return nil, e
		}
		steps, _ := r.Entry[fieldSteps].([]any)
		for i, rawStep := range steps {
			step, _ := rawStep.(map[string]any)
			done, _ := step["done"].(bool)
			if i < len(g.Steps) {
				g.Steps[i].Completed = done
			}
		}
		goals = append(goals, g)
	}
	return goals, nil
}

func schedulerGoalIDs(ctx context.Context, q queryer) ([]string, error) {
	rows, e := q.QueryContext(ctx, "SELECT id FROM goals ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// schedulerReconciledAt reads the instant of the last successful reconcile,
// kept in its own column so it can be updated without touching document and
// firing the Google-dirty trigger or invalidating open clients' revisions.
func schedulerReconciledAt(ctx context.Context, q queryer) (time.Time, error) {
	var t sql.NullTime
	e := q.QueryRowContext(ctx, "SELECT reconciled_at FROM scheduler_state WHERE id=1").Scan(&t)
	if errors.Is(e, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if e != nil {
		return time.Time{}, e
	}
	return t.Time, nil
}

// schedulerTouchReconciledAt persists the reconcile watermark alone, when
// Generate/Reconcile/Revalidate produced no change worth saving or rotating
// the revision for. It only updates an existing row: a document that has
// never been saved has nothing to reconcile a watermark against yet.
func schedulerTouchReconciledAt(ctx context.Context, tx *sql.Tx, now time.Time) error {
	_, e := tx.ExecContext(ctx, "UPDATE scheduler_state SET reconciled_at=$1 WHERE id=1", now)
	return e
}
func schedulerSave(ctx context.Context, tx *sql.Tx, d scheduler.Document, reconciledAt time.Time) error {
	raw, e := json.Marshal(d)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO scheduler_state(id,document,reconciled_at) VALUES(1,$1::jsonb,$2) ON CONFLICT(id) DO UPDATE SET document=EXCLUDED.document, reconciled_at=EXCLUDED.reconciled_at", raw, reconciledAt)
	return e
}
func schedulerReconcileTx(ctx context.Context, tx *sql.Tx, now time.Time) error {
	if e := lockGoals(ctx, tx); e != nil {
		return e
	}
	d, e := schedulerLoad(ctx, tx)
	if e != nil {
		return e
	}
	sinceInstant, e := schedulerReconciledAt(ctx, tx)
	if e != nil {
		return e
	}
	before, e := json.Marshal(d)
	if e != nil {
		return e
	}
	goals, e := schedulerGoals(ctx, tx)
	if e != nil {
		return e
	}
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	week := scheduler.Monday(now.In(loc).Format("2006-01-02"))
	sinceDate := d.LastDate
	from, to := schedulerRange(d, week, sinceDate)
	d.Generate(from, to, now, d.Busy, sinceInstant)
	d.Reconcile(goals, now)
	d.Revalidate(now, d.Busy)
	after, e := json.Marshal(d)
	if e != nil {
		return e
	}
	if string(before) == string(after) {
		return schedulerTouchReconciledAt(ctx, tx, now)
	}
	d.Revision = uuid.NewString()
	return schedulerSave(ctx, tx, d, now)
}

// SchedulerDocument returns the saved scheduler document, or a new one.
func (s *Store) SchedulerDocument(ctx context.Context) (scheduler.Document, error) {
	return schedulerLoad(ctx, s.DB)
}

// schedulerRange bounds the occurrence-generation window. from starts at the
// earliest active rule, but never earlier than sinceDate: dates before that
// watermark were already reconciled, so re-scanning them on every call would
// make generation cost grow without bound as rules and history accumulate.
func schedulerRange(d scheduler.Document, w string, sinceDate string) (string, string) {
	from := w
	to := scheduler.DateAdd(w, 62)
	for _, r := range d.Rules {
		if r.EffectiveFrom < from {
			from = r.EffectiveFrom
		}
	}
	if sinceDate != "" && from < sinceDate {
		from = sinceDate
	}
	return from, to
}

func schedulerValidationDates(d scheduler.Document, busy []scheduler.Busy) []string {
	known := map[string]bool{}
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	for date := range d.Settings.Dates {
		known[date] = true
	}
	for _, session := range d.Sessions {
		known[session.Date] = true
		if session.OccurrenceDate != "" {
			known[session.OccurrenceDate] = true
		}
		if session.Plan != nil {
			known[session.Plan.Start.In(loc).Format("2006-01-02")] = true
			known[session.Plan.End.Add(-time.Nanosecond).In(loc).Format("2006-01-02")] = true
		}
	}
	for _, reservation := range busy {
		if !reservation.End.After(reservation.Start) {
			continue
		}
		known[reservation.Start.In(loc).Format("2006-01-02")] = true
		known[reservation.End.Add(-time.Nanosecond).In(loc).Format("2006-01-02")] = true
		first := scheduler.DateAdd(reservation.Start.In(loc).Format("2006-01-02"), -1)
		last := scheduler.DateAdd(reservation.End.In(loc).Format("2006-01-02"), 1)
		for _, rule := range d.Rules {
			day, _ := time.Parse("2006-01-02", first)
			weekday := (int(day.Weekday())+6)%7 + 1
			date := scheduler.DateAdd(first, (rule.Weekday-weekday+7)%7)
			for date <= last {
				if date >= rule.EffectiveFrom && (rule.EffectiveTo == "" || date <= rule.EffectiveTo) {
					known[date] = true
				}
				date = scheduler.DateAdd(date, 7)
			}
		}
	}
	// A rule's plan may start after midnight on its scheduling date, and a
	// known reservation may cross midnight. Probe the adjacent occurrence
	// dates too; exact interval overlap validation filters the extras.
	baseDates := make([]string, 0, len(known))
	for date := range known {
		if scheduler.ValidDate(date) {
			baseDates = append(baseDates, date)
		}
	}
	for _, date := range baseDates {
		known[scheduler.DateAdd(date, -1)] = true
		known[scheduler.DateAdd(date, 1)] = true
	}
	dates := make([]string, 0, len(known))
	for date := range known {
		if scheduler.ValidDate(date) {
			dates = append(dates, date)
		}
	}
	return dates
}

func (s *Store) schedulerUpdate(ctx context.Context, w string, m *scheduler.Mutation, now time.Time, busy []scheduler.Busy) (scheduler.Week, error) {
	if !scheduler.ValidDate(w) || scheduler.Monday(w) != w {
		return scheduler.Week{}, fmt.Errorf("%w: week must be a Monday date", ErrInvalid)
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return scheduler.Week{}, e
	}
	defer rollback(tx)
	if e = lockGoals(ctx, tx); e != nil {
		return scheduler.Week{}, e
	}
	d, e := schedulerLoad(ctx, tx)
	if e != nil {
		return scheduler.Week{}, e
	}
	sinceInstant, e := schedulerReconciledAt(ctx, tx)
	if e != nil {
		return scheduler.Week{}, e
	}
	before, e := json.Marshal(d)
	if e != nil {
		return scheduler.Week{}, e
	}
	if busy == nil {
		busy = d.Busy
	} else {
		d.Busy = busy
	}
	goals, e := schedulerGoals(ctx, tx)
	if e != nil {
		return scheduler.Week{}, e
	}
	sinceDate := d.LastDate
	d.Reconcile(goals, now)
	if m != nil && m.Revision != d.Revision {
		return d.Week(w, now, busy), ErrConflict
	}
	originalRules := map[string]bool{}
	for id := range d.Rules {
		originalRules[id] = true
	}
	if m != nil {
		if week, ae := schedulerApply(ctx, tx, &d, m, w, now, busy); ae != nil {
			return week, ae
		}
	}
	from, to := schedulerRange(d, w, sinceDate)
	d.Generate(from, to, now, busy, sinceInstant)
	if m != nil && m.Action == actionRule {
		if week, re := schedulerRuleConflicts(&d, before, originalRules, w, now, busy, sinceInstant); re != nil {
			return week, re
		}
	}
	if e = schedulerPersist(ctx, tx, &d, before, now); e != nil {
		return scheduler.Week{}, e
	}
	out := d.Week(w, now, busy)
	return out, tx.Commit()
}

// schedulerPersist saves d under a new revision when it differs from before,
// and otherwise only moves the reconcile watermark.
func schedulerPersist(ctx context.Context, tx *sql.Tx, d *scheduler.Document, before []byte, now time.Time) error {
	after, e := json.Marshal(d)
	if e != nil {
		return e
	}
	if string(before) != string(after) {
		d.Revision = uuid.NewString()
		return schedulerSave(ctx, tx, *d, now)
	}
	return schedulerTouchReconciledAt(ctx, tx, now)
}

// schedulerApply applies m to d inside the scheduler transaction, first
// creating the subgoal m asks for. When Apply fails it restores d and returns
// the week to show with the error.
func schedulerApply(ctx context.Context, tx *sql.Tx, d *scheduler.Document, m *scheduler.Mutation, w string, now time.Time, busy []scheduler.Busy) (scheduler.Week, error) {
	baseline, e := json.Marshal(d)
	if e != nil {
		return scheduler.Week{}, e
	}
	if m.NewStep != nil {
		if e = schedulerCreateStep(ctx, tx, m); e != nil {
			return d.Week(w, now, busy), e
		}
		goals, ge := schedulerGoals(ctx, tx)
		if ge != nil {
			return scheduler.Week{}, ge
		}
		d.Reconcile(goals, now)
	}
	if m.Action == actionActual && m.Actual != nil && m.Actual.Status == "explicit" && scheduler.ValidDate(m.Actual.Date) {
		actual := *m.Actual
		actual.Date = d.ActualDate(actual.Start)
		m.Actual = &actual
	}
	if e = d.Apply(*m, now, busy); e != nil {
		// Unmarshal into a fresh document: decoding into d would merge, keeping
		// map keys added after the baseline.
		var restored scheduler.Document
		if ue := json.Unmarshal(baseline, &restored); ue != nil {
			return scheduler.Week{}, fmt.Errorf("restore after failed apply (%w): %w", e, ue)
		}
		*d = restored
		if _, ok := errors.AsType[*scheduler.ConflictError](e); ok {
			return d.Week(w, now, busy), e
		}
		return d.Week(w, now, busy), fmt.Errorf("%w: %w", ErrInvalid, e)
	}
	return scheduler.Week{}, nil
}

// schedulerRuleConflicts rejects a saved recurring plan whose new rule needs
// placement anywhere it could occur, returning the unchanged week (from
// before) with a ConflictError that lists the dates.
func schedulerRuleConflicts(d *scheduler.Document, before []byte, originalRules map[string]bool, w string, now time.Time, busy []scheduler.Busy, sinceInstant time.Time) (scheduler.Week, error) {
	dates := []string{}
	ids := []string{}
	for _, session := range d.Sessions {
		if session.Actual == nil && session.RuleID != "" && !originalRules[session.RuleID] && session.State == "attention" {
			dates = append(dates, session.Date)
			ids = append(ids, session.ConflictIDs...)
		}
	}
	probeBytes, pe := json.Marshal(d)
	if pe != nil {
		return scheduler.Week{}, pe
	}
	var probe scheduler.Document
	if pe = json.Unmarshal(probeBytes, &probe); pe != nil {
		return scheduler.Week{}, pe
	}
	probe.GenerateDates(schedulerValidationDates(*d, busy), now, busy, sinceInstant)
	newRules := map[string]bool{}
	for id := range d.Rules {
		if !originalRules[id] {
			newRules[id] = true
		}
	}
	probeDates, probeIDs := probeRuleConflicts(&probe, newRules)
	dates = append(dates, probeDates...)
	ids = append(ids, probeIDs...)
	if len(dates) == 0 {
		return scheduler.Week{}, nil
	}
	dateSet := map[string]bool{}
	for _, date := range dates {
		dateSet[date] = true
	}
	dates = dates[:0]
	for date := range dateSet {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	var original scheduler.Document
	if ue := json.Unmarshal(before, &original); ue != nil {
		return scheduler.Week{}, ue
	}
	return original.Week(w, now, busy), &scheduler.ConflictError{Message: fmt.Sprintf("Recurring plan needs placement on %v", dates), IDs: ids}
}

// probeRuleConflicts returns the dates and conflict IDs of probe sessions that
// need placement because of a new rule: its own sessions, and sessions that
// conflict with one of them.
func probeRuleConflicts(probe *scheduler.Document, newRules map[string]bool) ([]string, []string) {
	var dates, ids []string
	for _, session := range probe.Sessions {
		if session.Actual == nil && session.RuleID != "" && newRules[session.RuleID] && session.State == "attention" {
			dates = append(dates, session.Date)
			ids = append(ids, session.ConflictIDs...)
			continue
		}
		if session.Actual != nil || session.State != "attention" {
			continue
		}
		for _, conflictID := range session.ConflictIDs {
			conflicting := probe.Sessions[conflictID]
			if newRules[conflicting.RuleID] {
				dates = append(dates, conflicting.Date)
				ids = append(ids, session.ConflictIDs...)
				break
			}
		}
	}
	return dates, ids
}

// SchedulerWeek reconciles the schedule and returns week w.
func (s *Store) SchedulerWeek(ctx context.Context, week string, now time.Time, busy []scheduler.Busy) (scheduler.Week, error) {
	return s.schedulerUpdate(ctx, week, nil, now, busy)
}

// schedulerCreateStep appends m.NewStep to the assigned goal's steps and points
// the mutation's assignments at it. It runs inside the scheduler transaction, so
// a save rejected later (conflict, availability, validation) rolls the step back.
func schedulerCreateStep(ctx context.Context, tx *sql.Tx, m *scheduler.Mutation) error {
	assignments, e := newStepAssignments(m)
	if e != nil {
		return e
	}
	title := strings.TrimSpace(m.NewStep.Title)
	if title == "" {
		return fmt.Errorf("%w: enter a subgoal title", ErrInvalid)
	}
	goal, e := readOne(ctx, tx, kindGoal, assignments[0].GoalID)
	if errors.Is(e, ErrNotFound) || errors.Is(e, ErrInvalid) {
		return fmt.Errorf("%w: the goal for this subgoal no longer exists; refresh the schedule", ErrInvalid)
	}
	if e != nil {
		return e
	}
	goalTitle, _ := goal.Entry[fieldTitle].(string)
	if status, _ := goal.Entry["status"].(string); status == "done" || status == "dropped" {
		return fmt.Errorf("%w: can't add a subgoal to a %s goal", ErrInvalid, status)
	}
	steps, ok := goal.Entry[fieldSteps].([]any)
	if !ok && goal.Entry[fieldSteps] != nil {
		return fmt.Errorf("%w: goal %q has unreadable subgoals; open the goal to repair them", ErrInvalid, goalTitle)
	}
	if len(steps) >= 200 {
		return fmt.Errorf("%w: this goal already has 200 subgoals", ErrInvalid)
	}
	id := uuid.NewString()
	goal.Entry[fieldSteps] = append(slices.Clone(steps), map[string]any{"id": id, fieldTitle: title, "done": false})
	entry, e := PrepareSave(kindGoal, goal.Entry)
	if e != nil {
		return fmt.Errorf("%w: could not add a subgoal to %q: %w", ErrInvalid, goalTitle, e)
	}
	if _, e = saveTx(ctx, tx, kindGoal, entry, &goal.Revision, false); e != nil {
		return dbError(e)
	}
	if e = bump(ctx, tx, kindGoal); e != nil {
		return e
	}
	for _, a := range assignments {
		a.StepID, a.Title, a.GoalTitle = id, title, goalTitle
	}
	return nil
}

// newStepAssignments returns the assignments a new subgoal fills in: the
// session's or the rule's, depending on m.Action.
func newStepAssignments(m *scheduler.Mutation) ([]*scheduler.Assignment, error) {
	if m.Action != actionSession && m.Action != actionActual && m.Action != actionRule {
		return nil, fmt.Errorf("%w: a new subgoal can only be added when saving a session or recurring plan", ErrInvalid)
	}
	// Recording actual work on an existing session keeps its assignment, so only a new unplanned actual can take a new step.
	if m.Action == actionActual && m.ID != "" {
		return nil, fmt.Errorf("%w: a new subgoal can't be added when recording work on an existing session", ErrInvalid)
	}
	assignments := []*scheduler.Assignment{}
	if m.Session != nil && (m.Action == actionSession || m.Action == actionActual) {
		assignments = append(assignments, &m.Session.Assignment)
	}
	if m.Rule != nil && m.Action == actionRule {
		assignments = append(assignments, &m.Rule.Assignment)
	}
	if len(assignments) == 0 || assignments[0].GoalID == "" {
		return nil, fmt.Errorf("%w: a new subgoal needs a goal assignment", ErrInvalid)
	}
	return assignments, nil
}

// SchedulerGoalHours returns recorded hours per goal from the saved schedule.
func (s *Store) SchedulerGoalHours(ctx context.Context) (map[string]scheduler.GoalHours, error) {
	d, e := s.SchedulerDocument(ctx)
	if e != nil {
		return nil, e
	}
	return d.GoalHours(), nil
}

// SchedulerMutate applies m and returns the resulting week.
func (s *Store) SchedulerMutate(ctx context.Context, m scheduler.Mutation, now time.Time, busy []scheduler.Busy) (scheduler.Week, error) {
	return s.schedulerUpdate(ctx, m.Week, &m, now, busy)
}

// SchedulerTick reconciles the current week in the schedule's time zone.
func (s *Store) SchedulerTick(ctx context.Context, now time.Time) error {
	d, e := s.SchedulerDocument(ctx)
	if e != nil {
		return e
	}
	loc, e := time.LoadLocation(d.Settings.TimeZone)
	if e != nil {
		return e
	}
	_, e = s.SchedulerWeek(ctx, scheduler.Monday(now.In(loc).Format("2006-01-02")), now, nil)
	return e
}

// SchedulerInitializeTimeZone applies the browser zone once, before the user's
// first scheduler view; subsequent browser changes never alter saved settings.
func (s *Store) SchedulerInitializeTimeZone(ctx context.Context, zone string) error {
	if _, e := time.LoadLocation(zone); e != nil {
		return fmt.Errorf("%w: invalid IANA time zone", ErrInvalid)
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer rollback(tx)
	if e = lockGoals(ctx, tx); e != nil {
		return e
	}
	d, e := schedulerLoad(ctx, tx)
	if e != nil {
		return e
	}
	if !d.Settings.Initialized {
		reconciledAt, e := schedulerReconciledAt(ctx, tx)
		if e != nil {
			return e
		}
		d.Settings.TimeZone = zone
		d.Settings.Initialized = true
		d.Revision = uuid.NewString()
		if e = schedulerSave(ctx, tx, d, reconciledAt); e != nil {
			return e
		}
	}
	return tx.Commit()
}
