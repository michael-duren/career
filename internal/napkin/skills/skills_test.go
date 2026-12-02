package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

const seedsPerSkill = 1000

func TestRegistryMatchesSpec(t *testing.T) {
	want := map[int][]string{
		1: {"base_n", "size_total", "per_sec", "nic"},
		2: {"avg_rate", "peak_rate", "read_rate", "bandwidth", "concurrency"},
		3: {"path_latency", "fanout", "budget", "cache_need", "cross_region", "queue_sync"},
		4: {"db_writes", "db_storage", "cache_fit", "cache_nodes", "db_reads", "app_servers", "ws_servers", "brokers", "bottleneck"},
	}
	got := map[int][]string{}
	for _, s := range Skills() {
		got[s.Tier] = append(got[s.Tier], s.ID)
		if s.Name == "" || s.Icon == "" || s.AnswerKind == "" {
			t.Errorf("%s: needs a name, icon and kind of answer", s.ID)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("skills by tier = %v; want %v", got, want)
	}
}

// unfilled is text a generator leaves behind when a value is missing or a format verb is wrong.
var unfilled = []string{"%!", "NaN", "Inf", "<nil>", "undefined", "{", "}", "<b>", "${"}

func checkText(t *testing.T, where, s string) {
	t.Helper()
	if strings.TrimSpace(s) == "" {
		t.Errorf("%s: empty text", where)
		return
	}
	for _, bad := range unfilled {
		if strings.Contains(s, bad) {
			t.Errorf("%s: %q contains %q", where, s, bad)
		}
	}
	if strings.Count(s, "**")%2 != 0 {
		t.Errorf("%s: %q has unbalanced ** emphasis", where, s)
	}
}

func positive(x float64) bool { return x > 0 && !math.IsInf(x, 0) && !math.IsNaN(x) }

func checkStep(t *testing.T, where string, st Step) {
	t.Helper()
	checkText(t, where+" prompt", st.Prompt)
	if len(st.Solution) == 0 || len(st.Know) == 0 {
		t.Errorf("%s: needs solution lines and numbers to know", where)
	}
	for _, l := range st.Solution {
		checkText(t, where+" solution", l)
	}
	for _, k := range st.Know {
		checkText(t, where+" know", k)
	}

	switch st.Kind {
	case KindNumber, KindInt:
		checkText(t, where+" hint", st.Hint)
		truth := st.Truth()
		if !positive(truth) {
			t.Errorf("%s: answer %v is not finite and positive", where, truth)
		}
		lo, hi, ok := st.Accepted()
		if !ok || truth < lo || truth > hi {
			t.Errorf("%s: accepted range [%v, %v] does not contain %v", where, lo, hi, truth)
		}
		if st.Kind == KindNumber {
			if !(st.Full > 1 && st.Zero > st.Full) {
				t.Errorf("%s: bad bands %v / %v", where, st.Full, st.Zero)
			}
			if score, _ := napkin.ScoreNumber(truth, truth, st.Full, st.Zero); score != 100 {
				t.Errorf("%s: the answer scores %d", where, score)
			}
		} else if score := napkin.ScoreInt(truth, st.Int); score != 100 {
			t.Errorf("%s: the answer scores %d", where, score)
		}
		if len(st.Options) != 0 {
			t.Errorf("%s: a %s step has options", where, st.Kind)
		}
	case KindChoice:
		if len(st.Options) != 3 {
			t.Fatalf("%s: %d options; want 3", where, len(st.Options))
		}
		correct := 0
		for _, o := range st.Options {
			checkText(t, where+" option", o.Label)
			checkText(t, where+" note", o.Note)
			if o.Correct {
				correct++
			}
		}
		if correct != 1 {
			t.Errorf("%s: %d correct options; want exactly 1", where, correct)
		}
	default:
		t.Fatalf("%s: unknown kind %q", where, st.Kind)
	}

	// Every reveal has a drawing: the log scale for a number answer, plus the generator's visuals.
	if _, hasScale := st.Scale(st.Truth()); !hasScale && len(st.Visuals) == 0 {
		t.Errorf("%s: no visual", where)
	}
	for _, v := range st.Visuals {
		checkVisual(t, where, v)
	}
	if st.Path != nil {
		if len(st.Path.Hops) == 0 {
			t.Errorf("%s: empty request path", where)
		}
		for _, h := range st.Path.Hops {
			checkText(t, where+" path", h.Label)
		}
	}
}

func checkVisual(t *testing.T, where string, v Visual) {
	t.Helper()
	switch v := v.(type) {
	case MeterVisual:
		checkText(t, where+" meter", v.Label)
		if !positive(v.Value) || !positive(v.Warn) || v.Max < v.Warn {
			t.Errorf("%s: bad meter %+v", where, v)
		}
	case StackVisual:
		if len(v.Hops) == 0 {
			t.Errorf("%s: empty stack", where)
		}
		for _, h := range v.Hops {
			checkText(t, where+" stack", h.Label)
			if !positive(h.Ms) || h.Icon == "" {
				t.Errorf("%s: bad hop %+v", where, h)
			}
		}
	case NodesVisual:
		checkText(t, where+" nodes", v.Label)
		if v.Count < 1 || v.Icon == "" {
			t.Errorf("%s: bad nodes %+v", where, v)
		}
	case FanVisual:
		if v.Shards < 1 || !positive(v.Latency) {
			t.Errorf("%s: bad fan %+v", where, v)
		}
	case CharsVisual:
		if v.Length < 1 || v.Base < 2 || v.Base > 62 {
			t.Errorf("%s: bad chars %+v", where, v)
		}
	case PipeVisual:
		if !positive(v.Gbps) || !positive(v.Size) {
			t.Errorf("%s: bad pipe %+v", where, v)
		}
	case DuelVisual:
		if len(v.Constraints) < 2 {
			t.Errorf("%s: duel needs two constraints", where)
		}
	default:
		t.Errorf("%s: unexpected visual %T", where, v)
	}
}

func TestGeneratorsOverSeeds(t *testing.T) {
	for _, s := range Skills() {
		t.Run(s.ID, func(t *testing.T) {
			for seed := range uint64(seedsPerSkill) {
				st, err := Generate(s.ID, seed, napkin.SheetVersion)
				if err != nil {
					t.Fatal(err)
				}
				if st.Skill != s.ID {
					t.Fatalf("seed %d: skill = %q", seed, st.Skill)
				}
				checkStep(t, fmt.Sprintf("%s seed %d", s.ID, seed), st)
				if t.Failed() {
					return
				}
			}
		})
	}
}

func TestSeedDeterminism(t *testing.T) {
	for _, s := range Skills() {
		for _, seed := range []uint64{0, 1, 42, 1 << 40} {
			a, errA := Generate(s.ID, seed, napkin.SheetVersion)
			b, errB := Generate(s.ID, seed, napkin.SheetVersion)
			if errA != nil || errB != nil {
				t.Fatal(errA, errB)
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("%s seed %d: two runs differ", s.ID, seed)
			}
		}
	}
}

func TestVersionsShareSteps(t *testing.T) {
	// No skill generator changed after SheetV1, so a drill stored under either version rebuilds
	// the steps the golden file pins.
	for _, s := range Skills() {
		for _, seed := range []uint64{0, 1, 42, 1 << 40} {
			v1, errV1 := Generate(s.ID, seed, napkin.SheetV1)
			v2, errV2 := Generate(s.ID, seed, napkin.SheetV2)
			if errV1 != nil || errV2 != nil {
				t.Fatal(errV1, errV2)
			}
			if !reflect.DeepEqual(v1, v2) {
				t.Errorf("%s seed %d: sheet %s and %s differ", s.ID, seed, napkin.SheetV1, napkin.SheetV2)
			}
		}
	}
}

func TestSeedsVary(t *testing.T) {
	// Not a property of any one step, but a generator that ignored its source would pass the rest.
	for _, s := range Skills() {
		prompts := map[string]bool{}
		for seed := range uint64(50) {
			st, err := Generate(s.ID, seed, napkin.SheetVersion)
			if err != nil {
				t.Fatal(err)
			}
			prompts[st.Prompt+strings.Join(st.Solution, "|")] = true
		}
		if len(prompts) < 2 {
			t.Errorf("%s: 50 seeds gave one step", s.ID)
		}
	}
}

func TestGenerateErrors(t *testing.T) {
	if _, err := Generate("nope", 1, napkin.SheetVersion); !errors.Is(err, ErrUnknownSkill) {
		t.Errorf("unknown skill: err = %v", err)
	}
	if _, err := Generate("base_n", 1, "1999"); !errors.Is(err, ErrUnknownVersion) {
		t.Errorf("unknown version: err = %v", err)
	}
}

func TestVisualJSON(t *testing.T) {
	tests := []struct {
		v    any
		want string
	}{
		{MeterVisual{Value: 3500, Warn: 1e4, Max: 2e4, Unit: napkin.UnitRate, Label: "writes vs one primary"},
			`{"label":"writes vs one primary","max":20000,"type":"meter","unit":"rate","value":3500,"warn":10000}`},
		{StackVisual{Hops: []TimedHop{{"commit", 10, IconDatabase}}, Target: 50},
			`{"hops":[{"label":"commit","ms":10,"icon":"database"}],"target":50,"type":"stack"}`},
		{StackVisual{Hops: []TimedHop{{"cache read", 1, IconCache}}},
			`{"hops":[{"label":"cache read","ms":1,"icon":"cache"}],"type":"stack"}`},
		{FanVisual{Shards: 12, Latency: 8, Parallel: true}, `{"latency":8,"parallel":true,"shards":12,"type":"fan"}`},
		{NodesVisual{Count: 6, Icon: IconCache, Label: "cache nodes at 100k ops/s"},
			`{"count":6,"icon":"cache","label":"cache nodes at 100k ops/s","type":"nodes"}`},
		{DuelVisual{Constraints: []Constraint{{"memory", 1, IconCache}, {"ops/s", 9, IconRate}}},
			`{"constraints":[{"label":"memory","nodes":1,"icon":"cache"},{"label":"ops/s","nodes":9,"icon":"rate"}],"type":"duel"}`},
		{CharsVisual{Length: 7, Base: 62}, `{"base":62,"length":7,"type":"chars"}`},
		{PipeVisual{Gbps: 25, Size: 1e6}, `{"gbps":25,"size":1000000,"type":"pipe"}`},
		{RequestPath{Hops: []PathHop{{"read from the cache", IconCache}}},
			`{"hops":[{"label":"read from the cache","icon":"cache"}],"type":"path"}`},
		{ScaleVisual{Value: 1400, Truth: 1157, Full: 1.3, Zero: 10, Unit: napkin.UnitRate},
			`{"full":1.3,"truth":1157,"type":"scale","unit":"rate","value":1400,"zero":10}`},
	}
	for _, tt := range tests {
		got, err := json.Marshal(tt.v)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tt.want {
			t.Errorf("%T:\n got %s\nwant %s", tt.v, got, tt.want)
		}
	}
}

func TestStepScale(t *testing.T) {
	st := Number(Step{Unit: napkin.UnitRate, Answer: 1157})
	v, ok := st.Scale(1400)
	if !ok || v != (ScaleVisual{Value: 1400, Truth: 1157, Full: napkin.DefaultFull, Zero: napkin.DefaultZero, Unit: napkin.UnitRate}) {
		t.Errorf("Scale = %+v, %v", v, ok)
	}
	if _, ok := Int(Step{Int: napkin.IntAnswer{Answer: 7, Exact: true}}).Scale(7); ok {
		t.Error("an int step has no log scale")
	}
}

func TestKnownStep(t *testing.T) {
	// One seed pinned in full, so an accidental change to a generator's wording or math shows up.
	st, err := Generate("nic", 7, napkin.SheetVersion)
	if err != nil {
		t.Fatal(err)
	}
	want := Step{
		Skill:    "nic",
		Kind:     KindNumber,
		Prompt:   "One server has a **50 Gbps** NIC. Responses average **1 MB**. Max responses/s on bandwidth alone?",
		Hint:     "responses per second",
		Unit:     napkin.UnitRate,
		Answer:   6250,
		Full:     napkin.DefaultFull,
		Zero:     napkin.DefaultZero,
		Visuals:  []Visual{PipeVisual{Gbps: 50, Size: 1e6}},
		Solution: []string{"50 Gbps ÷ 8 = 6.25 GB/s", "÷ 1 MB = 6.25k/s"},
		Know:     []string{KnowBits, KnowNIC},
	}
	if !reflect.DeepEqual(st, want) {
		t.Errorf("nic seed 7:\n got %+v\nwant %+v", st, want)
	}
}

func TestExactIntRange(t *testing.T) {
	st := Int(Step{Int: napkin.IntAnswer{Answer: 7, Exact: true}})
	if lo, hi, ok := st.Accepted(); !ok || lo != 7 || hi != 7 {
		t.Errorf("Accepted = %v, %v, %v; want 7, 7, true", lo, hi, ok)
	}
	if _, _, ok := Choice(NewRand(1), Step{}).Accepted(); ok {
		t.Error("a choice step has no accepted range")
	}
}
