package scenarios

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

const seedsPerScenario = 1000

// unfilled is text a template leaves behind when a value is missing or a format verb is wrong.
var unfilled = []string{"%!", "NaN", "Inf", "<nil>", "undefined", "{", "}", "<b>", "</b>", "${"}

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

// knowExempt are scenario steps that cite no number to know: dividing by a ping interval or a
// refresh period needs none, as in the prototype.
var knowExempt = map[string]bool{"rides per_sec": true, "leaderboard per_sec": true}

// checkStep runs the skills' per-step checks (internal/napkin/skills TestGeneratorsOverSeeds).
func checkStep(t *testing.T, scenario, where string, st skills.Step) {
	t.Helper()
	if _, ok := skills.Lookup(st.Skill); !ok {
		t.Errorf("%s: skill %q is not a skill id", where, st.Skill)
	}
	checkText(t, where+" prompt", st.Prompt)
	if len(st.Solution) == 0 {
		t.Errorf("%s: needs solution lines", where)
	}
	if len(st.Know) == 0 && !knowExempt[scenario+" "+st.Skill] {
		t.Errorf("%s: needs numbers to know", where)
	}
	for _, l := range st.Solution {
		checkText(t, where+" solution", l)
	}
	for _, k := range st.Know {
		checkText(t, where+" know", k)
	}

	switch st.Kind {
	case skills.KindNumber, skills.KindInt:
		checkText(t, where+" hint", st.Hint)
		truth := st.Truth()
		if !positive(truth) {
			t.Errorf("%s: answer %v is not finite and positive", where, truth)
		}
		lo, hi, ok := st.Accepted()
		if !ok || truth < lo || truth > hi {
			t.Errorf("%s: accepted range [%v, %v] does not contain %v", where, lo, hi, truth)
		}
		if st.Kind == skills.KindNumber {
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
	case skills.KindChoice:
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

func checkVisual(t *testing.T, where string, v skills.Visual) {
	t.Helper()
	switch v := v.(type) {
	case skills.MeterVisual:
		checkText(t, where+" meter", v.Label)
		if !positive(v.Value) || !positive(v.Warn) || v.Max < v.Warn {
			t.Errorf("%s: bad meter %+v", where, v)
		}
	case skills.StackVisual:
		if len(v.Hops) == 0 {
			t.Errorf("%s: empty stack", where)
		}
		for _, h := range v.Hops {
			checkText(t, where+" stack", h.Label)
			if !positive(h.Ms) || h.Icon == "" {
				t.Errorf("%s: bad hop %+v", where, h)
			}
		}
	case skills.NodesVisual:
		checkText(t, where+" nodes", v.Label)
		if v.Count < 1 || v.Icon == "" {
			t.Errorf("%s: bad nodes %+v", where, v)
		}
	case skills.CharsVisual:
		if v.Length < 1 || v.Base < 2 || v.Base > 62 {
			t.Errorf("%s: bad chars %+v", where, v)
		}
	case skills.DuelVisual:
		if len(v.Constraints) < 2 {
			t.Errorf("%s: duel needs two constraints", where)
		}
		for _, c := range v.Constraints {
			if c.Nodes < 1 || c.Icon == "" {
				t.Errorf("%s: bad constraint %+v", where, c)
			}
		}
	default:
		t.Errorf("%s: unexpected visual %T", where, v)
	}
}

func checkRound(t *testing.T, id, where string, rd Round) {
	t.Helper()
	if len(rd.Facts) == 0 {
		t.Errorf("%s: no facts", where)
	}
	for _, f := range rd.Facts {
		checkText(t, where+" fact label", f.Label)
		checkText(t, where+" fact value", f.Value)
		if f.Icon == "" {
			t.Errorf("%s: fact %q has no icon", where, f.Label)
		}
	}
	if len(rd.Steps) == 0 {
		t.Errorf("%s: no steps", where)
	}
	for i, st := range rd.Steps {
		checkStep(t, id, fmt.Sprintf("%s step %d (%s)", where, i, st.Skill), st)
	}
	if len(rd.Sketch.Components) == 0 {
		t.Errorf("%s: empty capacity sketch", where)
	}
	for _, c := range rd.Sketch.Components {
		checkText(t, where+" sketch name", c.Name)
		checkText(t, where+" sketch count", c.Count)
		checkText(t, where+" sketch reason", c.Reason)
		if c.Icon == "" {
			t.Errorf("%s: sketch %q has no icon", where, c.Name)
		}
	}
	checkDesign(t, where+" design", rd.Design)
}

func checkDesign(t *testing.T, where string, d DesignQuestion) {
	t.Helper()
	checkText(t, where+" prompt", d.Prompt)
	if !strings.HasSuffix(d.Prompt, promptTail) {
		t.Errorf("%s: prompt does not end with the standard question: %q", where, d.Prompt)
	}
	checkText(t, where+" model answer", d.Model)
	checkText(t, where+" follow-up", d.FollowUp)
	if strings.Contains(d.Model, "**") || strings.Contains(d.FollowUp, "**") {
		t.Errorf("%s: model answer and follow-up carry no emphasis", where)
	}
	if len(d.Context) == 0 {
		t.Errorf("%s: no context values for the grader", where)
	}
	for _, c := range d.Context {
		checkText(t, where+" context label", c.Label)
		checkText(t, where+" context value", c.Value)
	}
	if n := len(d.Points); n < 4 || n > 7 {
		t.Errorf("%s: %d key points; want 4–7", where, n)
	}
	sum := 0
	ids := map[string]bool{}
	for _, p := range d.Points {
		checkText(t, where+" key point", p.Text)
		if p.ID == "" || ids[p.ID] {
			t.Errorf("%s: key point id %q is empty or repeated", where, p.ID)
		}
		ids[p.ID] = true
		if !slices.Contains(Concepts(), p.Concept) {
			t.Errorf("%s: key point %q has unknown concept %q", where, p.ID, p.Concept)
		}
		if p.Weight <= 0 {
			t.Errorf("%s: key point %q has weight %d", where, p.ID, p.Weight)
		}
		sum += p.Weight
	}
	if sum != 100 {
		t.Errorf("%s: weights sum to %d; want 100", where, sum)
	}
	if len(d.Flags) == 0 {
		t.Errorf("%s: no red flags", where)
	}
	flags := map[string]bool{}
	for _, f := range d.Flags {
		checkText(t, where+" red flag", f.Text)
		if f.ID == "" || flags[f.ID] {
			t.Errorf("%s: red flag id %q is empty or repeated", where, f.ID)
		}
		flags[f.ID] = true
	}
}

func TestRegistryMatchesSpec(t *testing.T) {
	got := make([]string, 0, len(registry))
	for _, s := range Scenarios() {
		got = append(got, s.ID)
		if s.Name == "" || s.Sub == "" {
			t.Errorf("%s: needs a name and a description", s.ID)
		}
	}
	if want := []string{"shortener", "chat", "rides", "leaderboard"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("scenarios = %v; want %v", got, want)
	}
}

func TestScenariosOverSeeds(t *testing.T) {
	for _, v := range goldenVersions {
		for _, s := range Scenarios() {
			t.Run(v+"/"+s.ID, func(t *testing.T) {
				for seed := range uint64(seedsPerScenario) {
					rd, err := Generate(s.ID, seed, v)
					if err != nil {
						t.Fatal(err)
					}
					checkRound(t, s.ID, fmt.Sprintf("%s %s seed %d", v, s.ID, seed), rd)
					if t.Failed() {
						return
					}
				}
			})
		}
	}
}

// opsAnswer is the bottleneck option for operations per second.
const opsAnswer = "Operations per second"

// bottleneckAnswer is the correct option of a round's bottleneck step, or "" without one.
func bottleneckAnswer(t *testing.T, rd Round) string {
	t.Helper()
	for _, st := range rd.Steps {
		if st.Skill != "bottleneck" {
			continue
		}
		for _, o := range st.Options {
			if o.Correct {
				return o.Label
			}
		}
	}
	return ""
}

func TestLeaderboardBottleneck(t *testing.T) {
	answers := func(version string) map[string]int {
		got := map[string]int{}
		for seed := range uint64(seedsPerScenario) {
			rd, err := Generate("leaderboard", seed, version)
			if err != nil {
				t.Fatal(err)
			}
			got[bottleneckAnswer(t, rd)]++
		}
		return got
	}
	// SheetV1 is kept as the prototype drew it: stored rounds must rebuild with ops as the answer.
	if v1 := answers(napkin.SheetV1); v1["Memory"] != 0 || v1[opsAnswer] != seedsPerScenario {
		t.Errorf("sheet %s answers = %v; want ops for every seed", napkin.SheetV1, v1)
	}
	v2 := answers(napkin.SheetV2)
	if v2["Memory"] == 0 || v2[opsAnswer] == 0 {
		t.Errorf("sheet %s answers = %v; want both memory and ops", napkin.SheetV2, v2)
	}
}

func TestLeaderboardMemoryRound(t *testing.T) {
	// The whole round, not only the bottleneck step, must say memory set the count.
	var rd Round
	found := false
	for seed := range uint64(seedsPerScenario) {
		var err error
		if rd, err = Generate("leaderboard", seed, napkin.SheetV2); err != nil {
			t.Fatal(err)
		}
		if bottleneckAnswer(t, rd) == "Memory" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no seed of sheet %s makes memory the bottleneck", napkin.SheetV2)
	}
	if c := rd.Sketch.Components[0]; c.Name != "Cache" || c.Reason != "memory" {
		t.Errorf("sketch cache = %+v; want set by memory", c)
	}
	if !strings.HasPrefix(rd.Design.Model, "Memory decides the node count") {
		t.Errorf("model answer credits the wrong constraint: %q", rd.Design.Model)
	}
	for _, p := range rd.Design.Points {
		if strings.Contains(p.Text, "Reads dominate") {
			t.Errorf("key point %q says reads dominate", p.ID)
		}
	}
}

func TestVersionsShareUnchangedScenarios(t *testing.T) {
	// Only the leaderboard changed in SheetV2; the others serve both versions from one build.
	for _, s := range Scenarios() {
		if s.ID == "leaderboard" {
			continue
		}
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

func TestStepSkills(t *testing.T) {
	// The prototype's chain of skills per scenario: what each one teaches.
	want := map[string][]string{
		"shortener":   {"peak_rate", "read_rate", "db_writes", "base_n", "cache_nodes", "db_reads", "app_servers", "path_latency"},
		"chat":        {"concurrency", "ws_servers", "peak_rate", "db_writes", "brokers", "path_latency", "budget"},
		"rides":       {"per_sec", "db_writes", "size_total", "cache_nodes", "bottleneck", "bandwidth"},
		"leaderboard": {"size_total", "cache_fit", "per_sec", "cache_nodes", "bottleneck"},
	}
	for _, s := range Scenarios() {
		rd, err := Generate(s.ID, 1, napkin.SheetVersion)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(rd.Steps))
		for _, st := range rd.Steps {
			got = append(got, st.Skill)
		}
		if !reflect.DeepEqual(got, want[s.ID]) {
			t.Errorf("%s steps = %v; want %v", s.ID, got, want[s.ID])
		}
	}
}

func TestSeedDeterminism(t *testing.T) {
	for _, s := range Scenarios() {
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

func TestSeedsVary(t *testing.T) {
	for _, s := range Scenarios() {
		models := map[string]bool{}
		for seed := range uint64(50) {
			rd, err := Generate(s.ID, seed, napkin.SheetVersion)
			if err != nil {
				t.Fatal(err)
			}
			models[rd.Design.Model] = true
		}
		if len(models) < 2 {
			t.Errorf("%s: 50 seeds gave one round", s.ID)
		}
	}
}

func TestGenerateErrors(t *testing.T) {
	if _, err := Generate("nope", 1, napkin.SheetVersion); !errors.Is(err, ErrUnknownScenario) {
		t.Errorf("unknown scenario: err = %v", err)
	}
	if _, err := Generate("chat", 1, "1999"); !errors.Is(err, skills.ErrUnknownVersion) {
		t.Errorf("unknown version: err = %v", err)
	}
}

func TestSketchJSON(t *testing.T) {
	// The shape of CapacitySketch in src/lib/napkin/visuals.ts.
	got, err := json.Marshal(Sketch{Components: []SketchComponent{{"Cache", "4 nodes", "ops/s, not memory", skills.IconCache}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"sketch","components":[{"name":"Cache","count":"4 nodes","reason":"ops/s, not memory","icon":"cache"}]}`
	if string(got) != want {
		t.Errorf("sketch JSON:\n got %s\nwant %s", got, want)
	}
}
