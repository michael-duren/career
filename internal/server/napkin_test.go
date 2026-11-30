package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/modules"
	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// napkinView, napkinStep and napkinReveal decode the API's round views; visuals are interfaces
// on the server, so they stay raw here.
type napkinView struct {
	ID         int64              `json:"id"`
	Title      string             `json:"title"`
	StepCount  int                `json:"stepCount"`
	FinishedAt *string            `json:"finishedAt"`
	Scenario   *play.ScenarioInfo `json:"scenario"`
	Facts      []json.RawMessage  `json:"facts"`
	Steps      []napkinStep       `json:"steps"`
	Summary    *play.RoundSummary `json:"summary"`
}

type napkinStep struct {
	Question play.Question `json:"question"`
	Reveal   *napkinReveal `json:"reveal"`
}

type napkinReveal struct {
	Score    *int               `json:"score"`
	OpenBook bool               `json:"openBook"`
	Solution []string           `json:"solution"`
	Visuals  []json.RawMessage  `json:"visuals"`
	Design   *play.DesignReveal `json:"design"`
}

var napkinHeaders = map[string]string{"Origin": testOrigin, "Content-Type": "application/json"}

type napkinClient struct {
	t *testing.T
	h *oauthHarness
}

func newNapkinClient(t *testing.T) (*napkinClient, *database.Store) {
	t.Helper()
	db := testDB(t)
	return &napkinClient{t: t, h: newOAuthHarness(t, db)}, db
}

func (c *napkinClient) get(path string) *httptest.ResponseRecorder {
	return c.h.do("GET", path, "", nil, true)
}

func (c *napkinClient) post(path string, body any) *httptest.ResponseRecorder {
	return c.h.do("POST", path, string(mustJSON(c.t, body)), napkinHeaders, true)
}

// want fails unless w has status code, and decodes its body into out when out is not nil.
func (c *napkinClient) want(w *httptest.ResponseRecorder, code int, out any) {
	c.t.Helper()
	if w.Code != code {
		c.t.Fatalf("status %d, want %d: %s", w.Code, code, w.Body.String())
	}
	if out != nil {
		mustUnmarshal(c.t, w.Body.Bytes(), out)
	}
}

func (c *napkinClient) start(kind, template string) napkinView {
	c.t.Helper()
	var v napkinView
	c.want(c.post("/api/napkin/rounds", map[string]string{"kind": kind, "template": template}), 201, &v)
	return v
}

// stepURL is the path of step n of round id.
func stepURL(id int64, n int) string { return fmt.Sprintf("/api/napkin/rounds/%d/steps/%d", id, n) }

// answerKey lists JSON keys that must not appear before a step is answered.
var answerKey = []string{`"answer"`, `"correct"`, `"note"`, `"solution"`, `"know"`, `"truth"`, `"accepted"`, `"visuals"`, `"model"`, `"points"`, `"flags"`, `"followUp"`, `"context"`, `"reveal":{`}

func noAnswerKey(t *testing.T, body string) {
	t.Helper()
	for _, key := range answerKey {
		if strings.Contains(body, key) {
			t.Fatalf("unanswered round carries %s: %s", key, body)
		}
	}
}

