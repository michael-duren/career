package scheduler

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const dateLayout = "2006-01-02"

// maxNotesLength is the longest session notes in characters. It leaves room
// in a Google event description, which holds 8192.
const maxNotesLength = 5000

// Goal statuses that stop scheduling.
const (
	goalDone    = "done"
	goalDropped = "dropped"
)

// Session states.
const (
	stateAccepted  = "accepted"
	stateAttention = "attention"
	stateCanceled  = "canceled"
)

// Actual statuses.
const (
	actualExplicit = "explicit"
	actualAssumed  = "assumed"
	actualSkipped  = "skipped"
)

// Errors from scheduling. Their messages are shown to the user; the ones
// wrapped with %w get the offending value added around them.
var (
	errInvalidLocalTime    = errors.New("invalid local time")
	errDaylightSavingGap   = errors.New("(daylight-saving gap)")
	errInvalidTimeZone     = errors.New("invalid IANA time zone")
	errDayLength           = errors.New("day must be greater than zero and at most 24 wall-clock hours; choose next day explicitly")
	errInvalidWeekday      = errors.New("invalid weekday")
	errInvalidDateOverride = errors.New("invalid date override")
	errDayOverlap          = errors.New("day intervals overlap after")
	errSubgoalNeedsGoal    = errors.New("subgoal requires a parent goal")
	errCommitmentTitle     = errors.New("fixed commitment needs a title")
	errGoalNotEligible     = errors.New("goal is not eligible on")
	errSubgoalUnavailable  = errors.New("subgoal is completed or deleted")
	errSessionInterval     = errors.New("valid date and positive planned interval required")
	errSessionOutsideDay   = errors.New("session must fit the configured day")
	errActualDate          = errors.New("valid actual date required")
	errActualStatus        = errors.New("actual status must be explicit, assumed or skipped")
	errActualInterval      = errors.New("positive actual interval required")
	errWeekMismatch        = errors.New("planned date must belong to the requested week")
	errSettingsRequired    = errors.New("settings required")
	errRuleRequired        = errors.New("rule required")
	errRuleFields          = errors.New("valid weekday, duration and effective dates required")
	errRuleNotFound        = errors.New("rule not found")
	errRuleChangeFrom      = errors.New("effectiveFrom required for rule changes")
	errRuleBackdated       = errors.New("recurrence cannot invent earlier occurrences")
	errRuleStartsPast      = errors.New("new recurrence cannot start in the past")
	errSessionRequired     = errors.New("session required")
	errActualPreservedEdit = errors.New("recorded actual work is preserved; edit actual time instead")
	errPlanInPast          = errors.New("plans must start in the future; record actual work for the past")
	errPlanRequired        = errors.New("planned interval required")
	errSessionNotFound     = errors.New("session not found")
	errActualPreservedSkip = errors.New("recorded actual work is preserved; use skip instead")
	errRuleEndFrom         = errors.New("effectiveFrom required to end a rule")
	errRuleEnded           = errors.New("rule already ended on")
	errRuleEndPast         = errors.New("a rule can only be ended from today or later; past occurrences are preserved")
	errActualRequired      = errors.New("actual required")
	errUnplannedSession    = errors.New("session required for unplanned actual")
	errGoalRequired        = errors.New("goal required")
	errUnplannedSubgoal    = errors.New("subgoal not found for unplanned actual")
	errCanceledActual      = errors.New("canceled session cannot record actual work; log unplanned actual work instead")
	errActualNeedsGoal     = errors.New("actual work requires a goal")
	errNoPlan              = errors.New("no original plan")
	errCompleteEarly       = errors.New("a session can only be completed on or after its scheduled date")
	errNoPlanToSkip        = errors.New("no original plan to skip")
	errActualDateMismatch  = errors.New("actual scheduling date must be")
	errActualInFuture      = errors.New("actual work cannot end in the future")
	errNothingToClear      = errors.New("session has no recorded work to clear")
	errUnplannedClear      = errors.New("unplanned work has no plan to restore; remove the session instead")
	errExplicitClear       = errors.New("recorded work times can't be cleared; edit the session in the scheduler")
	errNotesLength         = errors.New("notes must be at most 5000 characters")
	errNotesOccurrence     = errors.New("notes need a first occurrence of the recurring plan")
	errUnknownAction       = errors.New("unknown scheduler action")
	errSavedLastDate       = errors.New("invalid scheduler last date")
	errSavedGoal           = errors.New("invalid saved goal policy")
	errSavedEstimate       = errors.New("invalid saved estimate")
	errSavedWeekdays       = errors.New("invalid saved weekdays")
	errSavedEligibility    = errors.New("invalid saved eligibility")
	errSavedPause          = errors.New("invalid saved eligibility pause")
	errGoalIDMismatch      = errors.New("goal policy ID mismatch")
	errSavedWeek           = errors.New("invalid saved week")
	errSavedRule           = errors.New("invalid saved recurring rule")
	errRuleAssignment      = errors.New("rule assignment required")
	errSavedSessionID      = errors.New("invalid saved session identity")
	errSavedSessionState   = errors.New("invalid saved session state")
	errSavedSessionRule    = errors.New("saved session rule missing")
	errSavedPlan           = errors.New("invalid saved plan")
	errSavedSessionEmpty   = errors.New("saved session has neither plan nor actual")
	errSavedActual         = errors.New("actual assignment and date required")
)

// DateAdd returns the date n days after d, or "" when d is not a date.
func DateAdd(d string, n int) string {
	t, e := time.Parse(dateLayout, d)
	if e != nil {
		return ""
	}
	return t.AddDate(0, 0, n).Format(dateLayout)
}

// ValidDate reports whether d is a canonical YYYY-MM-DD date.
func ValidDate(d string) bool {
	t, e := time.Parse(dateLayout, d)
	return e == nil && t.Format(dateLayout) == d
}

// Monday returns the Monday of the week containing d, or "" when d is not a date.
func Monday(d string) string {
	t, e := time.Parse(dateLayout, d)
	if e != nil {
		return ""
	}
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format(dateLayout)
}

// New returns an empty document with default settings.
func New() Document {
	return Document{Revision: uuid.NewString(), Settings: Settings{TimeZone: "UTC", DefaultDay: DayInterval{Start: "05:00", End: "20:30"}, Weekdays: map[string]DayInterval{}, Dates: map[string]DayInterval{}}, Goals: map[string]Goal{}, Sessions: map[string]Session{}, Rules: map[string]Rule{}, ClosedWeeks: map[string][]Goal{}}
}

