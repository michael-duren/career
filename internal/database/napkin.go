package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// Napkin answer errors.
var (
	// ErrNapkinAnswered means the step already has an answer; each step is answered once.
	ErrNapkinAnswered = errors.New("this step is already answered")
	// ErrNapkinOutOfOrder means an earlier step of the round is still unanswered.
	ErrNapkinOutOfOrder = errors.New("answer the earlier steps first")
)

const napkinRoundColumns = "id, kind, template, seed, sheet_version, step_count, started_at, finished_at, progress_cutoff"

const napkinAnswerColumns = "skill, tier, raw, value, score, points, grade_source, grade_status, feedback, open_book, skipped, grade_error"

// NapkinProgressCutoff returns a time that splits the answers for good: every answer stored before
// it is committed and visible, and every answer stored later gets a later time. It briefly locks
// napkin_answers against writes, which waits for writes in flight to commit; answers take
// clock_timestamp() when inserted (migration 041), so an answer blocked by the lock is timed after it.
func (s *Store) NapkinProgressCutoff(ctx context.Context) (time.Time, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return time.Time{}, err
	}
	defer rollback(tx)
	// A stuck writer must not hold every round start, and the lock must not queue answer saves
	// behind it for long.
	if _, err = tx.ExecContext(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
		return time.Time{}, fmt.Errorf("napkin progress cutoff: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "LOCK TABLE napkin_answers IN SHARE MODE"); err != nil {
		return time.Time{}, fmt.Errorf("napkin progress cutoff: lock answers: %w", err)
	}
	var cutoff time.Time
	if err = tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&cutoff); err != nil {
		return time.Time{}, fmt.Errorf("napkin progress cutoff: %w", err)
	}
	return cutoff, tx.Commit()
}

// CreateNapkinRound stores a new round whose drill weighting uses the answers before cutoff (see
// NapkinProgressCutoff) and returns it as stored.
func (s *Store) CreateNapkinRound(ctx context.Context, kind, template string, seed int64, version string, stepCount int, cutoff time.Time) (play.Saved, error) {
	row := s.DB.QueryRowContext(ctx, "INSERT INTO napkin_rounds(kind, template, seed, sheet_version, step_count, progress_cutoff) VALUES($1,$2,$3,$4,$5,$6) RETURNING "+napkinRoundColumns,
		kind, template, seed, version, stepCount, cutoff)
	r, err := scanNapkinRound(row)
	if err != nil {
		return play.Saved{}, err
	}
	r.Answers = []play.Answer{}
	return r, nil
}

// NapkinRound returns the round with its answers in step order, or ErrNotFound.
func (s *Store) NapkinRound(ctx context.Context, id int64) (play.Saved, error) {
	return s.napkinRoundWhere(ctx, "WHERE id=$1", id)
}

// NapkinRoundCount returns how many rounds are stored, finished or not.
func (s *Store) NapkinRoundCount(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM napkin_rounds").Scan(&n)
	return n, err
}

// CurrentNapkinRound returns the newest unfinished round, or ErrNotFound when every round is
// finished.
func (s *Store) CurrentNapkinRound(ctx context.Context) (play.Saved, error) {
	return s.napkinRoundWhere(ctx, "WHERE finished_at IS NULL ORDER BY started_at DESC, id DESC LIMIT 1")
}

func (s *Store) napkinRoundWhere(ctx context.Context, where string, args ...any) (play.Saved, error) {
	r, err := scanNapkinRound(s.DB.QueryRowContext(ctx, "SELECT "+napkinRoundColumns+" FROM napkin_rounds "+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return play.Saved{}, ErrNotFound
	}
	if err != nil {
		return play.Saved{}, err
	}
	byRound, err := s.napkinAnswersOf(ctx, []int64{r.ID})
	if err != nil {
		return play.Saved{}, err
	}
	r.Answers = byRound[r.ID]
	return r, nil
}

// SaveNapkinAnswer stores the answer to step index of a round. Steps are answered in order and
// once each: an answered step returns ErrNapkinAnswered, a step past the next one
// ErrNapkinOutOfOrder, and a step the round does not have ErrNotFound. The last answer finishes
// the round.
func (s *Store) SaveNapkinAnswer(ctx context.Context, roundID int64, index int, a play.Answer) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	var stepCount, answered int
	err = tx.QueryRowContext(ctx, "SELECT step_count, (SELECT count(*) FROM napkin_answers WHERE round_id=$1) FROM napkin_rounds WHERE id=$1 FOR UPDATE", roundID).Scan(&stepCount, &answered)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case index < 0 || index >= stepCount:
		return ErrNotFound
	case index < answered:
		return ErrNapkinAnswered
	case index > answered:
		return ErrNapkinOutOfOrder
	}
	feedback, err := napkinFeedbackJSON(a.Feedback)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO napkin_answers(round_id, step_index, "+napkinAnswerColumns+") VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,NULLIF($14,''))",
		roundID, index, a.Skill, a.Tier, a.Raw, a.Value, a.Score, a.Points, a.Source, a.Status, feedback, a.OpenBook, a.Skipped, a.Error)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return ErrNapkinAnswered
	}
	if err != nil {
		return err
	}
	if index == stepCount-1 {
		if _, err = tx.ExecContext(ctx, "UPDATE napkin_rounds SET finished_at=(SELECT answered_at FROM napkin_answers WHERE round_id=$1 AND step_index=$2) WHERE id=$1", roundID, index); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveNapkinTicks stores the ticks on an answered design step. On a self-check, save also stores
// score as the self-check score and locks the ticks. While Claude grades the answer (or after
// grading failed) the ticks are kept for the comparison with the grade, without a score; save is
// refused there. Ticks on a locked self-check, a graded or skipped step return play.ErrTicksLocked.
func (s *Store) SaveNapkinTicks(ctx context.Context, roundID int64, index int, ticks play.Ticks, save bool, score int) error {
	raw, err := json.Marshal(map[string]any{"ticks": ticks, "saved": save})
	if err != nil {
		return err
	}
	var stored *int
	if save {
		stored = &score
	}
	// Merging keys keeps the fallback reason and a grade that lands meanwhile.
	res, err := s.DB.ExecContext(ctx, `UPDATE napkin_answers SET feedback=COALESCE(feedback, '{}'::jsonb) || $3::jsonb,
		score=CASE WHEN grade_source='self' THEN $4 ELSE score END
		WHERE round_id=$1 AND step_index=$2 AND NOT skipped AND (
			(grade_source='self' AND NOT COALESCE((feedback->>'saved')::boolean, false))
			OR (grade_source='ai' AND grade_status IN ('pending', 'failed') AND NOT $5))`, roundID, index, string(raw), stored, save)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return err
		}
		return play.ErrTicksLocked
	}
	return nil
}

