package skills

import (
	"math/rand/v2"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

// Kind is how a step is answered.
type Kind string

// Step kinds: a number with a unit, a whole number, or one of three options.
const (
	KindNumber Kind = "number"
	KindInt    Kind = "int"
	KindChoice Kind = "choice"
)

// Step is one generated question with everything its reveal needs. Prompt marks emphasis with
// **double asterisks** (the prototype's <b>), which the client renders as bold; no other text
// carries markup.
type Step struct {
	Skill  string
	Kind   Kind
	Prompt string
	// Hint names what to answer in, e.g. "per second" or "with a unit: GB, TB…".
	Hint string
	Unit napkin.Unit

	// Answer, Full and Zero grade a number step (napkin.ScoreNumber).
	Answer float64
	Full   float64
	Zero   float64
	// Int grades a whole-number step (napkin.ScoreInt).
	Int napkin.IntAnswer
	// Options are a choice step's three options, shuffled, exactly one correct.
	Options []napkin.Option

	// Path is the request path drawn before answering, on latency questions.
	Path *RequestPath
	// Visuals are drawn on the reveal; a number step also gets Scale.
	Visuals []Visual
	// Solution is the worked math, one line each, in the handwritten font.
	Solution []string
	// Know lists the numbers to know the step relied on.
	Know []string
}

// Number makes s a number step, with the default bands unless s sets its own.
func Number(s Step) Step {
	s.Kind = KindNumber
	if s.Full == 0 {
		s.Full, s.Zero = napkin.DefaultFull, napkin.DefaultZero
	}
	return s
}

// Int makes s a whole-number step. An exact answer accepts only itself, so its range is the answer.
func Int(s Step) Step {
	s.Kind = KindInt
	s.Unit = napkin.UnitInt
	if s.Int.Exact {
		s.Int.Lo, s.Int.Hi = s.Int.Answer, s.Int.Answer
	}
	return s
}

// Choice makes s a choice step with opts in a random order.
func Choice(r *rand.Rand, s Step, opts ...napkin.Option) Step {
	s.Kind = KindChoice
	s.Options = shuffle(r, opts)
	return s
}

// Truth is the step's true value: the number or whole-number answer, 0 for a choice step.
func (s Step) Truth() float64 {
	switch s.Kind {
	case KindNumber:
		return s.Answer
	case KindInt:
		return float64(s.Int.Answer)
	default:
		return 0
	}
}

// Accepted is the range [lo, hi] of answers that earn full marks: within the full band of a number
// answer, or the whole-number range. A choice step has none and returns false.
func (s Step) Accepted() (float64, float64, bool) {
	switch s.Kind {
	case KindNumber:
		return s.Answer / s.Full, s.Answer * s.Full, true
	case KindInt:
		return float64(s.Int.Lo), float64(s.Int.Hi), true
	default:
		return 0, 0, false
	}
}

// Scale builds the log-scale visual for an answer to a number step; other kinds return false.
func (s Step) Scale(value float64) (ScaleVisual, bool) {
	if s.Kind != KindNumber {
		return ScaleVisual{}, false
	}
	return ScaleVisual{Value: value, Truth: s.Answer, Full: s.Full, Zero: s.Zero, Unit: s.Unit}, true
}

// Numbers to know that several skills and scenarios cite (the prototype's KNOW).
const (
	KnowDay     = "86,400 s/day ≈ 10⁵"
	KnowBits    = "Networks are quoted in bits: ÷ 8 for bytes"
	KnowBase62  = "log₁₀ 62 ≈ 1.79 · 6 chars ≈ 57B, 7 chars ≈ 3.5T"
	KnowDBWrite = "DB primary: 10–20k simple writes/s"
	KnowDBRead  = "DB: up to 50k reads/s per node"
	KnowDBSize  = "DB: 64 TiB per instance, shard near 50 TiB"
	KnowDBLat   = "Indexed DB read: 1–5 ms cached, 5–30 ms disk"
	KnowCommit  = "DB commit: 5–15 ms"
	KnowCacheOp = "Cache: 100k–200k ops/s per node"
	KnowCacheMB = "Cache: up to ~1 TB per node"
	KnowCacheLt = "Cache read: < 1 ms"
	KnowConns   = "App server: 100k+ concurrent connections"
	KnowNIC     = "App server: 25 Gbps NIC"
	KnowCPU     = "Scale app servers at 70–80% CPU"
	KnowKafka   = "Kafka: ~1M msgs/s per broker, scale near 800k"
	KnowKafkaLt = "Kafka: 1–5 ms end to end in region"
	KnowRegions = "Cross-region: 50–150 ms · cross-AZ: 1–2 ms · same AZ: < 1 ms"
)

// pick returns a random element of xs, which must not be empty.
func pick[T any](r *rand.Rand, xs ...T) T { return xs[r.IntN(len(xs))] }

// between returns a random int in [lo, hi].
func between(r *rand.Rand, lo, hi int) int { return lo + r.IntN(hi-lo+1) }

// chance is true with probability p.
func chance(r *rand.Rand, p float64) bool { return r.Float64() < p }

func shuffle[T any](r *rand.Rand, xs []T) []T {
	out := append([]T(nil), xs...)
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
