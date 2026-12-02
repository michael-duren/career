package play

import (
	"strconv"
	"time"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// The API never sends skills.Step or scenarios.DesignQuestion as they are: both carry the answer
// key. A step goes out as a Question until it is answered, then also as a Reveal.

// Question is a step as it is shown before it is answered: no answer, correctness, solution or
// rubric.
type Question struct {
	Index      int         `json:"index"`
	Skill      string      `json:"skill"`
	SkillName  string      `json:"skillName"`
	Tier       int         `json:"tier"`
	Kind       skills.Kind `json:"kind"`
	AnswerKind string      `json:"answerKind"`
	Icon       skills.Icon `json:"icon"`
	Prompt     string      `json:"prompt"`
	Hint       string      `json:"hint"`
	// Unit is what a typed answer is read as; null on choice and design steps.
	Unit *napkin.Unit `json:"unit"`
	// Options are a choice step's option labels, in order; empty otherwise.
	Options []string            `json:"options"`
	Path    *skills.RequestPath `json:"path"`
	// Design is set on a design step.
	Design *DesignPrompt `json:"design"`
}

// DesignPrompt is what a design step shows above its prompt. It is only sent once the steps before
// it are answered, since the sketch holds their answers.
type DesignPrompt struct {
	Chip   string           `json:"chip"`
	Sketch scenarios.Sketch `json:"sketch"`
}

// Reveal is an answered step: its score and everything the reveal draws. Exactly one of Number,
// Choice and Design is set, by the step's kind.
type Reveal struct {
	Index    int  `json:"index"`
	Skipped  bool `json:"skipped"`
	Score    *int `json:"score"`
	Points   int  `json:"points"`
	OpenBook bool `json:"openBook"`
	// Verdict is null when skipped and on a design step.
	Verdict  *Verdict        `json:"verdict"`
	Number   *NumberReveal   `json:"number"`
	Choice   *ChoiceReveal   `json:"choice"`
	Design   *DesignReveal   `json:"design"`
	Solution []string        `json:"solution"`
	Know     []string        `json:"know"`
	Visuals  []skills.Visual `json:"visuals"`
}

// Verdict is the one-line judgment of a score. Bad marks a miss.
type Verdict struct {
	Text string `json:"text"`
	Bad  bool   `json:"bad"`
}

// NumberReveal is the answer to a number or whole-number step.
type NumberReveal struct {
	Raw       *string  `json:"raw"`
	Value     *float64 `json:"value"`
	ValueText *string  `json:"valueText"`
	Truth     float64  `json:"truth"`
	TruthText string   `json:"truthText"`
	// Accepted is the range that earns full marks.
	Accepted Range `json:"accepted"`
	Exact    bool  `json:"exact"`
}

// Range is a closed interval.
type Range struct {
	Lo float64 `json:"lo"`
	Hi float64 `json:"hi"`
}

// ChoiceReveal is a choice step's options with their correctness and notes, and the one picked.
type ChoiceReveal struct {
	Options []RevealedOption `json:"options"`
	Picked  *int             `json:"picked"`
}

// RevealedOption is one option of an answered choice step.
type RevealedOption struct {
	Label   string `json:"label"`
	Correct bool   `json:"correct"`
	Note    string `json:"note"`
}

// DesignStatus is what an answered design step shows, and what the play page switches on.
type DesignStatus string

// Design step statuses.
const (
	// DesignShown: skipped with Show answer; the rubric is read-only and unscored.
	DesignShown DesignStatus = "shown"
	// DesignSelf: left to the self-check, for the reason in Reason.
	DesignSelf DesignStatus = "self"
	// DesignPending: Claude is grading it; the model answer stays hidden until the grade lands.
	DesignPending DesignStatus = "pending"
	// DesignGraded: Claude's grade is in Grade.
	DesignGraded DesignStatus = "graded"
	// DesignFailed: grading gave up; Error says why and Re-grade queues it again.
	DesignFailed DesignStatus = "failed"
)

// DesignReveal is an answered design step: your text, the rubric, the model answer and your ticks,
// and Claude's grade once it lands. Fields that do not apply to Status are null.
type DesignReveal struct {
	Status DesignStatus         `json:"status"`
	Text   *string              `json:"text"`
	Points []scenarios.KeyPoint `json:"points"`
	Flags  []scenarios.RedFlag  `json:"flags"`
	// Model and FollowUp are null while pending, so the model answer cannot steer your ticks.
	Model    *string `json:"model"`
	FollowUp *string `json:"followUp"`
	Ticks    Ticks   `json:"ticks"`
	// Saved locks the ticks of a self-check; SelfScore is their saved score.
	Saved     bool `json:"saved"`
	SelfScore *int `json:"selfScore"`
	// Reason says why a self-check is not graded by Claude.
	Reason *Fallback `json:"reason"`
	// Hold says why a pending grade waits, or why a failed one cannot be graded again yet. The
	// server sets it from the current settings (SetHold).
	Hold *Hold `json:"hold"`
	// HoldReason is the redacted error behind a pause, null for other holds.
	HoldReason *string  `json:"holdReason"`
	Grade      *AIGrade `json:"grade"`
	// Error is the redacted reason grading failed.
	Error *string `json:"error"`
}

// StepView is one step of a round view: its question, and its reveal once answered.
type StepView struct {
	Question Question `json:"question"`
	Reveal   *Reveal  `json:"reveal"`
}

// ScenarioInfo names a scenario round's scenario.
type ScenarioInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Sub  string `json:"sub"`
}

