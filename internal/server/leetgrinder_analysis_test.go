package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func TestLeetgrinderAnalysisSettings(t *testing.T) {
	s, db, request := leetgrinderTestServer(t)
	ctx := context.Background()
	s.config.AnalysisModel, s.config.AnalysisDailyLimit = "claude-sonnet-5", 50

	body := request("GET", "/leetgrinder/settings", nil).Body.String()
	for _, want := range []string{`id="analysis"`, "Not configured", "ANTHROPIC_API_KEY", "claude-sonnet-5", "0 of 50", "0 queued", `name="enabled" value="true" checked`, "sent to Anthropic only while analysis is on"} {
		if !strings.Contains(body, want) {
			t.Errorf("settings lack %q", want)
		}
	}
	const key = "sk-ant-render-never-0123456789"
	s.config.AnthropicAPIKey = config.Secret(key)
	body = request("GET", "/leetgrinder/settings", nil).Body.String()
	if strings.Contains(body, key) || !strings.Contains(body, "Configured") || strings.Contains(body, "Not configured") {
		t.Fatal("key rendered or status missing")
	}

	settings, _ := db.LeetgrinderSettings(ctx)
	w := request("POST", "/leetgrinder/settings/analysis", url.Values{"revision": {settings.Revision}})
	if w.Code != 303 || w.Header().Get("Location") != "/leetgrinder/settings?saved=analysis#analysis" {
		t.Fatalf("turn off: %d %s", w.Code, w.Body.String())
	}
	if settings, _ = db.LeetgrinderSettings(ctx); settings.AnalysisEnabled {
		t.Fatal("analysis still on")
	}
	if body = request("GET", "/leetgrinder/settings", nil).Body.String(); strings.Contains(body, `name="enabled" value="true" checked`) {
		t.Fatal("toggle still checked")
	}
	if w = request("POST", "/leetgrinder/settings/analysis", url.Values{"revision": {settings.Revision}, "enabled": {"yes"}}); w.Code != 400 {
		t.Fatalf("bad value: %d", w.Code)
	}
	// A rejected save keeps the submitted choice.
	if w = request("POST", "/leetgrinder/settings/analysis", url.Values{"revision": {"00000000-0000-4000-8000-000000000000"}, "enabled": {"true"}}); w.Code != 409 || !strings.Contains(w.Body.String(), `name="enabled" value="true" checked`) || !strings.Contains(w.Body.String(), "reapply your analysis choice") {
		t.Fatalf("stale revision: %d", w.Code)
	}
	if err := db.PauseLeetgrinderAnalysis(ctx, time.Now().Add(time.Hour), "Anthropic API returned 401 authentication_error: check ANTHROPIC_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if body = request("GET", "/leetgrinder/settings", nil).Body.String(); !strings.Contains(body, "<dt>Paused</dt>") || !strings.Contains(body, "check ANTHROPIC_API_KEY") {
		t.Fatal("pause not shown")
	}
	if w = request("POST", "/leetgrinder/settings/analysis", url.Values{"revision": {settings.Revision}, "enabled": {"true"}}); w.Code != 303 {
		t.Fatalf("turn on: %d", w.Code)
	}
	if settings, _ = db.LeetgrinderSettings(ctx); !settings.AnalysisEnabled {
		t.Fatal("analysis still off")
	}
}

