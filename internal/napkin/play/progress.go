package play

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// Progress rules (docs/napkin/spec.md, "Progress").
const (
	// UnlockWindow answers in the tier below, averaging UnlockAverage or more, open a tier.
	UnlockWindow  = 5
	UnlockAverage = 75
	// SkillWindow is how many recent answers a skill score averages.
	SkillWindow = 8
	// AccuracyWindow is how many recent answers the accuracy stat averages.
	AccuracyWindow = 40
	// WeakestCount skills with at least WeakestMinAnswers answers make the weakest-skills list.
	WeakestCount      = 5
	WeakestMinAnswers = 2
	// UnansweredScore stands in for a skill with no answers when drill questions are weighted.
	UnansweredScore = 55
	// OpenBookTier is the lowest tier whose open-book answers do not count toward unlocking.
	OpenBookTier = 4
)

// Progress is what the stored answers add up to. Build it with Compute.
type Progress struct {
	// unlock holds each tier's scores that count toward unlocking the next, oldest first.
	unlock map[int][]int
	// skills holds each skill's scores, oldest first.
	skills map[string][]int
	// concepts holds each concept's key-point results from AI grades (100 hit, 50 partial,
	// 0 miss), oldest first.
	concepts map[scenarios.Concept][]int
	all      []int
	xp       int
	answered int
}

// Compute adds up answers given oldest first. Only counted answers take part (Answer.Counted).
func Compute(answers []Answer) Progress {
	p := Progress{unlock: map[int][]int{}, skills: map[string][]int{}, concepts: map[scenarios.Concept][]int{}}
	for _, a := range answers {
		if !a.Counted() {
			continue
		}
		if a.Feedback != nil && a.Feedback.Grade != nil {
			for _, m := range a.Feedback.Grade.Points {
				p.concepts[m.Concept] = append(p.concepts[m.Concept], m.Mark.result())
			}
		}
		score := *a.Score
		p.all = append(p.all, score)
		p.skills[a.Skill] = append(p.skills[a.Skill], score)
		if !a.OpenBook || a.Tier < OpenBookTier {
			p.unlock[a.Tier] = append(p.unlock[a.Tier], score)
		}
		p.xp += a.Points
		p.answered++
	}
	return p
}

// Unlocked reports whether a tier is open: tier 1 always is, any other once the last UnlockWindow
// answers in the tier below average UnlockAverage or more.
func (p Progress) Unlocked(tier int) bool {
	if tier <= 1 {
		return true
	}
	prev := lastN(p.unlock[tier-1], UnlockWindow)
	return len(prev) == UnlockWindow && mean(prev) >= UnlockAverage
}

// SkillScore is the average of the skill's last SkillWindow answers; false when it has none.
func (p Progress) SkillScore(id string) (float64, bool) {
	s := lastN(p.skills[id], SkillWindow)
	if len(s) == 0 {
		return 0, false
	}
	return mean(s), true
}

// ConceptScore is the average of the concept's last SkillWindow key-point results from AI
// grades; false when it has none.
func (p Progress) ConceptScore(c scenarios.Concept) (float64, bool) {
	s := lastN(p.concepts[c], SkillWindow)
	if len(s) == 0 {
		return 0, false
	}
	return mean(s), true
}

// result is a key point's mark as a score for its concept.
func (m Mark) result() int {
	switch m {
	case MarkHit:
		return 100
	case MarkPartial:
		return 50
	case MarkMiss:
	}
	return 0
}

// Summary is the progress the header, ladder and weakest-skills list show.
type Summary struct {
	XP       int `json:"xp"`
	Answered int `json:"answered"`
	// Accuracy is the rounded average of the last AccuracyWindow answers, null before any.
	Accuracy    *int        `json:"accuracy"`
	HighestTier int         `json:"highestTier"`
	Ladder      []Rung      `json:"ladder"`
	Weakest     []WeakSkill `json:"weakest"`
	// Concepts are the design concepts Claude has graded, in the spec's order.
	Concepts []ConceptResult `json:"concepts"`
}

// ConceptResult is one concept's rounded score and how many key-point results it averages.
type ConceptResult struct {
	Concept scenarios.Concept `json:"concept"`
	Score   int               `json:"score"`
	Answers int               `json:"answers"`
}