func TestNapkinDrillRound(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()

	var current struct {
		Round *napkinView `json:"round"`
	}
	c.want(c.get("/api/napkin/rounds/current"), 200, &current)
	if current.Round != nil {
		t.Fatal("current round before any")
	}

	w := c.post("/api/napkin/rounds", map[string]string{"kind": "drill", "template": "tier:1"})
	c.want(w, 201, nil)
	noAnswerKey(t, w.Body.String())
	var v napkinView
	mustUnmarshal(t, w.Body.Bytes(), &v)
	if v.Title != "Drill · Tier 1 Units" || v.StepCount != play.DrillLength || len(v.Steps) != 1 || v.Steps[0].Reveal != nil || v.Summary != nil || v.Facts == nil {
		t.Fatalf("new drill: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"facts":[]`) || !strings.Contains(w.Body.String(), `"options":[`) {
		t.Fatalf("empty slices must be []: %s", w.Body.String())
	}
	c.want(c.get("/api/napkin/rounds/current"), 200, &current)
	if current.Round == nil || current.Round.ID != v.ID {
		t.Fatal("current round", current.Round)
	}

	// Answers are never sent before a step is answered, and steps go in order.
	c.want(c.get(stepURL(v.ID, 0)), 409, nil)
	c.want(c.post(stepURL(v.ID, 1), map[string]bool{"skip": true}), 409, nil)
	c.want(c.post(stepURL(v.ID, 8), map[string]bool{"skip": true}), 404, nil)
	c.want(c.post(stepURL(v.ID+99, 0), map[string]bool{"skip": true}), 404, nil)
	c.want(c.get("/api/napkin/rounds/x"), 404, nil)

	saved, err := db.NapkinRound(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	round, err := play.Build(play.Template{Kind: play.KindDrill, Tier: 1}, uint64(saved.Seed), napkin.SheetVersion, play.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range round.Steps {
		if s.Skill != v.Steps[0].Question.Skill && i == 0 {
			t.Fatal("regenerated round differs from the one sent")
		}
		var sub map[string]any
		switch s.Kind {
		case skills.KindChoice:
			sub = map[string]any{"option": slices.IndexFunc(s.Options, func(o napkin.Option) bool { return o.Correct })}
		case skills.KindInt:
			sub = map[string]any{"raw": strconv.Itoa(s.Int.Answer)}
		default:
			sub = map[string]any{"raw": napkin.FormatUnit(s.Answer, s.Unit)}
		}
		sub["openBook"] = i == 0
		if i == 0 && s.Kind != skills.KindChoice {
			c.want(c.post(stepURL(v.ID, 0), map[string]string{"raw": "lots"}), 400, nil)
		}
		var out struct {
			Reveal   napkinReveal       `json:"reveal"`
			Next     *play.Question     `json:"next"`
			Finished bool               `json:"finished"`
			Summary  *play.RoundSummary `json:"summary"`
		}
		c.want(c.post(stepURL(v.ID, i), sub), 200, &out)
		if out.Reveal.Score == nil || *out.Reveal.Score != 100 || out.Reveal.Solution == nil || out.Reveal.Visuals == nil {
			t.Fatalf("step %d reveal: %+v", i, out.Reveal)
		}
		last := i == len(round.Steps)-1
		if last != out.Finished || last != (out.Next == nil) || last != (out.Summary != nil) {
			t.Fatalf("step %d: finished %v next %v", i, out.Finished, out.Next)
		}
		if !last && out.Next.Skill != round.Steps[i+1].Skill {
			t.Fatalf("next question is %s, want %s", out.Next.Skill, round.Steps[i+1].Skill)
		}
		// Each step is answered once.
		c.want(c.post(stepURL(v.ID, i), sub), 409, nil)
		var step napkinStep
		c.want(c.get(stepURL(v.ID, i)), 200, &step)
		if step.Reveal == nil || *step.Reveal.Score != 100 {
			t.Fatalf("step %d read back: %+v", i, step)
		}
	}
	c.want(c.get(fmt.Sprintf("/api/napkin/rounds/%d", v.ID)), 200, &v)
	if v.Summary == nil || *v.Summary.Score != 100 || !v.Summary.OpenBook || v.FinishedAt == nil || len(v.Steps) != play.DrillLength {
		t.Fatalf("replay: %+v", v.Summary)
	}
	c.want(c.get("/api/napkin/rounds/current"), 200, &current)
	if current.Round != nil {
		t.Fatal("finished round still current")
	}

	var history struct {
		Rounds []struct {
			ID       int64  `json:"id"`
			Title    string `json:"title"`
			Score    *int   `json:"score"`
			XP       int    `json:"xp"`
			OpenBook bool   `json:"openBook"`
		} `json:"rounds"`
		NextOffset *int `json:"nextOffset"`
	}
	c.want(c.get("/api/napkin/history"), 200, &history)
	if len(history.Rounds) != 1 || history.Rounds[0].ID != v.ID || *history.Rounds[0].Score != 100 || history.Rounds[0].XP != 78 || !history.Rounds[0].OpenBook || history.NextOffset != nil {
		t.Fatalf("history: %+v", history)
	}
	c.want(c.get("/api/napkin/history?limit=0"), 400, nil)

	var summary play.Summary
	c.want(c.get("/api/napkin/summary"), 200, &summary)
	if summary.XP != 78 || summary.Answered != 8 || *summary.Accuracy != 100 || summary.HighestTier != 2 || !summary.Ladder[1].Open {
		t.Fatalf("summary: %+v", summary)
	}
}

func TestNapkinLockedTiers(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()
	for _, tmpl := range []string{"tier:2", "tier:4", "skill:db_writes"} {
		c.want(c.post("/api/napkin/rounds", map[string]string{"kind": "drill", "template": tmpl}), 403, nil)
	}
	c.want(c.post("/api/napkin/rounds", map[string]string{"kind": "drill", "template": "tier:9"}), 400, nil)
	c.want(c.post("/api/napkin/rounds", map[string]string{"kind": "scenario", "template": "nope"}), 400, nil)
	// Scenarios are always allowed, as is a mixed drill (tier 1 only so far).
	c.start("scenario", "leaderboard")
	mixed := c.start("drill", "mixed")
	if mixed.Steps[0].Question.Tier != 1 {
		t.Fatal("mixed drill drew a locked tier")
	}

	// Five tier 1 answers averaging 75 open tier 2.
	r, err := db.CreateNapkinRound(ctx, "drill", "tier:1", 1, napkin.SheetVersion, 5)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		score := 75
		if err = db.SaveNapkinAnswer(ctx, r.ID, i, play.Answer{Skill: "nic", Tier: 1, Score: &score, Source: play.SourceAuto, Status: play.StatusFinal}); err != nil {
			t.Fatal(err)
		}
	}
	c.start("drill", "tier:2")
	c.want(c.post("/api/napkin/rounds", map[string]string{"kind": "drill", "template": "tier:3"}), 403, nil)
}

func TestNapkinScenarioDesignStep(t *testing.T) {
	c, _ := newNapkinClient(t)
	v := c.start("scenario", "shortener")
	if v.Scenario == nil || v.Scenario.ID != "shortener" || len(v.Facts) == 0 {
		t.Fatalf("scenario view: %+v", v)
	}
	var out struct {
		Next    *play.Question     `json:"next"`
		Summary *play.RoundSummary `json:"summary"`
	}
	n := 0
	for ; n < v.StepCount-1; n++ {
		c.want(c.post(stepURL(v.ID, n), map[string]any{"skip": true}), 200, &out)
	}
	if out.Next == nil || out.Next.Kind != play.KindDesign || out.Next.Design == nil || len(out.Next.Design.Sketch.Components) == 0 {
		t.Fatalf("design question: %+v", out.Next)
	}
	// Ticks need an answered design step, and only a design step takes them.
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"points": []string{"read_path"}}), 409, nil)
	c.want(c.post(stepURL(v.ID, 0)+"/ticks", map[string]any{}), 400, nil)
	c.want(c.post(stepURL(v.ID, n), map[string]any{"raw": "  "}), 400, nil)
	c.want(c.post(stepURL(v.ID, n), map[string]any{"raw": "Reads dominate; cache by region.", "openBook": true}), 200, &out)
	if out.Summary == nil || out.Summary.Sketch == nil || out.Summary.Score != nil || out.Summary.SelfCheck != nil {
		t.Fatalf("summary: %+v", out.Summary)
	}

	var step napkinStep
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"points": []string{"bogus"}}), 400, nil)
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"points": []string{"read_path"}, "flags": []string{}}), 200, &step)
	if d := step.Reveal.Design; d == nil || d.Saved || d.SelfScore != nil || !slices.Equal(d.Ticks.Points, []string{"read_path"}) || d.Status != play.DesignSelf || step.Reveal.OpenBook {
		t.Fatalf("ticks: %+v", step.Reveal.Design)
	}
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"points": []string{"read_path", "one_primary"}, "flags": []string{"write_queue"}, "save": true}), 200, &step)
	if d := step.Reveal.Design; !d.Saved || d.SelfScore == nil || *d.SelfScore != 35 {
		t.Fatalf("saved self-check: %+v", d)
	}
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"save": true}), 409, nil)

	var replay napkinView
	c.want(c.get(fmt.Sprintf("/api/napkin/rounds/%d", v.ID)), 200, &replay)
	if replay.Summary == nil || replay.Summary.SelfCheck == nil || *replay.Summary.SelfCheck != 35 {
		t.Fatalf("replay summary: %+v", replay.Summary)
	}
	// Self-checks and skips do not count toward progress.
	var summary play.Summary
	c.want(c.get("/api/napkin/summary"), 200, &summary)
	if summary.Answered != 0 || summary.XP != 0 || summary.Accuracy != nil {
		t.Fatalf("summary: %+v", summary)
	}
}

