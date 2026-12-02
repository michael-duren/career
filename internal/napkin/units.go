package napkin

import (
	"errors"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Unit is the kind of answer a question expects. It picks the suffixes the parser accepts and
// the formatter that displays a value.
type Unit string

// Answer units, named as in the spec and the prototype.
const (
	UnitCount   Unit = "count"
	UnitRate    Unit = "rate"
	UnitBytes   Unit = "bytes"
	UnitBitrate Unit = "bitrate"
	UnitMs      Unit = "ms"
	UnitInt     Unit = "int"
)

// Parsed is an answer read by ParseAnswer. Value is in the unit's base: a count, per second,
// bytes, bits per second or milliseconds. Note, when set, says how the input was read
// ("read as Gbps").
type Parsed struct {
	Value float64
	Note  string
}

// ParseError is an answer ParseAnswer rejects. Message is written for the person typing and is
// shown under the field as it is.
type ParseError struct {
	Message string
}

func (e *ParseError) Error() string { return e.Message }

var (
	countSuffix = map[string]float64{
		"": 1, "k": 1e3, "thousand": 1e3, "m": 1e6, "mm": 1e6, "mil": 1e6, "million": 1e6,
		"b": 1e9, "bn": 1e9, "billion": 1e9, "t": 1e12, "trillion": 1e12,
	}
	byteSuffix = map[string]float64{
		"b": 1, "kb": 1e3, "k": 1e3, "kib": 1 << 10, "mb": 1e6, "mib": 1 << 20, "gb": 1e9, "g": 1e9,
		"gib": 1 << 30, "tb": 1e12, "t": 1e12, "tib": 1 << 40, "pb": 1e15, "pib": 1 << 50,
	}
	bitSuffix = map[string]float64{
		"bps": 1, "kbps": 1e3, "mbps": 1e6, "gbps": 1e9, "tbps": 1e12, "gb": 1e9, "g": 1e9, "mb": 1e6, "m": 1e6,
	}
	msSuffix = map[string]float64{
		"": 1, "ms": 1, "msec": 1, "s": 1000, "sec": 1000, "secs": 1000, "us": 0.001, "µs": 0.001, "min": 60000,
	}

	answerStrip = strings.NewReplacer(",", "", "_", "", "~", "", "≈", "")
	answerRe    = regexp.MustCompile(`(?i)^([0-9]*\.?[0-9]+(?:e[+-]?[0-9]+)?)\s*(.*)$`)
	perSecondRe = regexp.MustCompile(`\s*(/s|/sec|per second|qps|rps|ops|req/s|msgs?/s|tps)$`)
)

// ParseAnswer reads a typed answer such as "1.2k", "35k/s", "64 TiB", "2 GB/s" or "25 ms" as a
// value of the given unit. On a bitrate question a bare number is Gbps and bytes per second are
// converted to bits; on a time question a bare number is milliseconds; on a size question a bare
// number is rejected. A rejected answer returns a *ParseError.
func ParseAnswer(raw string, unit Unit) (Parsed, error) {
	s := strings.Join(strings.Fields(answerStrip.Replace(raw)), " ")
	if s == "" {
		return Parsed{}, &ParseError{"Type an answer"}
	}
	m := answerRe.FindStringSubmatch(s)
	if m == nil {
		return Parsed{}, &ParseError{"Start with a number, like 1.2k or 3e5"}
	}
	// Out-of-range input parses to ±Inf or 0 with ErrRange; finite() rejects the infinite case.
	num, err := strconv.ParseFloat(m[1], 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return Parsed{}, &ParseError{"Start with a number, like 1.2k or 3e5"}
	}
	given := strings.TrimSpace(m[2])

	if unit == UnitBitrate && strings.HasSuffix(given, "B/s") {
		mult, ok := byteSuffix[strings.ToLower(strings.TrimSuffix(given, "/s"))]
		if !ok {
			return Parsed{}, unknownUnit(given)
		}
		return finite(num*mult*BitsPerByte, "bytes/s × 8", unit)
	}

	suf := strings.TrimSpace(perSecondRe.ReplaceAllString(strings.ToLower(given), ""))
	var table map[string]float64
	switch unit {
	case UnitBytes:
		if suf == "" {
			return Parsed{}, &ParseError{"Add a unit, like 400 GB"}
		}
		table = byteSuffix
	case UnitBitrate:
		if suf == "" {
			return finite(num*1e9, "read as Gbps", unit)
		}
		table = bitSuffix
	case UnitMs:
		table = msSuffix
	default:
		table = countSuffix
	}
	mult, ok := table[suf]
	if !ok {
		if _, isBytes := byteSuffix[suf]; isBytes && unit != UnitBytes && len(suf) > 1 {
			return Parsed{}, &ParseError{"That looks like bytes; this answer is a " + kindName(unit)}
		}
		return Parsed{}, unknownUnit(given)
	}
	return finite(num*mult, "", unit)
}

func finite(v float64, note string, unit Unit) (Parsed, error) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return Parsed{}, tooLarge(unit)
	}
	return Parsed{Value: v, Note: note}, nil
}

