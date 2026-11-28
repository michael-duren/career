package leetgrinder

import (
	"errors"
	"slices"
	"sort"
	"time"
)

// DailyGoal is a day's targets: new problems and goal-counting reviews.
type DailyGoal struct {
	New    int `json:"new"`
	Review int `json:"review"`
}

// DefaultGoal applies to days with no frozen goal, including every day
// before daily goals existed.
var DefaultGoal = DailyGoal{New: 2, Review: 1}

// Errors DailyGoal.Validate returns; the settings page shows them.
var (
	errGoalRange = errors.New("daily targets must be 0 to 10")
	errGoalEmpty = errors.New("set at least one daily target above 0")
)

// Validate checks that each target is 0 to MaxGoal and at least one is above 0.
func (g DailyGoal) Validate() error {
	if g.New < 0 || g.New > MaxGoal || g.Review < 0 || g.Review > MaxGoal {
		return errGoalRange
	}
	if g.New == 0 && g.Review == 0 {
		return errGoalEmpty
	}
	return nil
}

// Attempt kinds, as a day counts them.
const (
	// KindNew is the first local day with an attempt on the problem.
	KindNew = "new"
	// KindReview is a later day on a problem that was due by the end of the
	// day, flagged, or that day's review pick. It counts toward the goal.
	KindReview = "review"
	// KindPractice is a later day on a problem that was not due.
	KindPractice = "practice"
)

// DayProgress is what one local day's attempts did for its goal. Several
// attempts on one problem in a day count once.
type DayProgress struct {
	Date time.Time
	Goal DailyGoal
	// Kinds maps each problem attempted that day to its kind.
	Kinds map[string]string
	// Available counts the reviews that could count toward the goal that
	// day; see ReviewTarget.
	Available int
}

// New counts the day's new problems.
func (d DayProgress) New() int { return d.count(KindNew) }

// Reviews counts the day's goal-counting reviews.
func (d DayProgress) Reviews() int { return d.count(KindReview) }

// Practice counts the day's practice problems.
func (d DayProgress) Practice() int { return d.count(KindPractice) }

// ReviewTarget is the day's review target, capped at the reviews that
// could count that day: problems due or flagged by the end of the day, plus
// any other pick reviewed. A day with nothing due is met by new problems.
func (d DayProgress) ReviewTarget() int { return min(d.Goal.Review, d.Available) }

// Met reports whether the day reached both targets. It takes at least one
// attempt, so a day whose capped targets are both 0 is not met by doing
// nothing.
func (d DayProgress) Met() bool {
	return len(d.Kinds) > 0 && d.New() >= d.Goal.New && d.Reviews() >= d.ReviewTarget()
}

// Target is the day's goal with the review target capped.
func (d DayProgress) Target() DailyGoal { return DailyGoal{New: d.Goal.New, Review: d.ReviewTarget()} }

// NewLeft is how many new problems the goal still needs.
func (d DayProgress) NewLeft() int { return max(0, d.Goal.New-d.New()) }

// ReviewsLeft is how many reviews the goal still needs.
func (d DayProgress) ReviewsLeft() int { return max(0, d.ReviewTarget()-d.Reviews()) }

// Remaining is the work left to meet the goal: at least 1 until the day
// has an attempt.
func (d DayProgress) Remaining() int {
	if n := d.NewLeft() + d.ReviewsLeft(); n > 0 || len(d.Kinds) > 0 {
		return n
	}
	return 1
}

// Bonus counts work beyond the goal: extra new problems, extra reviews,
// and practice.
func (d DayProgress) Bonus() int {
	return max(0, d.New()-d.Goal.New) + max(0, d.Reviews()-d.ReviewTarget()) + d.Practice()
}

