// Package llmtest is an httptest stand-in for the Anthropic Messages API, shared by the tests of
// the packages built on internal/llm.
package llmtest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Key is an API key for tests; responses and errors must never contain it.
const Key = "sk-ant-test-secret-key-0123456789"

// API records requests and answers each with the configured reply.
type API struct {
	*httptest.Server

	mu       sync.Mutex
	requests []Request
	status   int
	// body is the raw response body; empty sends a message with text.
	body string
	text string
	stop string
	// hook runs during each request, before the reply.
	hook func()
}

// Request is one recorded request.
type Request struct {
	Path   string
	Header http.Header
	Body   map[string]any
}

// New starts a fake that answers every request with text as the model's end_turn answer. It
// closes with the test.
func New(t *testing.T, text string) *API {
	t.Helper()
	f := &API{status: http.StatusOK, stop: "end_turn", text: text}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

// Reply answers the next requests with status and a raw body, such as an API error.
func (f *API) Reply(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

// Answer answers the next requests with text as the model's answer and stop as its stop reason.
func (f *API) Answer(text, stop string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body, f.text, f.stop = http.StatusOK, "", text, stop
}

// OnRequest runs hook during each request, before the reply.
func (f *API) OnRequest(hook func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hook = hook
}

// Take returns the requests recorded since the last Take.
func (f *API) Take() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.requests
	f.requests = nil
	return out
}

func (f *API) serve(w http.ResponseWriter, r *http.Request) {
	// A failed read leaves raw short; the JSON below then fails and the body is recorded as nil.
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	// A body that is not JSON is recorded as nil, and the test fails on what it expected.
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	f.requests = append(f.requests, Request{r.URL.Path, r.Header.Clone(), body})
	status, reply, text, stop, hook := f.status, f.body, f.text, f.stop, f.hook
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if reply == "" {
		content := []map[string]any{{"type": "thinking", "thinking": "", "signature": "sig"}, {"type": "text", "text": text}}
		b, err := json.Marshal(map[string]any{"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-sonnet-5", "content": content, "stop_reason": stop, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 10, "output_tokens": 20}})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		reply = string(b)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The test reads what it needs from the client side; a failed write shows up there.
	_, _ = w.Write([]byte(reply))
}