func tooLarge(unit Unit) *ParseError {
	if unit == UnitInt {
		return &ParseError{"Type a whole number"}
	}
	return &ParseError{"That number is too large"}
}

func unknownUnit(given string) *ParseError {
	return &ParseError{`Unknown unit "` + given + `"`}
}

func kindName(unit Unit) string {
	switch unit {
	case UnitMs:
		return "time"
	case UnitBitrate:
		return "bitrate"
	default:
		return "count"
	}
}

// FormatUnit displays a value of the given unit the way the reveal and the live preview do.
func FormatUnit(v float64, unit Unit) string {
	switch unit {
	case UnitRate:
		return FormatRate(v)
	case UnitBytes:
		return FormatBytes(v)
	case UnitBitrate:
		return FormatBits(v)
	case UnitMs:
		return FormatMs(v)
	case UnitInt:
		return jsString(v)
	default:
		return FormatCount(v)
	}
}

type scaleStep struct {
	at     float64
	suffix string
}

var (
	countSteps  = []scaleStep{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "k"}}
	byteSteps   = []scaleStep{{1e15, " PB"}, {1e12, " TB"}, {1e9, " GB"}, {1e6, " MB"}, {1e3, " KB"}}
	bitSteps    = []scaleStep{{1e12, " Tbps"}, {1e9, " Gbps"}, {1e6, " Mbps"}, {1e3, " Kbps"}}
	superscript = strings.NewReplacer(
		"-", "⁻", "0", "⁰", "1", "¹", "2", "²", "3", "³", "4", "⁴", "5", "⁵", "6", "⁶", "7", "⁷", "8", "⁸", "9", "⁹",
	)
)

// FormatCount renders a count with an SI suffix and about two significant figures: "1.2k", "3.5M".
func FormatCount(n float64) string { return scaled(n, countSteps, "") }

// FormatRate renders a per-second rate: "1.2k/s".
func FormatRate(n float64) string { return FormatCount(n) + "/s" }

// FormatBytes renders a size in SI bytes: "400 GB", "512 B".
func FormatBytes(n float64) string { return scaled(n, byteSteps, " B") }

// FormatBits renders a bitrate: "1.4 Gbps", "800 bps".
func FormatBits(n float64) string { return scaled(n, bitSteps, " bps") }

// FormatMs renders milliseconds: "1.5 ms", "120 ms", or seconds once the milliseconds round to
// 1000 ("1 s", "2.5 s").
func FormatMs(n float64) string {
	switch {
	case jsRound(n) >= 1000:
		return Sig(n/1000) + " s"
	case n < 10:
		return trimFixed(n, 1) + " ms"
	default:
		return jsString(jsRound(n)) + " ms"
	}
}

