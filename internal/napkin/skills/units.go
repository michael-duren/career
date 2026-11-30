package skills

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

// Tier 1: units.

func baseN(r *rand.Rand) Step {
	base := pick(r, 62, 62, 62, 62, 36, 16, 2)
	var n float64
	var k int
	for {
		n = pick(r, 1, 2, 3.5, 5, 8) * math.Pow10(between(r, 5, 12))
		x := math.Log(n) / math.Log(float64(base))
		k = ceilInt(x - 1e-9)
		// Skip counts that sit right on a power of the base, where the length is ambiguous.
		if math.Abs(x-math.Round(x)) >= 0.03 {
			break
		}
	}
	l, lb := math.Log10(n), math.Log10(float64(base))
	b := float64(base)
	prompt := fmt.Sprintf("A monotonic counter will reach **%s** IDs. How many **base%d** characters does the largest ID need?",
		napkin.FormatCount(n), base)
	know := fmt.Sprintf("log₁₀ %d ≈ %s", base, napkin.Fixed(lb, 2))
	switch base {
	case 2:
		prompt = fmt.Sprintf("A counter will reach **%s**. How many **bits** does the largest value need?", napkin.FormatCount(n))
		know = "2¹⁰ ≈ 10³, so bits ≈ 3.32 × decimal digits"
	case 62:
		know = KnowBase62
	}
	return Int(Step{
		Prompt:  prompt,
		Hint:    "characters (a whole number)",
		Int:     napkin.IntAnswer{Answer: k, Exact: true},
		Visuals: []Visual{CharsVisual{Length: k, Base: base}},
		Solution: []string{
			fmt.Sprintf("log₁₀(%s) ≈ %s", napkin.Sci(n), napkin.Fixed(l, 2)),
			fmt.Sprintf("÷ log₁₀(%d) ≈ %s → %s", base, napkin.Fixed(lb, 2), napkin.Fixed(l/lb, 2)),
			fmt.Sprintf("round up → %d", k),
			fmt.Sprintf("check: %d%s ≈ %s < %s ≤ %d%s ≈ %s", base, napkin.Superscript(k-1), napkin.Sci(math.Pow(b, float64(k-1))),
				napkin.Sci(n), base, napkin.Superscript(k), napkin.Sci(math.Pow(b, float64(k)))),
		},
		Know: []string{know},
	})
}

type dataset struct {
	what  string
	count []float64
	size  []float64
}

var datasets = []dataset{
	{"businesses", []float64{1e6, 10e6, 50e6}, []float64{1000, 2000}},
	{"user profiles", []float64{100e6, 500e6, 1e9}, []float64{1000, 2000, 5000}},
	{"short links", []float64{1e9, 10e9}, []float64{500}},
	{"leaderboard rows (36 B id + 4 B score)", []float64{1e9, 10e9}, []float64{40}},
	{"product listings", []float64{10e6, 100e6}, []float64{5000, 10000}},
	{"chat messages", []float64{10e9, 100e9}, []float64{200, 1000}},
}

func sizeTotal(r *rand.Rand) Step {
	d := pick(r, datasets...)
	n, s := pick(r, d.count...), pick(r, d.size...)
	t := n * s
	verdict := "over ~50 TiB: this one needs sharding"
	if t < 5e13 {
		verdict = "fits one DB instance (64 TiB) easily"
	}
	return Number(Step{
		Prompt:  fmt.Sprintf("**%s** %s at **%s** each. Total size?", napkin.FormatCount(n), d.what, napkin.FormatBytes(s)),
		Hint:    "with a unit: GB, TB…",
		Unit:    napkin.UnitBytes,
		Answer:  t,
		Visuals: []Visual{MeterVisual{Value: t, Warn: 5e13, Max: 7.04e13, Unit: napkin.UnitBytes, Label: "vs one DB instance (64 TiB)"}},
		Solution: []string{
			fmt.Sprintf("%s × %s B = %s B", napkin.Sci(n), num(s), napkin.Sci(t)),
			"≈ " + napkin.FormatBytes(t),
			verdict,
		},
		Know: []string{"10⁹ B = 1 GB · 10¹² B = 1 TB", KnowDBSize},
	})
}

func perSec(r *rand.Rand) Step {
	what := pick(r, "orders", "uploads", "API calls", "messages", "rides", "page views")
	x := pick(r, 5e6, 10e6, 50e6, 100e6, 500e6, 1e9, 5e9)
	return Number(Step{
		Prompt: fmt.Sprintf("**%s** %s a day. Average per second?", napkin.FormatCount(x), what),
		Hint:   "per second",
		Unit:   napkin.UnitRate,
		Answer: x / napkin.SecondsPerDay,
		Solution: []string{
			napkin.FormatCount(x) + " ÷ 86,400 s",
			fmt.Sprintf("≈ %s ÷ 10⁵ = %s", napkin.FormatCount(x), napkin.FormatRate(x/napkin.DayShortcut)),
			fmt.Sprintf("(exact %s; the shortcut runs ~15%% high, fine)", napkin.FormatRate(x/napkin.SecondsPerDay)),
		},
		Know: []string{KnowDay},
	})
}

func nic(r *rand.Rand) Step {
	g := pick(r, 10, 25, 25, 50, 100)
	s := pick(r, 10e3, 100e3, 1e6, 5e6)
	bytesPerSec := float64(g) * 1e9 / napkin.BitsPerByte
	t := bytesPerSec / s
	return Number(Step{
		Prompt: fmt.Sprintf("One server has a **%d Gbps** NIC. Responses average **%s**. Max responses/s on bandwidth alone?",
			g, napkin.FormatBytes(s)),
		Hint:    "responses per second",
		Unit:    napkin.UnitRate,
		Answer:  t,
		Visuals: []Visual{PipeVisual{Gbps: float64(g), Size: s}},
		Solution: []string{
			fmt.Sprintf("%d Gbps ÷ 8 = %s/s", g, napkin.FormatBytes(bytesPerSec)),
			fmt.Sprintf("÷ %s = %s", napkin.FormatBytes(s), napkin.FormatRate(t)),
		},
		Know: []string{KnowBits, KnowNIC},
	})
}

// num writes a number as the prototype's template strings do (String(n)) for the plain values
// the generators print: 1000, 0.1, 400.
func num(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func ceilInt(x float64) int { return int(math.Ceil(x)) }

func plural(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}
