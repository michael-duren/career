//go:build anthropic_smoke

package grader

import (
	"context"
	"testing"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// TestSmokeRealAPI grades one design answer with the real Anthropic API, end to end, and checks
// the parsed result. It sends one paid request with ANTHROPIC_API_KEY and the configured grading
// model, so it runs only with the anthropic_smoke tag (make smoke-napkin-grading), never in CI
// or make check; the lint compiles it with the tag but does not run it.
func TestSmokeRealAPI(t *testing.T) {
	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	key := c.AnthropicAPIKey.Reveal()
	if key == "" {
		t.Fatal("ANTHROPIC_API_KEY is not set; the smoke check needs a real key")
	}
	tmpl, err := play.ParseTemplate("scenario", "shortener")
	if err != nil {
		t.Fatal(err)
	}
	round, err := play.Build(tmpl, 3, napkin.SheetVersion, play.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	d := round.Steps[len(round.Steps)-1].Design
	if d == nil {
		t.Fatal("the shortener round has no design step last")
	}
	client := NewClient(key, c.NapkinGraderModel, "", nil)
	// The rubric's own model answer covers its key points, so a working grader finds some.
	grade, err := client.Grade(context.Background(), d, d.Model)
	if err != nil {
		t.Fatalf("grade: %v", err)
	}
	if grade.Model != client.Model() || len(grade.Points) != len(d.Points) {
		t.Fatalf("model %q, %d marks for %d key points", grade.Model, len(grade.Points), len(d.Points))
	}
	found := 0
	for i, p := range grade.Points {
		if p.ID != d.Points[i].ID {
			t.Fatalf("mark %d is for %q, want %q", i, p.ID, d.Points[i].ID)
		}
		if p.Mark != play.MarkMiss {
			found++
		}
	}
	graded := play.Answer{Tier: 1}.Graded(d, grade)
	if found == 0 || graded.Score == nil || *graded.Score <= 0 || *graded.Score > 100 {
		t.Fatalf("%d key points found, score %v, in %+v", found, graded.Score, grade)
	}
	t.Logf("model %s: %d of %d key points found, score %d", grade.Model, found, len(d.Points), *graded.Score)
}
