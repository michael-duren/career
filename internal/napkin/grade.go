package napkin

import (
	"errors"
	"math"
	"strconv"
)

// Default bands for number questions: full marks within 1.3× of the answer, nothing from 10× off.
// Latency questions pass looser bands (path 1.6 / 5, budget 1.4 / 4, fan-out 1.6 / 6).
const (
	DefaultFull = 1.3
	DefaultZero = 10
)

// Scores for whole-number questions.
const (
	scoreFull  = 100
	scoreOffBy = 40
)

// ErrNoOption is returned by ScoreDecision for a pick that is not one of the options.
var ErrNoOption = errors.New("napkin: no such option")

// ScoreNumber scores answer against truth on a log scale. With r the larger of answer/truth and
// truth/answer, the score is 100 when r ≤ full, 0 when r ≥ zero, and linear in log r between.
// It returns the ratio r too, for VerdictFor; a non-positive answer scores 0 with r = +Inf.
func ScoreNumber(answer, truth, full, zero float64) (int, float64) {
	if !(answer > 0) {
		return 0, math.Inf(1)
	}
	r := math.Max(answer/truth, truth/answer)
	switch {
	case r <= full:
		return scoreFull, r
	case r >= zero:
		return 0, r
	default:
		return int(jsRound(scoreFull * (1 - math.Log(r/full)/math.Log(zero/full)))), r
	}
}

// IntAnswer is the truth for a whole-number question. Exact questions (code lengths, bit widths)
// take only Answer; the rest accept anything from Lo to Hi, the counts from the conservative and
// optimistic per-node capacities.
type IntAnswer struct {
	Answer int
	Exact  bool
	Lo     int
	Hi     int
}

// ScoreInt scores a whole-number answer, rounding it first. An exact question scores 100 for the
// answer and 40 for off by one. A range question scores 100 inside [Lo, Hi] and decays on a log
// scale to 0 at 3× outside it.
func ScoreInt(answer float64, want IntAnswer) int {
	a := jsRound(answer)
	if want.Exact {
		switch math.Abs(a - float64(want.Answer)) {
		case 0:
			return scoreFull
		case 1:
			return scoreOffBy
		default:
			return 0
		}
	}
	lo, hi := float64(want.Lo), float64(want.Hi)
	switch {
	case a >= lo && a <= hi:
		return scoreFull
	case a <= 0:
		return 0
	case a < lo:
		s, _ := ScoreNumber(lo/a, 1, 1, 3)
		return s
	default:
		s, _ := ScoreNumber(a/hi, 1, 1, 3)
		return s
	}
}

// Option is one choice on a decision question. Note names the mistake behind a wrong option, or
// why the right one is right.
type Option struct {
	Label   string
	Correct bool
	Note    string
}

// ScoreDecision scores the picked option, by index: 100 if it is the correct one, else 0.
func ScoreDecision(options []Option, picked int) (int, error) {
	if picked < 0 || picked >= len(options) {
		return 0, ErrNoOption
	}
	if options[picked].Correct {
		return scoreFull, nil
	}
	return 0, nil
}

// Slip is a recognizable mistake behind a wrong number.
type Slip int

// Slips VerdictFor names. SlipBits only applies to rate and bitrate questions.
const (
	SlipNone     Slip = iota
	SlipBits          // ~8× off: bits vs bytes
	SlipHundred       // ~100× off: a missed factor
	SlipThousand      // ~1000× off: a unit slip
)

// DetectSlip returns the slip a ratio r between answer and truth points to, if any.
func DetectSlip(r float64, unit Unit) Slip {
	switch {
	case r > 7 && r < 9.2 && (unit == UnitBitrate || unit == UnitRate):
		return SlipBits
	case r > 700 && r < 1400:
		return SlipThousand
	case r > 70 && r < 140:
		return SlipHundred
	default:
		return SlipNone
	}
}

// Verdict is the one-line judgment shown with a number score. Bad marks it as a miss.
type Verdict struct {
	Text string
	Bad  bool
}

// VerdictFor words the result of a number question from the answer, the truth, the ratio
// ScoreNumber returned and the question's full band: "Spot on", "Within 2×", "Within 3× (high)",
// "Off by 5× low", or a slip line such as "Off by ~8× high. Bits vs bytes?".
func VerdictFor(answer, truth, ratio, full float64, unit Unit) Verdict {
	if ratio <= full {
		return Verdict{Text: "Spot on"}
	}
	dir := "low"
	if answer > truth {
		dir = "high"
	}
	switch DetectSlip(ratio, unit) {
	case SlipBits:
		return Verdict{Text: "Off by ~8× " + dir + ". Bits vs bytes?", Bad: true}
	case SlipThousand:
		return Verdict{Text: "Off by ~1000× " + dir + ". Unit slip?", Bad: true}
	case SlipHundred:
		return Verdict{Text: "Off by ~100× " + dir + ". Missed a factor?", Bad: true}
	case SlipNone:
	}
	switch {
	case ratio <= 2:
		return Verdict{Text: "Within 2×"}
	case ratio <= 3:
		return Verdict{Text: "Within 3× (" + dir + ")", Bad: true}
	case math.IsInf(ratio, 1):
		return Verdict{Text: "Off (" + dir + ")", Bad: true}
	default:
		return Verdict{Text: "Off by " + strconv.FormatFloat(jsRound(ratio), 'f', -1, 64) + "× " + dir, Bad: true}
	}
}
