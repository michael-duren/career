package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// napkinSecrets are the answer-key values of the steps not yet answered: texts that must not
// appear in any string, formatted answers that must not appear as a whole token, ids no string
// may equal, and numbers no numeric field may hold.
type napkinSecrets struct {
	texts   []string
	tokens  []string
	ids     []string
	numbers []float64
}

// minSecretText is the shortest solution line checked: shorter lines are generic verdicts
// ("shard"). Lines that echo an option label, which every question shows, are not checked either.
const minSecretText = 12

// containsToken reports whether text appears in s with no letter, digit or point either side.
func containsToken(s, text string) bool {
	return regexp.MustCompile(`(^|[^\pL\pN.])` + regexp.QuoteMeta(text) + `($|[^\pL\pN.])`).MatchString(s)
}

// hiddenSecrets collects the answer key of every step from index from on.
func hiddenSecrets(r play.Round, from int) napkinSecrets {
	var s napkinSecrets
	for _, st := range r.Steps[from:] {
		switch st.Kind {
		case skills.KindNumber:
			s.tokens = append(s.tokens, napkin.FormatUnit(st.Answer, st.Unit))
			s.numbers = append(s.numbers, st.Answer)
		case skills.KindInt:
			s.numbers = append(s.numbers, float64(st.Int.Answer))
		case skills.KindChoice:
			for _, o := range st.Options {
				s.texts = append(s.texts, o.Note)
			}
		case play.KindDesign:
		}
		for _, line := range st.Solution {
			if utf8.RuneCountInString(line) >= minSecretText && !slices.ContainsFunc(st.Options, func(o napkin.Option) bool { return strings.Contains(o.Label, line) }) {
				s.texts = append(s.texts, line)
			}
		}
		if d := st.Design; d != nil {
			s.texts = append(s.texts, d.Model, d.FollowUp)
			for _, p := range d.Points {
				s.ids, s.texts = append(s.ids, p.ID), append(s.texts, p.Text)
			}
			for _, f := range d.Flags {
				s.ids, s.texts = append(s.ids, f.ID), append(s.texts, f.Text)
			}
			for _, c := range d.Context {
				s.texts = append(s.texts, c.Label+" · "+c.Value)
			}
		}
	}
	return s
}

// numericKeys may hold any number: they count steps, not answers.
var numericKeys = []string{"id", "index", "tier", "stepCount"}

// noLeak fails when body, outside the reveals and summary of answered steps, carries a value of
// the answer key of a step not yet answered.
func noLeak(t *testing.T, label string, body []byte, secrets napkinSecrets) {
	t.Helper()
	var doc any
	mustUnmarshal(t, body, &doc)
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if k != "reveal" && k != "summary" {
					walk(k, child)
				}
			}
		case []any:
			for _, child := range x {
				walk(key, child)
			}
		case string:
			for _, id := range secrets.ids {
				if x == id {
					t.Fatalf("%s: %q carries rubric id %q: %s", label, key, id, body)
				}
			}
			for _, token := range secrets.tokens {
				if containsToken(x, token) {
					t.Fatalf("%s: %q carries answer %q: %s", label, key, token, body)
				}
			}
			for _, text := range secrets.texts {
				if text != "" && strings.Contains(x, text) {
					t.Fatalf("%s: %q carries %q: %s", label, key, text, body)
				}
			}
		case float64:
			if !slices.Contains(numericKeys, key) && slices.Contains(secrets.numbers, x) {
				t.Fatalf("%s: %q carries answer %v: %s", label, key, x, body)
			}
		}
	}
	walk("", doc)
}

