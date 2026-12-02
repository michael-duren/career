package skills

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

var update = flag.Bool("update", false, "rewrite testdata/steps.json from the generators")

var goldenPath = filepath.Join("testdata", "steps.json")

// goldenSeeds are the seeds pinned for every skill.
var goldenSeeds = []uint64{1, 2, 3}

// goldenStep is one pinned step: everything a stored round would regenerate.
type goldenStep struct {
	Skill    string     `json:"skill"`
	Seed     uint64     `json:"seed"`
	Version  string     `json:"version"`
	Accepted []float64  `json:"accepted"`
	Step     goldenBody `json:"step"`
}

// goldenBody is Step with JSON names, so the file reads as data rather than Go field names.
type goldenBody struct {
	Kind     Kind           `json:"kind"`
	Prompt   string         `json:"prompt"`
	Hint     string         `json:"hint"`
	Unit     napkin.Unit    `json:"unit"`
	Answer   float64        `json:"answer"`
	Full     float64        `json:"full"`
	Zero     float64        `json:"zero"`
	Int      goldenInt      `json:"int"`
	Options  []goldenOption `json:"options"`
	Path     *RequestPath   `json:"path"`
	Visuals  []Visual       `json:"visuals"`
	Solution []string       `json:"solution"`
	Know     []string       `json:"know"`
}

type goldenInt struct {
	Answer int  `json:"answer"`
	Exact  bool `json:"exact"`
	Lo     int  `json:"lo"`
	Hi     int  `json:"hi"`
}

type goldenOption struct {
	Label   string `json:"label"`
	Correct bool   `json:"correct"`
	Note    string `json:"note"`
}

func generateGolden(t *testing.T) []goldenStep {
	t.Helper()
	out := make([]goldenStep, 0, len(registry)*len(goldenSeeds))
	for _, s := range Skills() {
		for _, seed := range goldenSeeds {
			st, err := Generate(s.ID, seed, napkin.SheetV1)
			if err != nil {
				t.Fatal(err)
			}
			opts := make([]goldenOption, len(st.Options))
			for i, o := range st.Options {
				opts[i] = goldenOption(o)
			}
			g := goldenStep{Skill: s.ID, Seed: seed, Version: napkin.SheetV1, Step: goldenBody{
				Kind: st.Kind, Prompt: st.Prompt, Hint: st.Hint, Unit: st.Unit,
				Answer: st.Answer, Full: st.Full, Zero: st.Zero, Int: goldenInt(st.Int), Options: opts,
				Path: st.Path, Visuals: st.Visuals, Solution: st.Solution, Know: st.Know,
			}}
			if lo, hi, ok := st.Accepted(); ok {
				g.Accepted = []float64{lo, hi}
			}
			out = append(out, g)
		}
	}
	return out
}

// TestGoldenSteps pins whole generated steps across processes and Go releases: a change in draw
// order, a formula or the standard library's PCG or Shuffle would change every stored seed's
// question. The file pins napkin.SheetV1, the version every skill generator still serves. A change
// to a generator needs a new sheet version that keeps the old generator for the old versions, as
// the leaderboard scenario does, and its own golden file.
func TestGoldenSteps(t *testing.T) {
	got := generateGolden(t)
	if *update {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(goldenPath, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}

	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	var want []any
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	// Compare decoded values: the visuals are interfaces, so both sides go through the wire form.
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var have []any
	if err = json.Unmarshal(encoded, &have); err != nil {
		t.Fatal(err)
	}
	if len(have) != len(want) {
		t.Fatalf("got %d golden steps; want %d", len(have), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(have[i], want[i]) {
			t.Errorf("step %d differs from %s\n got %v\nwant %v", i, goldenPath, have[i], want[i])
		}
	}
}