// Sig rounds to a readable precision: whole numbers from 100, one decimal from 10, two from 1,
// and two significant figures below 1.
func Sig(n float64) string {
	a := math.Abs(n)
	switch {
	case a >= 100:
		return jsString(jsRound(n))
	case a >= 10:
		return trimFixed(n, 1)
	case a >= 1:
		return trimFixed(n, 2)
	case a == 0:
		return "0"
	default:
		e := int(math.Floor(math.Log10(a)))
		if math.Pow10(e) > a {
			e--
		}
		return jsString(roundHalfUp(n, 1-e))
	}
}

// Sci renders scientific notation with a superscript exponent: "3.5×10¹²", "10⁶".
func Sci(n float64) string {
	if n == 0 {
		return "0"
	}
	e := int(math.Floor(math.Log10(math.Abs(n)) + 1e-9))
	m := trimFixed(n/math.Pow10(e), 2)
	head := ""
	if m != "1" {
		head = m + "×"
	}
	return head + "10" + Superscript(e)
}

// Fixed renders n with exactly d decimals, keeping trailing zeros, as the prototype's n.toFixed(d)
// does: "3.50", "12.04".
func Fixed(n float64, d int) string {
	return strconv.FormatFloat(roundHalfUp(n, d), 'f', d, 64)
}

// Superscript writes an integer in superscript digits: 7 → "⁷", -3 → "⁻³".
func Superscript(n int) string { return superscript.Replace(strconv.Itoa(n)) }

// scaled picks the largest step n reaches (steps run largest first, then base with no scaling) and
// moves up one step when the value rounds to 1000, so 999,999 reads "1M", not "1000k". The largest
// step has none above it: 999.6e12 stays "1000T".
func scaled(n float64, steps []scaleStep, base string) string {
	all := slices.Concat(steps, []scaleStep{{1, base}})
	i := len(all) - 1
	for j, s := range all {
		if math.Abs(n) >= s.at {
			i = j
			break
		}
	}
	if i > 0 && math.Abs(jsRound(n/all[i].at)) >= 1000 {
		i--
	}
	return Sig(n/all[i].at) + all[i].suffix
}

// trimFixed rounds to d decimals and drops trailing zeros, as String(Number(n.toFixed(d))) does
// in the prototype.
func trimFixed(n float64, d int) string { return jsString(roundHalfUp(n, d)) }

// roundHalfUp rounds |n| to d decimals with ties going up, the way JavaScript's toFixed and
// toPrecision do; strconv rounds ties to even, which would make Go and the TypeScript formatter
// disagree on values such as 1.25. It works on the exact binary value of n.
func roundHalfUp(n float64, d int) float64 {
	if math.IsInf(n, 0) || math.IsNaN(n) {
		return n
	}
	r := new(big.Rat).SetFloat64(math.Abs(n))
	scale := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(d)), nil))
	r.Mul(r, scale)
	r.Add(r, big.NewRat(1, 2))
	whole := new(big.Int).Quo(r.Num(), r.Denom())
	out, _ := new(big.Rat).SetFrac(whole, scale.Num()).Float64() // nearest float64; exactness is not needed
	return math.Copysign(out, n)
}

// jsRound is JavaScript's Math.round: halves round toward +∞.
func jsRound(x float64) float64 {
	f := math.Floor(x)
	if x-f >= 0.5 {
		return f + 1
	}
	return f
}

// jsString formats a number as JavaScript's String(n) does for the magnitudes shown here: the
// shortest form that reads back as n, with no exponent below 10²¹ and no negative zero.
func jsString(n float64) string {
	if n == 0 {
		return "0"
	}
	a := math.Abs(n)
	if a >= 1e21 || a < 1e-6 {
		s := strconv.FormatFloat(n, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		sign := exp[:1]
		exp = strings.TrimLeft(exp[1:], "0")
		return mant + "e" + sign + exp
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}
