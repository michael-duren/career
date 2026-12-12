package leetgrinder

import (
	_ "embed"
	"fmt"
	"strconv"
	"time"

	"github.com/michael-duren/career-strategy/internal/timefmt"
)

// Styles is the Leetgrinder stylesheet.
//
//go:embed style.css
var Styles string

// AttemptForm is the attempt form's submitted or saved values, kept as text
// so a rejected save can be retried.
type AttemptForm struct {
	Correctness

	ID       string
	Revision string
	Outcome  string
	Minutes  string
	Assisted bool
	Notes    string
	// WantsReview and Approach are the learner's own assessment.
	WantsReview bool
	Approach    string
	// Review marks attempts logged from a review card; Return is "",
	// "overview", or "reviews" and picks the page to go back to.
	Review bool
	Return string
	Error  string
	// Time and Space are the complexity controls as submitted.
	Time, Space ComplexityInput
	// Code and CodeLanguage are optional pasted code on a new attempt;
	// corrections keep the code an attempt was saved with.
	Code, CodeLanguage string

	// OptimalNotice is shown in the optimal complexity panel after Re-estimate.
	OptimalNotice string
}

// ComplexityInput is one complexity control: Choice is "", a canonical
// value from Complexities, or "other", in which case Other holds the text.
type ComplexityInput struct {
	Choice, Other string
}

// complexityOther is the Choice for a complexity typed as text.
const complexityOther = "other"

// NewComplexityInput selects a saved value in the control.
func NewComplexityInput(value string) ComplexityInput {
	switch {
	case value == "" || IsCanonicalComplexity(value):
		return ComplexityInput{Choice: value}
	default:
		return ComplexityInput{Choice: complexityOther, Other: value}
	}
}

// Value is the stated complexity before normalisation. Without JavaScript
// the text field is always submitted, so it also counts when nothing is
// selected; the page script disables it unless "Other" is chosen.
func (c ComplexityInput) Value() string {
	if c.Choice == "" || c.Choice == complexityOther {
		return c.Other
	}
	return c.Choice
}

// OverviewPage is the dashboard. IDs are fresh attempt IDs for its forms.
type OverviewPage struct {
	Today     Today
	IDs       map[string]string
	NextTodos []TodoItem
}

// LogPage is the LOG tab. Ref and Error keep a rejected problem reference.
type LogPage struct {
	OverviewPage

	Ref, Error string
}

// LogRecent is how many recent attempts the LOG tab lists.
const LogRecent = 10

// ReviewsPage is the REVIEWS tab. IDs are fresh attempt IDs for its forms.
type ReviewsPage struct {
	Today Today
	IDs   map[string]string
}

// GeneralForm keeps the submitted text so a rejected save can be retried.
type GeneralForm struct {
	Timezone, GoalNew, GoalReview, Revision string
	NewFromTodos                            bool
	SpotCheckRate                           string
}

// NewGeneralForm fills the general section from saved settings.
func NewGeneralForm(s Settings) GeneralForm {
	return GeneralForm{Timezone: s.Timezone, GoalNew: strconv.Itoa(s.Goal.New), GoalReview: strconv.Itoa(s.Goal.Review), Revision: s.Revision, NewFromTodos: s.NewFromTodos, SpotCheckRate: strconv.Itoa(s.SpotCheckRate)}
}

// SpotCheckRateOptions are the spot-check rate choices, in percent.
func SpotCheckRateOptions() []string {
	out := make([]string, 0, MaxSpotCheckRate+1)
	for n := 0; n <= MaxSpotCheckRate; n++ {
		out = append(out, strconv.Itoa(n))
	}
	return out
}

// GoalOptions are the choices for each daily target.
func GoalOptions() []string {
	out := make([]string, 0, MaxGoal+1)
	for n := 0; n <= MaxGoal; n++ {
		out = append(out, strconv.Itoa(n))
	}
	return out
}

// GoalLabel reads "2 new + 1 review".
func GoalLabel(g DailyGoal) string {
	review := "reviews"
	if g.Review == 1 {
		review = "review"
	}
	return fmt.Sprintf("%d new + %d %s", g.New, g.Review, review)
}

// ProblemReview is the review state shown on a problem's page; Card.Reviews
// is 0 for a problem without attempts.
type ProblemReview struct {
	Card   Card
	Due    bool
	Recall float64
	// FlagReason explains a flag, or is "".
	FlagReason string
	Pick       bool
	Location   *time.Location
	// Kinds is how each local day counts an attempt; nil hides the labels.
	Kinds func(Attempt) string
}

// NewProblemReview reads slug's review state from today.
func NewProblemReview(today Today, slug string) ProblemReview {
	r := ProblemReview{Location: today.Settings.Location(), Pick: today.Picked(slug), Kinds: today.KindOf}
	if c, ok := today.Card(slug); ok {
		r.Card, r.Due, r.Recall = c, today.Due(c), c.Retrievability(today.Now)
		if c.Flag != nil {
			r.FlagReason = c.Flag.Reason(today.Now, r.Location)
		}
	}
	return r
}

// AttemptTime is when a was logged, in the settings time zone (UTC when the
// settings are unavailable).
func (r ProblemReview) AttemptTime(a Attempt) time.Time {
	if r.Location == nil {
		return a.CreatedAt.UTC()
	}
	return a.CreatedAt.In(r.Location)
}

