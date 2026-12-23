// Package scheduler plans weekly sessions against goals, recurring rules and
// external busy time, and records the work actually done.
package scheduler

import "time"

// DayInterval is the local wall-clock span of a planning day; NextDay means End is on the following date.
type DayInterval struct {
	Start   string `json:"start"`
	End     string `json:"end"`
	NextDay bool   `json:"nextDay"`
}

// Settings holds the time zone and planning day spans, with per-weekday and per-date overrides.
type Settings struct {
	Initialized bool                   `json:"initialized,omitempty"`
	TimeZone    string                 `json:"timeZone"`
	DefaultDay  DayInterval            `json:"defaultDay"`
	Weekdays    map[string]DayInterval `json:"weekdays"`
	Dates       map[string]DayInterval `json:"dates"`
}

// Step is a subgoal of a goal.
type Step struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Completed bool   `json:"completed"`
}

// Pause is an inclusive date range when a goal was not eligible.
type Pause struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Goal is the scheduler copy of a timeline goal and its eligibility history.
type Goal struct {
	Pauses           []Pause  `json:"pauses,omitempty"`
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	Color            string   `json:"color"`
	StartDate        string   `json:"startDate"`
	EndDate          string   `json:"endDate"`
	Status           string   `json:"status"`
	DailyHours       *float64 `json:"dailyHours"`
	SelectedWeekdays []int    `json:"selectedWeekdays"`
	Steps            []Step   `json:"steps"`
	DependsOn        []string `json:"dependsOn"`
	EligibleFrom     string   `json:"eligibleFrom,omitempty"`
	StoppedDate      string   `json:"stoppedDate,omitempty"`
}

// Assignment is what a session or rule is for: a goal, a subgoal or a titled fixed commitment.
type Assignment struct {
	GoalID    string `json:"goalId,omitempty"`
	StepID    string `json:"stepId,omitempty"`
	Title     string `json:"title"`
	GoalTitle string `json:"goalTitle,omitempty"`
	Color     string `json:"color,omitempty"`
}

// Plan is a planned time interval.
type Plan struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Actual is recorded work for a session: explicit times, assumed as planned, or skipped.
type Actual struct {
	Status          string    `json:"status"`
	Date            string    `json:"date"`
	Start           time.Time `json:"start"`
	End             time.Time `json:"end"`
	OutsideTimeline bool      `json:"outsideTimeline,omitempty"`
}

// Session is one planned or recorded block, standalone or an occurrence of a rule.
type Session struct {
	OccurrenceDate string     `json:"occurrenceDate,omitempty"`
	ID             string     `json:"id"`
	RuleID         string     `json:"ruleId,omitempty"`
	Date           string     `json:"date"`
	Assignment     Assignment `json:"assignment"`
	Plan           *Plan      `json:"plan"`
	Actual         *Actual    `json:"actual"`
	State          string     `json:"state"`
	Attention      string     `json:"attention,omitempty"`
	ConflictIDs    []string   `json:"conflictIds,omitempty"`
	Exception      bool       `json:"exception"`
	Notes          string     `json:"notes,omitempty"`
}

// Rule is a weekly recurring session between effective dates.
type Rule struct {
	ID              string     `json:"id"`
	Weekday         int        `json:"weekday"`
	LocalStart      string     `json:"localStart"`
	DurationMinutes int        `json:"durationMinutes"`
	EffectiveFrom   string     `json:"effectiveFrom"`
	EffectiveTo     string     `json:"effectiveTo,omitempty"`
	Assignment      Assignment `json:"assignment"`
}

// Busy is a busy interval from an external calendar.
type Busy struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Summary is the weekly hours accounting for one goal.
type Summary struct {
	Goal                    Goal     `json:"goal"`
	RequiredHours           *float64 `json:"requiredHours"`
	ActualHours             float64  `json:"actualHours"`
	RemainingScheduledHours float64  `json:"remainingScheduledHours"`
	UncoveredHours          float64  `json:"uncoveredHours"`
	ExcessHours             float64  `json:"excessHours"`
	UnscheduledStepIDs      []string `json:"unscheduledStepIds"`
}

