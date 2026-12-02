package server

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/grader"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

var updateNapkinResponses = flag.Bool("update", false, "rewrite testdata/napkin_responses.json from the API")

// napkinResponsesPath holds real API responses. The play page's Vitest suite
// (src/lib/napkin/responses.test.ts) checks each one against its zod schemas, so a change to a
// response shape fails one side or the other.
var napkinResponsesPath = filepath.Join("testdata", "napkin_responses.json")

// napkinFixtureSeed seeds the rounds whose content the fixture pins.
const napkinFixtureSeed = 7

// Responses from POST /rounds use a random seed: only their key paths are compared. The rest come
// from seeded rounds and are compared whole.
var napkinRandomResponses = []string{"startDrill", "startScenario"}

// TestNapkinResponsesFixture records the responses the play page reads.
func TestNapkinResponsesFixture(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()
	got := map[string]any{}
	record := func(name string, w []byte) {
		var v any
		mustUnmarshal(t, w, &v)
		got[name] = normalizeNapkinResponse(v, true)
	}

	w := c.post("/api/napkin/rounds", map[string]string{"kind": "drill", "template": "tier:1"})
	c.want(w, 201, nil)
	record("startDrill", w.Body.Bytes())
	w = c.post("/api/napkin/rounds", map[string]string{"kind": "scenario", "template": "shortener"})
	c.want(w, 201, nil)
	record("startScenario", w.Body.Bytes())

	scenario := seedNapkinRound(ctx, t, db, play.KindScenario, "shortener")
	w = c.get("/api/napkin/rounds/current")
	c.want(w, 200, nil)
	record("current", w.Body.Bytes())
	var current struct {
		Round napkinView `json:"round"`
	}
	mustUnmarshal(t, w.Body.Bytes(), &current)
	if current.Round.ID != scenario {
		t.Fatalf("current round %d, want the seeded round %d", current.Round.ID, scenario)
	}
	answers := playNapkinRound(t, c, current.Round)
	record("answer", answers[0])
	record("finished", answers[len(answers)-1])
	var finished struct {
		Reveal napkinReveal `json:"reveal"`
	}
	mustUnmarshal(t, answers[len(answers)-1], &finished)
	design := finished.Reveal.Design
	if design == nil || len(design.Points) < 2 || len(design.Flags) == 0 {
		t.Fatalf("finished scenario has no design rubric: %+v", design)
	}
	w = c.post(stepURL(scenario, current.Round.StepCount-1)+"/ticks", map[string]any{
		"points": []string{design.Points[0].ID, design.Points[1].ID}, "flags": []string{design.Flags[0].ID}, "save": true,
	})
	c.want(w, 200, nil)
	record("ticks", w.Body.Bytes())
	w = c.get(fmt.Sprintf("/api/napkin/rounds/%d", scenario))
	c.want(w, 200, nil)
	record("scenarioRound", w.Body.Bytes())

	drill := seedNapkinRound(ctx, t, db, play.KindDrill, "tier:1")
	var drillView napkinView
	c.want(c.get(fmt.Sprintf("/api/napkin/rounds/%d", drill)), 200, &drillView)
	playNapkinRound(t, c, drillView)
	w = c.get(fmt.Sprintf("/api/napkin/rounds/%d", drill))
	c.want(w, 200, nil)
	record("drillRound", w.Body.Bytes())

	w = c.get("/api/napkin/history")
	c.want(w, 200, nil)
	record("history", w.Body.Bytes())

	w = c.get("/api/napkin/summary")
	c.want(w, 200, nil)
	record("progress", w.Body.Bytes())
	w = c.get("/api/napkin/numbers")
	c.want(w, 200, nil)
	record("numbers", w.Body.Bytes())
	recordNapkinGrading(ctx, t, db, record)
	recordNapkinDictation(t, record)

	if *updateNapkinResponses {
		data, err := json.MarshalIndent(got, "", "  ")
		noErr(t, err)
		noErr(t, os.WriteFile(napkinResponsesPath, append(data, '\n'), 0o644))
		return
	}
	raw, err := os.ReadFile(napkinResponsesPath)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/server -run TestNapkinResponsesFixture -update)", err)
	}
	var want map[string]any
	mustUnmarshal(t, raw, &want)
	for name, value := range got {
		if slices.Contains(napkinRandomResponses, name) {
			if g, w := keyPaths(value, ""), keyPaths(want[name], ""); !slices.Equal(g, w) {
				t.Errorf("%s key paths changed (rerun with -update):\n got %v\nwant %v", name, g, w)
			}
			continue
		}
		if !reflect.DeepEqual(value, want[name]) {
			t.Errorf("%s differs from %s (rerun with -update)", name, napkinResponsesPath)
		}
	}
	if len(want) != len(got) {
		t.Errorf("fixture has %d responses, the test records %d (rerun with -update)", len(want), len(got))
	}
}

