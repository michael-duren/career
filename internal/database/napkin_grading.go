package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// pendingGrade limits an update of a grading outcome to the job's answer ($1 round, $2 step)
// while it is still a pending AI grade, so an outcome never lands on an answer that changed
// meanwhile.
const pendingGrade = " WHERE round_id=$1 AND step_index=$2 AND grade_source='ai' AND grade_status='pending'"

// napkinGradingLockKey is the advisory lock that keeps one Napkin grading request in flight
// across replicas ("napkingr" in ASCII), apart from Leetgrinder analysis's lock.
const napkinGradingLockKey int64 = 0x6e61706b696e6772

// NapkinGrading is the stored state of Claude grading: the settings switch and the pause after an
// error that would hit every request.
type NapkinGrading struct {
	Enabled bool
	// PausedUntil is zero when requests are not held back.
	PausedUntil time.Time
	PauseReason string
}

// NapkinGradingJob is a pending design answer due for a grading try, with the round it belongs to
// so the worker can regenerate the design question.
type NapkinGradingJob struct {
	Round play.Saved
	Index int
	Text  string
	Tier  int
	// Tries counts the grading requests already made for this answer.
	Tries int
	// ConfigErrors counts the configuration errors its requests met, which do not count as tries.
	ConfigErrors int
	// Lease is the claim ClaimNapkinGrade took on the answer; empty until it is claimed.
	Lease string
	// Lost reports that the claim found an expired lease: an earlier request's outcome was never
	// stored, and the claim counted that request as a try.
	Lost bool
}

// NapkinGradingSettings returns the grading switch and pause; with no row yet, grading is on.
func (s *Store) NapkinGradingSettings(ctx context.Context) (NapkinGrading, error) {
	var g NapkinGrading
	var until sql.NullTime
	err := s.DB.QueryRowContext(ctx, "SELECT grading_enabled, paused_until, pause_reason FROM napkin_settings WHERE id=1").Scan(&g.Enabled, &until, &g.PauseReason)
	if errors.Is(err, sql.ErrNoRows) {
		return NapkinGrading{Enabled: true}, nil
	}
	if until.Valid {
		g.PausedUntil = until.Time
	}
	return g, err
}

// SetNapkinGradingEnabled turns Claude grading on or off.
func (s *Store) SetNapkinGradingEnabled(ctx context.Context, enabled bool) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO napkin_settings(id, grading_enabled) VALUES(1, $1)
ON CONFLICT (id) DO UPDATE SET grading_enabled=EXCLUDED.grading_enabled, updated_at=now()`, enabled)
	return err
}

// PauseNapkinGrading holds grading requests back until until, recording the (already redacted)
// reason.
func (s *Store) PauseNapkinGrading(ctx context.Context, until time.Time, reason string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO napkin_settings(id, paused_until, pause_reason) VALUES(1, $1, $2)
ON CONFLICT (id) DO UPDATE SET paused_until=EXCLUDED.paused_until, pause_reason=EXCLUDED.pause_reason, updated_at=now()`,
		until, leetgrinder.CleanAnalysisText(reason, leetgrinder.MaxAnalysisError))
	return err
}

// NapkinGradingUsage returns the grading requests made on the local date.
func (s *Store) NapkinGradingUsage(ctx context.Context, date time.Time) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT requests FROM napkin_grading_usage WHERE usage_date=$1", date.Format(time.DateOnly)).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// ReserveNapkinGradingRequest counts one request against the daily limit for the local date. It
// returns false, and counts nothing, once limit requests were already made that day.
func (s *Store) ReserveNapkinGradingRequest(ctx context.Context, date time.Time, limit int) (bool, error) {
	if limit <= 0 {
		return false, nil
	}
	var n int
	err := s.DB.QueryRowContext(ctx, `INSERT INTO napkin_grading_usage(usage_date, requests) VALUES($1, 1)
ON CONFLICT (usage_date) DO UPDATE SET requests=napkin_grading_usage.requests+1 WHERE napkin_grading_usage.requests < $2
RETURNING requests`, date.Format(time.DateOnly), limit).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// WithNapkinGradingLock runs fn while holding the grading advisory lock, so one grading request is
// in flight across replicas. It returns false without running fn when another worker holds it.
func (s *Store) WithNapkinGradingLock(ctx context.Context, fn func(context.Context) error) (bool, error) {
	return s.withAdvisoryLock(ctx, napkinGradingLockKey, fn)
}

// NextNapkinGrading returns the oldest pending AI grade that is due at now and not leased to a
// worker. A grade with no grade_next_at (just answered, or queued by Re-grade) is due at once.
func (s *Store) NextNapkinGrading(ctx context.Context, now time.Time) (NapkinGradingJob, bool, error) {
	var job NapkinGradingJob
	var finished sql.NullTime
	r := &job.Round
	err := s.DB.QueryRowContext(ctx, `SELECT r.id, r.kind, r.template, r.seed, r.sheet_version, r.step_count, r.started_at, r.finished_at, r.progress_cutoff,
	a.step_index, a.raw, a.tier, a.grade_tries, a.grade_config_errors
FROM napkin_answers a JOIN napkin_rounds r ON r.id=a.round_id
WHERE a.grade_source='ai' AND a.grade_status='pending' AND a.raw IS NOT NULL AND (a.grade_next_at IS NULL OR a.grade_next_at <= $1)
  AND (a.grade_lease_until IS NULL OR a.grade_lease_until <= $1)
ORDER BY a.answered_at, a.round_id, a.step_index
LIMIT 1`, now).Scan(&r.ID, &r.Kind, &r.Template, &r.Seed, &r.SheetVersion, &r.StepCount, &r.StartedAt, &finished, &r.ProgressCutoff, &job.Index, &job.Text, &job.Tier, &job.Tries, &job.ConfigErrors)
	if errors.Is(err, sql.ErrNoRows) {
		return job, false, nil
	}
	if finished.Valid {
		r.FinishedAt = &finished.Time
	}
	return job, err == nil, err
}

// ClaimNapkinGrade leases job's answer to lease until until, so no other worker sends a request
// for it before then. A lease that expired unreleased means a sent request's outcome was lost, so
// the claim counts it as a try and reports it in Lost. It returns false when the answer is no
// longer pending or another unexpired lease holds it.
func (s *Store) ClaimNapkinGrade(ctx context.Context, job NapkinGradingJob, lease string, now, until time.Time) (NapkinGradingJob, bool, error) {
	var tries int
	err := s.DB.QueryRowContext(ctx, `UPDATE napkin_answers SET grade_lease=$3, grade_lease_until=$4,
		grade_tries=grade_tries + CASE WHEN grade_lease IS NULL THEN 0 ELSE 1 END`+pendingGrade+`
		AND (grade_lease_until IS NULL OR grade_lease_until <= $5)
RETURNING grade_tries`, job.Round.ID, job.Index, lease, until, now).Scan(&tries)
	if errors.Is(err, sql.ErrNoRows) {
		return job, false, nil
	}
	if err != nil {
		return job, false, err
	}
	job.Lost = tries > job.Tries
	job.Tries, job.Lease = tries, lease
	return job, true, nil
}

// ReleaseNapkinGrade drops job's lease without recording an outcome, as when no request was sent
// or shutdown cut it short, so the answer is due again at once.
func (s *Store) ReleaseNapkinGrade(ctx context.Context, job NapkinGradingJob) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE napkin_answers SET grade_lease=NULL, grade_lease_until=NULL"+pendingGrade+" AND grade_lease=$3", job.Round.ID, job.Index, job.Lease)
	return err
}

