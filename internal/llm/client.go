// Package llm is the Anthropic Messages API client that Leetgrinder's complexity analysis and
// Napkin's design grading share: one model, structured output against a JSON schema, no SDK
// retries (the workers count and space every request), and errors that are safe to store and
// show because they never carry the API key, the request or the response body.
package llm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// Timeout bounds one request.
const Timeout = 5 * time.Minute

// ConfigPause is how long every worker of a feature waits after an error that would hit every
// request (bad key, permissions, billing, model, or a 400) before sending again.
const ConfigPause = 15 * time.Minute

// Error is a failed request. Its message is safe to store and show: it never contains the API
// key, the request body, or the response body.
type Error struct {
	Message string
	// Retry reports whether a later request may succeed.
	Retry bool
	// Pause asks the worker to stop sending for a while: the error is likely to hit every request
	// (configuration, account, or a request shape the model rejects).
	Pause bool
	// Config marks a certain configuration problem (key, permissions, billing, or model); it does
	// not count as a try.
	Config bool
}

func (e *Error) Error() string { return e.Message }

// Options configure a Client.
type Options struct {
	// Key is ANTHROPIC_API_KEY.
	Key   string
	Model string
	// ModelEnv names the variable that sets Model, for the hint on a 404.
	ModelEnv string
	// BaseURL and HTTP are optional and exist for tests.
	BaseURL string
	HTTP    *http.Client
}

// Client calls the Messages API with one model.
type Client struct {
	api      anthropic.Client
	model    string
	key      string
	modelEnv string
}

// New returns a client. The SDK's environment defaults are disabled, so only the key in o is
// ever sent, and the SDK does not retry.
func New(o Options) *Client {
	httpClient := o.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: Timeout + 10*time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(o.Key),
		option.WithHTTPClient(httpClient),
		option.WithMaxRetries(0),
		option.WithRequestTimeout(Timeout),
	}
	if o.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(o.BaseURL))
	}
	return &Client{api: anthropic.NewClient(opts...), model: o.Model, key: o.Key, modelEnv: o.ModelEnv}
}

// Model is the model the client asks.
func (c *Client) Model() string { return c.model }

// Request is one structured-output request.
type Request struct {
	System string
	// Prompt is the user message. Untrusted text in it must be fenced with a NewBoundary value.
	Prompt string
	// Schema is the JSON schema the API holds the answer to; the caller still validates it.
	Schema    map[string]any
	MaxTokens int64
	Effort    anthropic.OutputConfigEffort
	// Refusal is the error message when the model declines.
	Refusal string
}

// JSON sends r with adaptive thinking and returns the text of the answer, which the API held to
// r.Schema. Every failure is an *Error.
func (c *Client) JSON(ctx context.Context, r Request) (string, error) {
	adaptive := anthropic.ThinkingConfigAdaptiveParam{}
	msg, err := c.api.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: r.MaxTokens,
		System:    []anthropic.TextBlockParam{{Text: r.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(r.Prompt))},
		Thinking:  anthropic.ThinkingConfigParamUnion{OfAdaptive: &adaptive},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: r.Effort,
			Format: anthropic.JSONOutputFormatParam{Schema: r.Schema},
		},
	})
	if err != nil {
		return "", c.requestError(err)
	}
	switch msg.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonRefusal:
		return "", &Error{Message: r.Refusal}
	case anthropic.StopReasonMaxTokens:
		return "", &Error{Message: "the response was cut off at the output token limit"}
	default:
		return "", &Error{Message: "the response ended unexpectedly (" + safeWord(string(msg.StopReason)) + ")", Retry: true}
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if b, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(b.Text)
		}
	}
	return text.String(), nil
}

// requestError maps an SDK error onto a safe summary. Only the status code and error type of an
// API error are kept, never its body or request.
func (c *Client) requestError(err error) *Error {
	if apiErr, ok := errors.AsType[*anthropic.Error](err); ok {
		msg := fmt.Sprintf("Anthropic API returned %d", apiErr.StatusCode)
		if t := safeWord(string(apiErr.Type())); t != "" {
			msg += " " + t
		}
		switch apiErr.StatusCode {
		case http.StatusUnauthorized:
			msg += ": check ANTHROPIC_API_KEY"
		case http.StatusNotFound:
			if c.modelEnv != "" {
				msg += ": check " + c.modelEnv
			}
		}
		switch apiErr.StatusCode {
		case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound:
			return &Error{Message: msg, Retry: true, Pause: true, Config: true}
		case http.StatusBadRequest:
			// Inputs are bounded, so a 400 usually means the model or account cannot serve this
			// request shape (or credit ran out). It still counts as a try, so one bad input cannot
			// block the queue.
			return &Error{Message: msg, Retry: true, Pause: true}
		}
		retry := apiErr.StatusCode == http.StatusRequestTimeout || apiErr.StatusCode == http.StatusConflict || apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode >= 500
		return &Error{Message: msg, Retry: retry}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Message: "Anthropic API request timed out", Retry: true}
	}
	if errors.Is(err, context.Canceled) {
		return &Error{Message: "Anthropic API request was cancelled", Retry: true}
	}
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		if urlErr.Timeout() {
			return &Error{Message: "Anthropic API request timed out", Retry: true}
		}
		err = urlErr.Err
	}
	return &Error{Message: Redact("Anthropic API request failed: "+err.Error(), c.key), Retry: true}
}

// Failure is how a worker records a failed request.
type Failure struct {
	// Message is redacted and safe to store.
	Message string
	Retry   bool
	// Pause asks every worker of the feature to wait ConfigPause.
	Pause bool
	// Config marks a certain configuration problem, which does not count as a try.
	Config bool
	// Tries is the try count to store: one more than before, except after a certain
	// configuration error, which is not the input's fault.
	Tries int
}

// Classify reads a failed request's error for a worker. tries is the count before this request,
// and key is redacted from the message.
func Classify(err error, tries int, key string) Failure {
	out := Failure{Message: "the request failed", Retry: true, Tries: tries + 1}
	if e, ok := errors.AsType[*Error](err); ok {
		out.Message, out.Retry, out.Pause, out.Config = e.Message, e.Retry, e.Pause, e.Config
		if e.Config {
			out.Tries = tries
		}
	}
	out.Message = Redact(out.Message, key)
	return out
}

// Redact removes the key from s.
func Redact(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "[redacted]")
}

// safeWord keeps an identifier such as an error type short and printable.
func safeWord(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}

// NewBoundary returns a random value to fence untrusted text in a prompt with, so the text
// cannot close the fence itself.
func NewBoundary() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