func minutes(s string) (int, error) {
	t, e := time.Parse("15:04", s)
	if e != nil {
		return 0, fmt.Errorf("%w %q", errInvalidLocalTime, s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Local explicitly finds matching instants, including both sides of a DST fold.
func Local(d, s string, loc *time.Location) (time.Time, error) {
	wall, e := time.Parse(dateLayout+" 15:04", d+" "+s)
	if e != nil {
		return time.Time{}, e
	}
	offsets := map[int]bool{}
	for h := -36; h <= 36; h++ {
		_, o := wall.Add(time.Duration(h) * time.Hour).In(loc).Zone()
		offsets[o] = true
	}
	var first time.Time
	for o := range offsets {
		candidate := wall.Add(-time.Duration(o) * time.Second)
		if candidate.In(loc).Format(dateLayout+" 15:04") == d+" "+s && (first.IsZero() || candidate.Before(first)) {
			first = candidate
		}
	}
	if first.IsZero() {
		return first, fmt.Errorf("%s %s does not exist in %s %w", d, s, loc, errDaylightSavingGap)
	}
	return first, nil
}

// Interval returns the day span for d: its date override, else its weekday's, else the default.
func (s Settings) Interval(d string) DayInterval {
	if x, ok := s.Dates[d]; ok {
		return x
	}
	t, _ := time.Parse(dateLayout, d)
	if x, ok := s.Weekdays[strconv.Itoa((int(t.Weekday())+6)%7+1)]; ok {
		return x
	}
	return s.DefaultDay
}

// Day resolves the planning day for d to instants in the configured time zone.
func (s Settings) Day(d string) (Day, error) {
	loc, e := time.LoadLocation(s.TimeZone)
	if e != nil {
		return Day{}, errInvalidTimeZone
	}
	i := s.Interval(d)
	a, e := Local(d, i.Start, loc)
	if e != nil {
		return Day{}, e
	}
	endDate := d
	if i.NextDay {
		endDate = DateAdd(d, 1)
	}
	b, e := Local(endDate, i.End, loc)
	if e != nil {
		return Day{}, e
	}
	return Day{Valid: true, Date: d, Interval: i, Start: a, End: b}, nil
}

// Validate checks the time zone and every day span, and that no day runs into the next.
func (s Settings) Validate() error {
	if _, e := time.LoadLocation(s.TimeZone); e != nil {
		return errInvalidTimeZone
	}
	check := func(i DayInterval) error {
		a, e := minutes(i.Start)
		if e != nil {
			return e
		}
		b, e := minutes(i.End)
		if e != nil {
			return e
		}
		if i.NextDay {
			b += 1440
		}
		if b <= a || b-a > 1440 {
			return errDayLength
		}
		return nil
	}
	if e := check(s.DefaultDay); e != nil {
		return e
	}
	for k, i := range s.Weekdays {
		n, e := strconv.Atoi(k)
		if e != nil || n < 1 || n > 7 {
			return errInvalidWeekday
		}
		if e := check(i); e != nil {
			return e
		}
	}
	dates := map[string]bool{}
	for n := range 8 {
		dates[DateAdd("2026-01-05", n)] = true
	}
	for d, i := range s.Dates {
		if !ValidDate(d) {
			return errInvalidDateOverride
		}
		if e := check(i); e != nil {
			return e
		}
		dates[d] = true
		dates[DateAdd(d, -1)] = true
	}
	for d := range dates {
		a := s.Interval(d)
		b := s.Interval(DateAdd(d, 1))
		end, _ := minutes(a.End)
		start, _ := minutes(b.Start)
		if a.NextDay && end > start {
			return fmt.Errorf("%w %s", errDayOverlap, d)
		}
	}
	return nil
}

// Eligible reports whether g can be scheduled on d.
func Eligible(g Goal, d string) bool {
	for _, p := range g.Pauses {
		if d >= p.From && d <= p.To {
			return false
		}
	}
	return d >= g.StartDate && d <= g.EndDate && (g.EligibleFrom == "" || d >= g.EligibleFrom) && (g.StoppedDate == "" || d <= g.StoppedDate)
}

// Required returns the hours g needs in the week starting w, or nil when its
// daily hours are not set.
func Required(g Goal, w string) *float64 {
	if g.DailyHours == nil {
		return nil
	}
	n := 0
	for i := range 7 {
		d := DateAdd(w, i)
		if !Eligible(g, d) {
			continue
		}
		selected := g.SelectedWeekdays == nil
		for _, v := range g.SelectedWeekdays {
			if v == i+1 {
				selected = true
			}
		}
		if selected {
			n++
		}
	}
	v := *g.DailyHours * float64(n)
	return &v
}

func overlap(a, b Plan) bool { return a.Start.Before(b.End) && b.Start.Before(a.End) }

// stopped reports whether a goal status ends its scheduling.
func stopped(status string) bool { return status == goalDone || status == goalDropped }

// occurrence returns the rule occurrence date of s, falling back to its date.
func occurrence(s Session) string {
	if s.OccurrenceDate == "" {
		return s.Date
	}
	return s.OccurrenceDate
}

// markAttention flags s with err and, for a conflict, the blocks it overlaps.
func markAttention(s *Session, err error) {
	s.State = stateAttention
	s.Attention = err.Error()
	if c, ok := errors.AsType[*ConflictError](err); ok {
		s.ConflictIDs = c.IDs
	}
}

func (d *Document) assignment(a Assignment, date string) (Assignment, error) {
	if a.GoalID == "" {
		if a.StepID != "" {
			return a, errSubgoalNeedsGoal
		}
		if a.Title == "" {
			return a, errCommitmentTitle
		}
		return a, nil
	}
	g, ok := d.Goals[a.GoalID]
	if !ok || !Eligible(g, date) || stopped(g.Status) {
		return a, fmt.Errorf("%w %s", errGoalNotEligible, date)
	}
	a.GoalTitle = g.Title
	a.Color = g.Color
	a.Title = g.Title
	if a.StepID != "" {
		found := false
		for _, s := range g.Steps {
			if s.ID == a.StepID && !s.Completed {
				a.Title = s.Title
				found = true
			}
		}
		if !found {
			return a, errSubgoalUnavailable
		}
	}
	return a, nil
}

func (d *Document) validateSession(s Session, busy []Busy) error {
	if !ValidDate(s.Date) || s.Plan == nil || !s.Plan.End.After(s.Plan.Start) {
		return errSessionInterval
	}
	day, e := d.Settings.Day(s.Date)
	if e != nil {
		return e
	}
	if s.Plan.Start.Before(day.Start) || s.Plan.End.After(day.End) {
		return errSessionOutsideDay
	}
	ids := []string{}
	for id, x := range d.Sessions {
		if id != s.ID && x.State == stateAccepted && x.Plan != nil && overlap(*s.Plan, *x.Plan) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, x := range busy {
		if overlap(*s.Plan, Plan{Start: x.Start, End: x.End}) {
			ids = append(ids, x.ID)
		}
	}
	if len(ids) > 0 {
		return &ConflictError{Message: "Reservation conflicts with another block", IDs: ids}
	}
	return nil
}

const replacedPlan = "Recorded actual work has replaced the future plan"

func (d *Document) sessionIDs() []string {
	ids := make([]string, 0, len(d.Sessions))
	for id := range d.Sessions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := d.Sessions[ids[i]], d.Sessions[ids[j]]
		if a.Plan != nil && b.Plan != nil && !a.Plan.Start.Equal(b.Plan.Start) {
			return a.Plan.Start.Before(b.Plan.Start)
		}
		return ids[i] < ids[j]
	})
	return ids
}

func (d *Document) validateActual(id string, a Actual) error {
	if !ValidDate(a.Date) {
		return errActualDate
	}
	if a.Status == actualSkipped {
		return nil
	}
	if a.Status != actualExplicit && a.Status != actualAssumed {
		return errActualStatus
	}
	if !a.End.After(a.Start) {
		return errActualInterval
	}
	for key, s := range d.Sessions {
		if key != id && s.Actual != nil && s.Actual.Status != actualSkipped && overlap(Plan{Start: a.Start, End: a.End}, Plan{Start: s.Actual.Start, End: s.Actual.End}) {
			return &ConflictError{Message: "Actual work overlaps another actual session", IDs: []string{key}}
		}
	}
	return nil
}

// Reconcile brings the document up to date with the current goals at now:
// it snapshots weeks that closed since the last run, records when goals stop
// and resume, follows subgoals that moved to another goal, and revisits
// future sessions whose assignment changed.
func (d *Document) Reconcile(goals []Goal, now time.Time) {
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	today := now.In(loc).Format(dateLayout)
	d.closeWeeks(Monday(today))
	d.LastDate = today
	stepParents := d.reconcileGoals(goals, today)
	for id, r := range d.Rules {
		if p, ok := stepParents[r.Assignment.StepID]; ok {
			r.Assignment.GoalID = p
			d.Rules[id] = r
		}
	}
	for id, s := range d.Sessions {
		if next, changed := d.reconcileSession(s, stepParents, now); changed {
			d.Sessions[id] = next
		}
	}
}

// closeWeeks snapshots the goals for every week from the last reconciled date
// up to, not including, the current week.
func (d *Document) closeWeeks(current string) {
	if d.LastDate == "" {
		return
	}
	for w := Monday(d.LastDate); w < current; w = DateAdd(w, 7) {
		if _, ok := d.ClosedWeeks[w]; ok {
			continue
		}
		snapshot := make([]Goal, 0, len(d.Goals))
		for _, g := range d.Goals {
			snapshot = append(snapshot, g)
		}
		d.ClosedWeeks[w] = snapshot
	}
}

// reconcileGoals replaces the goals, keeping each goal's eligibility history.
// Goals that are gone are kept and marked dropped. It returns each subgoal's
// goal ID.
func (d *Document) reconcileGoals(goals []Goal, today string) map[string]string {
	next := map[string]Goal{}
	stepParents := map[string]string{}
	for _, g := range goals {
		old, ok := d.Goals[g.ID]
		next[g.ID] = reconcileGoal(g, old, ok, today)
		for _, s := range g.Steps {
			stepParents[s.ID] = g.ID
		}
	}
	for id, g := range d.Goals {
		if _, ok := next[id]; !ok {
			if g.StoppedDate == "" {
				g.StoppedDate = today
			}
			g.Status = goalDropped
			next[id] = g
		}
	}
	d.Goals = next
	return stepParents
}

// reconcileGoal carries the eligibility history of old (when known) into g,
// recording StoppedDate when g stops and adding a pause when g resumes.
func reconcileGoal(g, old Goal, known bool, today string) Goal {
	if known {
		g.EligibleFrom = old.EligibleFrom
		g.StoppedDate = old.StoppedDate
		g.Pauses = old.Pauses
	}
	isStopped := stopped(g.Status)
	wasStopped := known && stopped(old.Status)
	if isStopped && !wasStopped {
		g.StoppedDate = today
	}
	if !isStopped && wasStopped {
		if old.StoppedDate != "" && DateAdd(old.StoppedDate, 1) < today {
			g.Pauses = append(g.Pauses, Pause{From: DateAdd(old.StoppedDate, 1), To: DateAdd(today, -1)})
		}
		g.StoppedDate = ""
	}
	return g
}

// reconcileSession updates a future, uncanceled session for the reconciled
// goals. It reports false when s is left as it was.
func (d *Document) reconcileSession(s Session, stepParents map[string]string, now time.Time) (Session, bool) {
	if s.Plan == nil || !s.Plan.Start.After(now) || s.State == stateCanceled {
		return s, false
	}
	if s.Actual != nil {
		if s.Actual.Status == actualAssumed {
			// Checked off early as planned; the plan still stands.
			return s, false
		}
		s.State = stateAttention
		s.Attention = replacedPlan
		return s, true
	}
	if p, ok := stepParents[s.Assignment.StepID]; ok {
		s.Assignment.GoalID = p
	}
	a, e := d.assignment(s.Assignment, s.Date)
	if e != nil {
		s.State = stateCanceled
		s.Attention = e.Error()
	} else {
		s.Assignment = a
	}
	return s, true
}

// Generate creates sessions for each active rule occurrence between from and
// to. sinceInstant is the instant this document was last reconciled; a rule
// occurrence with no existing session and a computed start at or before that
// instant is skipped, so a goal or subgoal becoming eligible again (an
// extended end date, an unfinished subgoal, even mid-day today) never
// fabricates a session. A genuinely missed occurrence (its start falls after sinceInstant, even
// if now has since moved past it) still generates normally, so downtime
// catch-up keeps working. A zero sinceInstant (never reconciled) leaves the
// full range unrestricted.
func (d *Document) Generate(from, to string, now time.Time, busy []Busy, sinceInstant time.Time) {
	rules := make([]string, 0, len(d.Rules))
	for id := range d.Rules {
		rules = append(rules, id)
	}
	sort.Strings(rules)
	for date := from; date <= to; date = DateAdd(date, 1) {
		d.generateDate(date, rules, now, busy, sinceInstant)
	}
	d.Revalidate(now, busy)
}

// GenerateDates materializes only the supplied dates. It is used to validate
// known future reservations and day overrides without extending routine
// generation beyond its bounded window.
func (d *Document) GenerateDates(dates []string, now time.Time, busy []Busy, sinceInstant time.Time) {
	rules := make([]string, 0, len(d.Rules))
	for id := range d.Rules {
		rules = append(rules, id)
	}
	sort.Strings(rules)
	unique := make(map[string]bool, len(dates))
	for _, date := range dates {
		if ValidDate(date) {
			unique[date] = true
		}
	}
	ordered := make([]string, 0, len(unique))
	for date := range unique {
		ordered = append(ordered, date)
	}
	sort.Strings(ordered)
	for _, date := range ordered {
		d.generateDate(date, rules, now, busy, sinceInstant)
	}
	d.Revalidate(now, busy)
}

func (d *Document) generateDate(date string, rules []string, now time.Time, busy []Busy, sinceInstant time.Time) {
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	t, _ := time.Parse(dateLayout, date)
	weekday := (int(t.Weekday())+6)%7 + 1
	for _, id := range rules {
		r := d.Rules[id]
		if date < r.EffectiveFrom || (r.EffectiveTo != "" && date > r.EffectiveTo) || weekday != r.Weekday || d.excepted(r.ID, date) {
			continue
		}
		if s, ok := d.generateOccurrence(r, date, loc, now, busy, sinceInstant); ok {
			d.Sessions[s.ID] = s
		}
	}
}

// excepted reports whether the rule's occurrence on date was edited or canceled on its own.
func (d *Document) excepted(ruleID, date string) bool {
	for _, existing := range d.Sessions {
		if existing.RuleID == ruleID && existing.Exception && (existing.OccurrenceDate == date || existing.OccurrenceDate == "" && existing.Date == date) {
			return true
		}
	}
	return false
}

// generateOccurrence builds the session for rule r on date. It reports false
// when the occurrence keeps its existing session or must not be created.
func (d *Document) generateOccurrence(r Rule, date string, loc *time.Location, now time.Time, busy []Busy, sinceInstant time.Time) (Session, bool) {
	sid := r.ID + ":" + date
	old, exists := d.Sessions[sid]
	if exists && (old.Exception || old.Actual != nil || old.Plan != nil && !old.Plan.Start.After(now)) {
		return Session{}, false
	}
	a, e := d.assignment(r.Assignment, date)
	if e != nil {
		return Session{}, false
	}
	s := Session{ID: sid, RuleID: r.ID, OccurrenceDate: date, Date: date, Assignment: a, State: stateAccepted, ConflictIDs: []string{}, Notes: old.Notes}
	start, e := d.occurrenceStart(date, r.LocalStart, loc)
	switch {
	case e != nil:
		s.State = stateAttention
		s.Attention = e.Error()
	case !exists && !sinceInstant.IsZero() && !start.After(sinceInstant):
		return Session{}, false
	default:
		s.Plan = &Plan{Start: start, End: start.Add(time.Duration(r.DurationMinutes) * time.Minute)}
	}
	if s.Plan != nil {
		if err := d.validateSession(s, busy); err != nil {
			markAttention(&s, err)
		}
	}
	return s, true
}

// occurrenceStart is the instant a rule starting at localStart begins on
// date, moved to the next calendar day when date's span runs past midnight
// and localStart falls before the span starts.
func (d *Document) occurrenceStart(date, localStart string, loc *time.Location) (time.Time, error) {
	start, e := Local(date, localStart, loc)
	if e != nil {
		return start, e
	}
	day := d.Settings.Interval(date)
	m, _ := minutes(localStart)
	dayStart, _ := minutes(day.Start)
	if day.NextDay && m < dayStart {
		return Local(DateAdd(date, 1), localStart, loc)
	}
	return start, nil
}

// Revalidate rechecks every future, unrecorded plan for conflicts, giving
// accepted sessions first claim on their time.
func (d *Document) Revalidate(now time.Time, busy []Busy) {
	ids := d.sessionIDs()
	sort.SliceStable(ids, func(i, j int) bool {
		return d.Sessions[ids[i]].State == stateAccepted && d.Sessions[ids[j]].State != stateAccepted
	})
	for _, id := range ids {
		s := d.Sessions[id]
		if s.State == stateCanceled || s.Plan == nil || s.Actual != nil || !s.Plan.Start.After(now) {
			continue
		}
		s.State = stateAttention
		d.Sessions[id] = s
	}
	for _, id := range ids {
		s := d.Sessions[id]
		if s.State == stateCanceled || s.Plan == nil || s.Actual != nil || !s.Plan.Start.After(now) {
			continue
		}
		s.State = stateAccepted
		s.Attention = ""
		s.ConflictIDs = []string{}
		if e := d.validateSession(s, busy); e != nil {
			markAttention(&s, e)
		}
		d.Sessions[id] = s
	}
}

// Apply validates and applies one mutation at now. busy is the external busy
// time the changed plans must not overlap.
func (d *Document) Apply(m Mutation, now time.Time, busy []Busy) error {
	if err := checkMutationWeek(m); err != nil {
		return err
	}
	if m.Notes != nil {
		notes := strings.TrimSpace(strings.ReplaceAll(*m.Notes, "\r\n", "\n"))
		if utf8.RuneCountInString(notes) > maxNotesLength {
			return errNotesLength
		}
		m.Notes = &notes
	}
	switch m.Action {
	case "settings":
		return d.applySettings(m)
	case "rule":
		return d.applyRule(m, now, busy)
	case "session":
		return d.applySession(m, now, busy)
	case "cancel":
		return d.applyCancel(m, now)
	case "endRule":
		return d.applyEndRule(m, now)
	case "actual":
		return d.applyActual(m, now)
	case "clearActual":
		return d.applyClearActual(m, now, busy)
	default:
		return errUnknownAction
	}
}

// checkMutationWeek fails when a planned date falls outside the mutation's week.
func checkMutationWeek(m Mutation) error {
	if m.Week == "" {
		return nil
	}
	date := ""
	if m.Action == "session" && m.Session != nil {
		date = m.Session.Date
	}
	if m.Action == "rule" && m.Rule != nil {
		date = m.Rule.EffectiveFrom
		if m.ID != "" {
			date = m.EffectiveFrom
		}
	}
	if date != "" && Monday(date) != m.Week {
		return errWeekMismatch
	}
	return nil
}

func (d *Document) applySettings(m Mutation) error {
	if m.Settings == nil {
		return errSettingsRequired
	}
	if e := m.Settings.Validate(); e != nil {
		return e
	}
	d.Settings = *m.Settings
	d.Settings.Initialized = true
	return nil
}

// applyRule adds a recurring rule. With m.ID it replaces that rule from
// m.EffectiveFrom on, keeping earlier occurrences and recorded work.
func (d *Document) applyRule(m Mutation, now time.Time, busy []Busy) error {
	if m.Rule == nil {
		return errRuleRequired
	}
	r := *m.Rule
	if r.Weekday < 1 || r.Weekday > 7 || r.DurationMinutes < 1 || r.DurationMinutes > 1440 || !ValidDate(r.EffectiveFrom) || (r.EffectiveTo != "" && (!ValidDate(r.EffectiveTo) || r.EffectiveTo < r.EffectiveFrom)) {
		return errRuleFields
	}
	if _, e := minutes(r.LocalStart); e != nil {
		return e
	}
	var notes map[string]string
	if m.ID != "" {
		var err error
		if notes, err = d.splitRule(m, &r, now); err != nil {
			return err
		}
	}
	assignment, ae := d.assignment(r.Assignment, r.EffectiveFrom)
	if ae != nil {
		return ae
	}
	r.Assignment = assignment
	if err := d.checkRuleStart(r, now); err != nil {
		return err
	}
	r.ID = uuid.NewString()
	if m.ID != "" {
		for id, s := range d.Sessions {
			if s.RuleID == m.ID && s.Exception && occurrence(s) >= r.EffectiveFrom {
				s.RuleID = r.ID
				d.Sessions[id] = s
			}
		}
	}
	d.Rules[r.ID] = r
	return d.applyRuleNotes(r, notes, m.Notes, now, busy)
}

// applyRuleNotes gives the occurrences of a new rule r the notes carried over
// from the rule it replaces, keyed by their old dates, and sets first, when
// not nil, on its first occurrence.
func (d *Document) applyRuleNotes(r Rule, carried map[string]string, first *string, now time.Time, busy []Busy) error {
	for date, text := range carried {
		// An occurrence the new rule no longer has takes its notes with it, and
		// notes already on the new date win.
		date = weekdayIn(date, r.Weekday)
		if !d.noted(r.ID, date) {
			d.noteOccurrence(r, date, text, now, busy)
		}
	}
	if first == nil {
		return nil
	}
	date := weekdayIn(r.EffectiveFrom, r.Weekday)
	if date < r.EffectiveFrom {
		date = DateAdd(date, 7)
	}
	if !d.noteOccurrence(r, date, *first, now, busy) && *first != "" {
		return errNotesOccurrence
	}
	return nil
}

// weekdayIn is the date of weekday (1 is Monday) in the week of date.
func weekdayIn(date string, weekday int) string {
	return DateAdd(Monday(date), weekday-1)
}

// noted reports whether the rule's occurrence on date already has notes.
func (d *Document) noted(ruleID, date string) bool {
	for _, s := range d.Sessions {
		if s.RuleID == ruleID && occurrence(s) == date && s.Notes != "" {
			return true
		}
	}
	return false
}

// noteOccurrence sets the notes of the occurrence of r on date, creating it
// ahead of Generate when needed. It reports false when there is none.
func (d *Document) noteOccurrence(r Rule, date, notes string, now time.Time, busy []Busy) bool {
	if date < r.EffectiveFrom || r.EffectiveTo != "" && date > r.EffectiveTo {
		return false
	}
	for id, s := range d.Sessions {
		if s.RuleID == r.ID && occurrence(s) == date {
			s.Notes = notes
			d.Sessions[id] = s
			return true
		}
	}
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	s, ok := d.generateOccurrence(r, date, loc, now, busy, time.Time{})
	if !ok {
		return false
	}
	s.Notes = notes
	d.Sessions[s.ID] = s
	return true
}

// splitRule ends rule m.ID the day before m.EffectiveFrom and starts r then.
// Its future occurrences are removed, except those with recorded work, which
// become exceptions. It returns the notes of the removed ones by date.
func (d *Document) splitRule(m Mutation, r *Rule, now time.Time) (map[string]string, error) {
	old, ok := d.Rules[m.ID]
	if !ok {
		return nil, errRuleNotFound
	}
	if !ValidDate(m.EffectiveFrom) {
		return nil, errRuleChangeFrom
	}
	old.EffectiveTo = DateAdd(m.EffectiveFrom, -1)
	d.Rules[m.ID] = old
	r.EffectiveFrom = m.EffectiveFrom
	notes := map[string]string{}
	for id, s := range d.Sessions {
		if s.RuleID == m.ID && s.Date >= m.EffectiveFrom && s.Plan != nil && s.Plan.Start.After(now) && !s.Exception {
			if s.Actual != nil {
				s.Exception = true
				d.Sessions[id] = s
				continue
			}
			if s.Notes != "" {
				notes[occurrence(s)] = s.Notes
			}
			delete(d.Sessions, id)
		}
	}
	return notes, nil
}

// checkRuleStart fails when a rule would start before today, or today at a
// time already past.
func (d *Document) checkRuleStart(r Rule, now time.Time) error {
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	today := now.In(loc).Format(dateLayout)
	if r.EffectiveFrom < today {
		return errRuleBackdated
	}
	firstDate := r.EffectiveFrom
	if firstDate != today {
		return nil
	}
	day, _ := time.Parse(dateLayout, firstDate)
	if (int(day.Weekday())+6)%7+1 != r.Weekday {
		return nil
	}
	start, e := Local(firstDate, r.LocalStart, loc)
	interval := d.Settings.Interval(firstDate)
	m, _ := minutes(r.LocalStart)
	dayStart, _ := minutes(interval.Start)
	if interval.NextDay && m < dayStart {
		start, e = Local(DateAdd(firstDate, 1), r.LocalStart, loc)
	}
	if e == nil && !start.After(now) {
		return errRuleStartsPast
	}
	return nil
}

// applySession creates or moves a planned session.
func (d *Document) applySession(m Mutation, now time.Time, busy []Busy) error {
	if m.Session == nil {
		return errSessionRequired
	}
	s := *m.Session
	s.ID = m.ID
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if err := d.sessionIdentity(&s, now); err != nil {
		return err
	}
	// A checked-off or skipped session keeps that outcome when its plan moves.
	var kept *Actual
	old, exists := d.Sessions[s.ID]
	if exists {
		kept = old.Actual
	}
	if exists && m.Notes != nil && old.State != stateCanceled && samePlan(s, old) {
		// Only the notes changed: the plan is not checked again, so notes save on
		// a finished goal or a conflicting session, and a skip or check-off and
		// the link to a recurring rule stay as they are.
		old.Notes = *m.Notes
		d.Sessions[s.ID] = old
		return nil
	}
	s.Notes = old.Notes
	setNotes(&s, m)
	if s.Plan == nil {
		return errPlanRequired
	}
	a, e := d.assignment(s.Assignment, s.Date)
	if e != nil {
		return e
	}
	s.Assignment = a
	s.Actual = nil
	s.State = stateAccepted
	s.Attention = ""
	s.ConflictIDs = []string{}
	if e = d.validateSession(s, busy); e != nil {
		return e
	}
	// Rescheduled to a later day, or to a non-goal commitment, the session is a todo again.
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	if kept != nil && (s.Date > now.In(loc).Format(dateLayout) || s.Assignment.GoalID == "") {
		kept = nil
	}
	if kept != nil {
		a := Actual{Status: kept.Status, Date: s.Date, Start: s.Plan.Start, End: s.Plan.End}
		if e = d.validateActual(s.ID, a); e != nil {
			return e
		}
		g := d.Goals[s.Assignment.GoalID]
		a.OutsideTimeline = !Eligible(g, a.Date)
		s.Actual = &a
	}
	d.Sessions[s.ID] = s
	return nil
}

// setNotes replaces the notes of s when m carries notes.
func setNotes(s *Session, m Mutation) {
	if m.Notes != nil {
		s.Notes = *m.Notes
	}
}

// samePlan reports whether a and b have the same date, assignment and planned
// interval. A goal's title and color are copies that may be out of date, so
// only a fixed commitment is compared by title.
func samePlan(a, b Session) bool {
	x, y := a.Assignment, b.Assignment
	if x.GoalID != y.GoalID || x.StepID != y.StepID || x.GoalID == "" && x.Title != y.Title {
		return false
	}
	return a.Date == b.Date && a.Plan != nil && b.Plan != nil && a.Plan.Start.Equal(b.Plan.Start) && a.Plan.End.Equal(b.Plan.End)
}

// sessionIdentity sets the recurring identity of s from the saved session it
// replaces, or clears it for a new one.
func (d *Document) sessionIdentity(s *Session, now time.Time) error {
	old, ok := d.Sessions[s.ID]
	if !ok {
		// A new session has no recurring identity of its own; only Generate
		// assigns these, so a client-supplied value here is never trusted.
		s.RuleID = ""
		s.OccurrenceDate = ""
		s.Exception = false
		if s.Plan == nil || !s.Plan.Start.After(now) {
			return errPlanInPast
		}
		return nil
	}
	if old.Actual != nil && (old.Actual.Status == actualExplicit || old.Plan == nil) {
		return errActualPreservedEdit
	}
	s.RuleID = old.RuleID
	s.OccurrenceDate = old.OccurrenceDate
	s.Exception = old.RuleID != ""
	return nil
}

// applyCancel cancels a session. With scope "future" on a rule occurrence it
// also ends the rule from that occurrence, or from today if that is later.
func (d *Document) applyCancel(m Mutation, now time.Time) error {
	s, ok := d.Sessions[m.ID]
	if !ok {
		return errSessionNotFound
	}
	if s.Actual != nil && s.Actual.Status == actualExplicit {
		if s.Plan != nil || s.RuleID != "" {
			return errActualPreservedSkip
		}
		// An unplanned, non-recurring actual is a manual log entry with no
		// recurring identity to preserve; canceling it removes the mistake.
		delete(d.Sessions, m.ID)
		return nil
	}
	started := s.Plan != nil && !s.Plan.Start.After(now)
	if m.Scope == "future" && s.RuleID != "" && s.Actual == nil && !started {
		d.endRule(s.RuleID, occurrence(s), now)
		return nil
	}
	if m.Scope == "future" && s.RuleID != "" {
		// endRule keeps started or checked-off occurrences as history, so
		// stop the rule from today on; this one is canceled below and kept
		// as an exception.
		loc, _ := time.LoadLocation(d.Settings.TimeZone)
		from := occurrence(s)
		if today := now.In(loc).Format(dateLayout); from < today {
			from = today
		}
		d.endRule(s.RuleID, from, now)
	}
	s.Actual = nil
	s.State = stateCanceled
	s.Exception = true
	d.Sessions[m.ID] = s
	return nil
}

func (d *Document) applyEndRule(m Mutation, now time.Time) error {
	r, ok := d.Rules[m.ID]
	if !ok {
		return errRuleNotFound
	}
	if !ValidDate(m.EffectiveFrom) {
		return errRuleEndFrom
	}
	if r.EffectiveTo != "" && m.EffectiveFrom > r.EffectiveTo {
		return fmt.Errorf("%w %s", errRuleEnded, r.EffectiveTo)
	}
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	if m.EffectiveFrom < now.In(loc).Format(dateLayout) {
		return errRuleEndPast
	}
	d.endRule(m.ID, m.EffectiveFrom, now)
	return nil
}

// applyActual records work on a session, or logs unplanned work as a new one.
func (d *Document) applyActual(m Mutation, now time.Time) error {
	if m.Actual == nil {
		return errActualRequired
	}
	s, ok := d.Sessions[m.ID]
	if !ok {
		var err error
		if s, err = d.unplannedSession(m); err != nil {
			return err
		}
	}
	if s.State == stateCanceled {
		return errCanceledActual
	}
	if s.Assignment.GoalID == "" {
		return errActualNeedsGoal
	}
	a, err := d.resolveActual(s, *m.Actual, now)
	if err != nil {
		return err
	}
	if e := d.validateActual(s.ID, a); e != nil {
		return e
	}
	g := d.Goals[s.Assignment.GoalID]
	a.OutsideTimeline = !Eligible(g, a.Date)
	s.Actual = &a
	setNotes(&s, m)
	if s.Plan != nil && s.Plan.Start.After(now) && a.Status != actualAssumed {
		s.State = stateAttention
		s.Attention = replacedPlan
	}
	d.Sessions[s.ID] = s
	return nil
}

// unplannedSession builds the session for unplanned work logged on a goal or subgoal.
func (d *Document) unplannedSession(m Mutation) (Session, error) {
	if m.ID != "" || m.Session == nil {
		return Session{}, errUnplannedSession
	}
	s := Session{ID: uuid.NewString(), Date: d.ActualDate(m.Actual.Start), Assignment: m.Session.Assignment, State: stateAccepted}
	g, exists := d.Goals[s.Assignment.GoalID]
	if !exists {
		return Session{}, errGoalRequired
	}
	s.Assignment.GoalTitle = g.Title
	s.Assignment.Color = g.Color
	s.Assignment.Title = g.Title
	stepFound := s.Assignment.StepID == ""
	for _, step := range g.Steps {
		if step.ID == s.Assignment.StepID {
			s.Assignment.Title = step.Title
			stepFound = true
		}
	}
	if !stepFound {
		return Session{}, errUnplannedSubgoal
	}
	return s, nil
}

// resolveActual fills an assumed or skipped actual from the plan of s and
// checks an explicit one against its start time and now.
func (d *Document) resolveActual(s Session, a Actual, now time.Time) (Actual, error) {
	switch a.Status {
	case actualAssumed:
		if s.Plan == nil {
			return a, errNoPlan
		}
		loc, _ := time.LoadLocation(d.Settings.TimeZone)
		if s.Date > now.In(loc).Format(dateLayout) {
			return a, errCompleteEarly
		}
		a.Start = s.Plan.Start
		a.End = s.Plan.End
		a.Date = s.Date
	case actualSkipped:
		if s.Plan == nil {
			return a, errNoPlanToSkip
		}
		a.Date = s.Date
		a.Start = s.Plan.Start
		a.End = s.Plan.End
	case actualExplicit:
		expected := d.ActualDate(a.Start)
		if a.Date != expected {
			return a, fmt.Errorf("%w %s for this start time", errActualDateMismatch, expected)
		}
		if a.End.After(now) {
			return a, errActualInFuture
		}
	}
	return a, nil
}

// applyClearActual unchecks an assumed or skipped session, restoring its plan.
func (d *Document) applyClearActual(m Mutation, now time.Time, busy []Busy) error {
	s, ok := d.Sessions[m.ID]
	if !ok || s.Actual == nil {
		return errNothingToClear
	}
	if s.Plan == nil {
		return errUnplannedClear
	}
	if s.Actual.Status == actualExplicit {
		// Explicit times are real recorded work; edit or skip them in the scheduler instead.
		return errExplicitClear
	}
	s.Actual = nil
	setNotes(&s, m)
	if s.State == stateAttention && s.Attention == replacedPlan {
		s.State = stateAccepted
		s.Attention = ""
	}
	// A restored future plan must not silently overlap sessions saved since it was checked off.
	// Unchecking skips the Google availability fetch, so busy calendar time is rechecked on the next planning save.
	if s.State == stateAccepted && s.Plan.Start.After(now) {
		if e := d.validateSession(s, busy); e != nil {
			markAttention(&s, e)
		}
	}
	d.Sessions[s.ID] = s
	return nil
}

// endRule stops a recurring rule before the from date and removes its later
// occurrences that have neither started nor recorded actual work. It never
// extends a rule that already ends earlier. A rule ended on or before its
// first date is dropped once no session refers to it.
func (d *Document) endRule(ruleID, from string, now time.Time) {
	referenced := false
	for id, other := range d.Sessions {
		if other.RuleID != ruleID {
			continue
		}
		started := other.Plan != nil && !other.Plan.Start.After(now)
		if occurrence(other) >= from && !started && other.Actual == nil {
			delete(d.Sessions, id)
			continue
		}
		referenced = true
	}
	r, ok := d.Rules[ruleID]
	if !ok {
		return
	}
	if from <= r.EffectiveFrom && !referenced {
		delete(d.Rules, ruleID)
		return
	}
	if to := DateAdd(from, -1); r.EffectiveTo == "" || to < r.EffectiveTo {
		r.EffectiveTo = to
		d.Rules[ruleID] = r
	}
}

// Week builds the view of the week starting w at now: its days, sessions,
// goal hours, warnings and remaining unreserved time.
func (d *Document) Week(w string, now time.Time, busy []Busy) Week {
	out := Week{Revision: d.Revision, Week: w, Settings: d.Settings, Days: []Day{}, Goals: []Summary{}, Sessions: []Session{}, Rules: []Rule{}, Busy: busy, Warnings: []string{}, WarningTargets: []Warning{}}
	if out.Busy == nil {
		out.Busy = []Busy{}
	}
	end := DateAdd(w, 6)
	d.weekDays(&out, w)
	for _, r := range d.Rules {
		out.Rules = append(out.Rules, r)
	}
	d.weekSessions(&out, w, end)
	goals, historicalExtras := d.weekGoals(w, out.Sessions)
	uncovered := 0.
	for _, g := range goals {
		sum, ok := d.goalSummary(&out, g, w, end, historicalExtras[g.ID])
		if !ok {
			continue
		}
		uncovered += sum.UncoveredHours
		out.Goals = append(out.Goals, sum)
	}
	for _, day := range out.Days {
		out.RemainingCapacityHours += d.freeHours(day, now, busy)
	}
	if uncovered > out.RemainingCapacityHours {
		out.Warnings = append(out.Warnings, "Uncovered goal hours exceed remaining unreserved time")
	}
	return out
}

// weekDays adds the seven days of the week starting w, with a warning for each invalid day.
func (d *Document) weekDays(out *Week, w string) {
	for i := range 7 {
		day, e := d.Settings.Day(DateAdd(w, i))
		if e != nil {
			date := DateAdd(w, i)
			out.Days = append(out.Days, Day{Date: date, Interval: d.Settings.Interval(date), Reason: e.Error()})
			out.Warnings = append(out.Warnings, date+": "+e.Error())
			out.WarningTargets = append(out.WarningTargets, Warning{Message: date + ": " + e.Error(), Date: date})
		} else {
			out.Days = append(out.Days, day)
		}
	}
}

// weekSessions adds the sessions planned or recorded in the week, with a
// warning for each that needs attention.
func (d *Document) weekSessions(out *Week, w, end string) {
	for _, id := range d.sessionIDs() {
		s := d.Sessions[id]
		if s.Date >= w && s.Date <= end || s.Actual != nil && s.Actual.Date >= w && s.Actual.Date <= end {
			out.Sessions = append(out.Sessions, s)
			if s.State == stateAttention {
				out.Warnings = append(out.Warnings, s.Date+": "+s.Attention)
				out.WarningTargets = append(out.WarningTargets, Warning{Message: s.Date + ": " + s.Attention, Date: s.Date, GoalID: s.Assignment.GoalID, SessionID: s.ID})
			}
		}
	}
}

// weekGoals returns the goals for week w sorted by title: the snapshot of a
// closed week, else the current goals. A closed week also gets the current
// goals its sessions refer to that its snapshot lacks; those are returned as
// historical extras.
func (d *Document) weekGoals(w string, sessions []Session) ([]Goal, map[string]bool) {
	goals := []Goal{}
	closed, isClosed := d.ClosedWeeks[w]
	if isClosed {
		goals = closed
	} else {
		for _, g := range d.Goals {
			goals = append(goals, g)
		}
	}
	historicalExtras := map[string]bool{}
	if isClosed {
		seen := map[string]bool{}
		for _, g := range goals {
			seen[g.ID] = true
		}
		for _, s := range sessions {
			if s.Assignment.GoalID != "" && !seen[s.Assignment.GoalID] {
				if g, ok := d.Goals[s.Assignment.GoalID]; ok {
					goals = append(goals, g)
					seen[g.ID] = true
					historicalExtras[g.ID] = true
				}
			}
		}
	}
	sort.Slice(goals, func(i, j int) bool { return goals[i].Title < goals[j].Title })
	return goals, historicalExtras
}

// goalSummary totals the hours of g in the week and adds its warnings to
// out. It reports false for a goal outside the week with no work in it.
func (d *Document) goalSummary(out *Week, g Goal, w, end string, historicalExtra bool) (Summary, bool) {
	sum := Summary{Goal: g, RequiredHours: Required(g, w), UnscheduledStepIDs: []string{}}
	if historicalExtra {
		zero := 0.
		sum.RequiredHours = &zero
	}
	steps, hasWork := addGoalWork(&sum, out.Sessions, w, end)
	if !hasWork && outsideWeek(g, w, end) {
		return sum, false
	}
	for _, id := range g.DependsOn {
		if prerequisite, ok := d.Goals[id]; ok && prerequisite.Status != goalDone {
			message := g.Title + ": unfinished dependency " + prerequisite.Title
			out.Warnings = append(out.Warnings, message)
			out.WarningTargets = append(out.WarningTargets, Warning{Message: message, GoalID: g.ID})
		}
	}
	for _, step := range g.Steps {
		if !step.Completed && !steps[step.ID] {
			sum.UnscheduledStepIDs = append(sum.UnscheduledStepIDs, step.ID)
		}
	}
	if sum.RequiredHours == nil {
		message := g.Title + ": Hours not set"
		out.Warnings = append(out.Warnings, message)
		out.WarningTargets = append(out.WarningTargets, Warning{Message: message, GoalID: g.ID})
		return sum, true
	}
	covered := sum.ActualHours + sum.RemainingScheduledHours
	sum.UncoveredHours = max(0, *sum.RequiredHours-covered)
	sum.ExcessHours = max(0, covered-*sum.RequiredHours)
	if sum.UncoveredHours > 0 {
		message := fmt.Sprintf("%s: %.2f hours uncovered", g.Title, sum.UncoveredHours)
		out.Warnings = append(out.Warnings, message)
		out.WarningTargets = append(out.WarningTargets, Warning{Message: message, GoalID: g.ID})
	}
	return sum, true
}

// addGoalWork adds the actual and remaining scheduled hours of the goal of
// sum within the week. It returns the subgoals with work and whether the goal
// has any work at all, even outside the week.
func addGoalWork(sum *Summary, sessions []Session, w, end string) (map[string]bool, bool) {
	steps := map[string]bool{}
	hasWork := false
	for _, s := range sessions {
		if s.Assignment.GoalID != sum.Goal.ID {
			continue
		}
		hasWork = hasWork || s.Actual != nil || s.State != stateCanceled && s.Plan != nil
		if s.Actual != nil {
			if s.Actual.Status != actualSkipped && s.Actual.Date >= w && s.Actual.Date <= end {
				sum.ActualHours += s.Actual.End.Sub(s.Actual.Start).Hours()
				steps[s.Assignment.StepID] = true
			}
		} else if s.State == stateAccepted && s.Plan != nil && s.Date >= w && s.Date <= end {
			sum.RemainingScheduledHours += s.Plan.End.Sub(s.Plan.Start).Hours()
			steps[s.Assignment.StepID] = true
		}
	}
	return steps, hasWork
}

// outsideWeek reports whether g is not eligible at any point of the week from w to end.
func outsideWeek(g Goal, w, end string) bool {
	return g.StartDate > end || g.EndDate < w || g.EligibleFrom > end && g.EligibleFrom != "" || g.StoppedDate < w && g.StoppedDate != ""
}

// freeHours is the unreserved time left in day after now, outside accepted
// plans and busy time.
func (d *Document) freeHours(day Day, now time.Time, busy []Busy) float64 {
	if !day.Valid {
		return 0
	}
	start := day.Start
	if now.After(start) {
		start = now
	}
	if !day.End.After(start) {
		return 0
	}
	blocked := []Plan{}
	for _, s := range d.Sessions {
		if s.State == stateAccepted && s.Plan != nil {
			blocked = append(blocked, *s.Plan)
		}
	}
	for _, b := range busy {
		blocked = append(blocked, Plan{Start: b.Start, End: b.End})
	}
	sort.Slice(blocked, func(i, j int) bool { return blocked[i].Start.Before(blocked[j].Start) })
	cursor := start
	free := 0.
	for _, p := range blocked {
		if !p.End.After(cursor) || !p.Start.Before(day.End) {
			continue
		}
		if p.Start.After(cursor) {
			free += p.Start.Sub(cursor).Hours()
		}
		if p.End.After(cursor) {
			cursor = p.End
		}
		if cursor.After(day.End) {
			cursor = day.End
		}
	}
	free += day.End.Sub(cursor).Hours()
	return free
}

// GoalHours totals recorded (non-skipped) work per goal, overall and by the
// Monday of each actual's scheduling date, matching Week's actual accounting.
func (d *Document) GoalHours() map[string]GoalHours {
	out := map[string]GoalHours{}
	for _, s := range d.Sessions {
		if s.Assignment.GoalID == "" || s.Actual == nil || s.Actual.Status == actualSkipped {
			continue
		}
		hours := s.Actual.End.Sub(s.Actual.Start).Hours()
		sum, ok := out[s.Assignment.GoalID]
		if !ok {
			sum.WeekHours = map[string]float64{}
		}
		sum.TotalHours += hours
		sum.WeekHours[Monday(s.Actual.Date)] += hours
		out[s.Assignment.GoalID] = sum
	}
	return out
}

// ActualDate is the scheduling date of work starting at start: the previous
// date when start falls in a span that runs past midnight from it.
func (d *Document) ActualDate(start time.Time) string {
	loc, _ := time.LoadLocation(d.Settings.TimeZone)
	date := start.In(loc).Format(dateLayout)
	previous, err := d.Settings.Day(DateAdd(date, -1))
	if err == nil && previous.Interval.NextDay && start.Before(previous.End) && !start.Before(previous.Start) {
		return previous.Date
	}
	return date
}

// Validate checks imported history without requiring the original live goals;
// title snapshots and attribution are intentionally independent of those rows.
func (d *Document) Validate() error {
	if err := d.Settings.Validate(); err != nil {
		return err
	}
	d.fillMaps()
	if d.LastDate != "" && !ValidDate(d.LastDate) {
		return errSavedLastDate
	}
	for id, g := range d.Goals {
		if id != g.ID {
			return errGoalIDMismatch
		}
		if e := validateSavedGoal(g); e != nil {
			return e
		}
	}
	for w, goals := range d.ClosedWeeks {
		if !ValidDate(w) || Monday(w) != w {
			return errSavedWeek
		}
		for _, g := range goals {
			if e := validateSavedGoal(g); e != nil {
				return e
			}
		}
	}
	for id, r := range d.Rules {
		if e := validateSavedRule(id, r); e != nil {
			return e
		}
	}
	for id, s := range d.Sessions {
		if e := d.validateSavedSession(id, s); e != nil {
			return e
		}
	}
	d.Busy = nil
	return nil
}

// fillMaps replaces nil maps with empty ones.
func (d *Document) fillMaps() {
	if d.Settings.Weekdays == nil {
		d.Settings.Weekdays = map[string]DayInterval{}
	}
	if d.Settings.Dates == nil {
		d.Settings.Dates = map[string]DayInterval{}
	}
	if d.Goals == nil {
		d.Goals = map[string]Goal{}
	}
	if d.Sessions == nil {
		d.Sessions = map[string]Session{}
	}
	if d.Rules == nil {
		d.Rules = map[string]Rule{}
	}
	if d.ClosedWeeks == nil {
		d.ClosedWeeks = map[string][]Goal{}
	}
}

func validateSavedGoal(g Goal) error {
	if g.ID == "" || !ValidDate(g.StartDate) || !ValidDate(g.EndDate) || g.StartDate > g.EndDate {
		return errSavedGoal
	}
	if g.DailyHours != nil && (*g.DailyHours < 0 || *g.DailyHours > 24) {
		return errSavedEstimate
	}
	seen := map[int]bool{}
	for _, v := range g.SelectedWeekdays {
		if v < 1 || v > 7 || seen[v] {
			return errSavedWeekdays
		}
		seen[v] = true
	}
	if g.StoppedDate != "" && !ValidDate(g.StoppedDate) || g.EligibleFrom != "" && !ValidDate(g.EligibleFrom) {
		return errSavedEligibility
	}
	for _, p := range g.Pauses {
		if !ValidDate(p.From) || !ValidDate(p.To) || p.From > p.To {
			return errSavedPause
		}
	}
	return nil
}

func validateSavedRule(id string, r Rule) error {
	if id == "" || id != r.ID || r.Weekday < 1 || r.Weekday > 7 || r.DurationMinutes < 1 || r.DurationMinutes > 1440 || !ValidDate(r.EffectiveFrom) || r.EffectiveTo != "" && !ValidDate(r.EffectiveTo) {
		return errSavedRule
	}
	if _, e := minutes(r.LocalStart); e != nil {
		return e
	}
	if r.Assignment.GoalID == "" && r.Assignment.Title == "" {
		return errRuleAssignment
	}
	return nil
}

func (d *Document) validateSavedSession(id string, s Session) error {
	if id == "" || id != s.ID || !ValidDate(s.Date) || s.OccurrenceDate != "" && !ValidDate(s.OccurrenceDate) {
		return errSavedSessionID
	}
	if s.State != stateAccepted && s.State != stateAttention && s.State != stateCanceled {
		return errSavedSessionState
	}
	if utf8.RuneCountInString(s.Notes) > maxNotesLength {
		return errNotesLength
	}
	if s.RuleID != "" {
		if _, ok := d.Rules[s.RuleID]; !ok {
			return errSavedSessionRule
		}
	}
	if s.Plan != nil && (s.Plan.Start.IsZero() || !s.Plan.End.After(s.Plan.Start)) {
		return errSavedPlan
	}
	if s.Plan == nil && s.Actual == nil && s.State != stateAttention && s.State != stateCanceled {
		return errSavedSessionEmpty
	}
	if s.Actual != nil {
		return d.validateSavedActual(id, s)
	}
	return nil
}

func (d *Document) validateSavedActual(id string, s Session) error {
	if s.Assignment.GoalID == "" || !ValidDate(s.Actual.Date) {
		return errSavedActual
	}
	return d.validateActual(id, *s.Actual)
}
