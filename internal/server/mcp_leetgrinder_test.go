package server

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func TestMCPLeetgrinderTools(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	// Saved attempts get the database's time, so this test runs on the real
	// clock.
	now := time.Now().UTC()
	date := now.Format(time.DateOnly)
	monday := func(t time.Time) time.Time {
		d := leetgrinder.Date(t, time.UTC)
		return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	}
	weekOf := monday(now).Format(time.DateOnly)
	// Trends start at the first attempt's week, 20 days back: three weeks
	// before this one, or two when today is Sunday.
	trendWeeks := min(4, int(monday(now).Sub(monday(now.AddDate(0, 0, -20))).Hours()/24/7)+1)
	ctx := context.Background()
	settings, err := db.LeetgrinderSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.UpdateLeetgrinderSettings(ctx, settings.Revision, func(v *leetgrinder.Settings) error {
		v.Timezone, v.Goal = "UTC", leetgrinder.DailyGoal{New: 1, Review: 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Two problems struggled 20 days ago: both due, one picked for today.
	for _, slug := range []string{"two-sum", "valid-anagram"} {
		a := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: slug, Outcome: "struggled", Minutes: 30, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}
		if _, err = db.SaveLeetgrinderAttempt(ctx, a, ""); err != nil {
			t.Fatal(err)
		}
		if _, err = db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1 WHERE id=$2", now.AddDate(0, 0, -20), a.ID); err != nil {
			t.Fatal(err)
		}
	}
	token := func(scope string) string {
		clientID := h.register(testCallback)
		verifier := strings.Repeat("lg"+scope, 10)
		code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), scope).Query().Get("code")
		status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
		if status != 200 {
			t.Fatal(status, tokens)
		}
		return as[string](t, tokens["access_token"])
	}
	call := connectMCP(t, h, token("write"))

	today, failed := call("get_leetgrinder_today", nil)
	if failed || today["date"] != date || today["met"] != false || today["alsoDue"] != float64(1) {
		t.Fatal(today)
	}
	picks := as[[]any](t, today["reviewPicks"])
	if len(picks) != 1 || as[map[string]any](t, picks[0])["reason"] == "" || as[map[string]any](t, today["goal"])["review"] != float64(1) {
		t.Fatal("picks", today)
	}
	picked := as[string](t, as[map[string]any](t, picks[0])["slug"])

	reviews, failed := call("list_leetgrinder_reviews", map[string]any{"days": 3})
	if failed || reviews["total"] != float64(2) {
		t.Fatal(reviews)
	}
	first := as[map[string]any](t, as[[]any](t, reviews["reviews"])[0])
	if first["slug"] != picked || first["todaysPick"] != true || first["due"] != true || first["flagged"] != true || first["lastOutcome"] != "struggled" {
		t.Fatal("review order", reviews)
	}
	// days 0 lists only today's; limit caps the list, not the total.
	if only, callFailed := call("list_leetgrinder_reviews", map[string]any{"days": 0, "limit": 1}); callFailed || only["days"] != float64(0) || only["total"] != float64(2) || len(as[[]any](t, only["reviews"])) != 1 {
		t.Fatal(only)
	}
	for _, bad := range []map[string]any{{"days": 31}, {"days": -1}, {"limit": 101}, {"limit": -1}} {
		if out, callFailed := call("list_leetgrinder_reviews", bad); !callFailed || !strings.Contains(as[string](t, out["error"]), "days must be") {
			t.Fatal(bad, out)
		}
	}

	// Logging from chat: NeetCode links resolve, complexity is required for
	// a solve, and the attempt counts like any other.
	if out, callFailed := call("log_leetgrinder_attempt", map[string]any{"problem": "group-anagrams", "outcome": "solved", "minutes": 20}); !callFailed || !strings.Contains(as[string](t, out["error"]), "complexity") {
		t.Fatal(out)
	}
	if out, callFailed := call("log_leetgrinder_attempt", map[string]any{"problem": "https://example.com/x", "outcome": "solved", "minutes": 20}); !callFailed || !strings.Contains(as[string](t, out["error"]), "invalid") {
		t.Fatal(out)
	}
	id := uuid.NewString()
	args := map[string]any{"id": id, "problem": "https://neetcode.io/problems/two-integer-sum", "outcome": "solved", "minutes": 12, "timeComplexity": "O(n)", "spaceComplexity": "O(n)", "code": "def f(): pass", "codeLanguage": "python3"}
	logged, failed := call("log_leetgrinder_attempt", args)
	if failed || logged["problemSlug"] != "two-sum" || logged["id"] != id || logged["kind"] != "review" || logged["warning"] != nil || logged["historyUrl"] != testOrigin+"/leetgrinder/problem/two-sum" {
		t.Fatal(logged)
	}
	// A problem never seen before is logged with a warning, in case of a typo.
	freshArgs := map[string]any{"id": uuid.NewString(), "problem": "some-made-up-problem", "outcome": "unfinished", "minutes": 5}
	fresh, failed := call("log_leetgrinder_attempt", freshArgs)
	if failed || fresh["kind"] != "new" || !strings.Contains(as[string](t, fresh["warning"]), "some-made-up-problem") {
		t.Fatal(fresh)
	}
	// A retry after a lost response still warns: the problem is still unchecked.
	if again, callFailed := call("log_leetgrinder_attempt", freshArgs); callFailed || again["warning"] == nil {
		t.Fatal(again)
	}
	// The same id with the same values is not logged twice; changed values are refused.
	if again, callFailed := call("log_leetgrinder_attempt", args); callFailed || again["id"] != id {
		t.Fatal(again)
	}
	args["minutes"] = 13
	if out, callFailed := call("log_leetgrinder_attempt", args); !callFailed || !strings.Contains(as[string](t, out["error"]), "different values") {
		t.Fatal(out)
	}
	var count int
	var source string
	if err = db.DB.QueryRow("SELECT count(*), max(source) FROM leetgrinder_attempts WHERE problem_slug='two-sum' AND created_at > $1", now.AddDate(0, 0, -1)).Scan(&count, &source); err != nil || count != 1 || source != "mcp" {
		t.Fatalf("saved %d attempts from %q: %v", count, source, err)
	}

	stats, failed := call("get_leetgrinder_stats", map[string]any{"weeks": 4})
	if failed {
		t.Fatal(stats)
	}
	if topics := as[[]any](t, stats["topics"]); len(topics) == 0 {
		t.Fatal("topics", stats)
	}
	weeks := as[[]any](t, stats["weeklyTrends"])
	if len(weeks) != trendWeeks {
		t.Fatal("weeks", trendWeeks, stats)
	}
	this := as[map[string]any](t, weeks[len(weeks)-1])
	if this["weekOf"] != weekOf || this["problemsSolved"] != float64(1) || this["independentRate"] != float64(1) {
		t.Fatal("this week", this)
	}
	if out, callFailed := call("get_leetgrinder_stats", map[string]any{"weeks": 27}); !callFailed {
		t.Fatal(out)
	}

	// A read-only connection reads but cannot log.
	read := connectMCP(t, h, token("read"))
	if out, callFailed := read("get_leetgrinder_today", nil); callFailed {
		t.Fatal(out)
	}
	var before, after int
	if err = db.DB.QueryRow("SELECT count(*) FROM leetgrinder_attempts").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if out, callFailed := read("log_leetgrinder_attempt", map[string]any{"problem": "two-sum", "outcome": "unfinished", "minutes": 5}); !callFailed || !strings.Contains(strings.ToLower(as[string](t, out["error"])), "edit") {
		t.Fatal(out)
	}
	if err = db.DB.QueryRow("SELECT count(*) FROM leetgrinder_attempts").Scan(&after); err != nil || after != before {
		t.Fatalf("read-only call saved an attempt: %d -> %d %v", before, after, err)
	}
}

