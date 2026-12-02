package grader

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
	"github.com/michael-duren/career-strategy/internal/llm"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
)

// Worker timing and limits.
const (
	// MaxTries is how many requests one answer gets before grading gives up: the first, then
	// retries 1, 4 and 9 minutes after each failure.
	MaxTries = 4
	// MaxConfigErrors is how many configuration errors (bad key, permissions, billing, model) one
	// answer meets before grading gives up on it with that error. They do not count as tries, and
	// with the 15-minute pause between them the answer fails about 45 minutes after the first.
	MaxConfigErrors = 4
	// minRetry floors the wait before a failed answer is tried again: a configuration error does
	// not count as a try, so Backoff alone would make it due at once.
	minRetry = time.Minute
	// saveTimeout bounds one write of a request's outcome.
	saveTimeout = 5 * time.Second
	// leaseFor is how long a claimed answer is kept from other workers. It outlasts a request
	// (llm.Timeout) with room for this worker's next steps to retry storing the outcome.
	leaseFor = 15 * time.Minute
	// tick is how often the worker looks for due grades without a kick.
	tick = 30 * time.Second
	// maxPerStep bounds the requests one step sends, one after another.
	maxPerStep = 10
)

// errNotDesign is a pending grade on a step that has no design question, which only a changed
// scenario could cause.
var errNotDesign = errors.New("this step is not a design question")

// lostDetail is the stored error of an answer whose last allowed request's outcome was lost.
const lostDetail = "the outcome of an earlier grading request was lost"

// Backoff is how long after its tries-th failed try an answer is tried again: 1, 4, then 9
// minutes. A configuration error does not count as a try, and the pause it sets holds instead.
func Backoff(tries int) time.Duration {
	return time.Duration(tries*tries) * time.Minute
}

// Worker grades pending design answers in the background, one request at a time across replicas.
type Worker struct {
	Store *database.Store
	// Key is ANTHROPIC_API_KEY. Without it the worker never touches the network.
	Key        string
	Model      string
	DailyLimit int
	// BaseURL, HTTP and Now are overridden in tests.
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time

	once   sync.Once
	client *Client
	kick   chan struct{}

	mu sync.Mutex
	// unsaved writes the outcome of a request that could not be stored. This worker's next step
	// stores it before sending anything, so the response is not paid for again. The answer's
	// lease keeps other replicas from resending meanwhile; if this worker dies, or cannot store
	// it before the lease expires, the request counts as a lost try.
	unsaved func(context.Context) error
}

// Kick asks a running worker to look for due grades now, as after Done or Re-grade. It never
// blocks.
func (w *Worker) Kick() {
	select {
	case w.kicks() <- struct{}{}:
	default:
	}
}

