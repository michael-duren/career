package grader

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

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
	// tick is how often the worker looks for due grades without a kick.
	tick = 30 * time.Second
	// maxPerStep bounds the requests one step sends, one after another.
	maxPerStep = 10
)

// errNotDesign is a pending grade on a step that has no design question, which only a changed
// scenario could cause.
var errNotDesign = errors.New("this step is not a design question")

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
// paused, or while another worker holds the grading lock.
func (w *Worker) Step(ctx context.Context) error {
	if w.Key == "" {
		return nil
	}
	_, err := w.Store.WithNapkinGradingLock(ctx, func(ctx context.Context) error {
		for i := 0; i < maxPerStep && ctx.Err() == nil; i++ {
			// Settings are read before every request, so switching grading off stops the next one.
			settings, err := w.Store.NapkinGradingSettings(ctx)
			if err != nil || !settings.Enabled || w.now().Before(settings.PausedUntil) {
				return err
			}
			job, ok, err := w.Store.NextNapkinGrading(ctx, w.now())
			if err != nil || !ok {
				return err
			}
			date, err := UsageDate(ctx, w.Store, w.now())
			if err != nil {
				return err
			}
			reserved, err := w.Store.ReserveNapkinGradingRequest(ctx, date, w.DailyLimit)
			if err != nil || !reserved {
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

// grade sends one request and records its outcome, reporting whether it succeeded. A request cut
// short by shutdown is not recorded, so it runs again after the restart; it stays counted against
// the daily limit, since it may already have been billed.
func (w *Worker) grade(ctx context.Context, job database.NapkinGradingJob) (bool, error) {
	design, err := designOf(job)
	var grade play.AIGrade
	if err == nil {
		grade, err = w.api().Grade(ctx, design, job.Text)
		if err != nil && ctx.Err() != nil {
			return false, nil
		}
	}
	// The request already happened, so record it even if ctx was cancelled.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err == nil {
		graded := play.Answer{Tier: job.Tier}.Graded(design, grade)
		return true, w.Store.FinishNapkinGrade(finish, job, graded, job.Tries+1)
	}
	f := llm.Classify(err, job.Tries, w.Key)
	log.Printf("napkin grading: round %d step %d, try %d: %s", job.Round.ID, job.Index, f.Tries, f.Message)
	if f.Pause {
		if pauseErr := w.Store.PauseNapkinGrading(finish, w.now().Add(llm.ConfigPause), f.Message); pauseErr != nil {
			log.Printf("napkin grading: could not record the pause: %v", pauseErr)
		}
	}
	if f.Retry && f.Tries < MaxTries {
		return false, w.Store.RetryNapkinGrade(finish, job, f.Tries, f.Message, w.now().Add(Backoff(f.Tries)))
	}
	return false, w.Store.FailNapkinGrade(finish, job, f.Tries, f.Message)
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
