package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

const leetgrinderSettingsColumns = "timezone,goal_new,goal_review,ntfy_url,ntfy_topic,ntfy_token_ciphertext,notifications,analysis_enabled,new_from_todos,spot_check_rate,revision"

func scanLeetgrinderSettings(row interface{ Scan(dest ...any) error }) (leetgrinder.Settings, error) {
	var s leetgrinder.Settings
	var notifications []byte
	if err := row.Scan(&s.Timezone, &s.Goal.New, &s.Goal.Review, &s.NtfyURL, &s.NtfyTopic, &s.NtfyTokenCiphertext, &notifications, &s.AnalysisEnabled, &s.NewFromTodos, &s.SpotCheckRate, &s.Revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s, ErrNotFound
		}
		return s, err
	}
	if err := json.Unmarshal(notifications, &s.Notifications); err != nil {
		return s, fmt.Errorf("leetgrinder notification settings: %w", err)
	}
	if s.Notifications == nil {
		s.Notifications = map[string]leetgrinder.NotificationPref{}
	}
	return s, nil
}

// LeetgrinderSettings returns the saved settings.
func (s *Store) LeetgrinderSettings(ctx context.Context) (leetgrinder.Settings, error) {
	return scanLeetgrinderSettings(s.DB.QueryRowContext(ctx, "SELECT "+leetgrinderSettingsColumns+" FROM leetgrinder_settings WHERE id=1"))
}

