package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
	"github.com/michael-duren/career-strategy/internal/modules"
)

func TestCountsAPI(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	h := newOAuthHarness(t, db)
	countsAt := func(path string) map[string]int {
		t.Helper()
		w := h.do("GET", path, "", nil, true)
		var body struct{ Counts map[string]int }
		if w.Code != 200 || decodeJSON(w, &body) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return body.Counts
	}
	counts := func() map[string]int { return countsAt("/api/counts") }
	if w := h.do("GET", "/api/counts", "", nil, false); w.Code != 401 {
		t.Fatal("anonymous read", w.Code)
	}
	before := counts()
	// Schedule and Agents save nothing countable; Leetgrinder counts its attempts, Napkin math its rounds.
	for _, id := range []string{"schedule", "agents"} {
		if _, ok := before[id]; ok {
			t.Errorf("%s has no entries but is counted", id)
		}
	}
	if _, err := db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "two-sum", Outcome: "solved", Minutes: 10, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, ""); err != nil {
		t.Fatal(err)
	}
	if got := counts()["leetgrinder"]; got != before["leetgrinder"]+1 {
		t.Fatalf("leetgrinder %d after one attempt, want %d", got, before["leetgrinder"]+1)
	}
	if _, err := db.CreateNapkinRound(ctx, "drill", "tier:1", 7, "2026", 8, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := counts()["napkin"]; got != before["napkin"]+1 {
		t.Fatalf("napkin %d after one round, want %d", got, before["napkin"]+1)
	}
	if _, err := db.Save(ctx, "company", database.Entity{"slug": "tracked/globex", "title": "Globex", "category": "Test", "type": "company", "url": "https://globex.example", "status": "applied", "featured": false, "priority": "high", "tags": []any{}, "body": ""}, nil); err != nil {
		t.Fatal(err)
	}
	if got := counts()["companies"]; got != before["companies"]+1 {
		t.Fatalf("companies %d after one save, want %d", got, before["companies"]+1)
	}
	// Turned-off modules are left out. (No module that owns entry kinds depends on another
	// today, so a dependency case can't be shown here; readCounts uses Effective() regardless.)
	if _, err := db.UpdateAppSettings(ctx, modules.Patch{Modules: map[string]bool{"companies": false, "timeline": false}}); err != nil {
		t.Fatal(err)
	}
	after := counts()
	for _, id := range []string{"companies", "timeline"} {
		if _, ok := after[id]; ok {
			t.Errorf("%s is off but counted: %v", id, after)
		}
	}
	if n, ok := after["notes"]; !ok || n != before["notes"] {
		t.Errorf("notes is on but missing: %v", after)
	}
	// ?all=1 keeps them, for "paused · N kept" in Settings → Modules.
	if _, err := db.UpdateAppSettings(ctx, modules.Patch{Modules: map[string]bool{"leetgrinder": false, "napkin": false}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"leetgrinder", "napkin"} {
		if _, ok := counts()[id]; ok {
			t.Errorf("%s is off but counted", id)
		}
	}
	all := countsAt("/api/counts?all=1")
	for id, want := range map[string]int{"companies": before["companies"] + 1, "timeline": before["timeline"], "leetgrinder": before["leetgrinder"] + 1, "napkin": before["napkin"] + 1} {
		if n, ok := all[id]; !ok || n != want {
			t.Errorf("?all=1 %s = %d (present %v), want %d", id, n, ok, want)
		}
	}
	for _, id := range []string{"schedule", "agents"} {
		if _, ok := all[id]; ok {
			t.Errorf("?all=1 counts %s, which saves nothing countable", id)
		}
	}
}
