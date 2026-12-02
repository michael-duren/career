package play

import (
	"time"

	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// KindDesign is the kind of a scenario's last step, the written design question.
const KindDesign skills.Kind = "design"

// GradeSource is who graded an answer, as napkin_answers.grade_source stores it.
type GradeSource string

// Grade sources.
const (
	SourceAuto GradeSource = "auto"
	SourceSelf GradeSource = "self"
	SourceAI   GradeSource = "ai"
)

// GradeStatus is where an answer's grade stands, as napkin_answers.grade_status stores it.
type GradeStatus string

// Grade statuses. Only an AI grade is ever pending or failed.
const (
	StatusFinal   GradeStatus = "final"
	StatusPending GradeStatus = "pending"
	StatusFailed  GradeStatus = "failed"
)

// Answer is one stored answer: a row of napkin_answers.
type Answer struct {
	Skill string
	Tier  int
	// Raw is the text typed, the label of the option picked, or nil when skipped.
	Raw *string
	// Value is the parsed number, or the index of the option picked.
	Value *float64
	// Score is nil when skipped, and on a design step until it is graded or self-checked.
	Score    *int
	Points   int
	Source   GradeSource
	Status   GradeStatus
	Feedback *Feedback
	// Error is the redacted reason the last grading try failed, empty otherwise.
	Error    string
	OpenBook bool
	Skipped  bool
}

// Counted reports whether the answer counts toward progress: answered, finally graded, and not
// self-checked (grading yourself is too generous to count).
func (a Answer) Counted() bool {
	return !a.Skipped && a.Source != SourceSelf && a.Status == StatusFinal && a.Score != nil
}

// Feedback is what napkin_answers.feedback holds for a design step: your ticks and whether you
// saved them as a self-check (which locks them), why the answer was left to the self-check, and
// the validated AI grade. The store writes the ticks and the grade as separate keys, so ticks sent
// while grading runs and the grade landing never overwrite each other.
type Feedback struct {
	Ticks Ticks `json:"ticks"`
	Saved bool  `json:"saved"`
	// Fallback is set on a self-check: why Claude did not grade it.
	Fallback Fallback `json:"fallback,omitempty"`
	Grade    *AIGrade `json:"grade,omitempty"`
}

// Ticks are the key points and red flags you ticked on a design step, by id. Ids are unique only
// within a scenario, which the row's round fixes.
type Ticks struct {
	Points []string `json:"points"`
	Flags  []string `json:"flags"`
}

// Saved is a stored round: a row of napkin_rounds and its answers in step order.
type Saved struct {
	ID           int64
	Kind         string
	Template     string
	Seed         int64
	SheetVersion string
	StepCount    int
	StartedAt    time.Time
	FinishedAt   *time.Time
	// ProgressCutoff is when the progress a drill is weighted by was read: the answers stored
	// before it.
	ProgressCutoff time.Time
	Answers        []Answer
}

// NeedsProgress reports whether regenerating the round needs the progress stored before its
// progress cutoff: tier and mixed drills weight their skills by it.
func (t Template) NeedsProgress() bool {
	return t.Kind == KindDrill && t.Skill == ""
}

// Round is a regenerated round: its steps, and for a scenario its facts, capacity sketch and
// design question (the last step).
type Round struct {
	Template Template
	Facts    []scenarios.Fact
	Steps    []Step
	// Sketch is set for a scenario.
	Sketch *scenarios.Sketch
}

// Step is one step of a round. Design is set on a scenario's design step, whose Step carries only
// the skill, kind and prompt.
type Step struct {
	skills.Step

	Tier   int
	Design *scenarios.DesignQuestion
}

// Build regenerates a round from its template, seed and sheet version. before is the progress
// stored before the round's progress cutoff; drills weight their skills by it, and mixed drills draw
// from the tiers it had open.
func Build(t Template, seed uint64, version string, before Progress) (Round, error) {
	if t.Kind == KindScenario {
		return buildScenario(t, seed, version)
	}
	pool := before.drillPool(t)
	if len(pool) == 0 {
		return Round{}, ErrBadTemplate
	}
	r := skills.NewRand(seed)
	out := Round{Template: t, Facts: []scenarios.Fact{}}
	prev := ""
	for range DrillLength {
		id := before.pickWeighted(r, pool)
		if len(pool) > 1 && id == prev {
			id = before.pickWeighted(r, without(pool, prev))
		}
		prev = id
		st, err := skills.Generate(id, r.Uint64(), version)
		if err != nil {
			return Round{}, err
		}
		s, _ := skills.Lookup(id)
		out.Steps = append(out.Steps, Step{Step: st, Tier: s.Tier})
	}
	return out, nil
}

func buildScenario(t Template, seed uint64, version string) (Round, error) {
	rd, err := scenarios.Generate(t.Scenario, seed, version)
	if err != nil {
		return Round{}, err
	}
	out := Round{Template: t, Facts: rd.Facts, Sketch: &rd.Sketch}
	for _, st := range rd.Steps {
		out.Steps = append(out.Steps, Step{Step: st, Tier: scenarios.Tier})
	}
	design := rd.Design
	out.Steps = append(out.Steps, Step{
		Skill: scenarios.DesignSkill, Kind: KindDesign, Prompt: design.Prompt,
		Tier: scenarios.Tier, Design: &design,
	})
	return out, nil
}

func without(pool []string, id string) []string {
	out := make([]string, 0, len(pool))
	for _, p := range pool {
		if p != id {
			out = append(out, p)
		}
	}
	return out
}
