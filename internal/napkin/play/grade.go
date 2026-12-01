package play

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// Answer limits.
const (
	// MaxDesignAnswer is the most characters a design answer may have.
	MaxDesignAnswer = 3000
	// MaxNumberAnswer is the most characters a number answer may have.
	MaxNumberAnswer = 100
	// OpenBookFactor scales the points of an answer given with the numbers sheet open.
	OpenBookFactor = 0.75
)

// tierMultipliers scale points by tier (1 to 5).
var tierMultipliers = [...]float64{1, 1.5, 2, 2.5, 3}

// InputError is an answer that cannot be graded. Message is written for the person answering.
type InputError struct {
	Message string
}

func (e *InputError) Error() string { return e.Message }

// ErrTicksLocked is returned for ticks on a design step whose self-check is already saved.
var ErrTicksLocked = errors.New("this self-check is saved")

// Submission is an answer to one step: Raw text for a number, whole-number or design step, an
// Option index for a choice step, or Skip (Show answer). OpenBook says the numbers sheet was open
// while the step was unanswered.
type Submission struct {
	Raw      *string `json:"raw"`
	Option   *int    `json:"option"`
	Skip     bool    `json:"skip"`
	OpenBook bool    `json:"openBook"`
}

// Grade scores a submission to the step and returns the answer to store.
func (s Step) Grade(sub Submission) (Answer, error) {
	a := Answer{Skill: s.Skill, Tier: s.Tier, Source: SourceAuto, Status: StatusFinal}
	if sub.Skip {
		if sub.Raw != nil || sub.Option != nil {
			return Answer{}, &InputError{"Send skip alone"}
		}
		// A skipped design step stays an auto grade: Show answer is not a self-check.
		a.Skipped = true
		return a, nil
	}
	var score int
	switch s.Kind {
	case KindDesign:
		return s.gradeDesign(a, sub)
	case skills.KindChoice:
		if sub.Option == nil || sub.Raw != nil {
			return Answer{}, &InputError{"Pick one of the options"}
		}
		var err error
		if score, err = napkin.ScoreDecision(s.Options, *sub.Option); err != nil {
			return Answer{}, &InputError{"Pick one of the options"}
		}
		a.Raw = new(s.Options[*sub.Option].Label)
		a.Value = new(float64(*sub.Option))
	case skills.KindNumber, skills.KindInt:
		if sub.Raw == nil || sub.Option != nil {
			return Answer{}, &InputError{"Type an answer"}
		}
		raw := strings.TrimSpace(*sub.Raw)
		if utf8.RuneCountInString(raw) > MaxNumberAnswer {
			return Answer{}, &InputError{"That answer is too long"}
		}
		parsed, err := napkin.ParseAnswer(raw, s.Unit)
		if err != nil {
			if pe, ok := errors.AsType[*napkin.ParseError](err); ok {
				return Answer{}, &InputError{pe.Message}
			}
			return Answer{}, err
		}
		if s.Kind == skills.KindInt {
			score = napkin.ScoreInt(parsed.Value, s.Int)
		} else {
			score, _ = napkin.ScoreNumber(parsed.Value, s.Answer, s.Full, s.Zero)
		}
		a.Raw, a.Value = &raw, &parsed.Value
	}
	a.Score = &score
	a.OpenBook = sub.OpenBook
	mult := tierMultipliers[s.Tier-1]
	if sub.OpenBook {
		mult *= OpenBookFactor
	}
	a.Points = roundInt(float64(score) * mult / 10)
	return a, nil
}

// gradeDesign stores a design answer for self-check. It is not scored until the self-check is
// saved, and the numbers sheet costs nothing on a design step.
func (s Step) gradeDesign(a Answer, sub Submission) (Answer, error) {
	if sub.Raw == nil || sub.Option != nil {
		return Answer{}, &InputError{"Write something first, or use Show answer"}
	}
	text := strings.TrimSpace(*sub.Raw)
	if text == "" {
		return Answer{}, &InputError{"Write something first, or use Show answer"}
	}
	if utf8.RuneCountInString(text) > MaxDesignAnswer || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return Answer{}, &InputError{"Keep the answer under 3,000 characters"}
	}
	a.Raw = &text
	a.Source = SourceSelf
	return a, nil
}

// CheckTicks validates ticks against the step's design question, dropping repeats, and returns the
// self-check score they add up to: the ticked weights minus RedFlagPenalty per flag, floor 0.
func (s Step) CheckTicks(t Ticks) (Ticks, int, error) {
	if s.Design == nil {
		return Ticks{}, 0, &InputError{"Only a design step takes ticks"}
	}
	out := Ticks{Points: []string{}, Flags: []string{}}
	score := 0
	for _, id := range t.Points {
		i := slices.IndexFunc(s.Design.Points, func(p scenarios.KeyPoint) bool { return p.ID == id })
		if i < 0 {
			return Ticks{}, 0, &InputError{"Unknown key point " + id}
		}
		if !slices.Contains(out.Points, id) {
			out.Points = append(out.Points, id)
			score += s.Design.Points[i].Weight
		}
	}
	for _, id := range t.Flags {
		if !slices.ContainsFunc(s.Design.Flags, func(f scenarios.RedFlag) bool { return f.ID == id }) {
			return Ticks{}, 0, &InputError{"Unknown red flag " + id}
		}
		if !slices.Contains(out.Flags, id) {
			out.Flags = append(out.Flags, id)
			score -= scenarios.RedFlagPenalty
		}
	}
	return out, max(score, 0), nil
}