// GoalHours totals recorded hours for a goal, overall and per week (keyed by Monday).
type GoalHours struct {
	TotalHours float64            `json:"totalHours"`
	WeekHours  map[string]float64 `json:"weekHours"`
}

// Day is one resolved planning day; Reason explains an invalid day.
type Day struct {
	Valid    bool        `json:"valid"`
	Reason   string      `json:"reason,omitempty"`
	Date     string      `json:"date"`
	Interval DayInterval `json:"interval"`
	Start    time.Time   `json:"start"`
	End      time.Time   `json:"end"`
}

// Warning is a planning warning with the date, goal or session it points to.
type Warning struct {
	Message   string `json:"message"`
	Date      string `json:"date,omitempty"`
	GoalID    string `json:"goalId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

// Week is the scheduler view of one week, as returned to the client.
type Week struct {
	WarningTargets         []Warning `json:"warningTargets"`
	Revision               string    `json:"revision"`
	Week                   string    `json:"week"`
	Settings               Settings  `json:"settings"`
	Days                   []Day     `json:"days"`
	Goals                  []Summary `json:"goals"`
	Sessions               []Session `json:"sessions"`
	Rules                  []Rule    `json:"rules"`
	Busy                   []Busy    `json:"busy"`
	Warnings               []string  `json:"warnings"`
	RemainingCapacityHours float64   `json:"remainingCapacityHours"`
}

// Document is the saved scheduler state.
type Document struct {
	Busy     []Busy             `json:"busy,omitempty"`
	Revision string             `json:"revision"`
	Settings Settings           `json:"settings"`
	Goals    map[string]Goal    `json:"goals"`
	Sessions map[string]Session `json:"sessions"`
	Rules    map[string]Rule    `json:"rules"`
	// ClosedWeeks and LastDate track reconciliation for closed-week snapshots.
	ClosedWeeks map[string][]Goal `json:"closedWeeks"`
	LastDate    string            `json:"lastDate"`
}

// Mutation is one scheduler write. All writes use POST /api/scheduler/mutate, including settings, rule, session,
// cancel, endRule and actual. Week identifies the response week. ID is optional for creates.
type Mutation struct {
	Revision      string    `json:"revision"`
	Week          string    `json:"week"`
	Action        string    `json:"action"`
	ID            string    `json:"id,omitempty"`
	Settings      *Settings `json:"settings,omitempty"`
	Rule          *Rule     `json:"rule,omitempty"`
	Session       *Session  `json:"session,omitempty"`
	Actual        *Actual   `json:"actual,omitempty"`
	EffectiveFrom string    `json:"effectiveFrom,omitempty"`
	// Scope applies to "cancel": "future" ends the occurrence's rule the day
	// before it and removes later, not-yet-started occurrences of that rule.
	// Anything else (including empty) cancels only this occurrence.
	Scope string `json:"scope,omitempty"`
	// NewStep creates a subgoal on the assignment's goal in the same
	// transaction as the save, and assigns the session or rule to it.
	NewStep *NewStep `json:"newStep,omitempty"`
	// Notes replaces the session's notes on "session", "actual" and
	// "clearActual"; on "rule" it sets those of the first occurrence only. Nil
	// keeps the saved notes and an empty string clears them. Notes inside
	// Session are ignored, so a client that does not know them cannot erase them.
	Notes *string `json:"notes,omitempty"`
}

// NewStep is a subgoal to create along with a mutation.
type NewStep struct {
	Title string `json:"title"`
}

// ConflictError is an error for a plan or actual work that overlaps other
// blocks or recorded work, naming them.
type ConflictError struct {
	Message string   `json:"error"`
	IDs     []string `json:"conflictIds"`
}

func (e *ConflictError) Error() string { return e.Message }
