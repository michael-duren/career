package llm

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/michael-duren/career-strategy/internal/llm/llmtest"
)

func TestNewBoundary(t *testing.T) {
	a, err := NewBoundary()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewBoundary()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 24 || a == b {
		t.Errorf("boundaries %q %q", a, b)
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		name  string
		err   error
		tries int
		want  Failure
	}{
		{"retryable", &Error{Message: "busy", Retry: true}, 1, Failure{Message: "busy", Retry: true, Tries: 2}},
		{"final", &Error{Message: "declined"}, 0, Failure{Message: "declined", Tries: 1}},
		{"config keeps the try count and pauses", &Error{Message: "401", Retry: true, Pause: true, Config: true}, 2, Failure{Message: "401", Retry: true, Pause: true, Config: true, Tries: 2}},
		{"key redacted", &Error{Message: "failed " + llmtest.Key, Retry: true}, 0, Failure{Message: "failed [redacted]", Retry: true, Tries: 1}},
		{"other error", errors.New("boom " + llmtest.Key), 0, Failure{Message: "the request failed", Retry: true, Tries: 1}},
	} {
		if got := Classify(c.err, c.tries, llmtest.Key); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestJSONStopReasons(t *testing.T) {
	api := llmtest.New(t, `{"ok":true}`)
	c := New(Options{Key: llmtest.Key, Model: "claude-sonnet-5", ModelEnv: "TEST_MODEL", BaseURL: api.URL})
	r := Request{System: "s", Prompt: "p", Schema: map[string]any{"type": "object"}, MaxTokens: 100, Refusal: "declined here"}
	if text, err := c.JSON(context.Background(), r); err != nil || text != `{"ok":true}` || c.Model() != "claude-sonnet-5" {
		t.Fatalf("text %q %v", text, err)
	}
	api.Answer("{}", "refusal")
	var e *Error
	if _, err := c.JSON(context.Background(), r); !errors.As(err, &e) || e.Message != "declined here" || e.Retry {
		t.Errorf("refusal: %v", err)
	}
	api.Reply(404, `{"type":"error","error":{"type":"not_found_error","message":"model"}}`)
	if _, err := c.JSON(context.Background(), r); !errors.As(err, &e) || !strings.Contains(e.Message, "check TEST_MODEL") || !e.Config {
		t.Errorf("404: %v", err)
	}
}