func TestLeetgrinderAnalysisDisplayAndReanalyse(t *testing.T) {
	s, db, request := leetgrinderTestServer(t)
	ctx := context.Background()
	s.config.AnthropicAPIKey = config.Secret("sk-ant-test")
	s.config.AnalysisDailyLimit = 1
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	attempt, err := db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 20, Source: "extension", TimeComplexity: "O(n²)", SpaceComplexity: "O(1)", Code: "for i in a:\n  for j in a: pass", CodeLanguage: "python3"}, "")
	if err != nil {
		t.Fatal(err)
	}
	history := func() string { return request("GET", "/leetgrinder/problem/two-sum", nil).Body.String() }
	if body := history(); !strings.Contains(body, "Claude's assessment") || !strings.Contains(body, "Queued for analysis") || !strings.Contains(body, `id="attempt-`+attempt.ID+`"`) {
		t.Fatalf("queued card missing:\n%s", body)
	}

	job, ok, err := db.NextLeetgrinderAnalysis(ctx, now)
	if err != nil || !ok {
		t.Fatalf("job %v %v", ok, err)
	}
	f, tr := false, true
	result := leetgrinder.AnalysisResult{ActualTime: "O(n)", ActualSpace: "O(n)", TimeMatches: &f, SpaceMatches: &tr, Optimal: true, Explanation: "Uses a hash map. <script>alert(1)</script>"}
	if err = db.FinishLeetgrinderAnalysis(ctx, job, leetgrinder.AnalysisDone, 1, result, "claude-sonnet-5", "", now); err != nil {
		t.Fatal(err)
	}
	body := history()
	for _, want := range []string{"✗</span> your O(n²) does not match", "✓</span> matches your O(1)", ">O(n)</span>", "<dt>Optimal</dt>", "Assessed by claude-sonnet-5", "&lt;script&gt;", `action="/leetgrinder/problem/two-sum/attempts/` + attempt.ID + `/analysis"`, "Re-analyse"} {
		if !strings.Contains(body, want) {
			t.Errorf("history lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>alert") {
		t.Fatal("explanation not escaped")
	}
	// While requests are on hold, Re-analyse is hidden so the result is kept.
	if err = db.PauseLeetgrinderAnalysis(ctx, now.Add(time.Minute), "Anthropic API returned 402 billing_error"); err != nil {
		t.Fatal(err)
	}
	if body = history(); strings.Contains(body, "/analysis\"") || !strings.Contains(body, "Re-analyse is available once analysis resumes") || !strings.Contains(body, "Assessed by") {
		t.Error("Re-analyse offered while paused")
	}
	if err = db.PauseLeetgrinderAnalysis(ctx, now.Add(-time.Minute), ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/leetgrinder/problems", "/leetgrinder/log"} {
		if b := request("GET", path, nil).Body.String(); !strings.Contains(b, "Check complexity") {
			t.Errorf("%s lacks the complexity badge", path)
		}
	}

	// Re-analyse: session and same-origin form required.
	target := "/leetgrinder/problem/two-sum/attempts/" + attempt.ID + "/analysis"
	raw := func(origin string, session bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(""))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if session {
			r.AddCookie(&http.Cookie{Name: "session", Value: s.token()})
		}
		w := httptest.NewRecorder()
		s.RegisterRoutes().ServeHTTP(w, r)
		return w
	}
	// Without a session the request goes to sign-in, not the handler.
	if w := raw("https://example.com", false); w.Code != 401 && (w.Code != 303 || strings.Contains(w.Header().Get("Location"), "/leetgrinder")) {
		t.Errorf("no session: %d %s", w.Code, w.Header().Get("Location"))
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"cross origin": raw("https://evil.example", true),
		"no origin":    raw("", true),
	} {
		if w.Code != 403 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if state, _ := db.LeetgrinderState(ctx); !state.Analyses[attempt.ID].Done() {
		t.Fatal("rejected request changed the analysis")
	}
	w := request("POST", target, url.Values{})
	if w.Code != 303 || w.Header().Get("Location") != "/leetgrinder/problem/two-sum#attempt-"+attempt.ID {
		t.Fatalf("re-analyse: %d %s", w.Code, w.Header().Get("Location"))
	}
	state, _ := db.LeetgrinderState(ctx)
	if a := state.Analyses[attempt.ID]; a.Status != leetgrinder.AnalysisPending || a.Tries != 0 || a.ActualTime != "" {
		t.Fatalf("requeued %+v", a)
	}
	// Queued cards explain a pause or a used-up daily limit.
	if err = db.PauseLeetgrinderAnalysis(ctx, now.Add(time.Minute), "Anthropic API returned 402 billing_error"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(history(), "Analysis is paused") {
		t.Error("pause note missing")
	}
	if err = db.PauseLeetgrinderAnalysis(ctx, now.Add(-time.Minute), ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(history(), "Queued for analysis") {
		t.Error("queued note missing after the pause")
	}
	if ok, lookupErr := db.ReserveLeetgrinderAnalysisRequest(ctx, leetgrinder.Date(now, time.UTC), 1); lookupErr != nil || !ok {
		t.Fatal(ok, lookupErr)
	}
	s.now = func() time.Time { return now.Add(time.Hour) } // same day in the default zone
	if !strings.Contains(history(), "limit is used up") {
		t.Error("limit note missing")
	}
	// A replayed Re-analyse while on hold is refused and keeps the row.
	if w = request("POST", target, url.Values{}); w.Code != 409 || !strings.Contains(w.Body.String(), "limit is used up, so nothing was changed") {
		t.Errorf("re-analyse at the limit: %d", w.Code)
	}
	s.config.AnalysisDailyLimit = 50
	if b := request("GET", "/leetgrinder/problems", nil).Body.String(); strings.Contains(b, "Check complexity") {
		t.Error("badge kept after re-analyse")
	}
	if w = request("POST", "/leetgrinder/problem/two-sum/attempts/"+uuid.NewString()+"/analysis", url.Values{}); w.Code != 404 || !strings.Contains(w.Body.String(), `href="/leetgrinder/problem/two-sum#attempt-`) {
		t.Errorf("missing attempt page: %d", w.Code)
	}
	for _, bad := range []string{"/leetgrinder/problem/valid-anagram/attempts/" + attempt.ID + "/analysis", "/leetgrinder/problem/two-sum/attempts/not-a-uuid/analysis", "/leetgrinder/problem/two-sum/attempts/" + uuid.NewString() + "/analysis"} {
		if w = request("POST", bad, url.Values{}); w.Code != 404 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}

	// A failed analysis shows its error; with analysis off, queued attempts say so.
	job, _, _ = db.NextLeetgrinderAnalysis(ctx, now)
	if err = db.FinishLeetgrinderAnalysis(ctx, job, leetgrinder.AnalysisFailed, 4, leetgrinder.AnalysisResult{}, "claude-sonnet-5", "Anthropic API returned 500 api_error", now); err != nil {
		t.Fatal(err)
	}
	if body = history(); !strings.Contains(body, "Analysis failed: Anthropic API returned 500 api_error") || !strings.Contains(body, "Re-analyse") {
		t.Error("failed card missing")
	}
	s.config.AnthropicAPIKey = ""
	if _, err = db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 9, Source: "extension", TimeComplexity: "O(n)", SpaceComplexity: "O(n)", Code: "pass", CodeLanguage: "python3"}, ""); err != nil {
		t.Fatal(err)
	}
	if body = history(); !strings.Contains(body, "Analysis needs an Anthropic API key") || strings.Contains(body, "Re-analyse") {
		t.Error("no-key note missing, or Re-analyse offered without a key")
	}
	s.config.AnthropicAPIKey = config.Secret("sk-ant-test")
	settings, _ := db.LeetgrinderSettings(ctx)
	if _, err = db.UpdateLeetgrinderSettings(ctx, settings.Revision, func(s *leetgrinder.Settings) error { s.AnalysisEnabled = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if body = history(); !strings.Contains(body, "Analysis is turned off.") || strings.Contains(body, "Re-analyse") {
		t.Error("off note missing, or Re-analyse offered while off")
	}
}

func TestLeetgrinderReviseComplexity(t *testing.T) {
	s, db, request := leetgrinderTestServer(t)
	ctx := context.Background()
	s.config.AnthropicAPIKey = config.Secret("sk-ant-test")
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	attempt, err := db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 20, Source: "extension", TimeComplexity: "O(n²)", SpaceComplexity: "O(1)", Code: "seen = {}", CodeLanguage: "python3", CreatedAt: now.AddDate(0, 0, -2)}, "")
	if err != nil {
		t.Fatal(err)
	}
	history := func() string { return request("GET", "/leetgrinder/problem/two-sum", nil).Body.String() }
	target := "/leetgrinder/problem/two-sum/attempts/" + attempt.ID + "/complexity"
	if body := history(); strings.Contains(body, "Revise your complexity") {
		t.Fatal("revise offered before an assessment")
	}
	job, ok, err := db.NextLeetgrinderAnalysis(ctx, now)
	if err != nil || !ok {
		t.Fatalf("job %v %v", ok, err)
	}
	result := leetgrinder.AnalysisResult{ActualTime: "O(n)", ActualSpace: "O(n)", TimeMatches: new(false), SpaceMatches: new(false), Optimal: true, Explanation: "One pass with a hash map."}
	if err = db.FinishLeetgrinderAnalysis(ctx, job, leetgrinder.AnalysisDone, 1, result, "claude-sonnet-5", "", now.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	body := history()
	for _, want := range []string{"Revise your complexity", `action="` + target + `"`, `<option value="O(n)" selected>`} {
		if !strings.Contains(body, want) {
			t.Errorf("history lacks %q", want)
		}
	}
	if b := request("GET", "/leetgrinder/reviews", nil).Body.String(); !strings.Contains(b, "Time and space complexity judged wrong") {
		t.Fatal("problem not flagged before the revision")
	}

	state, _ := db.LeetgrinderState(ctx)
	revision := state.Attempts[0].Revision
	form := func(timeChoice, timeOther, space, rev string) url.Values {
		return url.Values{"revision": {rev}, "timeComplexity": {timeChoice}, "timeComplexityOther": {timeOther}, "spaceComplexity": {space}}
	}
	for name, tc := range map[string]struct {
		path   string
		values url.Values
		code   int
		want   string
	}{
		"bad format":      {target, form("other", "n squared", "O(n)", revision), 400, "big-O notation"},
		"missing space":   {target, form("O(n)", "", "", revision), 400, "both your time and your space"},
		"stale revision":  {target, form("O(n)", "", "O(n)", uuid.NewString()), 409, "nothing was saved"},
		"no revision":     {target, form("O(n)", "", "O(n)", ""), 409, "nothing was saved"},
		"unknown attempt": {"/leetgrinder/problem/two-sum/attempts/" + uuid.NewString() + "/complexity", form("O(n)", "", "O(n)", revision), 404, "not found"},
		"other problem":   {"/leetgrinder/problem/valid-anagram/attempts/" + attempt.ID + "/complexity", form("O(n)", "", "O(n)", revision), 404, "not found"},
	} {
		if w := request("POST", tc.path, tc.values); w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}

	w := request("POST", target, form("other", "o(n)", "O(n)", revision))
	if w.Code != 303 || w.Header().Get("Location") != "/leetgrinder/problem/two-sum#attempt-"+attempt.ID {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	state, _ = db.LeetgrinderState(ctx)
	if a := state.Attempts[0]; a.RevisedTime != "O(n)" || a.RevisedSpace != "O(n)" || a.TimeComplexity != "O(n²)" {
		t.Fatalf("revised attempt %+v", a)
	}
	if an := state.Analyses[attempt.ID]; !an.Done() {
		t.Fatalf("revision requeued the analysis %+v", an)
	}
	body = history()
	for _, want := range []string{"Revised after the assessment: time <strong>O(n)</strong>", "this assessment no longer flags the problem"} {
		if !strings.Contains(body, want) {
			t.Errorf("history after revision lacks %q", want)
		}
	}
	for _, path := range []string{"/leetgrinder/problems", "/leetgrinder/log"} {
		if b := request("GET", path, nil).Body.String(); strings.Contains(b, "Check complexity") {
			t.Errorf("%s keeps the complexity badge after the revision", path)
		}
	}
	if b := request("GET", "/leetgrinder/reviews", nil).Body.String(); strings.Contains(b, "complexity judged wrong") {
		t.Error("problem still flagged after the revision")
	}
	// The export carries the revision; once a correction retires it, it does not.
	exported := func() map[string]any {
		var out struct {
			Attempts []map[string]any `json:"attempts"`
		}
		if decodeErr := json.Unmarshal(request("GET", "/leetgrinder/export", nil).Body.Bytes(), &out); decodeErr != nil || len(out.Attempts) != 1 {
			t.Fatalf("export %+v %v", out, decodeErr)
		}
		return out.Attempts[0]
	}
	if a := exported(); a["revisedTimeComplexity"] != "O(n)" || a["revisedSpaceComplexity"] != "O(n)" || a["revisedAt"] == nil || a["timeComplexity"] != "O(n²)" {
		t.Errorf("export with a revision %+v", a)
	}
	state, _ = db.LeetgrinderState(ctx)
	correction := state.Attempts[0]
	correction.SpaceComplexity = "O(n)"
	if _, err = db.SaveLeetgrinderAttempt(ctx, correction, correction.Revision); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"revisedTimeComplexity", "revisedSpaceComplexity", "revisedAt"} {
		if _, ok := exported()[key]; ok {
			t.Errorf("export keeps %s after the revision was retired", key)
		}
	}
	// The form opened before the revision is stale now.
	if w = request("POST", target, form("O(n)", "", "O(n)", revision)); w.Code != 409 {
		t.Errorf("replayed revision: %d", w.Code)
	}
}
