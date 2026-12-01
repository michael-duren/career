package analysis

import (
	"encoding/json"
	"testing"

	"github.com/michael-duren/career-strategy/internal/llm/llmtest"
)

const testKey = llmtest.Key

// fakeAPI is the shared Messages API stand-in.
type fakeAPI = llmtest.API

// mustJSON marshals v, failing the test on error.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// newFakeAPI answers with a valid analysis until told otherwise.
func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	return llmtest.New(t, `{"actualTime":"O(n)","actualSpace":"O(n)","timeMatches":true,"spaceMatches":false,"optimal":true,"correctnessFeedback":"Claim: Check the code.","codeFeedback":"Clear names.","explanation":"One pass with a hash map."}`)
}
