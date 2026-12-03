package database

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

const leetgrinderAttemptColumns = "id,problem_slug,outcome,minutes,assisted,notes,created_at,revision,source,is_review,time_complexity,space_complexity,code,code_language,wants_review,approach,marked_at,claim,invariant,correctness_initially,after_step,therefore,termination,mode,missed,spot_check," +
	// A revision applies only to the analysed inputs it answered (migration 043).
	"CASE WHEN revised_sha256=input_sha256 THEN revised_time ELSE '' END,CASE WHEN revised_sha256=input_sha256 THEN revised_space ELSE '' END,CASE WHEN revised_sha256=input_sha256 THEN revised_at END"

// DeleteLeetgrinderAttempt deletes attempt id of problem slug.
func (s *Store) DeleteLeetgrinderAttempt(ctx context.Context, slug, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil || !leetgrinder.ValidSlug(slug) {
		return ErrInvalid
	}
	result, err := s.DB.ExecContext(ctx, "DELETE FROM leetgrinder_attempts WHERE id=$1 AND problem_slug=$2", parsed.String(), slug)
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

// LeetgrinderAttemptCount returns how many attempts are saved, full solves and quick reviews alike.
func (s *Store) LeetgrinderAttemptCount(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM leetgrinder_attempts").Scan(&n)
	return n, err
}

func scanLeetgrinderAttempt(row interface{ Scan(dest ...any) error }) (leetgrinder.Attempt, error) {
	var a leetgrinder.Attempt
	var revisedAt sql.NullTime
	err := row.Scan(&a.ID, &a.ProblemSlug, &a.Outcome, &a.Minutes, &a.Assisted, &a.Notes, &a.CreatedAt, &a.Revision, &a.Source, &a.IsReview, &a.TimeComplexity, &a.SpaceComplexity, &a.Code, &a.CodeLanguage, &a.WantsReview, &a.Approach, &a.MarkedAt, &a.Claim, &a.Invariant, &a.Initially, &a.AfterStep, &a.Therefore, &a.Termination, &a.Mode, &a.Missed, &a.SpotCheck, &a.RevisedTime, &a.RevisedSpace, &revisedAt)
	a.RevisedAt = revisedAt.Time
	return a, err
}

// LeetgrinderState reads every attempt, analysis and problem in one snapshot.
func (s *Store) LeetgrinderState(ctx context.Context) (leetgrinder.State, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return leetgrinder.State{Attempts: []leetgrinder.Attempt{}}, err
	}
	defer rollback(tx)
	state, err := loadLeetgrinderState(ctx, tx, true)
	if err != nil {
		return state, err
	}
	return state, tx.Commit()
}

// LeetgrinderStateWithoutCode is LeetgrinderState with every attempt's captured
// code left empty, for pages that never show it.
func (s *Store) LeetgrinderStateWithoutCode(ctx context.Context) (leetgrinder.State, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return leetgrinder.State{Attempts: []leetgrinder.Attempt{}}, err
	}
	defer rollback(tx)
	state, err := loadLeetgrinderState(ctx, tx, false)
	if err != nil {
		return state, err
	}
	return state, tx.Commit()
}

// LeetgrinderProblemState is LeetgrinderState with captured code kept only on
// slug's attempts, which is all a problem page shows.
func (s *Store) LeetgrinderProblemState(ctx context.Context, slug string) (leetgrinder.State, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return leetgrinder.State{Attempts: []leetgrinder.Attempt{}}, err
	}
	defer rollback(tx)
	state, err := loadLeetgrinderState(ctx, tx, false)
	if err != nil {
		return state, err
	}
	code, err := leetgrinderAttemptCode(ctx, tx, slug)
	if err != nil {
		return state, err
	}
	for i := range state.Attempts {
		if a := &state.Attempts[i]; a.ProblemSlug == slug {
			a.Code = code[a.ID]
		}
	}
	return state, tx.Commit()
}

// leetgrinderAttemptCode returns the captured code of slug's attempts by ID.
func leetgrinderAttemptCode(ctx context.Context, tx *sql.Tx, slug string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,code FROM leetgrinder_attempts WHERE problem_slug=$1 AND code<>''", slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	code := map[string]string{}
	for rows.Next() {
		var id, c string
		if err = rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		code[id] = c
	}
	return code, rows.Err()
}

