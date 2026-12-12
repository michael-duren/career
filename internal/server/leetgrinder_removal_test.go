package server

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func TestLeetgrinderRemoveFromReview(t *testing.T) {
	s, db, request := leetgrinderTestServer(t)
	ctx := context.Background()
	chicago, _ := time.LoadLocation("America/Chicago")
	now := time.Date(2026, 10, 10, 20, 0, 0, 0, chicago)
	s.now = func() time.Time { return now }
	settings, _ := db.LeetgrinderSettings(ctx)
	if _, err := db.UpdateLeetgrinderSettings(ctx, settings.Revision, func(v *leetgrinder.Settings) error {
		v.Timezone, v.Goal = "America/Chicago", leetgrinder.DailyGoal{Review: 2}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"two-sum", "isomorphic-strings", "valid-anagram"} {
		if _, err := db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: slug, Outcome: "struggled", Minutes: 30, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	// A clean first solve never enters the queue, so it cannot be removed.
	if _, err := db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "ransom-note", Outcome: "solved", Minutes: 10, TimeComplexity: "O(n)", SpaceComplexity: "O(1)"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1", now.AddDate(0, 0, -20)); err != nil {
		t.Fatal(err)
	}
	planned := func() []string {
		t.Helper()
		body := request("GET", "/leetgrinder", nil).Body.String()
		matches := regexp.MustCompile(`id="review-([a-z0-9-]+)"`).FindAllStringSubmatch(body, -1)
		slugs := make([]string, 0, len(matches))
		for _, m := range matches {
			slugs = append(slugs, m[1])
		}
		return slugs
	}
	picks := planned()
	if len(picks) != 2 {
		t.Fatalf("picks: %v", picks)
	}
	removed := picks[0]
	page := request("GET", "/leetgrinder/problem/"+removed, nil).Body.String()
	if !strings.Contains(page, `action="/leetgrinder/problem/`+removed+`/review/remove"`) || !strings.Contains(page, "Remove from review") {
		t.Fatal("problem page has no remove control")
	}
	for _, bad := range []string{"/leetgrinder/problem/never-attempted/review/remove", "/leetgrinder/problem/Bad%20Slug/review/remove", "/leetgrinder/problem/two-sum/review/restore", "/leetgrinder/problem/ransom-note/review/remove"} {
		if w := request("POST", bad, url.Values{}); w.Code != 404 {
			t.Fatalf("%s: %d", bad, w.Code)
		}
	}
	if w := request("GET", "/leetgrinder/problem/"+removed+"/review/remove", nil); w.Code == 303 {
		t.Fatal("GET removed the problem")
	}
	w := request("POST", "/leetgrinder/problem/"+removed+"/review/remove", url.Values{"return": {"reviews"}})
	if w.Code != 303 || w.Header().Get("Location") != "/leetgrinder/reviews" {
		t.Fatalf("remove: %d %s", w.Code, w.Header().Get("Location"))
	}
	// The removed pick leaves today's plan and the third due problem fills it.
	after := planned()
	if len(after) != 2 || slices.Contains(after, removed) || after[0] != picks[1] {
		t.Fatalf("plan after removal: %v (was %v)", after, picks)
	}
	reviews := request("GET", "/leetgrinder/reviews", nil).Body.String()
	queue, section, ok := strings.Cut(reviews, `id="removed-title"`)
	if !ok || !strings.Contains(section, `href="/leetgrinder/problem/`+removed+`"`) || !strings.Contains(section, `action="/leetgrinder/problem/`+removed+`/review/restore"`) {
		t.Fatal("reviews page does not list the removed problem")
	}
	if strings.Contains(queue, `/leetgrinder/problem/`+removed+`"`) {
		t.Fatal("removed problem still in the queue")
	}
	page = request("GET", "/leetgrinder/problem/"+removed, nil).Body.String()
	if !strings.Contains(page, "Removed from review on Sat 10 Oct 2026") || !strings.Contains(page, "Not scheduled") {
		t.Fatal("problem page does not show the removal")
	}
	// A clean solve keeps it out; a struggle puts it back.
	solve := func(outcome string, at time.Time) {
		t.Helper()
		a, err := db.SaveLeetgrinderAttempt(ctx, leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: removed, Outcome: outcome, Minutes: 10, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.DB.Exec("UPDATE leetgrinder_attempts SET created_at=$1 WHERE id=$2", at, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	solve("solved", now.Add(time.Hour))
	now = now.AddDate(0, 0, 30)
	today, err := db.LeetgrinderToday(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := today.Card(removed); !c.Removed || today.Due(c) {
		t.Fatalf("clean solve ended the removal: %+v", c)
	}
	if w = request("POST", "/leetgrinder/problem/"+removed+"/review/restore", url.Values{}); w.Code != 303 || w.Header().Get("Location") != "/leetgrinder/problem/"+removed {
		t.Fatalf("restore: %d %s", w.Code, w.Header().Get("Location"))
	}
	if today, err = db.LeetgrinderToday(ctx, now); err != nil {
		t.Fatal(err)
	}
	if c, _ := today.Card(removed); c.Removed || !c.Reviewable() {
		t.Fatalf("restore did not put it back: %+v", c)
	}
	if w = request("POST", "/leetgrinder/problem/"+removed+"/review/remove", url.Values{}); w.Code != 303 {
		t.Fatalf("remove again: %d", w.Code)
	}
	solve("struggled", now.Add(time.Hour))
	if today, err = db.LeetgrinderToday(ctx, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c, _ := today.Card(removed); c.Removed || !c.Reviewable() {
		t.Fatalf("struggle after removal left it out: %+v", c)
	}
}