// Logging can be the day's first access: the attempt counts as a review and
// the day is planned with it as today's pick.
func TestMCPLeetgrinderLogFirst(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	ctx := context.Background()
	settings, err := db.LeetgrinderSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.UpdateLeetgrinderSettings(ctx, settings.Revision, func(v *leetgrinder.Settings) error { v.Timezone = "UTC"; return nil }); err != nil {
		t.Fatal(err)
	}
	a := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "struggled", Minutes: 30, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}
	if _, err = db.SaveLeetgrinderAttempt(ctx, a, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=now()-interval '20 days' WHERE id=$1", a.ID); err != nil {
		t.Fatal(err)
	}
	clientID := h.register(testCallback)
	verifier := strings.Repeat("first", 10)
	code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), "write").Query().Get("code")
	status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
	if status != 200 {
		t.Fatal(status, tokens)
	}
	call := connectMCP(t, h, as[string](t, tokens["access_token"]))
	logged, failed := call("log_leetgrinder_attempt", map[string]any{"problem": "two-sum", "outcome": "unfinished", "minutes": 10})
	if failed || logged["kind"] != "review" {
		t.Fatal(logged)
	}
	// Today is planned, with the review as its pick.
	var picks int
	if err = db.DB.QueryRow("SELECT count(*) FROM leetgrinder_review_plan WHERE problem_slug='two-sum'").Scan(&picks); err != nil || picks != 1 {
		t.Fatalf("picks %d: %v", picks, err)
	}
}

