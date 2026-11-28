package notify

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

// Worker checks every minute whether a notification is due and sends it.
// The notification log deduplicates sends across ticks and restarts.
type Worker struct {
	Store *database.Store
	// SecretKey decrypts the stored ntfy token (config.LeetgrinderSecretKey).
	SecretKey []byte
	// Origin is the app's public origin for Click deep links.
	Origin string
	// HTTP and Now are overridden in tests.
	HTTP *http.Client
	Now  func() time.Time
}

// Run ticks every minute until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := w.Step(ctx); err != nil && ctx.Err() == nil {
			log.Printf("leetgrinder notifications: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Step sends every enabled notification whose time has passed today and
// that has not been sent, skipped, or retried to the cap yet. One that is
// later than its kind's window, such as after the server was down, is logged
// as skipped ("Too late to send") instead of sent. Nothing is sent or logged
// while the Leetgrinder module is turned off.
func (w *Worker) Step(ctx context.Context) error {
	app, err := w.Store.AppSettings(ctx)
	if err != nil {
		return fmt.Errorf("load module settings: %w", err)
	}
	if !app.Enabled("leetgrinder") {
		return nil
	}
	settings, err := w.Store.LeetgrinderSettings(ctx)
	if err != nil {
		return err
	}
	if settings.NtfyTopic == "" {
		return nil
	}
	now := w.now()
	loc := settings.Location()
	date := leetgrinder.Date(now, loc)
	var today *leetgrinder.Today
	var errs []error
	for _, kind := range leetgrinder.NotificationKinds {
		pref := settings.NotificationPref(kind.Key)
		at, ok := pref.TriggerAt(date, loc)
		if !pref.Enabled || !ok || now.Before(at) {
			continue
		}
		entry, err := w.Store.LeetgrinderNotification(ctx, kind.Key, date)
		switch {
		case errors.Is(err, database.ErrNotFound):
		case err != nil:
			errs = append(errs, err)
			continue
		case !retryable(entry, now):
			continue
		}
		if now.Sub(at) > kind.Window {
			if err = w.skipLate(ctx, kind.Key, date, entry, now); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if today == nil {
			t, todayErr := w.Store.LeetgrinderToday(ctx, now)
			if todayErr != nil {
				return errors.Join(append(errs, todayErr)...)
			}
			today = &t
		}
		if err = w.send(ctx, settings, kind.Key, pref, *today, date, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// skipLate logs kind's notification for date as skipped because it is past
// its window, with the last error when an earlier try failed.
func (w *Worker) skipLate(ctx context.Context, kind string, date time.Time, entry leetgrinder.NotificationLogEntry, now time.Time) error {
	detail := "Too late to send (past its window)"
	if entry.Detail != "" {
		detail = "Too late to send (last error: " + Truncate(entry.Detail, 160) + ")"
	}
	return w.Store.SkipLeetgrinderNotification(ctx, kind, date, detail, now)
}

// send composes kind's notification for date and sends it once claimed, or
// logs it as skipped when there is nothing to report.
func (w *Worker) send(ctx context.Context, settings leetgrinder.Settings, kind string, pref leetgrinder.NotificationPref, today leetgrinder.Today, date, now time.Time) error {
	msg, due := Compose(kind, pref, today, w.Origin)
	if !due {
		return w.Store.SkipLeetgrinderNotification(ctx, kind, date, "Nothing to report", now)
	}
	if _, claimed, err := w.Store.ClaimLeetgrinderNotification(ctx, kind, date, now); err != nil || !claimed {
		return err
	}
	status, detail := leetgrinder.NotifySent, Truncate(msg.Body, 240)
	if err := Send(ctx, w.HTTP, settings, w.SecretKey, msg); err != nil {
		status, detail = leetgrinder.NotifyFailed, err.Error()
	}
	// The send already happened, so record it even if ctx was cancelled.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return w.Store.FinishLeetgrinderNotification(finish, kind, date, status, detail, w.now())
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// retryable reports whether an existing row may be claimed again.
func retryable(e leetgrinder.NotificationLogEntry, now time.Time) bool {
	return (e.Status == leetgrinder.NotifyFailed || e.Status == leetgrinder.NotifySending) &&
		e.Attempts < leetgrinder.NotifyMaxAttempts && !e.SentAt.After(now.Add(-database.LeetgrinderNotifyRetryDelay))
}
