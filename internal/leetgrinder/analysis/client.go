// Package analysis asks an LLM, through the Anthropic Messages API, for the
// correctness reasoning and complexity of saved Leetgrinder attempt code.
package analysis

import (
	"context"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
	"github.com/michael-duren/career-strategy/internal/llm"
)

const (
	// Timeout bounds one request.
	Timeout = llm.Timeout
	// MaxTokens caps the output, including adaptive thinking, of one request.
	MaxTokens = 16000
)

// Input is one attempt to analyse.
type Input struct {
	Correctness leetgrinder.Correctness
	// Problem is the catalog entry; it may have only Slug set.
	Problem     leetgrinder.Problem
	Language    string
	Code        string
	StatedTime  string
	StatedSpace string
}

// Error is a failed request (see llm.Error). Its message is safe to store and show.
type Error = llm.Error

// Reference reports whether the problem has a known optimum to compare
// with. Without one the model estimates it.
func (in Input) Reference() bool { return in.Problem.HasOptimal() }

// Client calls the Messages API with one model, through the client Napkin grading shares.
type Client struct {
	llm *llm.Client
}

// NewClient returns a client for key and model. baseURL and httpClient are
// optional and exist for tests. Only key is ever sent, and the client does not
// retry: the worker counts and spaces every request itself.
func NewClient(key, model, baseURL string, httpClient *http.Client) *Client {
	return &Client{llm: llm.New(llm.Options{Key: key, Model: model, ModelEnv: "LEETGRINDER_ANALYSIS_MODEL", BaseURL: baseURL, HTTP: httpClient})}
}

// Model is the model the client asks.
func (c *Client) Model() string { return c.llm.Model() }

// Analyze requests one analysis and validates the structured response.
func (c *Client) Analyze(ctx context.Context, in Input) (leetgrinder.AnalysisResult, error) {
	boundary, err := llm.NewBoundary()
	if err != nil {
		return leetgrinder.AnalysisResult{}, &Error{Message: "could not build the request", Retry: true}
	}
	text, err := c.llm.JSON(ctx, llm.Request{
		System:    systemPrompt,
		Prompt:    userPrompt(in, boundary),
		Schema:    in.schema(),
		MaxTokens: MaxTokens,
		Effort:    anthropic.OutputConfigEffortMedium,
		Refusal:   "the model declined to analyse this code",
	})
	if err != nil {
		return leetgrinder.AnalysisResult{}, err
	}
	result, err := ParseResult(text, in)
	if err != nil {
		return result, &Error{Message: "the response was invalid: " + err.Error(), Retry: true}
	}
	return result, nil
}
