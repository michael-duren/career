package scenarios

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

var update = flag.Bool("update", false, "rewrite testdata/<version>/<scenario>.json from the templates")

// goldenVersions are the sheet versions whose rounds are pinned: every version stored rounds may
// carry.
var goldenVersions = []string{napkin.SheetV1, napkin.SheetV2}

// goldenPath is the file that pins one scenario's round under one sheet version.
func goldenPath(version, id string) string { return filepath.Join("testdata", version, id+".json") }

const goldenSeed = 1

type goldenRound struct {
	Scenario string         `json:"scenario"`
	Seed     uint64         `json:"seed"`
	Version  string         `json:"version"`
	Facts    []Fact         `json:"facts"`
	Steps    []goldenStep   `json:"steps"`
	Sketch   Sketch         `json:"sketch"`
	Design   DesignQuestion `json:"design"`
}

// goldenStep is skills.Step with JSON names, so the file reads as data rather than Go field names.
type goldenStep struct {
	Skill    string              `json:"skill"`
	Kind     skills.Kind         `json:"kind"`
	Prompt   string              `json:"prompt"`
	Hint     string              `json:"hint"`
	Unit     napkin.Unit         `json:"unit"`
	Answer   float64             `json:"answer"`
	Full     float64             `json:"full"`
	Zero     float64             `json:"zero"`
	Int      goldenInt           `json:"int"`
	Accepted []float64           `json:"accepted"`
	Options  []goldenOption      `json:"options"`
	Path     *skills.RequestPath `json:"path"`
	Visuals  []skills.Visual     `json:"visuals"`
	Solution []string            `json:"solution"`
	Know     []string            `json:"know"`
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

func generateGolden(t *testing.T, version, id string) goldenRound {
	t.Helper()
	rd, err := Generate(id, goldenSeed, version)
	if err != nil {
		t.Fatal(err)
	}
	steps := make([]goldenStep, len(rd.Steps))
	for i, st := range rd.Steps {
		opts := make([]goldenOption, len(st.Options))
		for j, o := range st.Options {
			opts[j] = goldenOption(o)
		}
		steps[i] = goldenStep{
			Skill: st.Skill, Kind: st.Kind, Prompt: st.Prompt, Hint: st.Hint, Unit: st.Unit,
			Answer: st.Answer, Full: st.Full, Zero: st.Zero, Int: goldenInt(st.Int), Options: opts,
			Path: st.Path, Visuals: st.Visuals, Solution: st.Solution, Know: st.Know,
		}
		if lo, hi, ok := st.Accepted(); ok {
			steps[i].Accepted = []float64{lo, hi}
		}
	}
	return goldenRound{
		Scenario: id, Seed: goldenSeed, Version: version,
		Facts: rd.Facts, Steps: steps, Sketch: rd.Sketch, Design: rd.Design,
	}
}

// TestGoldenRound pins one whole round per scenario and sheet version across processes and Go
// releases: a change in draw order, a formula, the wording or the standard library's PCG or Shuffle
// would change every stored seed's round. An intended change needs a new sheet version that keeps
// the old generator; add the version to goldenVersions, run
// `go test ./internal/napkin/scenarios -run TestGoldenRound -update`, and check that the diff only
// adds the new version's files.
func TestGoldenRound(t *testing.T) {
	for _, v := range goldenVersions {
		for _, s := range Scenarios() {
			t.Run(v+"/"+s.ID, func(t *testing.T) { checkGolden(t, v, s.ID) })
		}
	}
}

func checkGolden(t *testing.T, version, id string) {
	t.Helper()
	got := generateGolden(t, version, id)
	path := goldenPath(version, id)
	if *update {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	var want map[string]any
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	// Compare decoded values: the visuals are interfaces, so both sides go through the wire form.
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var have map[string]any
	if err = json.Unmarshal(encoded, &have); err != nil {
		t.Fatal(err)
	}
	for k := range want {
		if !reflect.DeepEqual(have[k], want[k]) {
			t.Errorf("%q differs from %s\n got %v\nwant %v", k, path, have[k], want[k])
		}
	}
	if len(have) != len(want) {
		t.Errorf("got %d top-level fields; want %d", len(have), len(want))
	}
}
