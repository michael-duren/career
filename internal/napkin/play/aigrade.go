package play

import (
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
)

// Fallback says why a design answer is left to the self-check instead of Claude grading
// (docs/napkin/spec.md, "Self-check"). The zero value means Claude grades it.
type Fallback string

// Fallbacks.
const (
	FallbackNone Fallback = ""
	// FallbackNoKey: ANTHROPIC_API_KEY is not set on the server.
	FallbackNoKey Fallback = "no_key"
	// FallbackOff: AI grading is switched off in the Napkin settings.
	FallbackOff Fallback = "off"
	// FallbackLimit: today's NAPKIN_GRADING_DAILY_LIMIT is used up, or it is 0.
	FallbackLimit Fallback = "limit"
)

// Hold says why a pending AI grade is not being worked on right now, or why a failed one cannot be
// graded again yet. The zero value means nothing holds it.
type Hold string

// Holds. Besides the fallbacks, a pending grade can wait out a pause after an error that would
// hit every request.
const (
	HoldNone   Hold = ""
	HoldNoKey  Hold = "no_key"
	HoldOff    Hold = "off"
	HoldLimit  Hold = "limit"
	HoldPaused Hold = "paused"
)

// Mark is the grader's verdict on one key point.
type Mark string

// Marks: a hit earns the point's full weight, a partial half of it, a miss nothing.
const (
	MarkHit     Mark = "hit"
	MarkPartial Mark = "partial"
	MarkMiss    Mark = "miss"
)

// NumberMark is the grader's check of a number quoted from the answer.
type NumberMark string

// Number marks.
const (
	NumberOK  NumberMark = "ok"
	NumberOff NumberMark = "off"
)

// AIGrade is a validated grade from Claude: what napkin_answers.feedback.grade holds. Every quote
// appears in the answer it grades.
type AIGrade struct {
	Model string `json:"model"`
	// Points has one entry per key point, in the rubric's order.
	Points []PointMark `json:"points"`
	// Flags are the red flags found, in the rubric's order.
	Flags     []FlagFound   `json:"flags"`
	Numbers   []NumberCheck `json:"numbers"`
	Strengths []string      `json:"strengths"`
	// Gaps are the biggest misses, each phrased as what to say next time.
	Gaps []string `json:"gaps"`
}

// PointMark is the grade of one key point. Concept is copied from the rubric so progress can
// score concepts from stored grades alone. Quote is empty on a miss.
type PointMark struct {
	ID      string            `json:"id"`
	Concept scenarios.Concept `json:"concept"`
	Mark    Mark              `json:"mark"`
	Quote   string            `json:"quote"`
}

// FlagFound is a red flag the grader found, with the words that show it.
type FlagFound struct {
	ID    string `json:"id"`
	Quote string `json:"quote"`
}

// NumberCheck compares a number quoted from the answer with the round's value for it.
type NumberCheck struct {
	Quote string `json:"quote"`
	// Label and Value name the context value it was checked against.
	Label string     `json:"label"`
	Value string     `json:"value"`
	Mark  NumberMark `json:"mark"`
}

// Score is the grade's score, computed here rather than taken from the model: a hit earns the
// point's full weight, a partial half, and each red flag costs RedFlagPenalty, floor 0. Weights
// come from d, so a point the grade names but the rubric does not have earns nothing.
func (g AIGrade) Score(d *scenarios.DesignQuestion) int {
	halves := 0
	for _, p := range g.Points {
		weight := 0
		for _, k := range d.Points {
			if k.ID == p.ID {
				weight = k.Weight
			}
		}
		switch p.Mark {
		case MarkHit:
			halves += 2 * weight
		case MarkPartial:
			halves += weight
		case MarkMiss:
		}
	}
	return max(roundInt(float64(halves)/2)-scenarios.RedFlagPenalty*len(g.Flags), 0)
}

// Found counts the key points the grader marked hit or partial.
func (g AIGrade) Found() int {
	n := 0
	for _, p := range g.Points {
		if p.Mark != MarkMiss {
			n++
		}
	}
	return n
}

// Route sends a design answer from Step.Grade to Claude grading (pending until the grader lands
// it), or leaves it to the self-check with the reason. Skipped answers and other steps are
// returned as they are.
func (a Answer) Route(why Fallback) Answer {
	if a.Skipped || a.Source != SourceSelf {
		return a
	}
	if why == FallbackNone {
		a.Source, a.Status = SourceAI, StatusPending
		return a
	}
	a.Feedback = &Feedback{Ticks: Ticks{Points: []string{}, Flags: []string{}}, Fallback: why}
	return a
}

// Graded is the answer once Claude's grade g has landed: final, scored on the server, and worth
// points at the step's tier multiplier. The numbers sheet costs nothing on a design step.
func (a Answer) Graded(d *scenarios.DesignQuestion, g AIGrade) Answer {
	score := g.Score(d)
	a.Source, a.Status, a.Score = SourceAI, StatusFinal, &score
	a.Points = roundInt(float64(score) * tierMultipliers[a.Tier-1] / 10)
	f := Feedback{Ticks: Ticks{Points: []string{}, Flags: []string{}}}
	if a.Feedback != nil {
		f = *a.Feedback
	}
	f.Grade = &g
	a.Feedback = &f
	return a
}