// loadLeetgrinderAttempts appends every attempt, newest first, to attempts.
// On error it returns the attempts read so far.
func loadLeetgrinderAttempts(ctx context.Context, tx queryer, columns string, attempts []leetgrinder.Attempt) ([]leetgrinder.Attempt, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+columns+" FROM leetgrinder_attempts ORDER BY created_at DESC,id")
	if err != nil {
		return attempts, err
	}
	defer rows.Close()
	for rows.Next() {
		a, scanErr := scanLeetgrinderAttempt(rows)
		if scanErr != nil {
			return attempts, scanErr
		}
		attempts = append(attempts, a)
	}
	return attempts, rows.Err()
}

// loadLeetgrinderState reads everything; withCode false leaves captured code
// out, for paths that only count and schedule attempts.
func loadLeetgrinderState(ctx context.Context, tx queryer, withCode bool) (leetgrinder.State, error) {
	state := leetgrinder.State{Attempts: []leetgrinder.Attempt{}}
	columns := leetgrinderAttemptColumns
	if !withCode {
		columns = strings.Replace(columns, ",code,", ",''::text,", 1)
	}
	var err error
	if state.Attempts, err = loadLeetgrinderAttempts(ctx, tx, columns, state.Attempts); err != nil {
		return state, err
	}
	if state.Analyses, err = loadLeetgrinderAnalyses(ctx, tx); err != nil {
		return state, err
	}
	if state.Problems, err = loadLeetgrinderProblems(ctx, tx); err != nil {
		return state, err
	}
	if state.Plans, err = loadLeetgrinderPlans(ctx, tx); err != nil {
		return state, err
	}
	if state.Goals, err = loadLeetgrinderGoals(ctx, tx); err != nil {
		return state, err
	}
	state.NewPlans, err = loadLeetgrinderNewPlans(ctx, tx)
	return state, err
}