// NapkinAnswers returns every answer oldest first, or only those given before a time when before
// is set (the progress a round was started with).
func (s *Store) NapkinAnswers(ctx context.Context, before *time.Time) ([]play.Answer, error) {
	query := "SELECT " + napkinAnswerColumns + " FROM napkin_answers"
	args := []any{}
	if before != nil {
		query += " WHERE answered_at < $1"
		args = append(args, *before)
	}
	rows, err := s.DB.QueryContext(ctx, query+" ORDER BY answered_at, round_id, step_index", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []play.Answer{}
	for rows.Next() {
		a, err := scanNapkinAnswer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// NapkinHistory returns a page of finished rounds, newest first, with their answers, and whether
// more follow.
func (s *Store) NapkinHistory(ctx context.Context, limit, offset int) ([]play.Saved, bool, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+napkinRoundColumns+" FROM napkin_rounds WHERE finished_at IS NOT NULL ORDER BY finished_at DESC, id DESC LIMIT $1 OFFSET $2", limit+1, offset)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []play.Saved{}
	for rows.Next() {
		r, scanErr := scanNapkinRound(rows)
		if scanErr != nil {
			return nil, false, scanErr
		}
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	ids := make([]int64, len(out))
	for i, r := range out {
		ids[i] = r.ID
	}
	byRound, err := s.napkinAnswersOf(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	for i := range out {
		out[i].Answers = byRound[out[i].ID]
	}
	return out, more, nil
}

// napkinAnswersOf returns the answers of each round in step order; every round has an entry.
func (s *Store) napkinAnswersOf(ctx context.Context, ids []int64) (map[int64][]play.Answer, error) {
	out := map[int64][]play.Answer{}
	for _, id := range ids {
		out[id] = []play.Answer{}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT round_id, "+napkinAnswerColumns+" FROM napkin_answers WHERE round_id = ANY($1) ORDER BY round_id, step_index", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		a, err := scanNapkinAnswer(rows, &id)
		if err != nil {
			return nil, err
		}
		out[id] = append(out[id], a)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanNapkinRound(row scanner) (play.Saved, error) {
	var r play.Saved
	var finished sql.NullTime
	if err := row.Scan(&r.ID, &r.Kind, &r.Template, &r.Seed, &r.SheetVersion, &r.StepCount, &r.StartedAt, &finished, &r.ProgressCutoff); err != nil {
		return play.Saved{}, err
	}
	if finished.Valid {
		r.FinishedAt = &finished.Time
	}
	return r, nil
}

// scanNapkinAnswer scans the answer columns, after any leading columns in lead.
func scanNapkinAnswer(row scanner, lead ...any) (play.Answer, error) {
	var a play.Answer
	var raw sql.NullString
	var value sql.NullFloat64
	var score sql.NullInt32
	var feedback []byte
	var gradeError sql.NullString
	dest := append(append([]any{}, lead...), &a.Skill, &a.Tier, &raw, &value, &score, &a.Points, &a.Source, &a.Status, &feedback, &a.OpenBook, &a.Skipped, &gradeError)
	if err := row.Scan(dest...); err != nil {
		return play.Answer{}, err
	}
	if raw.Valid {
		a.Raw = &raw.String
	}
	a.Error = gradeError.String
	if value.Valid {
		a.Value = &value.Float64
	}
	if score.Valid {
		a.Score = new(int(score.Int32))
	}
	if feedback != nil {
		var f play.Feedback
		if err := json.Unmarshal(feedback, &f); err != nil {
			return play.Answer{}, err
		}
		a.Feedback = &f
	}
	return a, nil
}

// napkinFeedbackJSON encodes feedback for a JSONB column; nil feedback stores SQL NULL.
func napkinFeedbackJSON(f *play.Feedback) (sql.NullString, error) {
	if f == nil {
		return sql.NullString{}, nil
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}
