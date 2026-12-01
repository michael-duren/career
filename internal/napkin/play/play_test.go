package play

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

func TestParseTemplate(t *testing.T) {
	cases := []struct {
		kind, template string
		want           Template
		title          string
		required       int
	}{
		{"drill", "mixed", Template{Kind: KindDrill}, "Mixed drill", 0},
		{"drill", "tier:1", Template{Kind: KindDrill, Tier: 1}, "Drill · Tier 1 Units", 1},
		{"drill", "tier:4", Template{Kind: KindDrill, Tier: 4}, "Drill · Tier 4 Limits", 4},
		{"drill", "skill:fanout", Template{Kind: KindDrill, Skill: "fanout"}, "Practice · Fan-out latency", 3},
		{"scenario", "chat", Template{Kind: KindScenario, Scenario: "chat"}, "Scenario · Chat app", 0},
	}
	for _, c := range cases {
		got, err := ParseTemplate(c.kind, c.template)
		if err != nil || got != c.want || got.String() != c.template || got.Title() != c.title || got.RequiredTier() != c.required {
			t.Errorf("%s %s: %+v %v %q %d", c.kind, c.template, got, err, got.Title(), got.RequiredTier())
		}
	}
	for _, bad := range [][2]string{
		{"drill", "tier:5"}, {"drill", "tier:0"}, {"drill", "tier:01"}, {"drill", "tier:x"}, {"drill", "skill:nope"},
		{"drill", "shortener"}, {"scenario", "mixed"}, {"scenario", "nope"}, {"quiz", "mixed"}, {"", ""},
	} {
		if _, err := ParseTemplate(bad[0], bad[1]); !errors.Is(err, ErrBadTemplate) {
			t.Errorf("%v accepted", bad)
		}
	}
}

// counted returns a counted answer for a skill and tier.
func counted(skill string, tier, score int) Answer {
	return Answer{Skill: skill, Tier: tier, Score: &score, Points: score / 10, Source: SourceAuto, Status: StatusFinal}
}

func repeat(n int, a Answer) []Answer {
	out := make([]Answer, n)
	for i := range out {
		out[i] = a
	}
	return out
}

func TestUnlocks(t *testing.T) {
	cases := []struct {
		name    string
		answers []Answer
		want    []bool // tiers 1–5
	}{
		{"nothing answered", nil, []bool{true, false, false, false, false}},
		{"four good answers are not enough", repeat(4, counted("per_sec", 1, 100)), []bool{true, false, false, false, false}},
		{"five at 75 open tier 2", repeat(5, counted("per_sec", 1, 75)), []bool{true, true, false, false, false}},
		{"five averaging under 75 do not", append(repeat(4, counted("per_sec", 1, 80)), counted("nic", 1, 50)), []bool{true, false, false, false, false}},
		{"only the last five count", append(repeat(5, counted("per_sec", 1, 0)), repeat(5, counted("nic", 1, 90))...), []bool{true, true, false, false, false}},
		{"a bad run closes it again", append(repeat(5, counted("nic", 1, 90)), repeat(5, counted("per_sec", 1, 0))...), []bool{true, false, false, false, false}},
		{"open book counts below tier 4", repeat(5, func() Answer { a := counted("fanout", 3, 100); a.OpenBook = true; return a }()), []bool{true, false, false, true, false}},
		{"open book at tier 4 does not", repeat(5, func() Answer { a := counted("db_writes", 4, 100); a.OpenBook = true; return a }()), []bool{true, false, false, false, false}},
		{"skips and self-checks do not count", append(repeat(5, Answer{Skill: "nic", Tier: 1, Skipped: true, Source: SourceAuto, Status: StatusFinal}), repeat(5, func() Answer { a := counted("design", 1, 100); a.Source = SourceSelf; return a }())...), []bool{true, false, false, false, false}},
		{"pending grades do not count", repeat(5, func() Answer { a := counted("design", 4, 100); a.Source, a.Status = SourceAI, StatusPending; return a }()), []bool{true, false, false, false, false}},
		{"final AI grades count", repeat(5, func() Answer { a := counted("design", 4, 100); a.Source = SourceAI; return a }()), []bool{true, false, false, false, true}},
	}
	for _, c := range cases {
		p := Compute(c.answers)
		for tier := 1; tier <= 5; tier++ {
			if p.Unlocked(tier) != c.want[tier-1] {
				t.Errorf("%s: tier %d open = %v", c.name, tier, p.Unlocked(tier))
			}
		}
	}
}

