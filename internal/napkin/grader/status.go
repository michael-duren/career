package grader

import (
	"context"
	"time"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// Config is the server's grading configuration from the environment.
type Config struct {
	KeyConfigured bool
	Model         string
	DailyLimit    int
}

// Status is whether Claude grades design answers right now, and why not: what the Napkin
// settings panel shows and what Done, Re-grade and a pending step's note go by.
type Status struct {
	Config
	database.NapkinGrading

	// Used is today's request count, retries included.
	Used int
	Now  time.Time
}

// LoadStatus reads the stored settings, pause and today's count.
func LoadStatus(ctx context.Context, db *database.Store, c Config, now time.Time) (Status, error) {
	g, err := db.NapkinGradingSettings(ctx)
	if err != nil {
		return Status{}, err
	}
	date, err := UsageDate(ctx, db, now)
	if err != nil {
		return Status{}, err
	}
	used, err := db.NapkinGradingUsage(ctx, date)
	if err != nil {
		return Status{}, err
	}
	return Status{Config: c, NapkinGrading: g, Used: used, Now: now}, nil
}

// Paused reports whether requests are held back after an error that would hit every request.
func (s Status) Paused() bool { return s.Now.Before(s.PausedUntil) }

// Fallback is why a new design answer goes to the self-check, or FallbackNone when Claude grades
// it. A pause does not send answers to the self-check: they wait for it to pass.
func (s Status) Fallback() play.Fallback {
	switch {
	case !s.KeyConfigured:
		return play.FallbackNoKey
	case !s.Enabled:
		return play.FallbackOff
	case s.Used >= s.DailyLimit:
		return play.FallbackLimit
	default:
		return play.FallbackNone
	}
}

// HoldReason is the redacted error behind a pause, for the hold note; empty for other holds.
func (s Status) HoldReason() string {
	if s.Hold() != play.HoldPaused {
		return ""
	}
	return s.PauseReason
}

// Hold is why a pending grade is not being worked on now, or a failed one cannot be graded again.
func (s Status) Hold() play.Hold {
	switch s.Fallback() {
	case play.FallbackNoKey:
		return play.HoldNoKey
	case play.FallbackOff:
		return play.HoldOff
	case play.FallbackLimit:
		return play.HoldLimit
	case play.FallbackNone:
	}
	if s.Paused() {
		return play.HoldPaused
	}
	return play.HoldNone
}
