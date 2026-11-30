package napkin

import (
	"errors"
	"math"
	"testing"
)

func TestScoreNumberBands(t *testing.T) {
	tests := []struct {
		name          string
		answer, truth float64
		full, zero    float64
		want          int
	}{
		{"exact", 1157, 1157, DefaultFull, DefaultZero, 100},
		{"inside full band high", 1500, 1157, DefaultFull, DefaultZero, 100},
		{"inside full band low", 1000, 1300, DefaultFull, DefaultZero, 100},
		{"day shortcut runs 15% high", 1e8 / DayShortcut, 1e8 / SecondsPerDay, DefaultFull, DefaultZero, 100},
		{"2x off", 2, 1, DefaultFull, DefaultZero, 79},
		{"3x off", 1, 3, DefaultFull, DefaultZero, 59},
		{"5x off", 5, 1, DefaultFull, DefaultZero, 34},
		{"at zero band", 10, 1, DefaultFull, DefaultZero, 0},
		{"past zero band", 1000, 1, DefaultFull, DefaultZero, 0},
		{"path band full", 1.5 * 1.6, 1.5, 1.6, 5, 100},
		{"path band middle", 4.5, 1.5, 1.6, 5, 45},
		{"budget band zero", 4, 1, 1.4, 4, 0},
		{"fan-out band", 3, 1, 1.6, 6, 52},
		{"zero answer", 0, 5, DefaultFull, DefaultZero, 0},
		{"negative answer", -5, 5, DefaultFull, DefaultZero, 0},
		{"NaN answer", math.NaN(), 5, DefaultFull, DefaultZero, 0},
	}
	for _, tt := range tests {
		got, _ := ScoreNumber(tt.answer, tt.truth, tt.full, tt.zero)
		if got != tt.want {
			t.Errorf("%s: ScoreNumber(%v, %v, %v, %v) = %d; want %d", tt.name, tt.answer, tt.truth, tt.full, tt.zero, got, tt.want)
		}
	}
}

func TestScoreNumberRatio(t *testing.T) {
	if _, r := ScoreNumber(4, 2, DefaultFull, DefaultZero); r != 2 {
		t.Errorf("high ratio = %v; want 2", r)
	}
	if _, r := ScoreNumber(2, 8, DefaultFull, DefaultZero); r != 4 {
		t.Errorf("low ratio = %v; want 4", r)
	}
	if _, r := ScoreNumber(0, 8, DefaultFull, DefaultZero); !math.IsInf(r, 1) {
		t.Errorf("zero answer ratio = %v; want +Inf", r)
	}
}

func TestScoreInt(t *testing.T) {
	exact := IntAnswer{Answer: 7, Exact: true}
	nodes := IntAnswer{Answer: 5, Lo: 3, Hi: 8}
	tests := []struct {
		name   string
		answer float64
		want   IntAnswer
		score  int
	}{
		{"exact hit", 7, exact, 100},
		{"exact rounds first", 7.4, exact, 100},
		{"exact off by one high", 8, exact, 40},
		{"exact off by one low", 6, exact, 40},
		{"exact off by two", 9, exact, 0},
		{"range low edge", 3, nodes, 100},
		{"range high edge", 8, nodes, 100},
		{"range inside", 5, nodes, 100},
		{"range rounds into range", 2.6, nodes, 100},
		{"above range 1.5x", 12, nodes, 63},
		{"above range 3x", 24, nodes, 0},
		{"below range 1.5x", 2, nodes, 63},
		{"below range 3x", 1, nodes, 0},
		{"zero", 0, nodes, 0},
		{"negative", -4, nodes, 0},
	}
	for _, tt := range tests {
		if got := ScoreInt(tt.answer, tt.want); got != tt.score {
			t.Errorf("%s: ScoreInt(%v, %+v) = %d; want %d", tt.name, tt.answer, tt.want, got, tt.score)
		}
	}
}