// recordNapkinGrading records a design step while Claude grades it, once graded, and once grading
// gave up, and the settings panel's grading section, from a server with a key and a fake API.
func recordNapkinGrading(ctx context.Context, t *testing.T, db *database.Store, record func(string, []byte)) {
	t.Helper()
	g := newNapkinGrading(t, db, func(*config.Config) {})
	designStep := func(template, text string) (int64, int) {
		id := seedNapkinRound(ctx, t, db, play.KindScenario, template)
		var v napkinView
		g.want(g.get(fmt.Sprintf("/api/napkin/rounds/%d", id)), 200, &v)
		n := skipToDesign(g.napkinClient, v)
		g.want(g.post(stepURL(id, n), map[string]any{"raw": text}), 200, nil)
		return id, n
	}
	id, n := designStep("shortener", gradedAnswer)
	g.want(g.post(stepURL(id, n)+"/ticks", map[string]any{"points": []string{"read_path", "regional_caches"}, "flags": []string{}}), 200, nil)
	w := g.get(stepURL(id, n))
	g.want(w, 200, nil)
	record("pending", w.Body.Bytes())
	g.step()
	w = g.get(stepURL(id, n))
	g.want(w, 200, nil)
	record("graded", w.Body.Bytes())

	id, n = designStep("chat", "Partition messages by conversation id.")
	g.api.Reply(500, `{"type":"error","error":{"type":"api_error","message":"busy"}}`)
	for try := 1; try <= grader.MaxTries; try++ {
		g.step()
		g.clock.t = g.clock.t.Add(grader.Backoff(try))
	}
	w = g.get(stepURL(id, n))
	g.want(w, 200, nil)
	record("failed", w.Body.Bytes())
	w = g.get("/api/napkin/settings")
	g.want(w, 200, nil)
	record("settings", w.Body.Bytes())
}

// recordNapkinDictation records the dictation status and a transcript from a server with transcription
// set up and a fake whisper.
func recordNapkinDictation(t *testing.T, record func(string, []byte)) {
	t.Helper()
	c, _ := newDictationClient(t, &fakeDictationWhisper{status: http.StatusOK, text: "Reads dominate at 100:1, so cache by region."}, true)
	w := c.get("/api/napkin/dictation")
	c.want(w, 200, nil)
	record("dictationStatus", w.Body.Bytes())
	w = c.dictate("audio/webm;codecs=opus", []byte("fake audio"))
	c.want(w, 200, nil)
	record("dictation", w.Body.Bytes())
}

// seedNapkinRound stores a round with napkinFixtureSeed, as POST /rounds would with that seed.
func seedNapkinRound(ctx context.Context, t *testing.T, db *database.Store, kind play.Kind, template string) int64 {
	t.Helper()
	tmpl, err := play.ParseTemplate(string(kind), template)
	noErr(t, err)
	answers, err := db.NapkinAnswers(ctx, nil)
	noErr(t, err)
	round, err := play.Build(tmpl, napkinFixtureSeed, napkin.SheetVersion, play.Compute(answers))
	noErr(t, err)
	saved, err := db.CreateNapkinRound(ctx, string(kind), template, napkinFixtureSeed, napkin.SheetVersion, len(round.Steps), time.Now())
	noErr(t, err)
	return saved.ID
}

// fixtureAnswer is a valid answer for a question of each kind and unit.
func fixtureAnswer(q play.Question) map[string]any {
	switch {
	case q.Kind == play.KindDesign:
		return map[string]any{"raw": "Reads dominate: cache by region; writes fit one primary."}
	case len(q.Options) > 0:
		return map[string]any{"option": 0}
	case q.Unit != nil && *q.Unit == napkin.UnitBytes:
		return map[string]any{"raw": "400 GB"}
	case q.Unit != nil && *q.Unit == napkin.UnitBitrate:
		return map[string]any{"raw": "1.4 Gbps"}
	case q.Unit != nil && *q.Unit == napkin.UnitMs:
		return map[string]any{"raw": "25 ms"}
	default:
		return map[string]any{"raw": "7"}
	}
}

// playNapkinRound answers every step of v in order and returns each answer response.
func playNapkinRound(t *testing.T, c *napkinClient, v napkinView) [][]byte {
	t.Helper()
	var out [][]byte
	q := v.Steps[len(v.Steps)-1].Question
	for n := len(v.Steps) - 1; n < v.StepCount; n++ {
		w := c.post(stepURL(v.ID, n), fixtureAnswer(q))
		var answer struct {
			Next *play.Question `json:"next"`
		}
		c.want(w, 200, &answer)
		out = append(out, w.Body.Bytes())
		if answer.Next != nil {
			q = *answer.Next
		}
	}
	return out
}

// normalizeNapkinResponse replaces the values that change from run to run: round ids and times.
func normalizeNapkinResponse(v any, top bool) any {
	switch x := v.(type) {
	case map[string]any:
		for k, value := range x {
			switch {
			case k == "startedAt", k == "finishedAt" && value != nil:
				x[k] = "2026-11-18T10:30:00Z"
			case k == "id" && top:
				x[k] = 1.0
			case k == "round":
				x[k] = normalizeNapkinResponse(value, true)
			default:
				x[k] = normalizeNapkinResponse(value, false)
			}
		}
	case []any:
		for i, value := range x {
			x[i] = normalizeNapkinResponse(value, false)
		}
	}
	return v
}

// keyPaths lists every object key path in v ("steps[].question.kind"), sorted and unique.
func keyPaths(v any, prefix string) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, value := range x {
			path := strings.TrimPrefix(prefix+"."+k, ".")
			out = append(out, path)
			out = append(out, keyPaths(value, path)...)
		}
	case []any:
		for _, value := range x {
			out = append(out, keyPaths(value, prefix+"[]")...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