// View is a round as the API sends it. Steps holds the answered steps and then the next one to
// answer; later steps are left out because their prompts can quote earlier answers.
type View struct {
	ID           int64            `json:"id"`
	Kind         string           `json:"kind"`
	Template     string           `json:"template"`
	Title        string           `json:"title"`
	Scenario     *ScenarioInfo    `json:"scenario"`
	SheetVersion string           `json:"sheetVersion"`
	StartedAt    time.Time        `json:"startedAt"`
	FinishedAt   *time.Time       `json:"finishedAt"`
	StepCount    int              `json:"stepCount"`
	Facts        []scenarios.Fact `json:"facts"`
	Steps        []StepView       `json:"steps"`
	// Summary is set once the round is finished.
	Summary *RoundSummary `json:"summary"`
}

// RoundSummary is a finished round's result.
type RoundSummary struct {
	// Score is the rounded average of the counted answers, null when none counted (a preview).
	Score *int `json:"score"`
	XP    int  `json:"xp"`
	// SelfCheck is the design step's saved self-check score, kept apart from Score.
	SelfCheck *int              `json:"selfCheck"`
	OpenBook  bool              `json:"openBook"`
	Rows      []SummaryRow      `json:"rows"`
	Sketch    *scenarios.Sketch `json:"sketch"`
}

// SummaryRow is one step of a finished round.
type SummaryRow struct {
	Index     int    `json:"index"`
	Skill     string `json:"skill"`
	SkillName string `json:"skillName"`
	Score     *int   `json:"score"`
	Points    int    `json:"points"`
	OpenBook  bool   `json:"openBook"`
	Skipped   bool   `json:"skipped"`
	// SelfCheck marks a design answer left to the self-check. A skipped design step is not one,
	// including rows stored as source 'self' before skips were stored as 'auto'.
	SelfCheck bool `json:"selfCheck"`
	// Pending marks a design answer Claude is still grading; the summary fills in its score once
	// the grade lands.
	Pending bool `json:"pending"`
}

// Question projects step i for showing before it is answered. answered is how many steps of the
// round are answered, which decides whether a design step's sketch may be sent.
func (r Round) Question(i, answered int) Question {
	s := r.Steps[i]
	q := Question{
		Index: i, Skill: s.Skill, Tier: s.Tier, Kind: s.Kind, Prompt: s.Prompt, Hint: s.Hint,
		Options: []string{}, Path: s.Path,
	}
	if s.Design != nil {
		q.SkillName, q.AnswerKind, q.Icon = scenarios.DesignName, scenarios.DesignAnswerKind, scenarios.IconPen
		if answered >= i && r.Sketch != nil {
			q.Design = &DesignPrompt{Chip: scenarios.DesignChip, Sketch: *r.Sketch}
		}
		return q
	}
	sk, _ := skills.Lookup(s.Skill)
	q.SkillName, q.AnswerKind, q.Icon = sk.Name, sk.AnswerKind, sk.Icon
	if s.Kind != skills.KindChoice {
		q.Unit = new(s.Unit)
	}
	for _, o := range s.Options {
		q.Options = append(q.Options, o.Label)
	}
	return q
}

