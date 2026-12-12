package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func loadLeetgrinderRemovals(ctx context.Context, q queryer) (map[string]time.Time, error) {
	rows, err := q.QueryContext(ctx, "SELECT problem_slug,removed_at FROM leetgrinder_review_removals")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	removals := map[string]time.Time{}
	for rows.Next() {
		var slug string
		var at time.Time
		if err = rows.Scan(&slug, &at); err != nil {
			return nil, err
		}
		removals[slug] = at
	}
	return removals, rows.Err()
}

// RemoveLeetgrinderReview takes slug out of the review queue as of now. A
// problem picked for today's reviews and not attempted today leaves today's
// plan too, so the next visit can pick another due problem. A slug without
// attempts is ErrNotFound.
func (s *Store) RemoveLeetgrinderReview(ctx context.Context, slug string, now time.Time) error {
	if !leetgrinder.ValidSlug(slug) {
		return ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	// Taken before reading the plan so a concurrent planner cannot re-pick
	// the problem or fill the slot this frees with a stale view.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", leetgrinderPlannerLock); err != nil {
		return err
	}
	var attempted bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM leetgrinder_attempts WHERE problem_slug=$1)", slug).Scan(&attempted); err != nil {
		return err
	}
	if !attempted {
		return ErrNotFound
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO leetgrinder_review_removals(problem_slug,removed_at) VALUES($1,$2)
ON CONFLICT (problem_slug) DO UPDATE SET removed_at=EXCLUDED.removed_at`, slug, now); err != nil {
		return err
	}
	settings, err := scanLeetgrinderSettings(tx.QueryRowContext(ctx, "SELECT "+leetgrinderSettingsColumns+" FROM leetgrinder_settings WHERE id=1"))
	if err != nil {
		return err
	}
	loc := settings.Location()
	date := leetgrinder.Date(now, loc)
	if err = dropLeetgrinderPick(ctx, tx, date.Format(time.DateOnly), slug, leetgrinder.StartOfDate(date, loc)); err != nil {
		return err
	}
	return tx.Commit()
}

// dropLeetgrinderPick deletes slug from day's review plan unless it has an
// attempt since dayStart, and closes the gap so later slots stay numbered
// from one, as the planner appends at the plan's length.
func dropLeetgrinderPick(ctx context.Context, tx *sql.Tx, day, slug string, dayStart time.Time) error {
	var slot int
	err := tx.QueryRowContext(ctx, `DELETE FROM leetgrinder_review_plan p WHERE plan_date=$1 AND problem_slug=$2
  AND NOT EXISTS (SELECT 1 FROM leetgrinder_attempts a WHERE a.problem_slug=p.problem_slug AND a.created_at>=$3)
RETURNING slot`, day, slug, dayStart).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Two passes, as the primary key is checked row by row: moving a slot
	// down in one pass can meet the next slot before it moves.
	if _, err = tx.ExecContext(ctx, "UPDATE leetgrinder_review_plan SET slot=-slot WHERE plan_date=$1 AND slot>$2", day, slot); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE leetgrinder_review_plan SET slot=-slot-1 WHERE plan_date=$1 AND slot<0", day)
	return err
}

// RestoreLeetgrinderReview puts slug back in the review queue. A slug that
// was not removed is ErrNotFound.
func (s *Store) RestoreLeetgrinderReview(ctx context.Context, slug string) error {
	if !leetgrinder.ValidSlug(slug) {
		return ErrInvalid
	}
	result, err := s.DB.ExecContext(ctx, "DELETE FROM leetgrinder_review_removals WHERE problem_slug=$1", slug)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
