package play

import (
	"testing"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
)

func designRound(t *testing.T) (Round, Step) {
	t.Helper()
	r, err := Build(Template{Kind: KindScenario, Scenario: "shortener"}, 9, napkin.SheetVersion, Progress{})
	if err != nil {
		t.Fatal(err)
	}
	return r, r.Steps[len(r.Steps)-1]
}

func TestRouteAndGraded(t *testing.T) {
	_, s := designRound(t)
	a, err := s.Grade(Submission{Raw: new("Scale reads with a cache.")})
	if err != nil {
		t.Fatal(err)
	}
	pending := a.Route(FallbackNone)
	if pending.Source != SourceAI || pending.Status != StatusPending || pending.Score != nil || pending.Counted() {
		t.Fatalf("pending %+v", pending)
	}
	self := a.Route(FallbackLimit)
	if self.Source != SourceSelf || self.Feedback == nil || self.Feedback.Fallback != FallbackLimit {
		t.Fatalf("self %+v", self)
	}
	skipped, _ := s.Grade(Submission{Skip: true})
	if got := skipped.Route(FallbackNone); got.Source != SourceAuto || got.Status != StatusFinal {
		t.Fatalf("skipped routed %+v", got)
	}

	g := AIGrade{Points: []PointMark{{ID: "read_path", Concept: scenarios.ConceptReadScaling, Mark: MarkHit}, {ID: "one_primary", Concept: scenarios.ConceptWriteScaling, Mark: MarkPartial}}}
	pending.Feedback = &Feedback{Ticks: Ticks{Points: []string{"read_path"}}}
	graded := pending.Graded(s.Design, g)
	// 25 + 10 at the tier 5 multiplier: 35 × 3 ÷ 10 = 10.5, rounded half up.
	if graded.Status != StatusFinal || graded.Score == nil || *graded.Score != 35 || graded.Points != 11 || !graded.Counted() ||
		graded.Feedback.Grade == nil || len(graded.Feedback.Ticks.Points) != 1 {
		t.Fatalf("graded %+v", graded)
	}
}

func TestDesignRevealStatuses(t *testing.T) {
	r, s := designRound(t)
	i := len(r.Steps) - 1
	text := new("Scale reads.")
	grade := &AIGrade{Points: []PointMark{{ID: "read_path", Mark: MarkHit, Quote: "Scale reads"}}}
	for _, c := range []struct {
		name   string
		answer Answer
		want   DesignStatus
		check  func(*DesignReveal) bool
	}{
		{"skipped", Answer{Skipped: true, Source: SourceAuto, Status: StatusFinal}, DesignShown, func(d *DesignReveal) bool { return d.Model != nil && d.Reason == nil }},
		{"legacy skipped self row", Answer{Skipped: true, Source: SourceSelf, Status: StatusFinal}, DesignShown, func(*DesignReveal) bool { return true }},
		{"self without a reason", Answer{Raw: text, Source: SourceSelf, Status: StatusFinal}, DesignSelf, func(d *DesignReveal) bool { return *d.Reason == FallbackOff }},
		{"self over the limit", Answer{Raw: text, Source: SourceSelf, Status: StatusFinal, Feedback: &Feedback{Fallback: FallbackLimit}}, DesignSelf, func(d *DesignReveal) bool { return *d.Reason == FallbackLimit }},
		{"pending hides the model answer", Answer{Raw: text, Source: SourceAI, Status: StatusPending}, DesignPending, func(d *DesignReveal) bool { return d.Model == nil && d.FollowUp == nil }},
		{"graded", Answer{Raw: text, Source: SourceAI, Status: StatusFinal, Score: new(25), Feedback: &Feedback{Grade: grade}}, DesignGraded, func(d *DesignReveal) bool { return d.Grade == grade && d.Model != nil }},
		{"failed", Answer{Raw: text, Source: SourceAI, Status: StatusFailed, Error: "Anthropic API returned 500"}, DesignFailed, func(d *DesignReveal) bool { return *d.Error == "Anthropic API returned 500" }},
		{"final without a grade", Answer{Raw: text, Source: SourceAI, Status: StatusFinal, Score: new(25)}, DesignFailed, func(d *DesignReveal) bool { return *d.Error == missingGrade }},
	} {
		a := c.answer
		a.Skill, a.Tier = s.Skill, s.Tier
		rev := r.Reveal(i, a)
		if d := rev.Design; d == nil || d.Status != c.want || !c.check(d) {
			t.Errorf("%s: %+v", c.name, rev.Design)
		}
	}
	// SetHold marks only pending and failed reveals.
	pending := r.Reveal(i, Answer{Raw: text, Source: SourceAI, Status: StatusPending})
	pending.SetHold(HoldOff, "")
	self := r.Reveal(i, Answer{Raw: text, Source: SourceSelf, Status: StatusFinal})
	self.SetHold(HoldOff, "")
	if pending.Design.Hold == nil || *pending.Design.Hold != HoldOff || pending.Design.HoldReason != nil || self.Design.Hold != nil {
		t.Fatalf("holds %+v %+v", pending.Design, self.Design)
	}
	// A pause carries its reason; a self-check takes neither.
	paused := r.Reveal(i, Answer{Raw: text, Source: SourceAI, Status: StatusPending})
	paused.SetHold(HoldPaused, "Anthropic API returned 401")
	self.SetHold(HoldPaused, "Anthropic API returned 401")
	if paused.Design.HoldReason == nil || *paused.Design.HoldReason != "Anthropic API returned 401" || self.Design.HoldReason != nil {
		t.Fatalf("hold reasons %+v %+v", paused.Design, self.Design)
	}
}

func TestConceptScoresAndPendingRows(t *testing.T) {
	_, s := designRound(t)
	a, err := s.Grade(Submission{Raw: new("Scale reads.")})
	if err != nil {
		t.Fatal(err)
	}
	pending := a.Route(FallbackNone)
	graded := pending.Graded(s.Design, AIGrade{Points: []PointMark{
		{ID: "read_path", Concept: scenarios.ConceptReadScaling, Mark: MarkHit},
		{ID: "id_blocks", Concept: scenarios.ConceptContention, Mark: MarkPartial},
		{ID: "hot_keys", Concept: scenarios.ConceptContention, Mark: MarkMiss},
	}})
	sum := Compute([]Answer{pending, graded}).Summary()
	want := []ConceptResult{{Concept: scenarios.ConceptReadScaling, Score: 100, Answers: 1}, {Concept: scenarios.ConceptContention, Score: 25, Answers: 2}}
	if len(sum.Concepts) != len(want) || sum.Concepts[0] != want[0] || sum.Concepts[1] != want[1] || sum.Answered != 1 || sum.XP != graded.Points {
		t.Fatalf("summary %+v", sum)
	}
	rows := Summarize([]Answer{pending, graded}, nil).Rows
	if !rows[0].Pending || rows[1].Pending || rows[0].SelfCheck {
		t.Fatalf("rows %+v", rows)
	}
}