// Reveal projects answered step i with its stored answer.
func (r Round) Reveal(i int, a Answer) Reveal {
	s := r.Steps[i]
	out := Reveal{
		Index: i, Skipped: a.Skipped, Score: a.Score, Points: a.Points, OpenBook: a.OpenBook,
		Solution: nonNil(s.Solution), Know: nonNil(s.Know), Visuals: []skills.Visual{},
	}
	switch s.Kind {
	case KindDesign:
		out.Design = designReveal(s.Design, a)
		return out
	case skills.KindChoice:
		c := &ChoiceReveal{Options: []RevealedOption{}}
		for _, o := range s.Options {
			c.Options = append(c.Options, RevealedOption{Label: o.Label, Correct: o.Correct, Note: o.Note})
		}
		if a.Value != nil {
			c.Picked = new(int(*a.Value))
			if a.Score != nil && *a.Score > 0 {
				out.Verdict = &Verdict{Text: "Correct"}
			} else {
				out.Verdict = &Verdict{Text: "Not quite", Bad: true}
			}
		}
		out.Choice = c
	case skills.KindNumber, skills.KindInt:
		out.Number, out.Verdict = numberReveal(s, a)
		if a.Value != nil {
			if scale, ok := s.Scale(*a.Value); ok {
				out.Visuals = append(out.Visuals, scale)
			}
		}
	}
	out.Visuals = append(out.Visuals, s.Visuals...)
	return out
}

func numberReveal(s Step, a Answer) (*NumberReveal, *Verdict) {
	lo, hi, _ := s.Accepted()
	n := &NumberReveal{Raw: a.Raw, Value: a.Value, Truth: s.Truth(), Accepted: Range{Lo: lo, Hi: hi}}
	if s.Kind == skills.KindInt {
		n.TruthText = strconv.Itoa(s.Int.Answer)
		n.Exact = s.Int.Exact
	} else {
		n.TruthText = napkin.FormatUnit(s.Answer, s.Unit)
	}
	if a.Value == nil || a.Score == nil {
		return n, nil
	}
	v := *a.Value
	if s.Kind == skills.KindInt {
		n.ValueText = new(strconv.Itoa(roundInt(v)))
		switch {
		case *a.Score == 100:
			return n, &Verdict{Text: "Spot on"}
		case *a.Score >= 40:
			return n, &Verdict{Text: "Close", Bad: true}
		default:
			return n, &Verdict{Text: "Off", Bad: true}
		}
	}
	n.ValueText = new(napkin.FormatUnit(v, s.Unit))
	_, ratio := napkin.ScoreNumber(v, s.Answer, s.Full, s.Zero)
	verdict := napkin.VerdictFor(v, s.Answer, ratio, s.Full, s.Unit)
	return n, &Verdict{Text: verdict.Text, Bad: verdict.Bad}
}

// designStatus decides what an answered design step shows from its stored source and status. A
// skipped step is shown whatever its source, including rows stored as 'self' before skips were
// stored as 'auto'.
func designStatus(a Answer) DesignStatus {
	if a.Skipped {
		return DesignShown
	}
	switch a.Source {
	case SourceAuto:
		return DesignShown
	case SourceSelf:
		return DesignSelf
	case SourceAI:
		switch a.Status {
		case StatusPending:
			return DesignPending
		case StatusFailed:
			return DesignFailed
		case StatusFinal:
			if a.Feedback == nil || a.Feedback.Grade == nil {
				return DesignFailed
			}
			return DesignGraded
		}
	}
	return DesignFailed
}

// missingGrade is the error shown for a final AI grade whose stored grade cannot be read.
const missingGrade = "the stored grade is missing; use Re-grade"