// FinishNapkinGrade stores a landed grade: the answer becomes final with the score and points the
// server computed, and the grade joins the feedback beside your ticks. A paid grade lands even
// after its lease expired, as long as the answer is still pending.
func (s *Store) FinishNapkinGrade(ctx context.Context, job NapkinGradingJob, graded play.Answer, tries int) error {
	if graded.Feedback == nil || graded.Feedback.Grade == nil || graded.Score == nil {
		return ErrInvalid
	}
	grade, err := json.Marshal(graded.Feedback.Grade)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE napkin_answers SET grade_status='final', score=$3, points=$4, grade_tries=$5, grade_config_errors=0, grade_error=NULL, grade_next_at=NULL, grade_lease=NULL, grade_lease_until=NULL,
		feedback=COALESCE(feedback, '{}'::jsonb) || jsonb_build_object('grade', $6::jsonb)`+pendingGrade, job.Round.ID, job.Index, *graded.Score, graded.Points, tries, string(grade))
	return err
}

// NapkinGradeFailure is a failed grading try as the worker records it.
type NapkinGradeFailure struct {
	Tries        int
	ConfigErrors int
	// Detail is the redacted error.
	Detail string
}

// RetryNapkinGrade records a failed try that will be tried again at next, and releases the lease.
// It records nothing once job's lease is no longer the answer's, so a worker that lost its lease
// cannot overwrite the state of a newer request.
func (s *Store) RetryNapkinGrade(ctx context.Context, job NapkinGradingJob, f NapkinGradeFailure, next time.Time) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE napkin_answers SET grade_tries=$4, grade_config_errors=$5, grade_error=$6, grade_next_at=$7, grade_lease=NULL, grade_lease_until=NULL"+pendingGrade+" AND grade_lease=$3",
		job.Round.ID, job.Index, job.Lease, f.Tries, f.ConfigErrors, cleanGradeError(f.Detail), next)
	return err
}

// FailNapkinGrade records the try that made grading give up, under job's lease like
// RetryNapkinGrade; Re-grade queues it again.
func (s *Store) FailNapkinGrade(ctx context.Context, job NapkinGradingJob, f NapkinGradeFailure) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE napkin_answers SET grade_status='failed', grade_tries=$4, grade_config_errors=$5, grade_error=$6, grade_next_at=NULL, grade_lease=NULL, grade_lease_until=NULL"+pendingGrade+" AND grade_lease=$3",
		job.Round.ID, job.Index, job.Lease, f.Tries, f.ConfigErrors, cleanGradeError(f.Detail))
	return err
}

// RegradeNapkinAnswer queues a failed AI grade again from scratch, due at once. An answer that is
// not a failed AI grade (or a final one whose grade is missing) returns ErrConflict.
func (s *Store) RegradeNapkinAnswer(ctx context.Context, roundID int64, index int) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE napkin_answers SET grade_status='pending', grade_tries=0, grade_config_errors=0, grade_error=NULL, grade_next_at=NULL, grade_lease=NULL, grade_lease_until=NULL, score=NULL, points=0
WHERE round_id=$1 AND step_index=$2 AND grade_source='ai' AND NOT skipped
  AND (grade_status='failed' OR (grade_status='final' AND feedback->'grade' IS NULL))`, roundID, index)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}

func cleanGradeError(detail string) string {
	return leetgrinder.CleanAnalysisText(detail, leetgrinder.MaxAnalysisError)
}