func TestMCPLeetgrinderQuickReview(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	ctx := context.Background()
	settings, err := db.LeetgrinderSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// No spot checks, so the outcome is deterministic.
	if _, err = db.UpdateLeetgrinderSettings(ctx, settings.Revision, func(v *leetgrinder.Settings) error {
		v.Timezone, v.SpotCheckRate = "UTC", 0
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"two-sum", "valid-anagram", "binary-search"} {
		a := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: slug, Outcome: "struggled", Minutes: 30, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}
		if _, err = db.SaveLeetgrinderAttempt(ctx, a, ""); err != nil {
			t.Fatal(err)
		}
		if _, err = db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1,marked_at=$1 WHERE id=$2", time.Now().AddDate(0, 0, -20), a.ID); err != nil {
			t.Fatal(err)
		}
	}
	clientID := h.register(testCallback)
	verifier := strings.Repeat("lgquick", 10)
	code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), "write").Query().Get("code")
	status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
	if status != 200 {
		t.Fatal(status, tokens)
	}
	call := connectMCP(t, h, as[string](t, tokens["access_token"]))

	reviews, failed := call("list_leetgrinder_reviews", map[string]any{"days": 0})
	if failed || reviews["total"] != float64(3) {
		t.Fatal(reviews)
	}
	for _, r := range as[[]any](t, reviews["reviews"]) {
		if r := as[map[string]any](t, r); r["suggestedMode"] != "full" || r["requiredMode"] != nil || r["spotCheck"] != nil {
			t.Fatal("struggled problems suggest a full review", r)
		}
	}
	for _, bad := range []map[string]any{
		{"problem": "two-sum", "mode": "quick", "outcome": "solved", "timeComplexity": "O(n)", "spaceComplexity": "O(n)"},
		{"problem": "two-sum", "mode": "fast", "outcome": "recalled"},
		{"problem": "two-sum", "mode": "quick", "outcome": "recalled"},
		{"problem": "two-sum", "mode": "quick", "outcome": "recalled", "missed": "time", "timeComplexity": "O(n)", "spaceComplexity": "O(n)"},
		{"problem": "two-sum", "mode": "quick", "outcome": "recalled", "assisted": true, "timeComplexity": "O(n)", "spaceComplexity": "O(n)"},
		{"problem": "two-sum", "outcome": "recalled", "minutes": 3, "timeComplexity": "O(n)", "spaceComplexity": "O(n)"},
	} {
		if out, callFailed := call("log_leetgrinder_attempt", bad); !callFailed {
			t.Errorf("accepted %v: %v", bad, out)
		}
	}
	logged, failed := call("log_leetgrinder_attempt", map[string]any{"problem": "two-sum", "mode": "quick", "outcome": "recalled", "notes": "hash map of complements", "timeComplexity": "O(n)", "spaceComplexity": "O(n)"})
	if failed || logged["mode"] != "quick" || logged["outcome"] != "recalled" || logged["minutes"] != float64(3) || logged["quickReviewsToday"] != float64(1) || logged["kind"] != nil || logged["spotCheck"] != nil {
		t.Fatal(logged)
	}
	// Partial defaults what was missed from the complexity check: two-sum's
	// optimum is O(n) time and space, binary search's O(log n) and O(1).
	logged, failed = call("log_leetgrinder_attempt", map[string]any{"problem": "binary-search", "mode": "quick", "outcome": "partial", "timeComplexity": "O(log n)", "spaceComplexity": "O(n)"})
	if failed || logged["missed"] != "space" {
		t.Fatal(logged)
	}
	// A retry with the same id derives nothing new and returns the saved review.
	if again, callFailed := call("log_leetgrinder_attempt", map[string]any{"id": logged["id"], "problem": "binary-search", "mode": "quick", "outcome": "partial", "timeComplexity": "O(log n)", "spaceComplexity": "O(n)"}); callFailed || again["id"] != logged["id"] || again["missed"] != "space" {
		t.Fatal("partial retry", again)
	}
	if logged, failed = call("log_leetgrinder_attempt", map[string]any{"problem": "valid-anagram", "mode": "quick", "outcome": "forgot"}); failed {
		t.Fatal(logged)
	}
	if out, callFailed := call("log_leetgrinder_attempt", map[string]any{"problem": "valid-anagram", "mode": "quick", "outcome": "recalled", "timeComplexity": "O(n)", "spaceComplexity": "O(1)"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "full re-solve") {
		t.Fatal("forgot must block quick mode", out)
	}
	if out, callFailed := call("log_leetgrinder_attempt", map[string]any{"problem": "two-sum", "mode": "quick", "outcome": "recalled", "timeComplexity": "O(n)", "spaceComplexity": "O(n)"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "not due") {
		t.Fatal("recalled problem is no longer due", out)
	}
	state, _ := db.LeetgrinderState(ctx)
	if i := slices.IndexFunc(state.Attempts, func(a leetgrinder.Attempt) bool { return a.ProblemSlug == "two-sum" && a.Quick() }); i < 0 || state.Attempts[i].Notes != "hash map of complements" || state.Attempts[i].Source != "mcp" {
		t.Fatal("approach not saved to notes")
	}
	reviews, failed = call("list_leetgrinder_reviews", map[string]any{"days": 3})
	if failed {
		t.Fatal(reviews)
	}
	found := map[string]map[string]any{}
	for _, r := range as[[]any](t, reviews["reviews"]) {
		found[as[string](t, as[map[string]any](t, r)["slug"])] = as[map[string]any](t, r)
	}
	if r := found["valid-anagram"]; r == nil || r["requiredMode"] != "full" || r["suggestedMode"] != "full" || r["flagged"] != true {
		t.Fatal("forgot review", r)
	}
	if r := found["binary-search"]; r == nil || r["requiredMode"] != nil || r["flagged"] != true || !strings.Contains(as[string](t, r["reason"]), "Space complexity missed in quick review") {
		t.Fatal("partial review", r)
	}
	// A spot check of the recalled review stays unnamed until it is due,
	// though two-sum, struggled before, is still listed as upcoming.
	if _, err = db.DB.Exec("UPDATE leetgrinder_attempts SET spot_check=true WHERE problem_slug='two-sum' AND mode='quick'"); err != nil {
		t.Fatal(err)
	}
	reviews, failed = call("list_leetgrinder_reviews", map[string]any{"days": 30})
	listed := false
	for _, r := range as[[]any](t, reviews["reviews"]) {
		r := as[map[string]any](t, r)
		if r["slug"] != "two-sum" {
			continue
		}
		listed = true
		if r["spotCheck"] != nil || r["requiredMode"] != nil || strings.Contains(as[string](t, r["reason"]), "Spot check") {
			t.Fatal("pending spot check named", r)
		}
	}
	if failed || !listed {
		t.Fatal("two-sum not listed", reviews)
	}
	stats, failed := call("get_leetgrinder_stats", nil)
	quick, _ := stats["quickReviews"].(map[string]any)
	spot, _ := stats["spotChecks"].(map[string]any)
	if failed || quick["count"] != float64(3) || quick["recallRate"] != 1.0/3 || spot["passed"] != float64(0) || spot["failed"] != float64(0) || spot["currentRate"] != float64(0) {
		t.Fatal(stats)
	}
	today, failed := call("get_leetgrinder_today", nil)
	if failed || as[map[string]any](t, today["done"])["quick"] != float64(3) || as[map[string]any](t, today["done"])["review"] != float64(0) {
		t.Fatal(today)
	}
}

// A recalled quick review picked for a spot check is named in the MCP review
// list only once it is due, as a required full re-solve.
func TestMCPLeetgrinderDueSpotCheck(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	ctx := context.Background()
	settings, _ := db.LeetgrinderSettings(ctx)
	if _, err := db.UpdateLeetgrinderSettings(ctx, settings.Revision, func(v *leetgrinder.Settings) error { v.Timezone = "UTC"; return nil }); err != nil {
		t.Fatal(err)
	}
	// Solved long ago, then a recalled quick review picked for a spot check
	// whose normal interval has passed.
	solve := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 10, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}
	spot := leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Mode: leetgrinder.ModeQuick, Outcome: leetgrinder.QuickRecalled, SpotCheck: true, Minutes: 3, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}
	for i, a := range []leetgrinder.Attempt{solve, spot} {
		if _, err := db.SaveLeetgrinderAttempt(ctx, a, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1,marked_at=$1 WHERE id=$2", time.Now().AddDate(-2, i, 0), a.ID); err != nil {
			t.Fatal(err)
		}
	}
	clientID := h.register(testCallback)
	verifier := strings.Repeat("lgspot", 10)
	code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), "write").Query().Get("code")
	status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
	if status != 200 {
		t.Fatal(status, tokens)
	}
	call := connectMCP(t, h, as[string](t, tokens["access_token"]))
	reviews, failed := call("list_leetgrinder_reviews", map[string]any{"days": 0})
	if failed || reviews["total"] != float64(1) {
		t.Fatal(reviews)
	}
	r := as[map[string]any](t, as[[]any](t, reviews["reviews"])[0])
	if r["slug"] != "two-sum" || r["spotCheck"] != true || r["requiredMode"] != "full" || r["suggestedMode"] != "full" || !strings.HasPrefix(as[string](t, r["reason"]), "Spot check of quick review from ") {
		t.Fatal("due spot check", r)
	}
	if out, callFailed := call("log_leetgrinder_attempt", map[string]any{"problem": "two-sum", "mode": "quick", "outcome": "recalled", "timeComplexity": "O(n)", "spaceComplexity": "O(n)"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "spot check") {
		t.Fatal("due spot check must refuse quick review", out)
	}
}