// TestNapkinNoAnswerValuesBeforeAnswering plays tier, mixed and scenario rounds and checks every
// body sent before a step is answered for that step's answer key: starts, the current round,
// mid-round replays, `next` questions, the design question and the 400 and 409 errors.
func TestNapkinNoAnswerValuesBeforeAnswering(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()
	for _, start := range [][2]string{{"drill", "tier:1"}, {"drill", "mixed"}, {"scenario", "shortener"}, {"scenario", "chat"}} {
		w := c.post("/api/napkin/rounds", map[string]string{"kind": start[0], "template": start[1]})
		c.want(w, 201, nil)
		var v napkinView
		mustUnmarshal(t, w.Body.Bytes(), &v)
		saved, err := db.NapkinRound(ctx, v.ID)
		noErr(t, err)
		tmpl, err := play.ParseTemplate(saved.Kind, saved.Template)
		noErr(t, err)
		before, err := db.NapkinAnswers(ctx, &saved.ProgressCutoff)
		noErr(t, err)
		round, err := play.Build(tmpl, uint64(saved.Seed), saved.SheetVersion, play.Compute(before))
		noErr(t, err)
		label := start[1]
		noLeak(t, label+" start", w.Body.Bytes(), hiddenSecrets(round, 0))
		noLeak(t, label+" current", c.get("/api/napkin/rounds/current").Body.Bytes(), hiddenSecrets(round, 0))

		for i, st := range round.Steps {
			secrets := hiddenSecrets(round, i)
			check := func(what string, w *httptest.ResponseRecorder, code int) {
				t.Helper()
				c.want(w, code, nil)
				noLeak(t, fmt.Sprintf("%s step %d %s", label, i, what), w.Body.Bytes(), secrets)
			}
			check("replay", c.get(fmt.Sprintf("/api/napkin/rounds/%d", v.ID)), 200)
			check("read unanswered", c.get(stepURL(v.ID, i)), 409)
			if i+1 < len(round.Steps) {
				check("read past", c.get(stepURL(v.ID, i+1)), 409)
				check("answer past", c.post(stepURL(v.ID, i+1), map[string]any{"raw": "lots"}), 409)
				check("ticks past", c.post(stepURL(v.ID, i+1)+"/ticks", map[string]any{"points": []string{"signals"}}), 409)
			}
			check("ticks unanswered", c.post(stepURL(v.ID, i)+"/ticks", map[string]any{"points": []string{"signals"}, "flags": []string{"bogus"}}), 409)
			switch st.Kind {
			case skills.KindChoice:
				check("bad answer", c.post(stepURL(v.ID, i), map[string]any{"option": 7}), 400)
			case play.KindDesign:
				check("bad answer", c.post(stepURL(v.ID, i), map[string]any{"raw": "  "}), 400)
			default:
				check("bad answer", c.post(stepURL(v.ID, i), map[string]any{"raw": "lots"}), 400)
			}
			w := c.post(stepURL(v.ID, i), map[string]any{"skip": true})
			c.want(w, 200, nil)
			if i+1 < len(round.Steps) {
				noLeak(t, fmt.Sprintf("%s step %d next", label, i), w.Body.Bytes(), hiddenSecrets(round, i+1))
			}
		}
	}
}

