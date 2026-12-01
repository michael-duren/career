// Package grader grades Napkin design answers with Claude (docs/napkin/spec.md, "Claude
// grading"), on the Messages API client Leetgrinder's analysis shares (internal/llm): it builds
// the request with the answer fenced as untrusted data, validates the structured response, and
// runs the background worker that grades pending answers one request at a time.
package grader

import (
	"context"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/michael-duren/career-strategy/internal/llm"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
)

// MaxTokens caps the output, including adaptive thinking, of one request.
const MaxTokens = 16000

// ModelEnv is the variable that sets the grading model.
const ModelEnv = "NAPKIN_GRADER_MODEL"

// Client grades design answers with one model.
type Client struct {
	llm *llm.Client
}

// NewClient returns a client for key and model. baseURL and httpClient are optional and exist for
// tests. Only key is ever sent, and the client does not retry: the worker spaces every request.
func NewClient(key, model, baseURL string, httpClient *http.Client) *Client {
	return &Client{llm: llm.New(llm.Options{Key: key, Model: model, ModelEnv: ModelEnv, BaseURL: baseURL, HTTP: httpClient})}
}

// Model is the model the client asks.
func (c *Client) Model() string { return c.llm.Model() }

// Grade requests one grade of answer against d and validates it. Failures are *llm.Error values
// whose messages are safe to store.
func (c *Client) Grade(ctx context.Context, d *scenarios.DesignQuestion, answer string) (play.AIGrade, error) {
	boundary, err := llm.NewBoundary()
	if err != nil {
		return play.AIGrade{}, &llm.Error{Message: "could not build the request", Retry: true}
	}
	text, err := c.llm.JSON(ctx, llm.Request{
		System:    systemPrompt,
		Prompt:    userPrompt(d, answer, boundary),
		Schema:    schema(d),
		MaxTokens: MaxTokens,
		Effort:    anthropic.OutputConfigEffortMedium,
		Refusal:   "the model declined to grade this answer",
	})
	if err != nil {
		return play.AIGrade{}, err
	}
	grade, err := ParseGrade(text, d, answer)
	if err != nil {
		return play.AIGrade{}, &llm.Error{Message: "the response was invalid: " + err.Error(), Retry: true}
	}
	grade.Model = c.Model()
	return grade, nil
}