func TestSummary(t *testing.T) {
	answers := make([]Answer, 0, 14)
	// 10 answers of nic at 100 then 2 of per_sec at 40 and 60; fanout once (too few for weakest).
	answers = append(answers, repeat(10, counted("nic", 1, 100))...)
	answers = append(answers, counted("per_sec", 1, 40), counted("per_sec", 1, 60), counted("fanout", 3, 10))
	answers = append(answers, Answer{Skill: "base_n", Tier: 1, Skipped: true, Source: SourceAuto, Status: StatusFinal})
	s := Compute(answers).Summary()
	if s.XP != 100+4+6+1 || s.Answered != 13 || s.Accuracy == nil || *s.Accuracy != roundInt(float64(1000+40+60+10)/13) {
		t.Fatalf("stats: %+v", s)
	}
	if s.HighestTier != 2 || len(s.Ladder) != 5 || !s.Ladder[1].Open || s.Ladder[2].Open {
		t.Fatalf("ladder: %+v", s.Ladder)
	}
	// Tier 1's last five: 100, 100, 100, 40, 60.
	if r := s.Ladder[0]; r.Average == nil || *r.Average == 0 || *r.Average != 80 || r.Answers != 5 || r.Name != "Units" {
		t.Fatalf("tier 1 rung: %+v", r)
	}
	if s.Ladder[3].Average != nil || s.Ladder[3].Answers != 0 {
		t.Fatalf("tier 4 rung: %+v", s.Ladder[3])
	}
	want := []WeakSkill{
		{Skill: "per_sec", Name: "Per day → per second", Tier: 1, Icon: skills.IconRate, Score: 50, Answers: 2},
		{Skill: "nic", Name: "Bandwidth ↔ throughput", Tier: 1, Icon: skills.IconWire, Score: 100, Answers: 10},
	}
	if !reflect.DeepEqual(s.Weakest, want) {
		t.Fatalf("weakest: %+v", s.Weakest)
	}

	empty := Compute(nil).Summary()
	raw, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"weakest":[]`) || !strings.Contains(string(raw), `"accuracy":null`) || empty.HighestTier != 1 {
		t.Fatalf("empty summary: %s", raw)
	}
}

func TestSelfChecksStayOutOfProgress(t *testing.T) {
	base := append(repeat(5, counted("per_sec", 1, 80)), counted("nic", 1, 90), counted("nic", 1, 70))
	self := func(skill string, tier, score int) Answer {
		a := counted(skill, tier, score)
		a.Source, a.Points = SourceSelf, 30
		return a
	}
	// Saved self-checks: a design step's, and rows on a real skill and tier, which would change XP,
	// accuracy, the ladder and the weakest skills if they counted.
	withSelf := append(slices.Clone(base), self(scenarios.DesignSkill, scenarios.Tier, 100), self("nic", 1, 0), self("nic", 1, 0), self("per_sec", 1, 0))
	want, got := Compute(base), Compute(withSelf)
	if !reflect.DeepEqual(got.Summary(), want.Summary()) {
		t.Fatalf("self-checks changed progress:\n got %+v\nwant %+v", got.Summary(), want.Summary())
	}
	if !got.Unlocked(2) {
		t.Fatal("self-checks closed tier 2")
	}
	if score, _ := got.SkillScore("nic"); score != 80 {
		t.Fatalf("nic score %v, want 80", score)
	}
}

func TestSummarizeTagsOnlyAnsweredSelfChecks(t *testing.T) {
	saved := counted(scenarios.DesignSkill, scenarios.Tier, 60)
	saved.Source, saved.Points = SourceSelf, 0
	unsaved := Answer{Skill: scenarios.DesignSkill, Tier: scenarios.Tier, Raw: new("shard"), Source: SourceSelf, Status: StatusFinal}
	skipped := Answer{Skill: scenarios.DesignSkill, Tier: scenarios.Tier, Skipped: true, Source: SourceAuto, Status: StatusFinal}
	// Before skips were stored as auto grades, a skipped design step was stored as a self-check.
	legacy := skipped
	legacy.Source = SourceSelf
	cases := []struct {
		name      string
		answer    Answer
		selfCheck *int
		tagged    bool
	}{
		{"saved", saved, new(60), true},
		{"answered, not saved", unsaved, nil, true},
		{"skipped", skipped, nil, false},
		{"skipped, stored as self", legacy, nil, false},
	}
	for _, c := range cases {
		s := Summarize([]Answer{counted("per_sec", 1, 80), c.answer}, nil)
		if !reflect.DeepEqual(s.SelfCheck, c.selfCheck) || s.Rows[1].SelfCheck != c.tagged || s.Score == nil || *s.Score != 80 || s.XP != 8 {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
}

func TestWeakestKeepsFiveLowestAndSkillScoreUsesLastEight(t *testing.T) {
	answers := make([]Answer, 0, 26)
	for i, s := range skills.Skills()[:7] {
		answers = append(answers, counted(s.ID, s.Tier, 10*i), counted(s.ID, s.Tier, 10*i))
	}
	// Twelve answers: four zeros then eight 100s; only the last eight count.
	answers = append(answers, repeat(4, counted("bandwidth", 2, 0))...)
	answers = append(answers, repeat(8, counted("bandwidth", 2, 100))...)
	p := Compute(answers)
	if got, ok := p.SkillScore("bandwidth"); !ok || got != 100 {
		t.Fatalf("bandwidth score %v %v", got, ok)
	}
	if _, ok := p.SkillScore("brokers"); ok {
		t.Fatal("unanswered skill has a score")
	}
	weak := p.Summary().Weakest
	ids := make([]string, len(weak))
	for i, w := range weak {
		ids[i] = w.Skill
	}
	if !slices.Equal(ids, []string{"base_n", "size_total", "per_sec", "nic", "avg_rate"}) {
		t.Fatalf("weakest %v", ids)
	}
}

func TestDrillSelection(t *testing.T) {
	// Tier 1 skills: every answer of nic is perfect and per_sec always wrong, so per_sec is drawn
	// far more often (weight 5 vs 1; base_n and size_total are unanswered at 2.8).
	history := append(repeat(8, counted("nic", 1, 100)), repeat(8, counted("per_sec", 1, 0))...)
	p := Compute(history)
	counts := map[string]int{}
	for seed := range uint64(300) {
		r, err := Build(Template{Kind: KindDrill, Tier: 1}, seed, napkin.SheetVersion, p)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Steps) != DrillLength || len(r.Facts) != 0 || r.Sketch != nil {
			t.Fatalf("drill shape: %d steps", len(r.Steps))
		}
		for i, s := range r.Steps {
			if s.Tier != 1 {
				t.Fatalf("seed %d: tier %d step in a tier 1 drill", seed, s.Tier)
			}
			if i > 0 && r.Steps[i-1].Skill == s.Skill {
				t.Fatalf("seed %d: %s twice in a row", seed, s.Skill)
			}
			counts[s.Skill]++
		}
	}
	if counts["per_sec"] <= 2*counts["nic"] || counts["base_n"] <= counts["nic"] {
		t.Fatalf("weights not applied: %v", counts)
	}

	// Determinism: the same seed, version and history give the same round.
	a, errA := Build(Template{Kind: KindDrill}, 42, napkin.SheetVersion, p)
	b, errB := Build(Template{Kind: KindDrill}, 42, napkin.SheetVersion, Compute(history))
	if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("same seed and history gave different rounds")
	}
	if _, err := Build(Template{Kind: KindDrill}, 42, "1999", p); !errors.Is(err, skills.ErrUnknownVersion) {
		t.Fatal("unknown version accepted", err)
	}
}

func TestMixedDrillDrawsFromOpenTiers(t *testing.T) {
	open := map[int]bool{1: true, 2: true}
	p := Compute(repeat(5, counted("nic", 1, 100)))
	for seed := range uint64(50) {
		r, err := Build(Template{Kind: KindDrill}, seed, napkin.SheetVersion, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range r.Steps {
			if !open[s.Tier] {
				t.Fatalf("mixed drill drew tier %d", s.Tier)
			}
		}
	}
	r, err := Build(Template{Kind: KindDrill, Skill: "brokers"}, 7, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range r.Steps {
		if s.Skill != "brokers" {
			t.Fatalf("practice drill drew %s", s.Skill)
		}
	}
}

func TestScenarioRound(t *testing.T) {
	r, err := Build(Template{Kind: KindScenario, Scenario: "shortener"}, 9, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	gen, _ := scenarios.Generate("shortener", 9, napkin.SheetVersion)
	last := r.Steps[len(r.Steps)-1]
	if len(r.Steps) != len(gen.Steps)+1 || last.Kind != KindDesign || last.Design == nil || last.Skill != scenarios.DesignSkill || r.Sketch == nil {
		t.Fatalf("scenario shape: %+v", last)
	}
	for _, s := range r.Steps {
		if s.Tier != scenarios.Tier {
			t.Fatalf("tier %d", s.Tier)
		}
	}
}

func TestGrade(t *testing.T) {
	r, err := Build(Template{Kind: KindScenario, Scenario: "shortener"}, 3, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	var number, whole, choice Step
	for _, s := range r.Steps {
		switch s.Kind {
		case skills.KindNumber:
			number = s
		case skills.KindInt:
			whole = s
		case skills.KindChoice:
			choice = s
		case KindDesign:
		}
	}
	design := r.Steps[len(r.Steps)-1]
	right := slices.IndexFunc(choice.Options, func(o napkin.Option) bool { return o.Correct })
	wrong := (right + 1) % len(choice.Options)
	truth := napkin.FormatUnit(number.Answer, number.Unit)

	cases := []struct {
		name   string
		step   Step
		sub    Submission
		score  *int
		points int
		source GradeSource
		errMsg string
	}{
		{"number spot on", number, Submission{Raw: new(truth)}, new(100), 30, SourceAuto, ""},
		{"number open book", number, Submission{Raw: new(truth), OpenBook: true}, new(100), 23, SourceAuto, ""},
		{"number unparsable", number, Submission{Raw: new("lots")}, nil, 0, "", "Start with a number, like 1.2k or 3e5"},
		{"number with option", number, Submission{Raw: new("1"), Option: new(0)}, nil, 0, "", "Type an answer"},
		{"number too long", number, Submission{Raw: new(strings.Repeat("1", 101))}, nil, 0, "", "That answer is too long"},
		{"whole exact", whole, Submission{Raw: new(strconv.Itoa(whole.Int.Answer))}, new(100), 30, SourceAuto, ""},
		{"choice right", choice, Submission{Option: &right}, new(100), 30, SourceAuto, ""},
		{"choice wrong", choice, Submission{Option: &wrong}, new(0), 0, SourceAuto, ""},
		{"choice out of range", choice, Submission{Option: new(3)}, nil, 0, "", "Pick one of the options"},
		{"choice with text", choice, Submission{Raw: new("A")}, nil, 0, "", "Pick one of the options"},
		{"skip", number, Submission{Skip: true, OpenBook: true}, nil, 0, SourceAuto, ""},
		{"skip with answer", number, Submission{Skip: true, Raw: new("1")}, nil, 0, "", "Send skip alone"},
		{"design", design, Submission{Raw: new("  scale reads  "), OpenBook: true}, nil, 0, SourceSelf, ""},
		{"design skip", design, Submission{Skip: true}, nil, 0, SourceAuto, ""},
		{"design empty", design, Submission{Raw: new("   ")}, nil, 0, "", "Write something first, or use Show answer"},
		{"design too long", design, Submission{Raw: new(strings.Repeat("é", 3001))}, nil, 0, "", "Keep the answer under 3,000 characters"},
	}
	for _, c := range cases {
		a, err := c.step.Grade(c.sub)
		if c.errMsg != "" {
			ie, ok := errors.AsType[*InputError](err)
			if !ok || ie.Message != c.errMsg {
				t.Errorf("%s: error %v", c.name, err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(a.Score, c.score) || a.Points != c.points || a.Source != c.source || a.Status != StatusFinal || a.Tier != 5 || a.Skill != c.step.Skill {
			t.Errorf("%s: %+v %v", c.name, a, err)
		}
	}
	if a, _ := design.Grade(Submission{Raw: new("  scale reads  "), OpenBook: true}); *a.Raw != "scale reads" || a.OpenBook || a.Counted() {
		t.Errorf("design answer %+v", a)
	}
	if a, _ := number.Grade(Submission{Skip: true}); !a.Skipped || a.Raw != nil || a.Counted() {
		t.Errorf("skip %+v", a)
	}
	if a, _ := choice.Grade(Submission{Option: &wrong}); *a.Raw != choice.Options[wrong].Label || *a.Value != float64(wrong) {
		t.Errorf("choice stored %+v", a)
	}
}

func TestGradePointsByTier(t *testing.T) {
	cases := []struct {
		skill    string
		tier     int
		openBook bool
		points   int
	}{
		{"per_sec", 1, false, 10},
		{"avg_rate", 2, false, 15},
		{"path_latency", 3, false, 20},
		{"db_reads", 4, false, 25},
		{"per_sec", 1, true, 8},       // 7.5 rounds up
		{"avg_rate", 2, true, 11},     // 11.25
		{"path_latency", 3, true, 15}, // 15
		{"db_reads", 4, true, 19},     // 18.75
	}
	for _, c := range cases {
		st, err := skills.Generate(c.skill, 3, napkin.SheetVersion)
		if err != nil {
			t.Fatal(err)
		}
		if st.Kind != skills.KindNumber {
			t.Fatalf("%s is not a number step", c.skill)
		}
		step := Step{Step: st, Tier: c.tier}
		a, err := step.Grade(Submission{Raw: new(napkin.FormatUnit(st.Answer, st.Unit)), OpenBook: c.openBook})
		if err != nil || a.Score == nil || *a.Score != 100 || a.Points != c.points || a.Tier != c.tier {
			t.Errorf("%s tier %d open book %v: %+v %v, want %d points", c.skill, c.tier, c.openBook, a, err, c.points)
		}
	}
}

func TestCheckTicks(t *testing.T) {
	r, err := Build(Template{Kind: KindScenario, Scenario: "shortener"}, 3, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	design := r.Steps[len(r.Steps)-1]
	ticks, score, err := design.CheckTicks(Ticks{Points: []string{"read_path", "one_primary", "read_path"}, Flags: []string{"write_queue"}})
	if err != nil || score != 25+20-10 || !slices.Equal(ticks.Points, []string{"read_path", "one_primary"}) || !slices.Equal(ticks.Flags, []string{"write_queue"}) {
		t.Fatal(ticks, score, err)
	}
	if _, score, _ = design.CheckTicks(Ticks{Flags: []string{"write_queue", "one_region"}}); score != 0 {
		t.Fatal("score below 0:", score)
	}
	if ticks, _, _ = design.CheckTicks(Ticks{}); ticks.Points == nil || ticks.Flags == nil {
		t.Fatal("nil ticks")
	}
	for _, bad := range []Ticks{{Points: []string{"nope"}}, {Flags: []string{"read_path"}}} {
		if _, _, err = design.CheckTicks(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	if _, _, err = r.Steps[0].CheckTicks(Ticks{}); err == nil {
		t.Error("ticks on a number step")
	}
}

// answerKeyFields are JSON keys that only a reveal may carry.
var answerKeyFields = []string{
	`"answer"`, `"Answer"`, `"correct"`, `"Correct"`, `"note"`, `"Note"`, `"solution"`, `"Solution"`, `"know"`,
	`"truth"`, `"accepted"`, `"visuals"`, `"Visuals"`, `"Full"`, `"Int"`, `"model"`, `"points"`, `"flags"`,
	`"followUp"`, `"context"`, `"Options"`,
}

// questionLeak returns the first answer-key value of step s that the question JSON raw carries:
// the formatted truth or the number itself, an option note, a solution line, or the design
// rubric (ids, texts, context, model answer, follow-up). It returns "" when there is none.
func questionLeak(t *testing.T, raw []byte, s Step) string {
	t.Helper()
	var texts, tokens, ids []string
	var numbers []float64
	switch s.Kind {
	case skills.KindNumber:
		tokens = append(tokens, napkin.FormatUnit(s.Answer, s.Unit))
		numbers = append(numbers, s.Answer)
	case skills.KindInt:
		numbers = append(numbers, float64(s.Int.Answer))
	case skills.KindChoice:
		for _, o := range s.Options {
			texts = append(texts, o.Note)
		}
	}
	// Short solution lines are generic verdicts ("shard"), and some echo an option label every
	// question shows; neither is checked.
	for _, line := range s.Solution {
		if utf8.RuneCountInString(line) >= 12 && !slices.ContainsFunc(s.Options, func(o napkin.Option) bool { return strings.Contains(o.Label, line) }) {
			texts = append(texts, line)
		}
	}
	if d := s.Design; d != nil {
		texts = append(texts, d.Model, d.FollowUp)
		for _, p := range d.Points {
			ids, texts = append(ids, p.ID), append(texts, p.Text)
		}
		for _, f := range d.Flags {
			ids, texts = append(ids, f.ID), append(texts, f.Text)
		}
		for _, c := range d.Context {
			texts = append(texts, c.Label+" · "+c.Value)
		}
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(key string, v any) string
	walk = func(key string, v any) string {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if leak := walk(k, child); leak != "" {
					return leak
				}
			}
		case []any:
			for _, child := range x {
				if leak := walk(key, child); leak != "" {
					return leak
				}
			}
		case string:
			if slices.Contains(ids, x) {
				return "rubric id " + x
			}
			for _, token := range tokens {
				if regexp.MustCompile(`(^|[^\pL\pN.])` + regexp.QuoteMeta(token) + `($|[^\pL\pN.])`).MatchString(x) {
					return "the answer " + strconv.Quote(token)
				}
			}
			for _, text := range texts {
				if text != "" && strings.Contains(x, text) {
					return strconv.Quote(text)
				}
			}
		case float64:
			if key != "index" && key != "tier" && slices.Contains(numbers, x) {
				return "the answer " + strconv.FormatFloat(x, 'g', -1, 64)
			}
		}
		return ""
	}
	return walk("", doc)
}

func TestQuestionsCarryNoAnswerKey(t *testing.T) {
	rounds := make([]Round, 0, 5*len(scenarios.Scenarios())+len(skills.Skills()))
	for _, s := range scenarios.Scenarios() {
		for seed := range uint64(5) {
			r, err := Build(Template{Kind: KindScenario, Scenario: s.ID}, seed, napkin.SheetVersion, Progress{})
			if err != nil {
				t.Fatal(err)
			}
			rounds = append(rounds, r)
		}
	}
	for _, s := range skills.Skills() {
		r, err := Build(Template{Kind: KindDrill, Skill: s.ID}, 1, napkin.SheetVersion, Progress{})
		if err != nil {
			t.Fatal(err)
		}
		rounds = append(rounds, r)
	}
	everyTierOpen := Compute(slices.Concat(repeat(5, counted("nic", 1, 100)), repeat(5, counted("avg_rate", 2, 100)), repeat(5, counted("fanout", 3, 100))))
	for seed := range uint64(5) {
		for _, tmpl := range []Template{{Kind: KindDrill, Tier: 1}, {Kind: KindDrill, Tier: 2}, {Kind: KindDrill, Tier: 3}, {Kind: KindDrill, Tier: 4}, {Kind: KindDrill}} {
			r, err := Build(tmpl, seed, napkin.SheetVersion, everyTierOpen)
			if err != nil {
				t.Fatal(err)
			}
			rounds = append(rounds, r)
		}
	}
	for _, r := range rounds {
		for i, s := range r.Steps {
			raw, err := json.Marshal(r.Question(i, i))
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			for _, key := range answerKeyFields {
				if strings.Contains(text, key) {
					t.Fatalf("%s step %d question carries %s: %s", s.Skill, i, key, text)
				}
			}
			if leak := questionLeak(t, raw, s); leak != "" {
				t.Fatalf("%s step %d question carries %s: %s", s.Skill, i, leak, text)
			}
			if !strings.Contains(text, `"options":[`) {
				t.Fatalf("options not an array: %s", text)
			}
			if s.Kind == KindDesign && !strings.Contains(text, `"sketch"`) {
				t.Fatalf("design question has no sketch once the steps before it are answered: %s", text)
			}
		}
	}
	// The sketch holds earlier answers, so a design question sent early leaves it out.
	r := rounds[0]
	last := len(r.Steps) - 1
	if q := r.Question(last, last-1); q.Design != nil {
		t.Fatal("sketch sent before the steps before it are answered")
	}
}

func TestViewAndReveal(t *testing.T) {
	r, err := Build(Template{Kind: KindScenario, Scenario: "chat"}, 11, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	saved := Saved{ID: 4, Kind: "scenario", Template: "chat", SheetVersion: napkin.SheetVersion, StepCount: len(r.Steps)}
	v := NewView(saved, r)
	if len(v.Steps) != 1 || v.Steps[0].Reveal != nil || v.Summary != nil || v.Scenario == nil || v.Scenario.Name != "Chat app" || v.StepCount != len(r.Steps) {
		t.Fatalf("fresh view: %+v", v)
	}
	for i, s := range r.Steps {
		sub := Submission{Skip: true}
		if s.Kind == KindDesign {
			sub = Submission{Raw: new("partition by conversation")}
		}
		a, gradeErr := s.Grade(sub)
		if gradeErr != nil {
			t.Fatal(gradeErr)
		}
		saved.Answers = append(saved.Answers, a)
		v = NewView(saved, r)
		if i+1 < len(r.Steps) && (len(v.Steps) != i+2 || v.Steps[i+1].Reveal != nil || v.Steps[i].Reveal == nil) {
			t.Fatalf("after step %d: %d steps", i, len(v.Steps))
		}
	}
	if len(v.Steps) != len(r.Steps) || v.Summary == nil || v.Summary.Score != nil || v.Summary.Sketch == nil || len(v.Summary.Rows) != len(r.Steps) {
		t.Fatalf("finished view: %+v", v.Summary)
	}
	design := v.Steps[len(r.Steps)-1].Reveal.Design
	if design == nil || design.Status != DesignSelf || len(design.Points) == 0 || design.Model == nil || design.Reason == nil || *design.Reason != FallbackOff || design.SelfScore != nil || design.Ticks.Points == nil {
		t.Fatalf("design reveal: %+v", design)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"solution", "know", "visuals", "options", "rows", "facts", "steps", "points", "flags"} {
		if strings.Contains(string(raw), `"`+key+`":null`) {
			t.Fatalf("%s is null: %s", key, raw)
		}
	}

	// A saved self-check shows its score in the reveal and the summary.
	last := len(saved.Answers) - 1
	saved.Answers[last].Feedback = &Feedback{Ticks: Ticks{Points: []string{"partition"}}, Saved: true}
	saved.Answers[last].Score = new(25)
	v = NewView(saved, r)
	if d := v.Steps[last].Reveal.Design; d.SelfScore == nil || *d.SelfScore != 25 || !d.Saved || v.Summary.SelfCheck == nil || *v.Summary.SelfCheck != 25 || v.Summary.Score != nil {
		t.Fatalf("self-check: %+v %+v", d, v.Summary)
	}
}

func TestRevealOfNumberAndChoice(t *testing.T) {
	r, err := Build(Template{Kind: KindScenario, Scenario: "shortener"}, 5, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	number := r.Steps[0]
	a, err := number.Grade(Submission{Raw: new(napkin.FormatUnit(number.Answer*8, number.Unit))})
	if err != nil {
		t.Fatal(err)
	}
	rev := r.Reveal(0, a)
	if rev.Number == nil || rev.Verdict == nil || !rev.Verdict.Bad || rev.Number.ValueText == nil || rev.Number.TruthText == "" ||
		len(rev.Visuals) != len(number.Visuals)+1 || rev.Visuals[0].VisualType() != "scale" || len(rev.Solution) == 0 {
		t.Fatalf("number reveal: %+v", rev)
	}
	skipped, _ := number.Grade(Submission{Skip: true})
	rev = r.Reveal(0, skipped)
	if rev.Verdict != nil || rev.Number.Value != nil || len(rev.Visuals) != len(number.Visuals) || !rev.Skipped {
		t.Fatalf("skipped reveal: %+v", rev)
	}
	for i, s := range r.Steps {
		if s.Kind != skills.KindChoice {
			continue
		}
		a, err := s.Grade(Submission{Option: new(0)})
		if err != nil {
			t.Fatal(err)
		}
		rev = r.Reveal(i, a)
		if rev.Choice == nil || len(rev.Choice.Options) != 3 || rev.Choice.Picked == nil || *rev.Choice.Picked != 0 || rev.Verdict == nil {
			t.Fatalf("choice reveal: %+v", rev)
		}
		raw, err := json.Marshal(rev)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"correct":true`) {
			t.Fatalf("choice reveal without correctness: %s", raw)
		}
		break
	}
}
