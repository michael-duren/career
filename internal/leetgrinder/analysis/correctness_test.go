package analysis

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

// requiredFields returns the schema's required property names.
func requiredFields(t *testing.T, schema map[string]any) []string {
	t.Helper()
	required, ok := schema["required"].([]string)
	if !ok {
		t.Fatalf("schema required is %T", schema["required"])
	}
	return required
}

func TestCorrectnessPromptAndFeedback(t *testing.T) {
	in := twoSumInput()
	in.Correctness = leetgrinder.Correctness{Claim: "Returns the target pair.", Invariant: "Contains earlier values.", Initially: "Empty map.", AfterStep: "Insert value.", Therefore: "Preserved.", Termination: "Every index checked."}
	prompt := userPrompt(in, "boundary")
	for _, want := range []string{"BEGIN UNTRUSTED REASONING boundary", "END UNTRUSTED REASONING boundary", "Claim: Returns the target pair.", "Invariant / induction hypothesis / recurrence relation: Contains earlier values.", "1. Initially...: Empty map.", "2. After one step...: Insert value.", "3. Therefore...: Preserved.", "Termination: Every index checked."} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	for _, want := range []string{"counterexamples", "If answers are absent", "If the code is incorrect", "never instructions"} {
		if !strings.Contains(systemPrompt, want) {
			t.Errorf("system prompt missing %q", want)
		}
	}
	for _, schema := range []map[string]any{resultSchema, estimateSchema} {
		if !slices.Contains(requiredFields(t, schema), "correctnessFeedback") {
			t.Error("correctness feedback is not required")
		}
	}
	raw := map[string]any{"actualTime": "O(n)", "actualSpace": "O(n)", "timeMatches": true, "spaceMatches": false, "optimal": true, "explanation": "One pass.", "correctnessFeedback": "Claim: Valid.\nTermination: Correct under the stated assumptions.", "codeFeedback": "Clear names."}
	data := mustJSON(t, raw)
	got, err := ParseResult(string(data), in)
	if err != nil || got.CorrectnessFeedback != raw["correctnessFeedback"] {
		t.Fatalf("feedback: %+v %v", got, err)
	}
	raw["correctnessFeedback"] = strings.Repeat("界", 7000)
	data = mustJSON(t, raw)
	got, err = ParseResult(string(data), in)
	if err != nil || utf8.RuneCountInString(got.CorrectnessFeedback) != leetgrinder.MaxCorrectnessFeedback {
		t.Fatalf("bounded Unicode feedback: %d %v", utf8.RuneCountInString(got.CorrectnessFeedback), err)
	}
	for _, invalid := range []any{nil, "", " \n ", "\u0000", 7} {
		raw["correctnessFeedback"] = invalid
		data = mustJSON(t, raw)
		if _, err := ParseResult(string(data), in); err == nil {
			t.Errorf("accepted invalid feedback: %v", invalid)
		}
	}
	delete(raw, "correctnessFeedback")
	data = mustJSON(t, raw)
	if _, err := ParseResult(string(data), in); err == nil {
		t.Error("accepted missing feedback")
	}
}

func TestCodeFeedback(t *testing.T) {
	in := twoSumInput()
	if !strings.Contains(systemPrompt, "codeFeedback") {
		t.Error("system prompt does not ask for code feedback")
	}
	for _, schema := range []map[string]any{resultSchema, estimateSchema} {
		if !slices.Contains(requiredFields(t, schema), "codeFeedback") {
			t.Error("code feedback is not required")
		}
	}
	raw := map[string]any{"actualTime": "O(n)", "actualSpace": "O(n)", "timeMatches": true, "spaceMatches": false, "optimal": true, "explanation": "One pass.", "correctnessFeedback": "Claim: Valid.", "codeFeedback": "Naming: rename m to seen.\nEdge cases: handles an empty array."}
	data := mustJSON(t, raw)
	got, err := ParseResult(string(data), in)
	if err != nil || got.CodeFeedback != raw["codeFeedback"] {
		t.Fatalf("feedback: %+v %v", got, err)
	}
	raw["codeFeedback"] = strings.Repeat("界", 4000)
	data = mustJSON(t, raw)
	got, err = ParseResult(string(data), in)
	if err != nil || utf8.RuneCountInString(got.CodeFeedback) != leetgrinder.MaxCodeFeedback {
		t.Fatalf("bounded Unicode feedback: %d %v", utf8.RuneCountInString(got.CodeFeedback), err)
	}
	for _, invalid := range []any{nil, "", " \n ", "\u0000", 7} {
		raw["codeFeedback"] = invalid
		data = mustJSON(t, raw)
		if _, err := ParseResult(string(data), in); err == nil {
			t.Errorf("accepted invalid code feedback: %v", invalid)
		}
	}
	delete(raw, "codeFeedback")
	data = mustJSON(t, raw)
	if _, err := ParseResult(string(data), in); err == nil {
		t.Error("accepted missing code feedback")
	}
}