func (d DayProgress) count(kind string) int {
	n := 0
	for _, k := range d.Kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// History classifies every attempt by local day in loc, using the frozen
// goals and review plans in state. The result has an entry for every day
// with an attempt and for each of extra.
func History(state State, loc *time.Location, extra ...time.Time) map[time.Time]*DayProgress {
	return history(replayAll(state, loc), state, loc, extra...)
}

// history is History over replays already made.
func history(replays map[string]*slugReplay, state State, loc *time.Location, extra ...time.Time) map[time.Time]*DayProgress {
	days := map[time.Time]*DayProgress{}
	day := func(date time.Time) *DayProgress {
		d := days[date]
		if d == nil {
			d = &DayProgress{Date: date, Goal: state.GoalFor(date), Kinds: map[string]string{}}
			days[date] = d
		}
		return d
	}
	for _, date := range extra {
		day(date)
	}
	type snapshot struct {
		date  time.Time
		after Card
	}
	history := map[string][]snapshot{}
	for slug, r := range replays {
		for i, date := range r.dates {
			// Quick reviews have their own counter and never count toward
			// the goal, so a day with only quick reviews of a problem
			// leaves it out.
			if r.full[i] {
				day(date).Kinds[slug] = classify(state, slug, date, r.befores[i], loc)
			}
			after := r.final
			if i+1 < len(r.befores) {
				after = r.befores[i+1]
			}
			history[slug] = append(history[slug], snapshot{date, after})
		}
	}
	// Available counts problems in the review queue by the end of each day,
	// as they stood before it, plus reviews counted through a pick or a
	// re-solve of another due problem.
	for date, d := range days {
		count := 0
		for slug, snaps := range history {
			if d.Kinds[slug] == KindReview {
				count++
				continue
			}
			i := sort.Search(len(snaps), func(i int) bool { return !snaps[i].date.Before(date) })
			if i > 0 && queuedBy(snaps[i-1].after, state, date, loc) {
				count++
			}
		}
		d.Available = count
	}
	return days
}

// dueBy reports whether a card as it stood before date is due or flagged by
// the end of date.
func dueBy(before Card, state State, date time.Time, loc *time.Location) bool {
	return before.Reviews > 0 && (before.FSRSDue.Before(EndOfDate(date, loc)) || flaggedBy(before, state, date, loc))
}

// queuedBy reports whether a card as it stood before date was in the review
// queue by the end of date: due and struggled with or a spot check, or
// flagged. A re-solve of any due problem still counts as a review, but only
// queued problems are picked, listed and raise the day's review target.
func queuedBy(before Card, state State, date time.Time, loc *time.Location) bool {
	return before.Reviews > 0 && ((before.Struggled || before.SpotCheck()) && before.FSRSDue.Before(EndOfDate(date, loc)) || flaggedBy(before, state, date, loc))
}

// flaggedBy reports whether a card as it stood before date was flagged
// before date.
func flaggedBy(before Card, state State, date time.Time, loc *time.Location) bool {
	f := flagFor(before.Last, before.Problem, state.Analyses, loc)
	return f != nil && f.Date.Before(date)
}

// classify decides the kind of a problem's attempts on date, given its card
// as it stood before that day.
// A flag counts only when it was raised before date; a later
// re-analysis moves that date, so a past day can change with it.
func classify(state State, slug string, date time.Time, before Card, loc *time.Location) string {
	if before.Reviews == 0 {
		return KindNew
	}
	if dueBy(before, state, date, loc) {
		return KindReview
	}
	if slices.Contains(state.Plans[date], slug) {
		return KindReview
	}
	return KindPractice
}

// Streaks are counts of consecutive goal-met days.
type Streaks struct {
	// Current ends today, or yesterday while today's goal is not met yet.
	Current int
	Longest int
	// Active counts consecutive days with any attempt, the same way.
	Active int
}

// ComputeStreaks walks history up to today. today is today's progress,
// whose goal is today's frozen goal.
func ComputeStreaks(history map[time.Time]*DayProgress, today DayProgress) Streaks {
	met := func(date time.Time) bool {
		if date.Equal(today.Date) {
			return today.Met()
		}
		d, ok := history[date]
		return ok && d.Met()
	}
	active := func(date time.Time) bool {
		d, ok := history[date]
		return ok && len(d.Kinds) > 0
	}
	run := func(ok func(time.Time) bool) int {
		day := today.Date
		if !ok(day) {
			day = day.AddDate(0, 0, -1)
		}
		n := 0
		for ok(day) {
			n++
			day = day.AddDate(0, 0, -1)
		}
		return n
	}
	s := Streaks{Current: run(met), Active: run(active)}
	dates := make([]time.Time, 0, len(history))
	for d := range history {
		if !d.After(today.Date) {
			dates = append(dates, d)
		}
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	length := 0
	var prev time.Time
	for _, d := range dates {
		if !met(d) {
			length = 0
			continue
		}
		if length > 0 && DaysBetween(prev, d) == 1 {
			length++
		} else {
			length = 1
		}
		prev = d
		s.Longest = max(s.Longest, length)
	}
	s.Longest = max(s.Longest, s.Current)
	return s
}

// GoalFor is date's frozen goal, or DefaultGoal when none was frozen.
func (s State) GoalFor(date time.Time) DailyGoal {
	if g, ok := s.Goals[date]; ok {
		return g
	}
	return DefaultGoal
}

// GoalMetDays lists the last n local dates ending today with whether each
// met its goal, oldest first.
func GoalMetDays(history map[time.Time]*DayProgress, today DayProgress, n int) []CalendarDay {
	out := make([]CalendarDay, 0, n)
	for i := n - 1; i >= 0; i-- {
		date := today.Date.AddDate(0, 0, -i)
		day := CalendarDay{Date: date}
		if date.Equal(today.Date) {
			day.Met, day.Active = today.Met(), len(today.Kinds) > 0
		} else if d, ok := history[date]; ok {
			day.Met, day.Active = d.Met(), len(d.Kinds) > 0
		}
		out = append(out, day)
	}
	return out
}

// CalendarDay is one cell of the goal calendar.
type CalendarDay struct {
	Date        time.Time
	Met, Active bool
}
