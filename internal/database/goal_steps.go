package database

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// StepMove relocates one goal step (a "mini goal") within its goal or to
// another goal. Both goals' revisions must match so a stale graph never
// overwrites newer edits.
type StepMove struct {
	StepID       string `json:"stepId"`
	From         string `json:"from"`
	FromRevision string `json:"fromRevision"`
	To           string `json:"to"`
	ToRevision   string `json:"toRevision"`
	// Index is the step's position in the destination goal after the move.
	Index int `json:"index"`
}

// MoveGoalStep applies a StepMove in one transaction, so a step moved between
// goals is never lost or duplicated. It returns the saved goals, the source
// first; a move within one goal returns a single result.
func (s *Store) MoveGoalStep(ctx context.Context, m StepMove) ([]Result, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)
	if err = lockGoals(ctx, tx); err != nil {
		return nil, err
	}
	if err = schedulerReconcileTx(ctx, tx, time.Now()); err != nil {
		return nil, err
	}
	from, err := readOne(ctx, tx, kindGoal, m.From)
	if err != nil {
		return nil, err
	}
	if from.Revision != m.FromRevision {
		return nil, ErrConflict
	}
	steps, _ := from.Entry[fieldSteps].([]any)
	at := slices.IndexFunc(steps, func(v any) bool { o, _ := v.(map[string]any); return o["id"] == m.StepID })
	if at < 0 {
		return nil, fmt.Errorf("%w: step not found in source goal", ErrNotFound)
	}
	step := steps[at]
	from.Entry[fieldSteps] = slices.Delete(slices.Clone(steps), at, at+1)
	to := from
	if m.From != m.To {
		if to, err = readOne(ctx, tx, kindGoal, m.To); err != nil {
			return nil, err
		}
		if to.Revision != m.ToRevision {
			return nil, ErrConflict
		}
	}
	dest, _ := to.Entry[fieldSteps].([]any)
	if slices.ContainsFunc(dest, func(v any) bool { o, _ := v.(map[string]any); return o["id"] == m.StepID }) {
		return nil, fmt.Errorf("%w: destination goal already has this step", ErrInvalid)
	}
	to.Entry[fieldSteps] = slices.Insert(slices.Clone(dest), min(m.Index, len(dest)), step)
	goals := []Result{from}
	if m.From != m.To {
		goals = append(goals, to)
	}
	saved, err := saveMovedGoals(ctx, tx, goals)
	if err != nil {
		return nil, err
	}
	if err = bump(ctx, tx, kindGoal); err != nil {
		return nil, err
	}
	if err = schedulerReconcileTx(ctx, tx, time.Now()); err != nil {
		return nil, err
	}
	return saved, tx.Commit()
}

func (m StepMove) validate() error {
	if !ValidID(kindGoal, m.From) || !ValidID(kindGoal, m.To) || !uuidRE.MatchString(m.StepID) || m.Index < 0 {
		return fmt.Errorf("%w: goal IDs, step ID and a non-negative index required", ErrInvalid)
	}
	// One goal has one revision; differing values are a malformed request.
	if m.From == m.To && m.FromRevision != m.ToRevision {
		return fmt.Errorf("%w: a move within one goal needs matching revisions", ErrInvalid)
	}
	return nil
}

// saveMovedGoals validates and saves each goal of a step move, in order.
func saveMovedGoals(ctx context.Context, tx *sql.Tx, goals []Result) ([]Result, error) {
	var saved []Result
	for _, g := range goals {
		e, err := PrepareSave(kindGoal, g.Entry)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		r, err := saveTx(ctx, tx, kindGoal, e, &g.Revision, false)
		if err != nil {
			return nil, dbError(err)
		}
		saved = append(saved, r)
	}
	return saved, nil
}