func designReveal(d *scenarios.DesignQuestion, a Answer) *DesignReveal {
	out := &DesignReveal{
		Status: designStatus(a), Text: a.Raw, Points: nonNil(d.Points), Flags: nonNil(d.Flags),
		Model: new(d.Model), FollowUp: new(d.FollowUp), Ticks: Ticks{Points: []string{}, Flags: []string{}},
	}
	if a.Feedback != nil {
		out.Ticks = Ticks{Points: nonNil(a.Feedback.Ticks.Points), Flags: nonNil(a.Feedback.Ticks.Flags)}
	}
	switch out.Status {
	case DesignShown:
	case DesignSelf:
		reason := FallbackOff
		if a.Feedback != nil {
			out.Saved = a.Feedback.Saved
			if a.Feedback.Fallback != FallbackNone {
				reason = a.Feedback.Fallback
			}
		}
		if out.Saved {
			out.SelfScore = a.Score
		}
		out.Reason = &reason
	case DesignPending:
		out.Model, out.FollowUp = nil, nil
	case DesignGraded:
		out.Grade = a.Feedback.Grade
	case DesignFailed:
		message := a.Error
		if message == "" {
			message = missingGrade
		}
		out.Error = &message
	}
	return out
}

// NewView projects a stored round and its regenerated steps.
func NewView(saved Saved, r Round) View {
	v := View{
		ID: saved.ID, Kind: saved.Kind, Template: saved.Template, Title: r.Template.Title(),
		SheetVersion: saved.SheetVersion, StartedAt: saved.StartedAt, FinishedAt: saved.FinishedAt,
		StepCount: len(r.Steps), Facts: nonNil(r.Facts), Steps: []StepView{},
	}
	if r.Template.Kind == KindScenario {
		s, _ := scenarios.Lookup(r.Template.Scenario)
		v.Scenario = &ScenarioInfo{ID: s.ID, Name: s.Name, Sub: s.Sub}
	}
	answered := len(saved.Answers)
	for i := range r.Steps {
		if i > answered {
			break
		}
		sv := StepView{Question: r.Question(i, answered)}
		if i < answered {
			sv.Reveal = new(r.Reveal(i, saved.Answers[i]))
		}
		v.Steps = append(v.Steps, sv)
	}
	if answered >= len(r.Steps) {
		v.Summary = new(Summarize(saved.Answers, r.Sketch))
	}
	return v
}

// Summarize adds up a round's answers; sketch is the scenario's capacity sketch, nil for a drill.
func Summarize(answers []Answer, sketch *scenarios.Sketch) RoundSummary {
	out := RoundSummary{Rows: []SummaryRow{}, Sketch: sketch}
	var counted []int
	for i, a := range answers {
		row := SummaryRow{Index: i, Skill: a.Skill, SkillName: skillName(a.Skill), Score: a.Score, Points: a.Points, OpenBook: a.OpenBook, Skipped: a.Skipped, SelfCheck: a.Source == SourceSelf && !a.Skipped, Pending: a.Source == SourceAI && a.Status == StatusPending && !a.Skipped}
		out.Rows = append(out.Rows, row)
		out.XP += a.Points
		out.OpenBook = out.OpenBook || a.OpenBook
		switch {
		case a.Counted():
			counted = append(counted, *a.Score)
		case a.Source == SourceSelf && !a.Skipped && a.Score != nil:
			out.SelfCheck = a.Score
		}
	}
	if len(counted) > 0 {
		out.Score = new(roundInt(mean(counted)))
	}
	return out
}

func skillName(id string) string {
	if id == scenarios.DesignSkill {
		return scenarios.DesignName
	}
	s, _ := skills.Lookup(id)
	return s.Name
}

func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

// SetHold records why a pending grade waits, or a failed one cannot be graded again, with reason,
// the error behind a pause (empty for none); it does nothing to other reveals.
func (r *Reveal) SetHold(h Hold, reason string) {
	if r.Design == nil || h == HoldNone {
		return
	}
	switch r.Design.Status {
	case DesignPending, DesignFailed:
		r.Design.Hold = &h
		if reason != "" {
			r.Design.HoldReason = &reason
		}
	case DesignShown, DesignSelf, DesignGraded:
	}
}

// SetHold records h and reason on every pending or failed design reveal of the view.
func (v *View) SetHold(h Hold, reason string) {
	for _, s := range v.Steps {
		if s.Reveal != nil {
			s.Reveal.SetHold(h, reason)
		}
	}
}