// UpdateLeetgrinderSettings applies change to the current settings when
// expectedRevision still matches, validates the result, and stores it with a
// new revision. It returns ErrConflict for a stale revision and wraps
// ErrInvalid for invalid settings. Errors from change are returned as-is.
func (s *Store) UpdateLeetgrinderSettings(ctx context.Context, expectedRevision string, change func(*leetgrinder.Settings) error) (leetgrinder.Settings, error) {
	if _, err := uuid.Parse(expectedRevision); err != nil {
		return leetgrinder.Settings{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return leetgrinder.Settings{}, err
	}
	defer rollback(tx)
	current, err := scanLeetgrinderSettings(tx.QueryRowContext(ctx, "SELECT "+leetgrinderSettingsColumns+" FROM leetgrinder_settings WHERE id=1 FOR UPDATE"))
	if err != nil {
		return leetgrinder.Settings{}, err
	}
	if current.Revision != expectedRevision {
		return leetgrinder.Settings{}, ErrConflict
	}
	next := current
	if err = change(&next); err != nil {
		return leetgrinder.Settings{}, err
	}
	if err = next.Validate(); err != nil {
		return leetgrinder.Settings{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	notifications, err := json.Marshal(next.Notifications)
	if err != nil {
		return leetgrinder.Settings{}, err
	}
	var token any
	if len(next.NtfyTokenCiphertext) > 0 {
		token = next.NtfyTokenCiphertext
	}
	saved, err := scanLeetgrinderSettings(tx.QueryRowContext(ctx, `UPDATE leetgrinder_settings SET timezone=$1,goal_new=$2,goal_review=$3,ntfy_url=$4,ntfy_topic=$5,ntfy_token_ciphertext=$6,notifications=$7,analysis_enabled=$8,new_from_todos=$9,spot_check_rate=$10,revision=$11 WHERE id=1 RETURNING `+leetgrinderSettingsColumns,
		next.Timezone, next.Goal.New, next.Goal.Review, next.NtfyURL, next.NtfyTopic, token, notifications, next.AnalysisEnabled, next.NewFromTodos, next.SpotCheckRate, uuid.NewString()))
	if err != nil {
		return leetgrinder.Settings{}, err
	}
	return saved, tx.Commit()
}

// LeetgrinderNtfyTokenStored reports whether an encrypted ntfy token exists.
func (s *Store) LeetgrinderNtfyTokenStored(ctx context.Context) (bool, error) {
	var stored bool
	err := s.DB.QueryRowContext(ctx, "SELECT ntfy_token_ciphertext IS NOT NULL FROM leetgrinder_settings WHERE id=1").Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return stored, err
}

// LeetgrinderToday loads settings and history and returns today's view for
// now. On first access for a local date it freezes that date's goal from
// settings and plans its review picks and, when picking from todos is on,
// its new picks; later accesses only add picks when a frozen target has
// more slots than its plan and more cards are due or todos queued. Accesses
// that would change nothing read one snapshot without a lock.
func (s *Store) LeetgrinderToday(ctx context.Context, now time.Time) (leetgrinder.Today, error) {
	day, err := s.leetgrinderDay(ctx, now)
	if err != nil {
		return leetgrinder.Today{}, err
	}
	if day.replay == nil {
		replay := leetgrinder.ReplayAttempts(day.state, day.settings.Location())
		day.replay = &replay
	}
	today := leetgrinder.NewTodayFrom(day.settings, day.state, now, *day.replay)
	today.NewPicksFailed = day.newPicksErr != nil
	return today, nil
}

// PlanLeetgrinderToday freezes today's goal, review picks and new picks as
// LeetgrinderToday does, without building today's view. A new-pick error is
// returned after the goal and review picks are saved.
func (s *Store) PlanLeetgrinderToday(ctx context.Context, now time.Time) error {
	day, err := s.leetgrinderDay(ctx, now)
	if err != nil {
		return err
	}
	return day.newPicksErr
}

// leetgrinderPlannerLock is the advisory lock that serializes planning
// today's goal and picks, and todo set deletes that would race with it.
const leetgrinderPlannerLock = 724193611

// leetgrinderDay is what today's view is built from, once today is planned.
type leetgrinderDay struct {
	settings leetgrinder.Settings
	state    leetgrinder.State
	// replay is state's replay, or nil when planning did not need one.
	replay *leetgrinder.Replay
	// newPicksErr is why today's new picks could not be planned. The goal
	// and review picks were still planned; a later access retries.
	newPicksErr error
}

// leetgrinderDay plans today if needed and returns the state it planned.
func (s *Store) leetgrinderDay(ctx context.Context, now time.Time) (leetgrinderDay, error) {
	if day, ok, err := s.leetgrinderTodayPlanned(ctx, now); err != nil || ok {
		return day, err
	}
	return s.planLeetgrinderToday(ctx, now)
}

// leetgrinderTodayPlanned reads today's state from one read-only snapshot.
// It reports false when today's goal is not frozen yet or its review or
// new-pick plan would take more picks; those need planLeetgrinderToday.
func (s *Store) leetgrinderTodayPlanned(ctx context.Context, now time.Time) (leetgrinderDay, bool, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return leetgrinderDay{}, false, err
	}
	defer rollback(tx)
	settings, err := scanLeetgrinderSettings(tx.QueryRowContext(ctx, "SELECT "+leetgrinderSettingsColumns+" FROM leetgrinder_settings WHERE id=1"))
	if err != nil {
		return leetgrinderDay{}, false, err
	}
	loc := settings.Location()
	date := leetgrinder.Date(now, loc)
	state, err := loadLeetgrinderState(ctx, tx, false)
	if err != nil {
		return leetgrinderDay{}, false, err
	}
	goal, ok := state.Goals[date]
	if !ok {
		return leetgrinderDay{}, false, nil
	}
	// New picks stay short while no todo is left to pick. They are
	// optional, so a failed check leaves today as planned.
	var newPicksErr error
	if leetgrinder.NewPicksWanted(settings, state, date) > 0 {
		more, moreErr := leetgrinderNewPickCandidates(ctx, tx, leetgrinder.StartOfDate(date, loc), state.NewPlans[date], 1)
		if moreErr != nil {
			newPicksErr = fmt.Errorf("leetgrinder new picks: %w", moreErr)
			log.Printf("%v", newPicksErr)
		} else if len(more) > 0 {
			return leetgrinderDay{}, false, nil
		}
	}
	// A failed query aborts the transaction; the snapshot was read, and a
	// read-only transaction has nothing to commit.
	if newPicksErr == nil {
		if err = tx.Commit(); err != nil {
			return leetgrinderDay{}, false, err
		}
	}
	day := leetgrinderDay{settings: settings, state: state, newPicksErr: newPicksErr}
	// A plan shorter than its target stays short while nothing more is due.
	if existing := state.Plans[date]; len(existing) < goal.Review {
		replay := leetgrinder.ReplayAttempts(state, loc)
		if len(leetgrinder.PlanReviews(replay.Cards(), date, loc, goal.Review, existing)) > len(existing) {
			return leetgrinderDay{}, false, nil
		}
		day.replay = &replay
	}
	return day, true, nil
}

// planLeetgrinderToday freezes today's goal and extends its review and
// new-pick plans under a lock, re-checking each, and returns the planned
// state. A new-pick failure is rolled back on its own and returned in
// newPicksErr.
func (s *Store) planLeetgrinderToday(ctx context.Context, now time.Time) (leetgrinderDay, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return leetgrinderDay{}, err
	}
	defer rollback(tx)
	// Serializes planners so concurrent first visits agree on one plan.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", leetgrinderPlannerLock); err != nil {
		return leetgrinderDay{}, err
	}
	settings, err := scanLeetgrinderSettings(tx.QueryRowContext(ctx, "SELECT "+leetgrinderSettingsColumns+" FROM leetgrinder_settings WHERE id=1"))
	if err != nil {
		return leetgrinderDay{}, err
	}
	loc := settings.Location()
	date := leetgrinder.Date(now, loc)
	day := date.Format(time.DateOnly)
	if _, err = tx.ExecContext(ctx, "INSERT INTO leetgrinder_daily_goal(local_date,goal_new,goal_review) VALUES($1,$2,$3) ON CONFLICT (local_date) DO NOTHING", day, settings.Goal.New, settings.Goal.Review); err != nil {
		return leetgrinderDay{}, err
	}
	state, err := loadLeetgrinderState(ctx, tx, false)
	if err != nil {
		return leetgrinderDay{}, err
	}
	// Plans do not enter the replay, so today's view reuses it.
	replay := leetgrinder.ReplayAttempts(state, loc)
	existing := state.Plans[date]
	plan := leetgrinder.PlanReviews(replay.Cards(), date, loc, state.GoalFor(date).Review, existing)
	for slot := len(existing); slot < len(plan); slot++ {
		if _, err = tx.ExecContext(ctx, "INSERT INTO leetgrinder_review_plan(plan_date,problem_slug,slot) VALUES($1,$2,$3)", day, plan[slot], slot+1); err != nil {
			return leetgrinderDay{}, err
		}
	}
	// New picks are optional: a failure there still keeps the goal and
	// review picks, and is logged and reported with the planned day.
	var newErr error
	if wanted := leetgrinder.NewPicksWanted(settings, state, date); wanted > 0 {
		if _, err = tx.ExecContext(ctx, "SAVEPOINT new_picks"); err != nil {
			return leetgrinderDay{}, err
		}
		var more []leetgrinder.NewPick
		if more, newErr = planLeetgrinderNewPicks(ctx, tx, day, leetgrinder.StartOfDate(date, loc), state.NewPlans[date], wanted); newErr != nil {
			if _, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT new_picks"); err != nil {
				return leetgrinderDay{}, errors.Join(fmt.Errorf("leetgrinder new picks: %w", newErr), err)
			}
		} else if len(more) > 0 {
			state.NewPlans[date] = append(slices.Clone(state.NewPlans[date]), more...)
		}
	}
	if err = tx.Commit(); err != nil {
		return leetgrinderDay{}, err
	}
	if len(plan) > 0 {
		state.Plans[date] = plan
	}
	planned := leetgrinderDay{settings: settings, state: state, replay: &replay}
	if newErr != nil {
		planned.newPicksErr = fmt.Errorf("leetgrinder new picks: %w", newErr)
		log.Printf("%v", planned.newPicksErr)
	}
	return planned, nil
}