// loadLeetgrinderNewPlans reads every date's frozen new picks with the title
// of the todo set each came from.
func loadLeetgrinderNewPlans(ctx context.Context, tx queryer) (map[time.Time][]leetgrinder.NewPick, error) {
	rows, err := tx.QueryContext(ctx, `SELECT n.plan_date,n.problem_slug,COALESCE(s.id::text,''),COALESCE(s.title,'')
FROM leetgrinder_new_plan n LEFT JOIN leetgrinder_todo_sets s ON s.id=n.set_id
ORDER BY n.plan_date,n.slot`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := map[time.Time][]leetgrinder.NewPick{}
	for rows.Next() {
		var date time.Time
		var pick leetgrinder.NewPick
		if err = rows.Scan(&date, &pick.Slug, &pick.SetID, &pick.SetTitle); err != nil {
			return nil, err
		}
		d := leetgrinder.Date(date, time.UTC)
		plans[d] = append(plans[d], pick)
	}
	return plans, rows.Err()
}

// leetgrinderNewPickCandidates returns up to limit todo problems to pick as
// new problems on the day starting at dayStart, oldest entry first, a set's
// entries in its saved order. A
// candidate is still to do, has no attempt before that day (so an attempt on
// it counts as new), and is not in picked. A problem queued more than once
// is offered once, from its oldest entry still to do.
func leetgrinderNewPickCandidates(ctx context.Context, tx queryer, dayStart time.Time, picked []leetgrinder.NewPick, limit int) ([]leetgrinder.NewPick, error) {
	skip := make([]string, len(picked))
	for i, p := range picked {
		skip[i] = p.Slug
	}
	rows, err := tx.QueryContext(ctx, `SELECT slug,COALESCE(set_key::text,''),COALESCE(s.title,'')
FROM (
  SELECT DISTINCT ON (slug) slug,set_key,queued_at,position,id FROM (`+leetgrinderTodoRows+`) todo
  WHERE done_at IS NULL AND NOT (slug = ANY($2::text[]))
    AND NOT EXISTS (SELECT 1 FROM leetgrinder_attempts a WHERE a.problem_slug=todo.slug AND a.created_at<$1)
  ORDER BY slug,`+leetgrinderTodoQueueOrder+`
) next LEFT JOIN leetgrinder_todo_sets s ON s.id=next.set_key
ORDER BY next.queued_at,next.set_key,next.position,next.id LIMIT $3`, dayStart, skip, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []leetgrinder.NewPick
	for rows.Next() {
		var pick leetgrinder.NewPick
		if err = rows.Scan(&pick.Slug, &pick.SetID, &pick.SetTitle); err != nil {
			return nil, err
		}
		out = append(out, pick)
	}
	return out, rows.Err()
}

func loadLeetgrinderPlans(ctx context.Context, tx queryer) (map[time.Time][]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT plan_date,problem_slug FROM leetgrinder_review_plan ORDER BY plan_date,slot")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := map[time.Time][]string{}
	for rows.Next() {
		var date time.Time
		var slug string
		if err = rows.Scan(&date, &slug); err != nil {
			return nil, err
		}
		d := leetgrinder.Date(date, time.UTC)
		plans[d] = append(plans[d], slug)
	}
	return plans, rows.Err()
}

func loadLeetgrinderGoals(ctx context.Context, tx queryer) (map[time.Time]leetgrinder.DailyGoal, error) {
	rows, err := tx.QueryContext(ctx, "SELECT local_date,goal_new,goal_review FROM leetgrinder_daily_goal")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	goals := map[time.Time]leetgrinder.DailyGoal{}
	for rows.Next() {
		var date time.Time
		var g leetgrinder.DailyGoal
		if err = rows.Scan(&date, &g.New, &g.Review); err != nil {
			return nil, err
		}
		goals[leetgrinder.Date(date, time.UTC)] = g
	}
	return goals, rows.Err()
}

// SaveLeetgrinderAttempt saves a new attempt, or corrects one at expectedRevision.
func (s *Store) SaveLeetgrinderAttempt(ctx context.Context, a leetgrinder.Attempt, expectedRevision string) (leetgrinder.Attempt, error) {
	return s.SaveLeetgrinderAttemptWithProblem(ctx, a, expectedRevision, nil, time.Time{})
}

// SaveLeetgrinderAttemptWithProblem saves an attempt, adds its problem to the
// catalog, and, when meta is set, stores the problem's LeetCode metadata in
// the same transaction.
func (s *Store) SaveLeetgrinderAttemptWithProblem(ctx context.Context, a leetgrinder.Attempt, expectedRevision string, meta *leetgrinder.ProblemMetadata, now time.Time) (leetgrinder.Attempt, error) {
	if err := prepareLeetgrinderAttempt(&a, expectedRevision, meta); err != nil {
		return leetgrinder.Attempt{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return leetgrinder.Attempt{}, err
	}
	defer rollback(tx)
	if err = ensureLeetgrinderProblem(ctx, tx, a.ProblemSlug); err != nil {
		return leetgrinder.Attempt{}, err
	}
	if meta != nil {
		if err = upsertLeetgrinderMetadata(ctx, tx, a.ProblemSlug, *meta, "extension", now); err != nil {
			return leetgrinder.Attempt{}, err
		}
	}
	if expectedRevision == "" {
		saved, insertErr := insertLeetgrinderAttempt(ctx, tx, a)
		if insertErr != nil {
			return leetgrinder.Attempt{}, insertErr
		}
		return saved, tx.Commit()
	}
	// Corrections change only what the learner states; source, review flag,
	// and captured code stay as first recorded. marked_at moves to now only
	// when the correction makes the attempt flag its problem (a struggle or
	// a mark, see Attempt.SelfFlagged) and it did not before.
	saved, err := scanLeetgrinderAttempt(tx.QueryRowContext(ctx, `UPDATE leetgrinder_attempts SET outcome=$3,minutes=$4,assisted=$5,notes=$6,revision=$7,time_complexity=$9,space_complexity=$10,wants_review=$11,approach=$12,claim=$13,invariant=$14,correctness_initially=$15,after_step=$16,therefore=$17,termination=$18,
	marked_at=CASE WHEN ($3<>'solved' OR $5 OR $11 OR $12='suboptimal') AND NOT (outcome<>'solved' OR assisted OR wants_review OR approach='suboptimal') THEN clock_timestamp() ELSE marked_at END WHERE id=$1 AND revision=$2 AND problem_slug=$8 AND mode='full' RETURNING `+leetgrinderAttemptColumns, a.ID, expectedRevision, a.Outcome, a.Minutes, a.Assisted, a.Notes, uuid.NewString(), a.ProblemSlug, a.TimeComplexity, a.SpaceComplexity, a.WantsReview, a.Approach, a.Claim, a.Invariant, a.Initially, a.AfterStep, a.Therefore, a.Termination))
	if errors.Is(err, sql.ErrNoRows) {
		// A quick review is never corrected; say so rather than report a
		// stale revision.
		var quick bool
		if qErr := tx.QueryRowContext(ctx, "SELECT mode='quick' FROM leetgrinder_attempts WHERE id=$1 AND problem_slug=$2", a.ID, a.ProblemSlug).Scan(&quick); qErr == nil && quick {
			return leetgrinder.Attempt{}, ErrQuickCorrection
		}
		return leetgrinder.Attempt{}, ErrConflict
	}
	if err != nil {
		return leetgrinder.Attempt{}, err
	}
	return saved, tx.Commit()
}

// insertLeetgrinderAttempt inserts a new attempt once and returns it as
// stored. A retry of the same attempt returns the first save; a retry that
// differs is ErrConflict.
func insertLeetgrinderAttempt(ctx context.Context, tx *sql.Tx, a leetgrinder.Attempt) (leetgrinder.Attempt, error) {
	// is_review is decided here: the problem has an attempt on an earlier
	// local day in the settings time zone.
	_, err := tx.ExecContext(ctx, `INSERT INTO leetgrinder_attempts(id,problem_slug,outcome,minutes,assisted,notes,revision,source,is_review,time_complexity,space_complexity,code,code_language,wants_review,approach,claim,invariant,correctness_initially,after_step,therefore,termination,mode,missed,spot_check)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,EXISTS (SELECT 1 FROM leetgrinder_attempts b, leetgrinder_settings s WHERE s.id=1 AND b.problem_slug=$2
	AND (b.created_at AT TIME ZONE s.timezone)::date < (clock_timestamp() AT TIME ZONE s.timezone)::date),$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23) ON CONFLICT(id) DO NOTHING`,
		a.ID, a.ProblemSlug, a.Outcome, a.Minutes, a.Assisted, a.Notes, uuid.NewString(), a.Source, a.TimeComplexity, a.SpaceComplexity, a.Code, a.CodeLanguage, a.WantsReview, a.Approach, a.Claim, a.Invariant, a.Initially, a.AfterStep, a.Therefore, a.Termination, a.Mode, a.Missed, a.SpotCheck)
	if err != nil {
		return leetgrinder.Attempt{}, err
	}
	saved, err := scanLeetgrinderAttempt(tx.QueryRowContext(ctx, "SELECT "+leetgrinderAttemptColumns+" FROM leetgrinder_attempts WHERE id=$1 FOR UPDATE", a.ID))
	if err != nil {
		return leetgrinder.Attempt{}, err
	}
	if !sameAttempt(&saved, &a) {
		// A retry may pick a spot check differently; the first save holds.
		return leetgrinder.Attempt{}, ErrConflict
	}
	return saved, nil
}

// sameAttempt reports whether saved holds what a states, so a retried save
// of a can return saved.
func sameAttempt(saved, a *leetgrinder.Attempt) bool {
	return saved.ProblemSlug == a.ProblemSlug && saved.Outcome == a.Outcome && saved.Minutes == a.Minutes && saved.Assisted == a.Assisted && saved.Notes == a.Notes && saved.Source == a.Source &&
		saved.TimeComplexity == a.TimeComplexity && saved.SpaceComplexity == a.SpaceComplexity && saved.Code == a.Code && saved.CodeLanguage == a.CodeLanguage &&
		saved.WantsReview == a.WantsReview && saved.Approach == a.Approach && saved.Correctness == a.Correctness &&
		saved.Mode == a.Mode && saved.Missed == a.Missed
}

// prepareLeetgrinderAttempt validates and normalizes an attempt to save, and
// meta when set. It defaults the source to "web" and canonicalizes the ID.
func prepareLeetgrinderAttempt(a *leetgrinder.Attempt, expectedRevision string, meta *leetgrinder.ProblemMetadata) error {
	id, err := uuid.Parse(a.ID)
	if err != nil || !leetgrinder.ValidSlug(a.ProblemSlug) || a.Minutes < 1 || a.Minutes > 240 || !utf8.ValidString(a.Notes) || strings.ContainsRune(a.Notes, 0) || utf8.RuneCountInString(a.Notes) > 2000 {
		return ErrInvalid
	}
	if a.NormalizeDetails() != nil {
		return ErrInvalid
	}
	if meta != nil && (meta.Normalize() != nil || meta.Title == "") {
		return ErrInvalid
	}
	if a.Source == "" {
		a.Source = "web"
	}
	if a.Source != "web" && a.Source != "extension" && a.Source != "mcp" {
		return ErrInvalid
	}
	a.ID = id.String()
	if expectedRevision != "" {
		if _, err = uuid.Parse(expectedRevision); err != nil {
			return ErrInvalid
		}
		if a.Quick() {
			return ErrQuickCorrection
		}
	}
	return nil
}

// ErrQuickCorrection refuses a correction of a quick review: it is a grade,
// not a solution, so it is deleted and logged again instead.
var ErrQuickCorrection = errors.New("quick reviews cannot be corrected")
