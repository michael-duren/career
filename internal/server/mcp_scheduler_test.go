package server

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/michael-duren/career-strategy/internal/scheduler"
)

func TestMCPWeeklyScheduleCRUD(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	token := func(scope string) string {
		clientID := h.register(testCallback)
		verifier := strings.Repeat("ws"+scope, 10)
		code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), scope).Query().Get("code")
		status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
		if status != 200 {
			t.Fatal(status, tokens)
		}
		return as[string](t, tokens["access_token"])
	}
	call := connectMCP(t, h, token("write"))
	today := time.Now().UTC().Format(time.DateOnly)
	mon := scheduler.Monday(scheduler.DateAdd(today, 14))
	wed := scheduler.DateAdd(mon, 2)

	goal, failed := call("create_career_entry", map[string]any{"kind": "goal", "entry": map[string]any{"title": "Ship", "startDate": scheduler.DateAdd(today, -30), "endDate": scheduler.DateAdd(today, 90), "status": "planned", "steps": []any{map[string]any{"title": "Draft"}}}})
	if failed {
		t.Fatal(goal)
	}
	goalID := as[string](t, goal["id"])

	week, failed := call("get_weekly_schedule", map[string]any{"date": wed})
	if failed || week["week"] != mon || week["revision"] == "" {
		t.Fatal(week)
	}
	sessions := func(week map[string]any) []map[string]any {
		sessions := as[[]any](t, week["sessions"])
		out := make([]map[string]any, 0, len(sessions))
		for _, raw := range sessions {
			out = append(out, as[map[string]any](t, raw))
		}
		return out
	}

	read := connectMCP(t, h, token("read"))
	if out, callFailed := read("save_schedule_session", map[string]any{"revision": week["revision"], "date": mon, "start": mon + "T10:00", "end": mon + "T11:00", "goalId": goalID}); !callFailed || !strings.Contains(as[string](t, out["error"]), "read-only") {
		t.Fatal("read-only token saved a session", out)
	}

	noted := func(week map[string]any, id, want string) {
		t.Helper()
		for _, s := range sessions(week) {
			if s["id"] == id {
				if got, _ := s["notes"].(string); got != want {
					t.Fatalf("notes %q, want %q", got, want)
				}
				return
			}
		}
		t.Fatal("session missing", id, week)
	}

	// Create, then edit, a one-off goal session; local times use the schedule zone.
	created, failed := call("save_schedule_session", map[string]any{"revision": week["revision"], "date": mon, "start": mon + "T10:00", "end": mon + "T11:00", "goalId": goalID, "notes": "outline first"})
	if failed || len(sessions(created)) != 1 {
		t.Fatal(created)
	}
	session := sessions(created)[0]
	sessionID := as[string](t, session["id"])
	noted(created, sessionID, "outline first")
	if as[map[string]any](t, session["assignment"])["title"] != "Ship" || as[map[string]any](t, session["plan"])["start"] != mon+"T10:00:00Z" {
		t.Fatal("session", session)
	}
	if out, callFailed := call("save_schedule_session", map[string]any{"revision": week["revision"], "date": mon, "start": mon + "T12:00", "end": mon + "T13:00", "goalId": goalID}); !callFailed || !strings.Contains(as[string](t, out["error"]), "changed since") {
		t.Fatal("stale revision accepted", out)
	}
	edited, failed := call("save_schedule_session", map[string]any{"revision": created["revision"], "id": sessionID, "date": mon, "start": mon + "T12:00:00Z", "end": mon + "T13:00:00Z", "goalId": goalID, "newStepTitle": "Review"})
	if failed || len(sessions(edited)) != 1 {
		t.Fatal(edited)
	}
	noted(edited, sessionID, "outline first") // omitted notes are kept
	if got := sessions(edited)[0]; got["id"] != sessionID || as[map[string]any](t, got["plan"])["start"] != mon+"T12:00:00Z" || as[map[string]any](t, got["assignment"])["title"] != "Review" {
		t.Fatal("edited session", got)
	}

	// Fixed commitments need a title; overlapping plans are refused.
	if out, callFailed := call("save_schedule_session", map[string]any{"revision": edited["revision"], "date": mon, "start": mon + "T14:00", "end": mon + "T15:00"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "title") {
		t.Fatal("untitled commitment", out)
	}
	if out, callFailed := call("save_schedule_session", map[string]any{"revision": edited["revision"], "date": mon, "start": mon + "T12:30", "end": mon + "T13:30", "title": "Lunch"}); !callFailed {
		t.Fatal("overlap accepted", out)
	}
	if out, callFailed := call("save_schedule_session", map[string]any{"revision": edited["revision"], "date": mon, "start": "noon", "end": mon + "T15:00", "title": "Lunch"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "start must be") {
		t.Fatal("bad time accepted", out)
	}
	lunch, failed := call("save_schedule_session", map[string]any{"revision": edited["revision"], "date": mon, "start": mon + "T14:00", "end": mon + "T15:00", "title": "Lunch"})
	if failed || len(sessions(lunch)) != 2 {
		t.Fatal(lunch)
	}
	var lunchID string
	for _, s := range sessions(lunch) {
		if s["id"] != sessionID {
			lunchID = as[string](t, s["id"])
		}
	}
	removed, failed := call("remove_schedule_session", map[string]any{"revision": lunch["revision"], "id": lunchID})
	if failed {
		t.Fatal(removed)
	}
	for _, s := range sessions(removed) {
		if s["id"] == lunchID && s["state"] != "canceled" {
			t.Fatal("not canceled", s)
		}
	}

	// Recurring rules: create, change from a later date, then end.
	ruled, failed := call("save_schedule_rule", map[string]any{"revision": removed["revision"], "weekday": 3, "localStart": "09:00", "durationMinutes": 60, "effectiveFrom": mon, "goalId": goalID})
	if failed || len(as[[]any](t, ruled["rules"])) != 1 {
		t.Fatal(ruled)
	}
	ruleID := as[string](t, as[map[string]any](t, as[[]any](t, ruled["rules"])[0])["id"])
	occurrences := 0
	for _, s := range sessions(ruled) {
		if s["ruleId"] == ruleID && s["date"] == wed {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Fatal("rule occurrence", ruled)
	}
	changed, failed := call("save_schedule_rule", map[string]any{"revision": ruled["revision"], "id": ruleID, "weekday": 3, "localStart": "10:00", "durationMinutes": 30, "effectiveFrom": scheduler.DateAdd(mon, 7), "goalId": goalID})
	if failed {
		t.Fatal(changed)
	}
	var newRuleID string
	for _, raw := range as[[]any](t, changed["rules"]) {
		rule := as[map[string]any](t, raw)
		if rule["id"] == ruleID && rule["effectiveTo"] != scheduler.DateAdd(mon, 6) {
			t.Fatal("old rule not split", rule)
		}
		if rule["id"] != ruleID {
			newRuleID = as[string](t, rule["id"])
		}
	}
	if newRuleID == "" || changed["week"] != scheduler.DateAdd(mon, 7) {
		t.Fatal("changed rule", changed)
	}
	if out, callFailed := call("end_schedule_rule", map[string]any{"revision": changed["revision"], "id": newRuleID, "from": scheduler.DateAdd(today, -1)}); !callFailed || !strings.Contains(as[string](t, out["error"]), "today or later") {
		t.Fatal("ended rule in the past", out)
	}
	ended, failed := call("end_schedule_rule", map[string]any{"revision": changed["revision"], "id": newRuleID, "from": scheduler.DateAdd(mon, 14)})
	if failed || ended["week"] != scheduler.DateAdd(mon, 14) {
		t.Fatal(ended)
	}
	for _, s := range sessions(ended) {
		if s["ruleId"] == newRuleID {
			t.Fatal("ended rule still has occurrences", s)
		}
	}
	for _, raw := range as[[]any](t, ended["rules"]) {
		if rule := as[map[string]any](t, raw); rule["id"] == newRuleID && rule["effectiveTo"] != scheduler.DateAdd(mon, 13) {
			t.Fatal("rule not ended", rule)
		}
	}
	if out, callFailed := call("end_schedule_rule", map[string]any{"revision": ended["revision"], "id": ruleID, "from": scheduler.DateAdd(mon, 28)}); !callFailed || !strings.Contains(as[string](t, out["error"]), "already ended") {
		t.Fatal("replaced rule extended", out)
	}

	// Actual work: skip a plan, and log unplanned past work.
	skipped, failed := call("record_schedule_actual", map[string]any{"revision": ended["revision"], "sessionId": sessionID, "status": "skipped", "notes": ""})
	if failed || skipped["week"] != mon {
		t.Fatal(skipped)
	}
	noted(skipped, sessionID, "") // an empty string clears them
	for _, s := range sessions(skipped) {
		if s["id"] == sessionID && as[map[string]any](t, s["actual"])["status"] != "skipped" {
			t.Fatal("not skipped", s)
		}
	}
	if out, callFailed := call("record_schedule_actual", map[string]any{"revision": skipped["revision"], "status": "assumed"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "sessionId") {
		t.Fatal("assumed without session", out)
	}
	yesterday := scheduler.DateAdd(today, -1)
	logged, failed := call("record_schedule_actual", map[string]any{"revision": skipped["revision"], "status": "explicit", "start": yesterday + "T09:00", "end": yesterday + "T10:00", "goalId": goalID})
	if failed || logged["week"] != scheduler.Monday(yesterday) {
		t.Fatal(logged)
	}
	found := false
	for _, s := range sessions(logged) {
		if actual, _ := s["actual"].(map[string]any); actual != nil && actual["date"] == yesterday && s["plan"] == nil {
			found = true
		}
	}
	if !found {
		t.Fatal("unplanned actual missing", logged)
	}

	// Settings.
	if out, callFailed := call("update_schedule_settings", map[string]any{"revision": logged["revision"], "timeZone": "Not/AZone", "defaultDay": map[string]any{"start": "06:00", "end": "22:00"}}); !callFailed || !strings.Contains(as[string](t, out["error"]), "time zone") {
		t.Fatal("invalid zone accepted", out)
	}
	settled, failed := call("update_schedule_settings", map[string]any{"revision": logged["revision"], "timeZone": "America/Chicago", "defaultDay": map[string]any{"start": "06:00", "end": "22:00"}, "weekdays": map[string]any{"6": map[string]any{"start": "08:00", "end": "12:00"}}})
	if failed {
		t.Fatal(settled)
	}
	settings := as[map[string]any](t, settled["settings"])
	if settings["timeZone"] != "America/Chicago" || as[map[string]any](t, settings["defaultDay"])["end"] != "22:00" || as[map[string]any](t, settings["weekdays"])["6"] == nil {
		t.Fatal("settings", settings)
	}
}