func TestNapkinNumbers(t *testing.T) {
	c, _ := newNapkinClient(t)
	w := c.get("/api/napkin/numbers")
	var sheet struct {
		Version string `json:"version"`
		Groups  []struct {
			Name string `json:"name"`
			Icon string `json:"icon"`
			Rows []struct {
				Label string `json:"label"`
			} `json:"rows"`
		} `json:"groups"`
	}
	c.want(w, 200, &sheet)
	if sheet.Version != napkin.SheetVersion || len(sheet.Groups) != 6 || sheet.Groups[3].Icon != "database" || len(sheet.Groups[0].Rows) == 0 {
		t.Fatalf("sheet: %s", w.Body.String())
	}
}

func TestNapkinModuleOff(t *testing.T) {
	c, db := newNapkinClient(t)
	v := c.start("drill", "tier:1")
	paths := []string{"/napkin", "/api/napkin/summary", "/api/napkin/numbers", "/api/napkin/history", "/api/napkin/rounds/current", fmt.Sprintf("/api/napkin/rounds/%d", v.ID)}
	if _, err := db.UpdateAppSettings(context.Background(), modules.Patch{Modules: map[string]bool{"napkin": false}}); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if w := c.get(path); w.Code != 404 {
			t.Errorf("%s while off: %d", path, w.Code)
		}
	}
	for _, path := range []string{"/api/napkin/rounds", stepURL(v.ID, 0), stepURL(v.ID, 0) + "/ticks"} {
		if w := c.post(path, map[string]any{"kind": "drill", "template": "tier:1"}); w.Code != 404 {
			t.Errorf("POST %s while off: %d", path, w.Code)
		}
	}
	// The data is kept: turning it back on restores the round.
	if _, err := db.UpdateAppSettings(context.Background(), modules.Patch{Modules: map[string]bool{"napkin": true}}); err != nil {
		t.Fatal(err)
	}
	var current struct {
		Round *napkinView `json:"round"`
	}
	c.want(c.get("/api/napkin/rounds/current"), 200, &current)
	if current.Round == nil || current.Round.ID != v.ID {
		t.Fatal("round lost while off")
	}
}

func TestNapkinRequiresSession(t *testing.T) {
	c, _ := newNapkinClient(t)
	if w := c.h.do("GET", "/api/napkin/summary", "", nil, false); w.Code != 401 {
		t.Fatalf("no session: %d", w.Code)
	}
	if w := c.h.do("POST", "/api/napkin/rounds", `{"kind":"drill","template":"tier:1"}`, map[string]string{"Origin": "https://evil.example", "Content-Type": "application/json"}, true); w.Code != 403 {
		t.Fatalf("cross origin: %d", w.Code)
	}
	var body map[string]json.RawMessage
	c.want(c.post("/api/napkin/rounds", map[string]any{"kind": "drill", "template": "tier:1", "extra": 1}), 400, &body)
}
