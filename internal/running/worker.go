// Package running transcribes queued Audio thoughts clips through the local whisper server
// (internal/whisper).
package running

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/whisper"
)

// Worker transcribes queued running clips through the local whisper server.
type Worker struct {
	Store      *database.Store
	URL, Model string
	Client     *http.Client
}

// Run claims and transcribes clips every few seconds until ctx is done.
func (w *Worker) Run(ctx context.Context) {
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		_ = w.Store.ResetRunningClaims(ctx)
		_ = w.Step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

// Step transcribes the next claimed clip, if any, and records the outcome.
func (w *Worker) Step(ctx context.Context) error {
	c, err := w.Store.ClaimRunningClip(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ctx, span := otel.Tracer("career/running").Start(ctx, "running.transcribe")
	defer span.End()
	meter := otel.Meter("career/running")
	duration, _ := meter.Float64Histogram("running_transcribe_duration_seconds")
	failures, _ := meter.Int64Counter("running_transcribe_failures_total")
	start := time.Now()
	defer func() { duration.Record(ctx, time.Since(start).Seconds()) }()
	text, unavailable, err := w.transcribe(ctx, c)
	if err == nil {
		err = w.Store.FinishRunningClip(ctx, c, text, w.Model)
	}
	if err != nil {
		span.RecordError(err)
		failures.Add(ctx, 1)
		return w.Store.RetryRunningClip(ctx, c, "Local transcription failed; retry pending or use Retranscribe", unavailable)
	}
	return nil
}
func (w *Worker) transcribe(ctx context.Context, c database.RunningClip) (string, bool, error) {
	client := whisper.Client{URL: w.URL, HTTP: w.Client}
	text, err := client.Transcribe(ctx, path.Base(c.ID), c.MIME, c.Audio)
	return text, errors.Is(err, whisper.ErrUnavailable), err
}