// TestNapkinOrderBeforeValidation checks that a step not yet reached answers 409 before its
// answer or ticks are validated, so a 400 cannot reveal its kind, unit or rubric.
func TestNapkinOrderBeforeValidation(t *testing.T) {
	c, _ := newNapkinClient(t)
	v := c.start("scenario", "shortener")
	design := v.StepCount - 1
	for _, path := range []string{stepURL(v.ID, 1), stepURL(v.ID, design)} {
		for _, body := range []map[string]any{{"raw": "lots"}, {"option": 9}, {"raw": "  "}, {}} {
			w := c.post(path, body)
			if w.Code != 409 || !strings.Contains(w.Body.String(), database.ErrNapkinOutOfOrder.Error()) {
				t.Fatalf("POST %s %v: %d %s", path, body, w.Code, w.Body.String())
			}
		}
	}
	// A guessed rubric id, an unknown one, and ticks on a step that takes none all answer 409.
	for _, n := range []int{0, design} {
		for _, body := range []map[string]any{{"points": []string{"read_path"}}, {"points": []string{"bogus"}}, {"flags": []string{"write_queue"}}} {
			if w := c.post(stepURL(v.ID, n)+"/ticks", body); w.Code != 409 {
				t.Fatalf("ticks on unanswered step %d %v: %d %s", n, body, w.Code, w.Body.String())
			}
		}
	}
	// An answered step answers 409 too, whatever is sent.
	c.want(c.post(stepURL(v.ID, 0), map[string]any{"skip": true}), 200, nil)
	if w := c.post(stepURL(v.ID, 0), map[string]any{"raw": "lots"}); w.Code != 409 || !strings.Contains(w.Body.String(), database.ErrNapkinAnswered.Error()) {
		t.Fatalf("answered step: %d %s", w.Code, w.Body.String())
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
	r, err := db.CreateNapkinRound(ctx, "drill", "tier:1", 1, napkin.SheetVersion, 5, time.Now())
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

// skipToDesign skips every step of scenario round v before its design step and returns the design
// step's index.
func skipToDesign(c *napkinClient, v napkinView) int {
	c.t.Helper()
	n := 0
	for ; n < v.StepCount-1; n++ {
		c.want(c.post(stepURL(v.ID, n), map[string]any{"skip": true}), 200, nil)
	}
	return n
}

func TestNapkinSkippedDesignStepIsNoSelfCheck(t *testing.T) {
	c, _ := newNapkinClient(t)
	v := c.start("scenario", "rides")
	n := skipToDesign(c, v)
	var out struct {
		Reveal  napkinReveal       `json:"reveal"`
		Summary *play.RoundSummary `json:"summary"`
	}
	c.want(c.post(stepURL(v.ID, n), map[string]any{"skip": true}), 200, &out)
	// Show answer sends the rubric, read-only.
	if d := out.Reveal.Design; d == nil || len(d.Points) == 0 || len(d.Flags) == 0 || d.Model == nil || d.FollowUp == nil || d.Saved || d.Status != play.DesignShown {
		t.Fatalf("skipped design reveal: %+v", out.Reveal.Design)
	}
	if out.Summary == nil || out.Summary.SelfCheck != nil || out.Summary.Rows[n].SelfCheck || !out.Summary.Rows[n].Skipped {
		t.Fatalf("summary of a skipped design step: %+v", out.Summary)
	}
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"points": []string{}, "save": true}), 409, nil)
}

func TestNapkinSelfCheckLeftOutOfProgress(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()

	// Five tier 1 answers at 60: tier 2 stays locked, and nic is the weakest skill at 60.
	r, err := db.CreateNapkinRound(ctx, "drill", "tier:1", 1, napkin.SheetVersion, 5, time.Now())
	noErr(t, err)
	for i := range 5 {
		score := 60
		noErr(t, db.SaveNapkinAnswer(ctx, r.ID, i, play.Answer{Skill: "nic", Tier: 1, Score: &score, Points: 6, Source: play.SourceAuto, Status: play.StatusFinal}))
	}
	var before play.Summary
	c.want(c.get("/api/napkin/summary"), 200, &before)

	// A full-marks self-check on a scenario's design step.
	v := c.start("scenario", "leaderboard")
	n := skipToDesign(c, v)
	var out struct {
		Reveal napkinReveal `json:"reveal"`
	}
	c.want(c.post(stepURL(v.ID, n), map[string]any{"raw": "One sorted set takes the writes; shard by contest."}), 200, &out)
	all := make([]string, 0, len(out.Reveal.Design.Points))
	for _, p := range out.Reveal.Design.Points {
		all = append(all, p.ID)
	}
	var step napkinStep
	c.want(c.post(stepURL(v.ID, n)+"/ticks", map[string]any{"points": all, "flags": []string{}, "save": true}), 200, &step)
	if d := step.Reveal.Design; d == nil || !d.Saved || d.SelfScore == nil || *d.SelfScore != 100 {
		t.Fatalf("saved self-check: %+v", step.Reveal.Design)
	}
	// Self-check rows on a real tier 1 skill, as if graded at 100: they would open tier 2 and lift
	// nic out of the weakest skills if they counted.
	selfRound, err := db.CreateNapkinRound(ctx, "drill", "tier:1", 2, napkin.SheetVersion, 5, time.Now())
	noErr(t, err)
	for i := range 5 {
		score := 100
		noErr(t, db.SaveNapkinAnswer(ctx, selfRound.ID, i, play.Answer{Skill: "nic", Tier: 1, Score: &score, Points: 10, Source: play.SourceSelf, Status: play.StatusFinal}))
	}

	var after play.Summary
	c.want(c.get("/api/napkin/summary"), 200, &after)
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("self-checks changed progress:\n got %+v\nwant %+v", after, before)
	}
	if after.XP != 30 || after.Answered != 5 || *after.Accuracy != 60 || after.Ladder[1].Open || after.Ladder[4].Average != nil || len(after.Weakest) != 1 || after.Weakest[0].Score != 60 {
		t.Fatalf("progress: %+v", after)
	}
	c.want(c.post("/api/napkin/rounds", map[string]string{"kind": "drill", "template": "tier:2"}), 403, nil)

	// The round keeps the self-check apart from its average and earns no XP for it.
	type historyRound struct {
		ID        int64 `json:"id"`
		Score     *int  `json:"score"`
		XP        int   `json:"xp"`
		SelfCheck *int  `json:"selfCheck"`
	}
	var history struct {
		Rounds []historyRound `json:"rounds"`
	}
	c.want(c.get("/api/napkin/history"), 200, &history)
	i := slices.IndexFunc(history.Rounds, func(h historyRound) bool { return h.ID == v.ID })
	if i < 0 || history.Rounds[i].Score != nil || history.Rounds[i].XP != 0 || history.Rounds[i].SelfCheck == nil || *history.Rounds[i].SelfCheck != 100 {
		t.Fatalf("history: %+v", history.Rounds)
	}
}

