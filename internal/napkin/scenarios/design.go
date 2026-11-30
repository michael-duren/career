package scenarios

import (
	"encoding/json"

	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// The design step as the play page labels it (docs/napkin/spec.md, "Design questions").
const (
	DesignSkill      = "design"
	DesignName       = "Design question"
	DesignChip       = "Non-functional requirements"
	DesignAnswerKind = "Written · design"
	// IconPen is the kind-of-answer icon of a design step; the frontend's NapkinIconName has it.
	IconPen skills.Icon = "pen"
)

// RedFlagPenalty is the points each red flag found costs. The grader must floor the total at 0.
const RedFlagPenalty = 10

// Text several scenarios share.
const (
	hintPerSec   = "per second"
	labelOps     = "ops/s"
	pointSignals = "signals"
)

// promptTail ends every design prompt.
const promptTail = "Which direction do you scale, and why? What tells you whether to scale reads or writes, and where is the contention?"

// Concept tags a key point. Concepts are scored like skills and feed the weakest-skills list.
type Concept string

// The concept tags from the spec.
const (
	ConceptReadScaling  Concept = "read_scaling"
	ConceptWriteScaling Concept = "write_scaling"
	ConceptContention   Concept = "contention"
	ConceptCaching      Concept = "caching"
	ConceptLatency      Concept = "latency"
	ConceptConsistency  Concept = "consistency"
	ConceptAvailability Concept = "availability"
	ConceptPartitioning Concept = "partitioning"
	ConceptAsync        Concept = "async"
	ConceptSignals      Concept = "signals"
)

// Concepts lists every concept tag.
func Concepts() []Concept {
	return []Concept{
		ConceptReadScaling, ConceptWriteScaling, ConceptContention, ConceptCaching, ConceptLatency,
		ConceptConsistency, ConceptAvailability, ConceptPartitioning, ConceptAsync, ConceptSignals,
	}
}

// DesignQuestion is the written question that ends a scenario. Its text carries the round's
// numbers; Prompt marks emphasis with **double asterisks**, like a step's prompt.
type DesignQuestion struct {
	Prompt string `json:"prompt"`
	// Context is the round's computed values, given to the grader so it can check numbers quoted.
	Context []ContextValue `json:"context"`
	// Points are the rubric: 4–7 key points whose weights sum to 100.
	Points []KeyPoint `json:"points"`
	// Flags are mistakes that cost RedFlagPenalty each.
	Flags    []RedFlag `json:"flags"`
	Model    string    `json:"model"`
	FollowUp string    `json:"followUp"`
}

// ContextValue is one computed value of the round, such as "Peak writes · 3.5k/s".
type ContextValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// KeyPoint is one rubric line. ID is stable across rounds but unique only within its scenario
// (`signals` appears in all four), so stored verdicts and ticks key by (scenario, id).
type KeyPoint struct {
	ID      string  `json:"id"`
	Text    string  `json:"text"`
	Concept Concept `json:"concept"`
	Weight  int     `json:"weight"`
}

// RedFlag is one mistake that costs points.
type RedFlag struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// SketchComponent is one box of a capacity sketch: its count and what sets it.
type SketchComponent struct {
	Name  string `json:"name"`
	Count string `json:"count"`
	// Reason is handwritten on the sketch, e.g. "ops/s, not memory".
	Reason string      `json:"reason"`
	Icon   skills.Icon `json:"icon"`
}

// Sketch is the capacity sketch a scenario ends on: one box per component. The client draws the
// clients box in front of them. It marshals to the frontend's CapacitySketch
// (src/lib/napkin/visuals.ts).
type Sketch struct {
	Components []SketchComponent
}

// VisualType returns "sketch".
func (Sketch) VisualType() string { return "sketch" }

// MarshalJSON writes {"type": "sketch", "components": [...]}.
func (s Sketch) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Type       string            `json:"type"`
		Components []SketchComponent `json:"components"`
	}{s.VisualType(), s.Components})
}

func nfr(requirements string) string {
	return "Non-functional requirements: " + requirements + " " + promptTail
}
