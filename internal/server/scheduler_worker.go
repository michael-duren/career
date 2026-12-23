package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sort"
	"time"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/scheduler"
)

const schedulerGoogleBatchSize = 20

// RunScheduler generates routine sessions even with no browser open and retries durable exports.
func RunScheduler(ctx context.Context, c config.Config, db *database.Store) {
	s := &Server{db: db, config: c}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var lastReconcile time.Time
	for {
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("scheduler: panic recovered: %v", r)
				}
			}()
			cycle, stop := context.WithTimeout(ctx, 55*time.Second)
			defer stop()
			s.schedulerCycle(cycle, time.Now(), &lastReconcile)
		}()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// schedulerCycle runs one scheduler tick and Google sync and returns true
// when it attempted the tick, even if the tick failed. It does nothing and
// returns false while the Schedule module is unusable (off, or Timeline off)
// or while module settings cannot be loaded.
func (s *Server) schedulerCycle(ctx context.Context, now time.Time, lastReconcile *time.Time) bool {
	settings, err := s.moduleSettings(ctx)
	if err != nil {
		log.Printf("scheduler paused: %v", err)
		return false
	}
	if !settings.Enabled("schedule") {
		return false
	}
	tick := s.db.SchedulerTick
	if s.schedulerTick != nil {
		tick = s.schedulerTick
	}
	if err := tick(ctx, now); err != nil {
		log.Printf("scheduler catch-up: %v", err)
		return true
	}
	if s.googleConfigured() {
		periodic := now.Sub(*lastReconcile) >= 5*time.Minute
		if err := s.syncSchedulerGoogle(ctx, now, periodic); err != nil {
			log.Printf("scheduler Google sync: %v", err)
		} else if periodic {
			*lastReconcile = now
		}
	}
	return true
}