// planLeetgrinderNewPicks saves up to wanted more new picks for day after
// existing and returns them.
func planLeetgrinderNewPicks(ctx context.Context, tx *sql.Tx, day string, dayStart time.Time, existing []leetgrinder.NewPick, wanted int) ([]leetgrinder.NewPick, error) {
	more, err := leetgrinderNewPickCandidates(ctx, tx, dayStart, existing, wanted)
	if err != nil {
		return nil, err
	}
	for i, pick := range more {
		if _, err = tx.ExecContext(ctx, "INSERT INTO leetgrinder_new_plan(plan_date,problem_slug,slot,set_id) VALUES($1,$2,$3,$4)", day, pick.Slug, len(existing)+i+1, nullableUUID(pick.SetID)); err != nil {
			return nil, err
		}
	}
	return more, nil
}

// LeetgrinderDailyGoal returns the goal frozen for a local date, if any.
func (s *Store) LeetgrinderDailyGoal(ctx context.Context, date time.Time) (leetgrinder.DailyGoal, bool, error) {
	var g leetgrinder.DailyGoal
	err := s.DB.QueryRowContext(ctx, "SELECT goal_new,goal_review FROM leetgrinder_daily_goal WHERE local_date=$1", date.Format(time.DateOnly)).Scan(&g.New, &g.Review)
	if errors.Is(err, sql.ErrNoRows) {
		return g, false, nil
	}
	return g, err == nil, err
}

// LeetgrinderExport is everything the history export writes.
type LeetgrinderExport struct {
	State     leetgrinder.State
	Settings  leetgrinder.Settings
	TodoSets  []leetgrinder.TodoSet
	TodoItems []leetgrinder.TodoItem
}

// LeetgrinderExport reads attempts, catalog, plans, goals, settings and todos
// in one snapshot, so the file is consistent with itself.
func (s *Store) LeetgrinderExport(ctx context.Context) (LeetgrinderExport, error) {
	var out LeetgrinderExport
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer rollback(tx)
	if out.State, err = loadLeetgrinderState(ctx, tx, true); err != nil {
		return out, err
	}
	if out.Settings, err = scanLeetgrinderSettings(tx.QueryRowContext(ctx, "SELECT "+leetgrinderSettingsColumns+" FROM leetgrinder_settings WHERE id=1")); err != nil {
		return out, err
	}
	if out.TodoSets, out.TodoItems, err = loadLeetgrinderTodoExport(ctx, tx); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