// Run grades due answers on every kick and every 30 s until ctx ends. A restart picks up the
// answers left pending. It returns at once without a key.
func (w *Worker) Run(ctx context.Context) {
	if w.Key == "" {
		log.Print("napkin grading: ANTHROPIC_API_KEY is not set, so design answers are self-checked")
		return
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		if err := w.Step(ctx); err != nil && ctx.Err() == nil {
			log.Printf("napkin grading: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.kicks():
		}
	}
}

// Step grades due answers, oldest first, until none is due, the daily limit is reached, a request
// fails, or maxPerStep requests were sent. It does nothing without a key, while grading is off or
// paused, or while another worker holds the grading lock. An outcome an earlier step could not
// store is stored first, and until it is, no request is sent. Each request is sent under a lease
// on its answer (database.Store.ClaimNapkinGrade).
func (w *Worker) Step(ctx context.Context) error {
	if w.Key == "" {
		return nil
	}
	_, err := w.Store.WithNapkinGradingLock(ctx, func(ctx context.Context) error {
		if err := w.saveUnsaved(ctx); err != nil {
			return err
		}
		for i := 0; i < maxPerStep && ctx.Err() == nil; i++ {
			job, ok, err := w.claim(ctx)
			if err != nil || !ok {
				return err
			}
			if ok, err = w.grade(ctx, job); err != nil || !ok {
				// A failure ends the step, so an outage costs one request per tick.
				return err
			}
		}
		return nil
	})
	return err
}

// claim returns the next answer to send a request for, leased to this worker, with the request
// counted against the daily limit. It reports false when grading is off or paused, nothing is
// due, or the limit is reached. An answer whose lost outcomes used up its tries fails on the way.
func (w *Worker) claim(ctx context.Context) (database.NapkinGradingJob, bool, error) {
	for {
		// Settings are read before every request, so switching grading off stops the next one.
		settings, err := w.Store.NapkinGradingSettings(ctx)
		if err != nil || !settings.Enabled || w.now().Before(settings.PausedUntil) {
			return database.NapkinGradingJob{}, false, err
		}
		job, ok, err := w.Store.NextNapkinGrading(ctx, w.now())
		if err != nil || !ok {
			return job, false, err
		}
		if job, ok, err = w.Store.ClaimNapkinGrade(ctx, job, uuid.NewString(), w.now(), w.now().Add(leaseFor)); err != nil {
			return job, false, err
		}
		if !ok {
			continue
		}
		if job.Lost && job.Tries >= MaxTries {
			log.Printf("napkin grading: round %d step %d: %s after %d tries", job.Round.ID, job.Index, lostDetail, job.Tries)
			if err = w.Store.FailNapkinGrade(ctx, job, database.NapkinGradeFailure{Tries: job.Tries, ConfigErrors: job.ConfigErrors, Detail: lostDetail}); err != nil {
				return job, false, err
			}
			continue
		}
		date, err := UsageDate(ctx, w.Store, w.now())
		if err != nil {
			return job, false, errors.Join(err, w.release(ctx, job))
		}
		reserved, err := w.Store.ReserveNapkinGradingRequest(ctx, date, w.DailyLimit)
		if err != nil || !reserved {
			return job, false, errors.Join(err, w.release(ctx, job))
		}
		return job, true, nil
	}
}

// grade sends one request and records its outcome, reporting whether it succeeded. A request cut
// short by shutdown is not recorded and its lease is released, so it runs again after the
// restart, and grade returns ctx.Err(); it stays counted against the daily limit, since it may
// already have been billed.
func (w *Worker) grade(ctx context.Context, job database.NapkinGradingJob) (bool, error) {
	design, err := designOf(job)
	var grade play.AIGrade
	if err == nil {
		grade, err = w.api().Grade(ctx, design, job.Text)
		if err != nil && ctx.Err() != nil {
			return false, errors.Join(ctx.Err(), w.release(ctx, job))
		}
	}
	if err == nil {
		graded := play.Answer{Tier: job.Tier}.Graded(design, grade)
		return true, w.save(ctx, job, func(ctx context.Context) error {
			return w.Store.FinishNapkinGrade(ctx, job, graded, job.Tries+1)
		})
	}
	f := llm.Classify(err, job.Tries, w.Key)
	failure := database.NapkinGradeFailure{Tries: f.Tries, ConfigErrors: job.ConfigErrors, Detail: f.Message}
	if f.Config {
		failure.ConfigErrors++
	}
	log.Printf("napkin grading: round %d step %d, try %d: %s", job.Round.ID, job.Index, f.Tries, f.Message)
	wait := max(Backoff(f.Tries), minRetry)
	var pauseErr error
	if f.Pause {
		pauseErr = w.write(ctx, func(ctx context.Context) error {
			return w.Store.PauseNapkinGrading(ctx, w.now().Add(llm.ConfigPause), f.Message)
		})
		if pauseErr != nil {
			pauseErr = fmt.Errorf("record the grading pause: %w", pauseErr)
			// Without the stored pause, this answer waits it out itself, so configuration errors
			// cannot use up MaxConfigErrors in minutes.
			wait = max(wait, llm.ConfigPause)
		}
	}
	record := func(ctx context.Context) error { return w.Store.FailNapkinGrade(ctx, job, failure) }
	if f.Retry && f.Tries < MaxTries && failure.ConfigErrors < MaxConfigErrors {
		next := w.now().Add(wait)
		record = func(ctx context.Context) error { return w.Store.RetryNapkinGrade(ctx, job, failure, next) }
	}
	return false, errors.Join(pauseErr, w.save(ctx, job, record))
}

// save stores a request's outcome with record. If the write fails it is kept, and the next step
// retries the write instead of sending the request again.
func (w *Worker) save(ctx context.Context, job database.NapkinGradingJob, record func(context.Context) error) error {
	err := w.write(ctx, record)
	if err == nil {
		return nil
	}
	log.Printf("napkin grading: round %d step %d: could not store the outcome of a sent request; the write is retried before the next request: %v", job.Round.ID, job.Index, err)
	w.mu.Lock()
	w.unsaved = record
	w.mu.Unlock()
	return fmt.Errorf("store the grading outcome of round %d step %d: %w", job.Round.ID, job.Index, err)
}

// saveUnsaved stores the outcome an earlier step could not store, if there is one.
func (w *Worker) saveUnsaved(ctx context.Context) error {
	w.mu.Lock()
	record := w.unsaved
	w.mu.Unlock()
	if record == nil {
		return nil
	}
	if err := w.write(ctx, record); err != nil {
		return fmt.Errorf("store an earlier grading outcome: %w", err)
	}
	w.mu.Lock()
	w.unsaved = nil
	w.mu.Unlock()
	return nil
}

// release drops job's lease when no outcome will be recorded for it.
func (w *Worker) release(ctx context.Context, job database.NapkinGradingJob) error {
	if err := w.write(ctx, func(ctx context.Context) error { return w.Store.ReleaseNapkinGrade(ctx, job) }); err != nil {
		// Logged here too: Run drops errors once shutdown starts, and a lease left held counts
		// as a lost try when it expires.
		log.Printf("napkin grading: round %d step %d: could not release the grading lease: %v", job.Round.ID, job.Index, err)
		return fmt.Errorf("release the grading lease of round %d step %d: %w", job.Round.ID, job.Index, err)
	}
	return nil
}

// write runs one write of an outcome. The request already happened, so it runs even if ctx was
// cancelled.
func (w *Worker) write(ctx context.Context, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	return fn(ctx)
}

// designOf regenerates the job's round and returns its step's design question.
func designOf(job database.NapkinGradingJob) (*scenarios.DesignQuestion, error) {
	t, err := play.ParseTemplate(job.Round.Kind, job.Round.Template)
	if err != nil {
		return nil, &llm.Error{Message: "the round can no longer be generated"}
	}
	// Only scenarios have design steps, and they do not depend on earlier progress.
	round, err := play.Build(t, uint64(job.Round.Seed), job.Round.SheetVersion, play.Progress{})
	if err != nil || job.Index >= len(round.Steps) || round.Steps[job.Index].Design == nil {
		return nil, &llm.Error{Message: errNotDesign.Error()}
	}
	return round.Steps[job.Index].Design, nil
}

// UsageDate is the local date grading requests are counted on, in the workspace's Leetgrinder
// time zone (the one stored time zone that every install has, defaulting like Leetgrinder's).
func UsageDate(ctx context.Context, db *database.Store, now time.Time) (time.Time, error) {
	settings, err := db.LeetgrinderSettings(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return leetgrinder.Date(now, settings.Location()), nil
}

func (w *Worker) kicks() chan struct{} {
	w.once.Do(w.init)
	return w.kick
}

func (w *Worker) api() *Client {
	w.once.Do(w.init)
	return w.client
}

func (w *Worker) init() {
	w.kick = make(chan struct{}, 1)
	w.client = NewClient(w.Key, w.Model, w.BaseURL, w.HTTP)
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}
