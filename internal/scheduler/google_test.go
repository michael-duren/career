package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoogleBusyExcludesOutputAndRejectsPartialErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body.Items) != 1 || body.Items[0].ID != "input" {
			t.Errorf("items = %+v", body.Items)
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"calendars":{"input":{"errors":[{"reason":"notFound"}]}}}`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	c := GoogleClient{HTTP: server.Client(), APIBase: server.URL}
	_, err := c.FreeBusy(context.Background(), "token", []string{"input", "output"}, "output", time.Now(), time.Now().Add(time.Hour))
	if err == nil {
		t.Fatal("partial Google availability must fail closed")
	}
}
func TestGoogleEventRetryUsesStableIdentity(t *testing.T) {
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method)
		if !strings.HasSuffix(r.URL.Path, GoogleEventID("account", "session")) && r.Method != http.MethodPost {
			t.Errorf("unstable path: %s", r.URL.Path)
		}
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNotFound)
			writeEmptyJSON(t, w)
			return
		}
		var event GoogleEvent
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
		}
		if event.ID != GoogleEventID("account", "session") {
			t.Errorf("event ID = %s", event.ID)
		}
		w.WriteHeader(http.StatusConflict)
		writeEmptyJSON(t, w)
	}))
	defer server.Close()
	c := GoogleClient{HTTP: server.Client(), APIBase: server.URL}
	err := c.UpsertEvent(context.Background(), "token", "calendar", GoogleEvent{ID: GoogleEventID("account", "session")})
	if err == nil {
		t.Fatal("unresolved conflict should remain retryable")
	}
	if len(calls) != 3 {
		t.Fatalf("want PUT POST PUT, got %v", calls)
	}
}
func TestGoogleSecretEncryption(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	raw := []byte(`{"refresh_token":"private"}`)
	sealed, err := SealGoogleSecret(key, raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "private") {
		t.Fatal("plaintext credential")
	}
	opened, err := OpenGoogleSecret(key, sealed)
	if err != nil || string(opened) != string(raw) {
		t.Fatalf("round trip: %s %v", opened, err)
	}
	sealed[len(sealed)-1] ^= 1
	if _, err = OpenGoogleSecret(key, sealed); err == nil {
		t.Fatal("tampered credential accepted")
	}
}

func TestGoogleBusyReturnsIntervalsAndSkipsEmptySelection(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if _, err := w.Write([]byte(`{"calendars":{"input":{"busy":[{"start":"2026-09-28T10:00:00Z","end":"2026-09-28T11:00:00Z"}]}}}`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	c := GoogleClient{HTTP: server.Client(), APIBase: server.URL}
	from := instant("2026-09-28T00:00:00Z")
	busy, err := c.FreeBusy(context.Background(), "token", []string{"input", "input", "output"}, "output", from, from.Add(24*time.Hour))
	if err != nil || len(busy) != 1 || busy[0].CalendarID != "input" || busy[0].End.Sub(busy[0].Start) != time.Hour {
		t.Fatalf("busy=%+v err=%v", busy, err)
	}
	busy, err = c.FreeBusy(context.Background(), "token", []string{"output"}, "output", from, from.Add(time.Hour))
	if err != nil || len(busy) != 0 || calls != 1 {
		t.Fatalf("output exclusion: %+v %v calls=%d", busy, err, calls)
	}
}

func TestGoogleAuthorizationRevokedRequiresReconnect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		if _, err := w.Write([]byte(`{"error":"invalid_grant"}`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	c := GoogleClient{HTTP: server.Client(), TokenURL: server.URL, APIBase: server.URL}
	if _, err := c.Token(context.Background(), nil); !errors.Is(err, ErrGoogleReconnect) {
		t.Fatalf("refresh error=%v", err)
	}
	if _, err := c.Calendars(context.Background(), "expired"); !errors.Is(err, ErrGoogleReconnect) {
		t.Fatalf("calendar error=%v", err)
	}
}

func TestGoogleDeletedEventSignalsNewIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusConflict)
		} else {
			w.WriteHeader(http.StatusGone)
		}
		writeEmptyJSON(t, w)
	}))
	defer server.Close()
	c := GoogleClient{HTTP: server.Client(), APIBase: server.URL}
	if err := c.UpsertEvent(context.Background(), "token", "calendar", GoogleEvent{ID: "deleted"}); !errors.Is(err, ErrGoogleEventDeleted) {
		t.Fatalf("deleted event=%v", err)
	}
}

// writeEmptyJSON writes an empty JSON object body.
func writeEmptyJSON(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	if _, err := w.Write([]byte(`{}`)); err != nil {
		t.Error(err)
	}
}

func TestUserMessage(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{ErrGoogleEventDeleted, "Google event was deleted and needs a new identity"},
		{ErrGoogleReconnect, "Google authorization expired; reconnect your account"},
		{errGoogleUnavailable, "Google Calendar is unavailable; retry your saved draft"},
		{errGoogleAuthUnavailable, "Google authorization is unavailable"},
		{errGoogleInvalidAuth, "Google returned an invalid authorization"},
		{errGoogleNoIdentity, "Google account identity is missing"},
		{errGoogleTooManyCals, "Google calendar list exceeds supported size"},
		{errGoogleNoCalendar, "Google did not return a destination calendar"},
		{errGoogleIncomplete, "Google availability is incomplete; check selected calendars and retry"},
		{errGoogleInvalidBusy, "Google returned invalid busy times"},
		{fmt.Errorf("%w: Google credentials cannot be decrypted; restore the scheduler key or reconnect", ErrGoogleReconnect), "Google authorization expired; reconnect your account: Google credentials cannot be decrypted; restore the scheduler key or reconnect"},
		{errTooManyBusyCalendars, "select at most 50 busy calendars"},
		{googleError{Status: http.StatusInternalServerError}, "Google Calendar request failed (HTTP 500)"},
		{errInvalidSealed, "invalid encrypted Google credentials"},
		{nil, ""},
	} {
		if got := UserMessage(tc.err); got != tc.want {
			t.Errorf("UserMessage(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

// TestEveryGoogleErrorHasUserMessage fails when a Google sentinel error has no
// userMessages entry. When you add an errGoogle* or ErrGoogle* sentinel, add
// it to googleSentinels below and to userMessages in google.go.
func TestEveryGoogleErrorHasUserMessage(t *testing.T) {
	googleSentinels := map[string]error{
		"ErrGoogleEventDeleted":    ErrGoogleEventDeleted,
		"ErrGoogleReconnect":       ErrGoogleReconnect,
		"errGoogleUnavailable":     errGoogleUnavailable,
		"errGoogleAuthUnavailable": errGoogleAuthUnavailable,
		"errGoogleInvalidAuth":     errGoogleInvalidAuth,
		"errGoogleNoIdentity":      errGoogleNoIdentity,
		"errGoogleTooManyCals":     errGoogleTooManyCals,
		"errGoogleNoCalendar":      errGoogleNoCalendar,
		"errGoogleIncomplete":      errGoogleIncomplete,
		"errGoogleInvalidBusy":     errGoogleInvalidBusy,
	}
	declared := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				value, isValue := spec.(*ast.ValueSpec)
				if !isValue {
					continue
				}
				for _, ident := range value.Names {
					if strings.HasPrefix(ident.Name, "errGoogle") || strings.HasPrefix(ident.Name, "ErrGoogle") {
						declared[ident.Name] = true
					}
				}
			}
		}
	}
	for ident := range declared {
		if _, ok := googleSentinels[ident]; !ok {
			t.Errorf("%s is not in googleSentinels; add it there and to userMessages", ident)
		}
	}
	for ident, sentinel := range googleSentinels {
		if !declared[ident] {
			t.Errorf("googleSentinels lists %s, which is not declared", ident)
		}
		mapped := false
		for _, m := range userMessages {
			if errors.Is(m.err, sentinel) {
				mapped = true
			}
		}
		if !mapped {
			t.Errorf("%s has no userMessages entry", ident)
		}
	}
}