func TestNapkinHistoryPages(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()
	played := make([]int64, 0, 3)
	for range 3 {
		id := seedNapkinRound(ctx, t, db, play.KindDrill, "tier:1")
		var v napkinView
		c.want(c.get(fmt.Sprintf("/api/napkin/rounds/%d", id)), 200, &v)
		playNapkinRound(t, c, v)
		played = append(played, id)
	}
	// An unfinished round is never listed.
	seedNapkinRound(ctx, t, db, play.KindDrill, "tier:1")

	type page struct {
		Rounds []struct {
			ID int64 `json:"id"`
		} `json:"rounds"`
		NextOffset *int `json:"nextOffset"`
	}
	var first, second page
	c.want(c.get("/api/napkin/history?limit=2"), 200, &first)
	if len(first.Rounds) != 2 || first.NextOffset == nil || *first.NextOffset != 2 {
		t.Fatalf("first page: %+v", first)
	}
	c.want(c.get(fmt.Sprintf("/api/napkin/history?limit=2&offset=%d", *first.NextOffset)), 200, &second)
	if len(second.Rounds) != 1 || second.NextOffset != nil {
		t.Fatalf("second page: %+v", second)
	}
	// Newest first across both pages: the reverse of the order they were played.
	got := []int64{first.Rounds[0].ID, first.Rounds[1].ID, second.Rounds[0].ID}
	want := []int64{played[2], played[1], played[0]}
	if !slices.Equal(got, want) {
		t.Fatalf("history order %v, want %v", got, want)
	}
	c.want(c.get("/api/napkin/history?offset=-1"), 400, nil)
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

// TestNapkinRoundThatCannotBeRebuilt checks that a stored round whose template no longer parses
// answers a distinct 500, not the 503 that asks for a retry.
func TestNapkinRoundThatCannotBeRebuilt(t *testing.T) {
	c, db := newNapkinClient(t)
	saved, err := db.CreateNapkinRound(context.Background(), "drill", "tier:9", 1, napkin.SheetVersion, 8, time.Now())
	noErr(t, err)
	for _, path := range []string{"/api/napkin/rounds/current", fmt.Sprintf("/api/napkin/rounds/%d", saved.ID), stepURL(saved.ID, 0)} {
		w := c.get(path)
		if w.Code != 500 || !strings.Contains(w.Body.String(), "can no longer be rebuilt") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}

// TestNapkinRoundRebuildsWithItsSheetVersion checks that a stored round is rebuilt with the
// generator of the sheet version it was created with: a SheetV1 leaderboard round keeps its
// facts after SheetV2 changed what the leaderboard draws, and an unknown version cannot be rebuilt.
func TestNapkinRoundRebuildsWithItsSheetVersion(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()
	tmpl := play.Template{Kind: play.KindScenario, Scenario: "leaderboard"}
	var seed uint64
	var v1, v2 play.Round
	for ; ; seed++ {
		var err error
		v1, err = play.Build(tmpl, seed, napkin.SheetV1, play.Progress{})
		noErr(t, err)
		v2, err = play.Build(tmpl, seed, napkin.SheetV2, play.Progress{})
		noErr(t, err)
		if !reflect.DeepEqual(v1.Facts, v2.Facts) {
			break
		}
	}
	for _, tc := range []struct {
		version string
		want    play.Round
	}{{napkin.SheetV1, v1}, {napkin.SheetV2, v2}} {
		saved, err := db.CreateNapkinRound(ctx, "scenario", "leaderboard", int64(seed), tc.version, len(tc.want.Steps), time.Now())
		noErr(t, err)
		var view napkinView
		c.want(c.get(fmt.Sprintf("/api/napkin/rounds/%d", saved.ID)), 200, &view)
		want, err := json.Marshal(tc.want.Facts)
		noErr(t, err)
		got, err := json.Marshal(view.Facts)
		noErr(t, err)
		if string(got) != string(want) {
			t.Errorf("sheet %s seed %d facts = %s; want %s", tc.version, seed, got, want)
		}
	}

	unknown, err := db.CreateNapkinRound(ctx, "scenario", "leaderboard", 1, "1999", len(v1.Steps), time.Now())
	noErr(t, err)
	if w := c.get(fmt.Sprintf("/api/napkin/rounds/%d", unknown.ID)); w.Code != 500 || !strings.Contains(w.Body.String(), "can no longer be rebuilt") {
		t.Fatalf("unknown version: %d %s", w.Code, w.Body.String())
	}
}

// TestNapkinDrillUsesItsProgressCutoff checks that a drill regenerates from the answers before
// its stored cutoff, not from those before it started.
func TestNapkinDrillUsesItsProgressCutoff(t *testing.T) {
	c, db := newNapkinClient(t)
	ctx := context.Background()
	cutoff := time.Now()
	// Answers stored after the cutoff, but before the round below starts, must not weight it.
	for i := range 4 {
		r, err := db.CreateNapkinRound(ctx, "drill", "skill:nic", int64(i), napkin.SheetVersion, 1, time.Now())
		noErr(t, err)
		noErr(t, db.SaveNapkinAnswer(ctx, r.ID, 0, play.Answer{Skill: "nic", Tier: 1, Score: new(0), Source: play.SourceAuto, Status: play.StatusFinal}))
	}
	weighted, err := db.NapkinAnswers(ctx, nil)
	noErr(t, err)
	tmpl := play.Template{Kind: play.KindDrill, Tier: 1}
	// Find a seed whose drill the stored answers would change, so the check below means something.
	var seed uint64
	for seed = 1; seed < 1000; seed++ {
		fresh, buildErr := play.Build(tmpl, seed, napkin.SheetVersion, play.Progress{})
		noErr(t, buildErr)
		skewed, buildErr := play.Build(tmpl, seed, napkin.SheetVersion, play.Compute(weighted))
		noErr(t, buildErr)
		if fresh.Steps[0].Skill != skewed.Steps[0].Skill {
			break
		}
	}
	if seed == 1000 {
		t.Fatal("no seed whose drill the answers change")
	}
	saved, err := db.CreateNapkinRound(ctx, "drill", "tier:1", int64(seed), napkin.SheetVersion, play.DrillLength, cutoff)
	noErr(t, err)
	want, err := play.Build(tmpl, seed, napkin.SheetVersion, play.Progress{})
	noErr(t, err)
	var v napkinView
	c.want(c.get(fmt.Sprintf("/api/napkin/rounds/%d", saved.ID)), 200, &v)
	if v.Steps[0].Question.Skill != want.Steps[0].Skill {
		t.Fatalf("first skill %q, want %q from the answers before the cutoff", v.Steps[0].Question.Skill, want.Steps[0].Skill)
	}
}