func TestScoreDecision(t *testing.T) {
	opts := []Option{
		{Label: "Add a queue", Note: "Over-engineering: one primary takes 10k writes/s"},
		{Label: "Write straight to the database", Correct: true, Note: "5k writes/s fits one primary"},
		{Label: "Shard now", Note: "Over-engineering"},
	}
	tests := []struct {
		picked int
		want   int
		err    error
	}{
		{1, 100, nil},
		{0, 0, nil},
		{2, 0, nil},
		{3, 0, ErrNoOption},
		{-1, 0, ErrNoOption},
	}
	for _, tt := range tests {
		got, err := ScoreDecision(opts, tt.picked)
		if got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("ScoreDecision(%d) = %d, %v; want %d, %v", tt.picked, got, err, tt.want, tt.err)
		}
	}
}

func TestDetectSlip(t *testing.T) {
	tests := []struct {
		r    float64
		unit Unit
		want Slip
	}{
		{8, UnitRate, SlipBits},
		{8, UnitBitrate, SlipBits},
		{8, UnitBytes, SlipNone},
		{8, UnitMs, SlipNone},
		{7, UnitRate, SlipNone},
		{9.2, UnitRate, SlipNone},
		{100, UnitMs, SlipHundred},
		{70, UnitMs, SlipNone},
		{140, UnitMs, SlipNone},
		{1000, UnitBytes, SlipThousand},
		{700, UnitBytes, SlipNone},
		{1400, UnitBytes, SlipNone},
		{2, UnitRate, SlipNone},
	}
	for _, tt := range tests {
		if got := DetectSlip(tt.r, tt.unit); got != tt.want {
			t.Errorf("DetectSlip(%v, %s) = %d; want %d", tt.r, tt.unit, got, tt.want)
		}
	}
}

func TestVerdictFor(t *testing.T) {
	tests := []struct {
		name          string
		answer, truth float64
		unit          Unit
		want          Verdict
	}{
		{"spot on", 1200, 1157, UnitRate, Verdict{Text: "Spot on"}},
		{"within 2x", 1.8, 1, UnitRate, Verdict{Text: "Within 2×"}},
		{"within 3x high", 2.5, 1, UnitRate, Verdict{Text: "Within 3× (high)", Bad: true}},
		{"within 3x low", 1, 2.5, UnitRate, Verdict{Text: "Within 3× (low)", Bad: true}},
		{"off by 5x high", 5, 1, UnitCount, Verdict{Text: "Off by 5× high", Bad: true}},
		{"off by 40x low", 1, 40, UnitCount, Verdict{Text: "Off by 40× low", Bad: true}},
		{"bits vs bytes high", 8, 1, UnitBitrate, Verdict{Text: "Off by ~8× high. Bits vs bytes?", Bad: true}},
		{"bits vs bytes low", 1, 8, UnitRate, Verdict{Text: "Off by ~8× low. Bits vs bytes?", Bad: true}},
		{"8x on bytes is not a bits slip", 8, 1, UnitBytes, Verdict{Text: "Off by 8× high", Bad: true}},
		{"missed a factor", 100, 1, UnitMs, Verdict{Text: "Off by ~100× high. Missed a factor?", Bad: true}},
		{"unit slip", 1, 1000, UnitBytes, Verdict{Text: "Off by ~1000× low. Unit slip?", Bad: true}},
		{"zero answer", 0, 5, UnitCount, Verdict{Text: "Off (low)", Bad: true}},
	}
	for _, tt := range tests {
		_, r := ScoreNumber(tt.answer, tt.truth, DefaultFull, DefaultZero)
		if got := VerdictFor(tt.answer, tt.truth, r, DefaultFull, tt.unit); got != tt.want {
			t.Errorf("%s: VerdictFor(%v, %v) = %+v; want %+v", tt.name, tt.answer, tt.truth, got, tt.want)
		}
	}
}

func TestVerdictUsesQuestionBand(t *testing.T) {
	if got := VerdictFor(1.5, 1, 1.5, 1.6, UnitMs); got.Text != "Spot on" {
		t.Errorf("1.5x inside a 1.6 band = %q; want Spot on", got.Text)
	}
}