func (s *Server) syncSchedulerGoogle(ctx context.Context, now time.Time, periodic bool) error {
	// One worker owns remote writes across service replicas. Local writes stay available.
	conn, err := s.db.DB.Conn(ctx)
	if err != nil {
		return err
	}
	var locked bool
	if err = conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(724193621)`).Scan(&locked); err != nil || !locked {
		_ = conn.Close() // the lock result is what the caller needs
		return err
	}
	release := heldLock{conn: conn, unlockSQL: `SELECT pg_advisory_unlock(724193621)`}.release
	defer release()
	return s.syncSchedulerGoogleLocked(ctx, now, periodic)
}

// googleSync is what one export pass works from: the outbox generation, the
// schedule and the Google connection.
type googleSync struct {
	generation int64
	doc        scheduler.Document
	c          database.SchedulerGoogleConnection
}

// googleJob is one session to write to Google, or one event to delete.
type googleJob struct {
	mapping database.SchedulerGoogleMapping
	event   scheduler.GoogleEvent
	remove  bool
	pending bool
}

// googleBatch is the work of one export pass.
type googleBatch struct {
	jobs map[string]googleJob
	// pending lists every pending job, starting after the saved pending cursor.
	pending []string
	// reconcile lists, on a periodic pass, the active sessions after cursor,
	// the reconciliation cursor.
	reconcile []string
	cursor    string
	// selected is the jobs this pass runs, in order.
	selected []string
}

// syncSchedulerGoogleLocked exports to Google while the worker holds the export lock.
func (s *Server) syncSchedulerGoogleLocked(ctx context.Context, now time.Time, periodic bool) error {
	var st googleSync
	var err error
	if st.generation, err = s.db.SchedulerGoogleOutbox(ctx); err != nil {
		return err
	}
	if st.generation == 0 && !periodic {
		return nil
	}
	if st.c, err = s.db.SchedulerGoogle(ctx); err != nil {
		return err
	}
	if len(st.c.Credentials) == 0 || st.c.ReconnectRequired {
		return nil
	}
	if st.c.AccountID == "" || st.c.CalendarID == "" {
		return errGoogleIdentity
	}
	if st.doc, err = s.db.SchedulerDocument(ctx); err != nil {
		return err
	}
	var availabilityErr error
	if periodic {
		if availabilityErr, err = s.refreshGoogleWeek(ctx, now, &st); err != nil {
			return err
		}
	}
	token, err := s.googleAccess(ctx, &st.c)
	if err != nil {
		return err
	}
	batch, err := s.planGoogleBatch(ctx, st, now, periodic)
	if err != nil {
		return err
	}
	exportErrors, remaining, err := s.exportGoogleBatch(ctx, &st.c, token, &batch, periodic)
	if err != nil {
		return err
	}
	return s.finishGoogleSync(ctx, st, exportErrors, remaining, availabilityErr)
}

// refreshGoogleWeek refreshes this week's availability and sessions on a
// periodic pass, then reloads st. It returns the availability error first:
// that one is reported but does not stop the export.
func (s *Server) refreshGoogleWeek(ctx context.Context, now time.Time, st *googleSync) (error, error) {
	loc, err := time.LoadLocation(st.doc.Settings.TimeZone)
	if err != nil {
		return nil, err
	}
	week := scheduler.Monday(now.In(loc).Format("2006-01-02"))
	busy, availabilityErr := s.fetchSchedulerAvailability(ctx, week, true, true)
	if availabilityErr == nil {
		if _, err = s.db.SchedulerWeek(ctx, week, now, busy); err != nil {
			return nil, err
		}
	}
	if st.generation, err = s.db.SchedulerGoogleOutbox(ctx); err != nil {
		return nil, err
	}
	if st.doc, err = s.db.SchedulerDocument(ctx); err != nil {
		return nil, err
	}
	if st.c, err = s.db.SchedulerGoogle(ctx); err != nil {
		return nil, err
	}
	return availabilityErr, nil
}

// planGoogleBatch builds the jobs and picks the ones this pass runs.
func (s *Server) planGoogleBatch(ctx context.Context, st googleSync, now time.Time, periodic bool) (googleBatch, error) {
	jobs, active, err := s.googleJobs(ctx, st, now)
	if err != nil {
		return googleBatch{}, err
	}
	b := googleBatch{jobs: jobs, reconcile: []string{}}
	sort.Strings(active)
	pending := []string{}
	for id, job := range jobs {
		if job.pending {
			pending = append(pending, id)
		}
	}
	sort.Strings(pending)
	pendingCursor, err := s.db.SchedulerGooglePendingCursor(ctx, st.c.AccountID, st.c.CalendarID)
	if err != nil {
		return googleBatch{}, err
	}
	next := sort.Search(len(pending), func(i int) bool { return pending[i] > pendingCursor })
	b.pending = append(append([]string(nil), pending[next:]...), pending[:next]...)
	if periodic {
		b.cursor, err = s.db.SchedulerGoogleReconciliationCursor(ctx, st.c.AccountID, st.c.CalendarID)
		if err != nil {
			return googleBatch{}, err
		}
		for _, id := range active {
			if id > b.cursor {
				b.reconcile = append(b.reconcile, id)
			}
		}
	}
	// Pending work always advances first. Reconciliation fills the remainder and
	// persists a separate cursor even when an ordinary outbox retry has no work.
	b.selected = append([]string(nil), b.pending...)
	included := map[string]bool{}
	for _, id := range b.selected {
		included[id] = true
	}
	for _, id := range b.reconcile {
		if !included[id] {
			b.selected = append(b.selected, id)
		}
	}
	if len(b.selected) > schedulerGoogleBatchSize {
		b.selected = b.selected[:schedulerGoogleBatchSize]
	}
	return b, nil
}

// googleJobs prepares a write job for each accepted session that has not
// started, and a delete job for each other mapped event still ahead of now. It
// also returns the IDs of the sessions to write.
func (s *Server) googleJobs(ctx context.Context, st googleSync, now time.Time) (map[string]googleJob, []string, error) {
	mappings, err := s.db.SchedulerGoogleMappings(ctx, st.c.AccountID)
	if err != nil {
		return nil, nil, err
	}
	existing := map[string]database.SchedulerGoogleMapping{}
	for _, m := range mappings {
		existing[m.SessionID] = m
	}
	jobs := map[string]googleJob{}
	active := []string{}
	for id, session := range st.doc.Sessions {
		if session.Plan == nil || session.State != "accepted" || !session.Plan.Start.After(now) {
			continue
		}
		job, err := s.googleWriteJob(ctx, st, id, session, existing[id])
		if err != nil {
			return nil, nil, err
		}
		jobs[id] = job
		active = append(active, id)
		delete(existing, id)
	}
	for id, m := range existing {
		session, exists := st.doc.Sessions[id]
		if !m.PlannedStart.After(now) || (exists && session.Plan != nil && !session.Plan.Start.After(now) && session.State == "accepted") {
			continue
		}
		jobs[id] = googleJob{mapping: m, remove: true, pending: true}
	}
	return jobs, active, nil
}

// googleWriteJob builds session id's event and prepares its mapping; previous
// is the session's current mapping, if any.
func (s *Server) googleWriteJob(ctx context.Context, st googleSync, id string, session scheduler.Session, previous database.SchedulerGoogleMapping) (googleJob, error) {
	c := st.c
	event := scheduler.GoogleEvent{ID: scheduler.GoogleEventID(c.AccountID, id), Summary: session.Assignment.Title, Description: "Managed by Career Weekly Scheduler. Changes in Google are overwritten. " + s.config.PublicOrigin + "/weekly-scheduler", Start: scheduler.GoogleEventTime{DateTime: session.Plan.Start.Format(time.RFC3339)}, End: scheduler.GoogleEventTime{DateTime: session.Plan.End.Format(time.RFC3339)}, Reminders: scheduler.GoogleReminders{Overrides: []scheduler.GoogleReminder{{Method: "popup", Minutes: 0}}}}
	if session.Assignment.StepID != "" {
		event.Summary = session.Assignment.GoalTitle + ": " + session.Assignment.Title
	}
	if session.Notes != "" {
		event.Description = session.Notes + "\n\n" + event.Description
	}
	event.ExtendedProperties.Private = map[string]string{"careerSchedulerSession": id}
	if previous.EventID != "" {
		event.ID = previous.EventID
	}
	if previous.CalendarID != "" && previous.CalendarID != c.CalendarID {
		return googleJob{}, errGoogleDestination
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return googleJob{}, err
	}
	m := database.SchedulerGoogleMapping{AccountID: c.AccountID, SessionID: id, CalendarID: c.CalendarID, EventID: event.ID, PlannedStart: session.Plan.Start, DesiredFingerprint: googleHash(string(raw)), DesiredGeneration: st.generation}
	if err = s.db.PrepareSchedulerGoogleMapping(ctx, m); err != nil {
		return googleJob{}, err
	}
	return googleJob{mapping: m, event: event, pending: previous.SyncedFingerprint != m.DesiredFingerprint}, nil
}

// exportGoogleBatch runs the selected jobs in order. A failed job is recorded
// on c and skipped, unless it needs a reconnect or the context ended. It
// returns the job errors and whether pending work is left.
func (s *Server) exportGoogleBatch(ctx context.Context, c *database.SchedulerGoogleConnection, token string, b *googleBatch, periodic bool) ([]error, bool, error) {
	succeeded := map[string]bool{}
	attempted := map[string]bool{}
	var exportErrors []error
	client := s.googleClient()
	for _, id := range b.selected {
		job := b.jobs[id]
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if err := s.startGoogleJob(ctx, *c, b, attempted, id, job, periodic); err != nil {
			return nil, false, err
		}
		jobErr, err := s.runGoogleJob(ctx, client, token, *c, id, job)
		if err != nil {
			return nil, false, err
		}
		if jobErr != nil {
			s.recordGoogleError(ctx, c, jobErr)
			if errors.Is(jobErr, scheduler.ErrGoogleReconnect) || ctx.Err() != nil {
				return nil, false, jobErr
			}
			exportErrors = append(exportErrors, jobErr)
			continue
		}
		succeeded[id] = true
	}
	if periodic && len(b.reconcile) == 0 {
		if err := s.db.SaveSchedulerGoogleReconciliationCursor(ctx, c.AccountID, c.CalendarID, ""); err != nil {
			return nil, false, err
		}
	}
	remaining := len(exportErrors) > 0
	for _, id := range b.pending {
		if !succeeded[id] {
			remaining = true
			break
		}
	}
	return exportErrors, remaining, nil
}

// startGoogleJob persists the job's position before the network call. A slow
// failed event cannot reclaim the first slot after a cycle deadline or restart.
func (s *Server) startGoogleJob(ctx context.Context, c database.SchedulerGoogleConnection, b *googleBatch, attempted map[string]bool, id string, job googleJob, periodic bool) error {
	if job.pending {
		if err := s.db.SaveSchedulerGooglePendingCursor(ctx, c.AccountID, c.CalendarID, id); err != nil {
			return err
		}
	}
	if !periodic || job.remove {
		return nil
	}
	if err := s.db.QueueSchedulerGoogleMapping(ctx, job.mapping); err != nil {
		return err
	}
	attempted[id] = true
	for len(b.reconcile) > 0 && attempted[b.reconcile[0]] {
		b.cursor = b.reconcile[0]
		b.reconcile = b.reconcile[1:]
	}
	return s.db.SaveSchedulerGoogleReconciliationCursor(ctx, c.AccountID, c.CalendarID, b.cursor)
}

// runGoogleJob deletes or writes one job's event and updates its mapping. It
// returns the job's error first; the second error stops the pass, as when the
// mapping of a recreated event cannot be prepared.
func (s *Server) runGoogleJob(ctx context.Context, client scheduler.GoogleClient, token string, c database.SchedulerGoogleConnection, id string, job googleJob) (error, error) {
	m := job.mapping
	if job.remove {
		err := client.DeleteEvent(ctx, token, m.CalendarID, m.EventID)
		if err == nil {
			err = s.db.DeleteSchedulerGoogleMapping(ctx, c.AccountID, id)
		}
		return err, nil
	}
	err := client.UpsertEvent(ctx, token, c.CalendarID, job.event)
	if errors.Is(err, scheduler.ErrGoogleEventDeleted) {
		job.event.ID = scheduler.GoogleEventID(c.AccountID, job.event.ID)
		m.EventID = job.event.ID
		raw, marshalErr := json.Marshal(job.event)
		if marshalErr != nil {
			return nil, marshalErr
		}
		m.DesiredFingerprint = googleHash(string(raw))
		if prepareErr := s.db.PrepareSchedulerGoogleMapping(ctx, m); prepareErr != nil {
			return nil, prepareErr
		}
		err = client.UpsertEvent(ctx, token, c.CalendarID, job.event)
	}
	if err == nil {
		err = s.db.CompleteSchedulerGoogleMapping(ctx, m)
	}
	return err, nil
}

// finishGoogleSync stores the connection's health after a pass and completes
// the outbox generation when no pending work is left.
func (s *Server) finishGoogleSync(ctx context.Context, st googleSync, exportErrors []error, remaining bool, availabilityErr error) error {
	current, err := s.db.SchedulerGoogle(ctx)
	if err != nil {
		return err
	}
	if current.Revision != st.c.Revision {
		return errGoogleExportChanged
	}
	c := current
	c.Error = ""
	if availabilityErr != nil {
		c.Error = scheduler.UserMessage(availabilityErr)
	}
	if len(exportErrors) > 0 {
		c.Error = scheduler.UserMessage(exportErrors[len(exportErrors)-1])
	}
	if err = s.db.UpdateSchedulerGoogleHealth(ctx, &c); err != nil {
		return err
	}
	if !remaining {
		if err = s.db.CompleteSchedulerGoogleOutbox(ctx, st.generation); err != nil {
			return err
		}
	}
	return errors.Join(append(exportErrors, availabilityErr)...)
}