// Rung is one tier on the ladder: its last-UnlockWindow average (null before any answer) and
// whether it is open.
type Rung struct {
	Tier

	Average *int `json:"average"`
	// Answers is how many answers the average is over, at most UnlockWindow.
	Answers int  `json:"answers"`
	Open    bool `json:"open"`
}

// WeakSkill is one entry of the weakest-skills list, with its rounded skill score.
type WeakSkill struct {
	Skill   string      `json:"skill"`
	Name    string      `json:"name"`
	Tier    int         `json:"tier"`
	Icon    skills.Icon `json:"icon"`
	Score   int         `json:"score"`
	Answers int         `json:"answers"`
}

// Summary computes the header stats, the ladder and the weakest skills.
func (p Progress) Summary() Summary {
	out := Summary{XP: p.xp, Answered: p.answered, HighestTier: 1, Ladder: []Rung{}, Weakest: []WeakSkill{}, Concepts: []ConceptResult{}}
	for _, c := range scenarios.Concepts() {
		if avg, ok := p.ConceptScore(c); ok {
			out.Concepts = append(out.Concepts, ConceptResult{Concept: c, Score: roundInt(avg), Answers: len(lastN(p.concepts[c], SkillWindow))})
		}
	}
	if recent := lastN(p.all, AccuracyWindow); len(recent) > 0 {
		out.Accuracy = new(roundInt(mean(recent)))
	}
	for _, t := range tiers {
		rung := Rung{Tier: t, Open: p.Unlocked(t.N)}
		if recent := lastN(p.unlock[t.N], UnlockWindow); len(recent) > 0 {
			rung.Average = new(roundInt(mean(recent)))
			rung.Answers = len(recent)
		}
		if rung.Open {
			out.HighestTier = t.N
		}
		out.Ladder = append(out.Ladder, rung)
	}
	type scored struct {
		WeakSkill

		avg float64
	}
	var weak []scored
	for _, s := range skills.Skills() {
		avg, ok := p.SkillScore(s.ID)
		if !ok || len(p.skills[s.ID]) < WeakestMinAnswers {
			continue
		}
		weak = append(weak, scored{WeakSkill{Skill: s.ID, Name: s.Name, Tier: s.Tier, Icon: s.Icon, Score: roundInt(avg), Answers: len(p.skills[s.ID])}, avg})
	}
	slices.SortStableFunc(weak, func(a, b scored) int {
		switch {
		case a.avg < b.avg:
			return -1
		case a.avg > b.avg:
			return 1
		default:
			return 0
		}
	})
	for i, w := range weak {
		if i == WeakestCount {
			break
		}
		out.Weakest = append(out.Weakest, w.WeakSkill)
	}
	return out
}

// weight is how likely a drill is to draw the skill: 1 + (100 − score) / 25, so weak skills come
// up more often.
func (p Progress) weight(id string) float64 {
	score, ok := p.SkillScore(id)
	if !ok {
		score = UnansweredScore
	}
	return 1 + (100-score)/25
}

// pickWeighted draws one skill of pool, which must not be empty, by weight.
func (p Progress) pickWeighted(r *rand.Rand, pool []string) string {
	weights := make([]float64, len(pool))
	total := 0.0
	for i, id := range pool {
		weights[i] = p.weight(id)
		total += weights[i]
	}
	x := r.Float64() * total
	for i, w := range weights {
		x -= w
		if x <= 0 {
			return pool[i]
		}
	}
	return pool[len(pool)-1]
}

// drillPool is the skills a drill of t draws from: one skill, one tier's, or every open tier's.
func (p Progress) drillPool(t Template) []string {
	var pool []string
	for _, s := range skills.Skills() {
		switch {
		case t.Skill != "":
			if s.ID == t.Skill {
				pool = append(pool, s.ID)
			}
		case t.Tier != 0:
			if s.Tier == t.Tier {
				pool = append(pool, s.ID)
			}
		case s.Tier < scenarios.Tier && p.Unlocked(s.Tier):
			pool = append(pool, s.ID)
		}
	}
	return pool
}

func lastN(xs []int, n int) []int {
	if len(xs) > n {
		return xs[len(xs)-n:]
	}
	return xs
}

func mean(xs []int) float64 {
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return float64(sum) / float64(len(xs))
}

// roundInt rounds half up, as the prototype's Math.round does.
func roundInt(x float64) int { return int(math.Floor(x + 0.5)) }
