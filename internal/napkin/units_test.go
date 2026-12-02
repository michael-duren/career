package napkin

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"testing"
)

type parseCase struct {
	Input string   `json:"input"`
	Unit  Unit     `json:"unit"`
	Value *float64 `json:"value"`
	Note  string   `json:"note"`
	Error string   `json:"error"`
}

func loadParseCases(t *testing.T) []parseCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/parse_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []parseCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no parse cases")
	}
	return cases
}

func TestParseAnswerFixture(t *testing.T) {
	known := map[Unit]bool{UnitCount: true, UnitRate: true, UnitBytes: true, UnitBitrate: true, UnitMs: true, UnitInt: true}
	for _, c := range loadParseCases(t) {
		t.Run(string(c.Unit)+"/"+c.Input, func(t *testing.T) {
			if !known[c.Unit] {
				t.Fatalf("unknown unit %q in fixture", c.Unit)
			}
			if (c.Value == nil) == (c.Error == "") {
				t.Fatal("fixture case needs exactly one of value or error")
			}
			got, err := ParseAnswer(c.Input, c.Unit)
			if c.Error != "" {
				var pe *ParseError
				if !errors.As(err, &pe) {
					t.Fatalf("ParseAnswer(%q, %s) = %+v, %v; want error %q", c.Input, c.Unit, got, err, c.Error)
				}
				if pe.Message != c.Error {
					t.Fatalf("ParseAnswer(%q, %s) error = %q; want %q", c.Input, c.Unit, pe.Message, c.Error)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAnswer(%q, %s) error = %v; want %v", c.Input, c.Unit, err, *c.Value)
			}
			if !closeTo(got.Value, *c.Value) {
				t.Errorf("ParseAnswer(%q, %s) = %v; want %v", c.Input, c.Unit, got.Value, *c.Value)
			}
			if got.Note != c.Note {
				t.Errorf("ParseAnswer(%q, %s) note = %q; want %q", c.Input, c.Unit, got.Note, c.Note)
			}
		})
	}
}

func closeTo(a, b float64) bool {
	if a == b {
		return true
	}
	return math.Abs(a-b) <= 1e-9*math.Max(math.Abs(a), math.Abs(b))
}

func TestFormatUnit(t *testing.T) {
	tests := []struct {
		v    float64
		unit Unit
		want string
	}{
		{1157, UnitCount, "1.16k"},
		{1200, UnitRate, "1.2k/s"},
		{3_500_000, UnitCount, "3.5M"},
		{2e9, UnitCount, "2B"},
		{3.5e12, UnitCount, "3.5T"},
		{999, UnitCount, "999"},
		{42, UnitCount, "42"},
		{12.34, UnitCount, "12.3"},
		{0.25, UnitCount, "0.25"},
		{0.0123, UnitCount, "0.012"},
		{0, UnitCount, "0"},
		{-1500, UnitCount, "-1.5k"},
		{400e9, UnitBytes, "400 GB"},
		{64 << 40, UnitBytes, "70.4 TB"},
		{512, UnitBytes, "512 B"},
		{2.5e15, UnitBytes, "2.5 PB"},
		{1.4e9, UnitBitrate, "1.4 Gbps"},
		{800, UnitBitrate, "800 bps"},
		{25e3, UnitBitrate, "25 Kbps"},
		{1.5, UnitMs, "1.5 ms"},
		{4, UnitMs, "4 ms"},
		{118.6, UnitMs, "119 ms"},
		{2500, UnitMs, "2.5 s"},
		{999_999, UnitCount, "1M"},
		{999.6, UnitCount, "1k"},
		{999.4, UnitCount, "999"},
		{-999_999, UnitCount, "-1M"},
		{999.6e12, UnitCount, "1000T"}, // no unit above T
		{999_999, UnitRate, "1M/s"},
		{999.6, UnitBytes, "1 KB"},
		{999_999, UnitBytes, "1 MB"},
		{999.6, UnitBitrate, "1 Kbps"},
		{999.6e9, UnitBitrate, "1 Tbps"},
		{999.6, UnitMs, "1 s"},
		{999.4, UnitMs, "999 ms"},
		{999.5, UnitMs, "1 s"},
		{999.5, UnitCount, "1k"},
		{999_500, UnitCount, "1M"},
		{-999.5, UnitCount, "-999"},
		{7, UnitInt, "7"},
		{7.5, UnitInt, "7.5"},
	}
	for _, tt := range tests {
		if got := FormatUnit(tt.v, tt.unit); got != tt.want {
			t.Errorf("FormatUnit(%v, %s) = %q; want %q", tt.v, tt.unit, got, tt.want)
		}
	}
}

func TestRoundingMatchesJavaScript(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		// toFixed rounds exact ties up; strconv would give 1.2 and 2.
		{"tie at one decimal", trimFixed(1.25, 1), "1.3"},
		{"tie at zero decimals", trimFixed(2.5, 0), "3"},
		{"negative tie", trimFixed(-1.25, 1), "-1.3"},
		// 1.005 is just below the tie in binary, so it rounds down.
		{"near tie", trimFixed(1.005, 2), "1"},
		{"Math.round half up", Sig(100.5), "101"},
		{"Math.round negative half", Sig(-100.5), "-100"},
		{"toPrecision tie", Sig(0.125), "0.13"},
		{"exponent form", jsString(1e21), "1e+21"},
		{"small exponent form", jsString(1.5e-7), "1.5e-7"},
		{"negative zero", jsString(math.Copysign(0, -1)), "0"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: got %q; want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestSci(t *testing.T) {
	tests := []struct {
		n    float64
		want string
	}{
		{0, "0"},
		{1e6, "10⁶"},
		{3.5e12, "3.5×10¹²"},
		{57e9, "5.7×10¹⁰"},
		{0.001, "10⁻³"},
	}
	for _, tt := range tests {
		if got := Sci(tt.n); got != tt.want {
			t.Errorf("Sci(%v) = %q; want %q", tt.n, got, tt.want)
		}
	}
}

func TestFixed(t *testing.T) {
	tests := []struct {
		n    float64
		d    int
		want string
	}{
		{3.5, 2, "3.50"},
		{12.0412, 2, "12.04"},
		{0.125, 2, "0.13"}, // JavaScript's toFixed rounds an exact tie up
		{5, 1, "5.0"},
		{1.79, 0, "2"},
	}
	for _, tt := range tests {
		if got := Fixed(tt.n, tt.d); got != tt.want {
			t.Errorf("Fixed(%v, %d) = %q; want %q", tt.n, tt.d, got, tt.want)
		}
	}
}

func TestSuperscript(t *testing.T) {
	for n, want := range map[int]string{0: "⁰", 7: "⁷", 12: "¹²", -3: "⁻³"} {
		if got := Superscript(n); got != want {
			t.Errorf("Superscript(%d) = %q; want %q", n, got, want)
		}
	}
}