// AttemptKind is "" or the label of how a's day counted its problem, left out
// for the first attempt (new).
func (r ProblemReview) AttemptKind(a Attempt) string {
	if r.Kinds == nil {
		return ""
	}
	if kind := r.Kinds(a); kind != KindNew && kind != "" {
		return KindLabel(kind)
	}
	return ""
}

var timezoneSuggestions = []string{"America/Chicago", "America/New_York", "America/Denver", "America/Phoenix", "America/Los_Angeles", "America/Anchorage", "Pacific/Honolulu", "Europe/London", "Europe/Berlin", "Asia/Kolkata", "Asia/Tokyo", "Australia/Sydney", "UTC"}

// SettingsPage is the settings page.
type SettingsPage struct {
	Settings Settings
	Now      time.Time
	General  GeneralForm
	// ZoneImpact, when set, asks the user to confirm a time zone change
	// before it is saved.
	ZoneImpact *ZoneImpact
	// TodayGoal is today's frozen goal, or nil when today has not started,
	// so the page can say when goal changes apply.
	TodayGoal *DailyGoal
	Error     string
	Saved     bool
	// Notify holds the ntfy and notification sections.
	Notify NotifyPanel
	// APITokens is the extension token section; see apitokens.templ.
	APITokens APITokensSection
	// Analysis is the complexity analysis section; see analysis.templ.
	Analysis AnalysisPanel
}

// ReviewRemovalURL is where a form posts to take slug out of the review
// queue, or with restore to put it back.
func ReviewRemovalURL(slug string, restore bool) string {
	if restore {
		return ProblemURL(slug) + "/review/restore"
	}
	return ProblemURL(slug) + "/review/remove"
}

// ReviewKey is the IDs key of slug's review form.
func ReviewKey(slug string) string { return "review-" + slug }

// DateLabel formats a date as "Mon 2 Jan 2006".
func DateLabel(t time.Time) string { return t.Format("Mon 2 Jan 2006") }

// CompactDate drops the weekday, for dense tables.
func CompactDate(t time.Time) string { return t.Format("2 Jan 2006") }

// AttemptStamp is an attempt's local date, 12-hour time and zone, as
// "10 Oct 2026 · 10:30 PM CDT".
func AttemptStamp(t time.Time) string {
	return t.Format("2 Jan 2006") + " · " + timefmt.Time(t) + " " + t.Format("MST")
}

// Percent formats a fraction as a whole percentage.
func Percent(f float64) string { return strconv.Itoa(int(f*100+0.5)) + "%" }

// ProblemURL is the path of slug's problem page.
func ProblemURL(slug string) string { return "/leetgrinder/problem/" + slug }

// Count formats n.
func Count(n int) string { return strconv.Itoa(n) }

// NumberLabel is "LEETCODE 1" style text, or "" while the number is unknown.
func NumberLabel(n int) string {
	if n == 0 {
		return ""
	}
	return "LEETCODE " + strconv.Itoa(n)
}

// NewForm is an empty attempt form for a new attempt with id.
func NewForm(id string) AttemptForm {
	return AttemptForm{ID: id, Outcome: outcomeUnfinished, Minutes: "25"}
}

// NewReviewForm is NewForm for a review card; ret picks the page to go back to.
func NewReviewForm(id string, ret string) AttemptForm {
	f := NewForm(id)
	f.Review, f.Return = true, ret
	return f
}

// EditForm fills the attempt form for correcting a.
func EditForm(a Attempt) AttemptForm {
	return AttemptForm{Correctness: a.Correctness, ID: a.ID, Revision: a.Revision, Outcome: a.Outcome, Minutes: Count(a.Minutes), Assisted: a.Assisted, Notes: a.Notes, WantsReview: a.WantsReview, Approach: a.Approach, Time: NewComplexityInput(a.TimeComplexity), Space: NewComplexityInput(a.SpaceComplexity)}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ByteSize formats a size such as captured code for display.
func ByteSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

// AttemptLabel names an attempt's result: its outcome, or for a quick
// review "Quick review · Recalled" and so on.
func AttemptLabel(a Attempt) string {
	if a.Quick() {
		return "Quick review · " + OutcomeLabel(a.Outcome)
	}
	return OutcomeLabel(a.Outcome)
}

// OutcomeLabel names a stored outcome.
func OutcomeLabel(s string) string {
	switch s {
	case outcomeSolved:
		return "Solved"
	case outcomeStruggled:
		return "Struggled"
	case QuickRecalled:
		return "Recalled"
	case QuickPartial:
		return "Partial"
	case QuickForgot:
		return "Forgot"
	default:
		return "Unfinished"
	}
}

// HistoryTab is the problem page tab to open first: the attempt form while
// it shows a draft or an error, the optimal panel after Re-estimate, the
// attempts once there are any, and otherwise the form.
func HistoryTab(form AttemptForm, attempted bool) string {
	switch {
	case form.Error != "" || form.Revision != "":
		return "record"
	case form.OptimalNotice != "":
		return "optimal"
	case attempted:
		return "attempts"
	default:
		return "record"
	}
}

// RecordTabLabel names the attempt form's tab and heading.
func RecordTabLabel(form AttemptForm) string {
	if form.Revision != "" {
		return "Correct your attempt"
	}
	return "Record an attempt"
}
