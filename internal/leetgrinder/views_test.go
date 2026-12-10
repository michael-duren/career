package leetgrinder

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
)

func TestProblemSiteLinks(t *testing.T) {
	for _, slug := range []string{"two-sum", "some-unmapped-problem"} {
		p := Problem{Slug: slug}
		pages := map[string]templ.Component{
			"history":   ProblemHistory(p, State{}, NewForm(uuid.NewString()), AnalysisAvailability{}, ProblemReview{}),
			"review":    reviewCard(ReviewItem{Problem: p}, AttemptForm{}, time.Time{}),
			"catalog":   Problems(ProblemsPage{Rows: []ProblemRow{{Problem: p}}, Total: 1, Location: time.UTC}),
			"dashboard": nextTodos([]TodoItem{{Problem: p}}),
			"todos":     Todos(TodosPage{Sets: []TodoSet{{ID: uuid.NewString(), Title: "Practice", Items: []TodoItem{{Problem: p}}}}, Location: time.UTC}),
		}
		for name, page := range pages {
			t.Run(slug+"/"+name, func(t *testing.T) {
				var out bytes.Buffer
				if err := page.Render(context.Background(), &out); err != nil {
					t.Fatal(err)
				}
				html := out.String()
				if !strings.Contains(html, `href="https://leetcode.com/problems/`+slug+`/"`) {
					t.Fatal("missing LeetCode link")
				}
				if slug == "two-sum" {
					if !strings.Contains(html, `href="https://neetcode.io/problems/two-integer-sum" target="_blank" rel="noopener noreferrer"`) {
						t.Fatal("missing NeetCode link or new-tab protection")
					}
				} else if strings.Contains(html, "https://neetcode.io/") {
					t.Fatal("unmapped problem has a NeetCode link")
				}
			})
		}
	}
}

func TestAttemptDraftEscapesAndRetainsInput(t *testing.T) {
	problem := Problem{Number: 1, Slug: "two-sum", Title: "Two Sum"}
	form := AttemptForm{ID: uuid.NewString(), Revision: uuid.NewString(), Outcome: "struggled", Minutes: "26", Assisted: true, Notes: "<script>alert(1)</script>", Error: "Please retry"}
	var out bytes.Buffer
	if err := ProblemHistory(problem, State{}, form, AnalysisAvailability{}, ProblemReview{}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{`value="26"`, `value="struggled" selected`, `checked`, `&lt;script&gt;`, `Please retry`, form.ID, form.Revision, "Save correction"} {
		if !strings.Contains(html, want) {
			t.Errorf("draft missing %q", want)
		}
	}
	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Fatal("unescaped draft")
	}
}

func TestProblemHistoryForAnyProblem(t *testing.T) {
	render := func(p Problem, state State) string {
		var out bytes.Buffer
		if err := ProblemHistory(p, state, NewForm(uuid.NewString()), AnalysisAvailability{}, ProblemReview{}).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	// An unknown slug shows its slug and waits for metadata.
	html := render(Problem{Slug: "some-new-problem"}, State{})
	for _, want := range []string{"<h1>some-new-problem</h1>", "Details load from LeetCode after you log an attempt.", `action="/leetgrinder/problem/some-new-problem/attempts"`, "No attempts recorded yet.", "appears after your first attempt"} {
		if !strings.Contains(html, want) {
			t.Errorf("unknown problem page missing %q", want)
		}
	}
	if strings.Contains(html, ">Latest</span>") || strings.Contains(html, "Not attempted") {
		t.Error("unattempted problem shows a result")
	}
	if html = render(Problem{Slug: "queued", InCatalog: true}, State{}); !strings.Contains(html, "Fetching details from LeetCode…") {
		t.Error("catalogued problem does not say it is fetching")
	}
	if html = render(Problem{Slug: "gone", InCatalog: true, NotFound: true}, State{}); !strings.Contains(html, "Not found on LeetCode") || strings.Contains(html, "Fetching details") {
		t.Error("not-found problem not marked")
	}
	if html = render(Problem{Slug: "given-up", InCatalog: true, FetchAttempts: MaxFetchAttempts}, State{}); strings.Contains(html, "Fetching details") {
		t.Error("gave-up fetch still says fetching")
	}
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	tried := State{Attempts: []Attempt{attempt("ransom-note", "solved", 10, false, now)}}
	html = render(testProblems["ransom-note"], tried)
	for _, want := range []string{"LEETCODE 383", "Ransom Note", "O(m + n)", "Claude's estimate"} {
		if !strings.Contains(html, want) {
			t.Errorf("model optimum page missing %q", want)
		}
	}
	html = render(testProblems["two-sum"], State{Attempts: []Attempt{attempt("two-sum", "solved", 10, false, now)}})
	for _, want := range []string{"Best-known bounds", `href="https://neetcode.io/problems/two-integer-sum"`, `href="/leetgrinder/problems?topic=hash-table"`, "Hash Table"} {
		if !strings.Contains(html, want) {
			t.Errorf("curated optimum page missing %q", want)
		}
	}
	if strings.Contains(html, "Claude's estimate") {
		t.Error("curated optimum labelled as an estimate")
	}
	if html = render(Problem{Slug: "x", Title: "X"}, State{Attempts: []Attempt{attempt("x", "solved", 10, false, now)}}); !strings.Contains(html, "Not known yet") {
		t.Error("missing optimum not explained")
	}
}

func TestRetiredPage(t *testing.T) {
	var out bytes.Buffer
	if err := Retired().Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `href="/leetgrinder"`) || !strings.Contains(out.String(), "retired") {
		t.Fatal("retired page lacks dashboard link")
	}
}

func TestProblemHistoryReviewState(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	solve := attempt("two-sum", "solved", 10, false, now.AddDate(0, 0, -3))
	state := State{Problems: testProblems, Attempts: []Attempt{solve}, Analyses: map[string]Analysis{
		solve.ID: {Status: AnalysisDone, Current: true, SpaceMatches: new(false), UpdatedAt: now.AddDate(0, 0, -3)},
	}, Plans: map[time.Time][]string{Date(now, time.UTC): {"two-sum"}}}
	settings := DefaultSettings()
	settings.Timezone = "UTC"
	review := NewProblemReview(NewToday(settings, state, now), "two-sum")
	if !review.Due || !review.Pick || review.FlagReason != "Space complexity judged wrong 3 days ago" {
		t.Fatalf("review %+v", review)
	}
	var out bytes.Buffer
	if err := ProblemHistory(testProblems["two-sum"], state, NewForm(uuid.NewString()), AnalysisAvailability{}, review).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Today's review", "Recall now", "Next due", "Sun 18 Oct 2026", "Space complexity judged wrong 3 days ago"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("history missing %q", want)
		}
	}
	rows := ProblemRows(state, BuildCards(state, time.UTC), now, time.UTC)
	if got := FilterProblems(rows, ParseProblemFilter(map[string][]string{"status": {"flagged"}})); len(got) != 1 {
		t.Fatalf("flagged filter: %d", len(got))
	}
}

func TestAttemptHistoryUsesSettingsZoneAndDayKind(t *testing.T) {
	settings := DefaultSettings()
	settings.Timezone = "America/Chicago"
	now := time.Date(2026, 10, 11, 4, 0, 0, 0, time.UTC)
	first := attempt("valid-anagram", "solved", 5, false, time.Date(2026, 10, 9, 15, 0, 0, 0, time.UTC))
	// 22:30 on 10 Oct in Chicago is already 11 Oct in UTC. The stored
	// is_review flag is stale: the problem was not due, so the day counts it
	// as practice.
	second := attempt("valid-anagram", "solved", 5, false, time.Date(2026, 10, 11, 3, 30, 0, 0, time.UTC))
	second.IsReview = true
	state := State{Problems: testProblems, Attempts: []Attempt{second, first}}
	review := NewProblemReview(NewToday(settings, state, now), "valid-anagram")
	if got := review.AttemptKind(second); got != "Practice" {
		t.Fatalf("kind %q", got)
	}
	if got := review.AttemptKind(first); got != "" {
		t.Fatalf("a new problem has no label, got %q", got)
	}
	var out bytes.Buffer
	if err := ProblemHistory(testProblems["valid-anagram"], state, NewForm(uuid.NewString()), AnalysisAvailability{}, review).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{"10 Oct 2026 · 10:30 PM CDT", "· Practice", `datetime="2026-10-11T03:30:00Z"`} {
		if !strings.Contains(html, want) {
			t.Errorf("history missing %q", want)
		}
	}
	if strings.Contains(html, "· Review") || strings.Contains(html, "UTC</time>") {
		t.Error("history still uses stale review flag or UTC times")
	}
	if got := (ProblemReview{}).AttemptTime(second).Format("15:04 MST"); got != "03:30 UTC" {
		t.Fatalf("fallback %q", got)
	}
}

func TestProblemHistoryShowsLatestAndBest(t *testing.T) {
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	render := func(state State) string {
		var out bytes.Buffer
		if err := ProblemHistory(testProblems["two-sum"], state, NewForm(uuid.NewString()), AnalysisAvailability{}, ProblemReview{}).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	html := render(State{Attempts: []Attempt{attempt("two-sum", "unfinished", 25, false, now), attempt("two-sum", "solved", 10, false, now.AddDate(0, -7, 0))}})
	for _, want := range []string{`>Latest</span>`, `status-unfinished">Unfinished</span>`, `>Best</span>`, `status-solved">Solved independently</span>`} {
		if !strings.Contains(html, want) {
			t.Errorf("solved-then-unfinished page missing %q", want)
		}
	}
	html = render(State{Attempts: []Attempt{attempt("two-sum", "solved", 10, false, now)}})
	if !strings.Contains(html, `>Latest</span>`) || strings.Contains(html, `>Best</span>`) {
		t.Error("equal best and latest should show only the latest")
	}
	if strings.Contains(html, "Mock interview") {
		t.Error("a practice attempt should not say mock interview")
	}
	mock := attempt("two-sum", "solved", 30, false, now)
	mock.Interview = true
	if html = render(State{Attempts: []Attempt{mock}}); !strings.Contains(html, "· Mock interview") {
		t.Error("an interview attempt should say mock interview")
	}
}

// checkFailedNewPicks checks that a failed plan says so instead of
// explaining a shortfall.
func checkFailedNewPicks(t *testing.T, settings Settings, state State, now time.Time) {
	t.Helper()
	var out bytes.Buffer
	failed := NewToday(settings, state, now)
	failed.NewPicksFailed = true
	if err := newPicks(failed).Render(context.Background(), &out); err != nil || !strings.Contains(out.String(), "could not be picked from your todos") || strings.Contains(out.String(), "Fewer todos") {
		t.Errorf("failed plan: %s %v", out.String(), err)
	}
}

func TestGoalCardNewPicks(t *testing.T) {
	now := time.Date(2026, 10, 2, 17, 0, 0, 0, time.UTC)
	date := Date(now, time.UTC)
	settings := DefaultSettings()
	settings.Timezone, settings.NewFromTodos = "UTC", true
	render := func(state State) string {
		t.Helper()
		var out bytes.Buffer
		if err := newPicks(NewToday(settings, state, now)).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	goals := map[time.Time]DailyGoal{date: {New: 2}}
	problems := map[string]Problem{"two-sum": {Slug: "two-sum", Title: "Two Sum"}}
	// One pick for a goal of two: the next pick and the shortfall are shown.
	state := State{Problems: problems, Goals: goals, NewPlans: map[time.Time][]NewPick{date: {{Slug: "two-sum", SetTitle: "Blind 75"}}}}
	html := render(state)
	for _, want := range []string{`Next new problem: <a href="/leetgrinder/problem/two-sum">Two Sum</a> from Blind 75`, "Fewer todos than today's new target could be picked"} {
		if !strings.Contains(html, want) {
			t.Errorf("short plan missing %q", want)
		}
	}
	// Once the pick is done, the goal still needs another new problem.
	state.Attempts = []Attempt{{ID: "a", ProblemSlug: "two-sum", Outcome: "unfinished", Minutes: 20, CreatedAt: now.Add(-time.Hour)}}
	if html = render(state); !strings.Contains(html, "Any other new problem counts toward the goal.") || !strings.Contains(html, "· done") {
		t.Errorf("done short plan: %s", html)
	}
	// With goal 1 and its one pick done, the goal is met and no note shows.
	goals[date] = DailyGoal{New: 1}
	if html = render(state); !strings.Contains(html, "Today's picked new problems are done.") || strings.Contains(html, "Any other new problem") || strings.Contains(html, "Fewer todos") {
		t.Errorf("met plan: %s", html)
	}
	// A short day whose new goal is met by other problems drops the note.
	goals[date] = DailyGoal{New: 2}
	state.Attempts = append(state.Attempts, Attempt{ID: "b", ProblemSlug: "binary-search", Outcome: "unfinished", Minutes: 20, CreatedAt: now.Add(-time.Hour)})
	if html = render(state); strings.Contains(html, "Fewer todos") {
		t.Errorf("met short plan still explains shortfall: %s", html)
	}
	// Picks added after the new goal was met with other problems are listed
	// without prompting for the next one.
	state.NewPlans[date] = append(state.NewPlans[date], NewPick{Slug: "valid-anagram"})
	if html = render(state); strings.Contains(html, "Next new problem") || strings.Contains(html, "picked new problems are done") || !strings.Contains(html, "valid-anagram") {
		t.Errorf("late top-up after goal met: %s", html)
	}
	// No todo could be picked: the note explains the empty list.
	if html = render(State{Goals: goals}); !strings.Contains(html, "Todos already done, or attempted on an earlier day, are skipped") || strings.Contains(html, "Next new problem") {
		t.Errorf("empty plan: %s", html)
	}
	// A full plan explains no shortfall.
	full := State{Problems: problems, Goals: goals, NewPlans: map[time.Time][]NewPick{date: {{Slug: "two-sum"}, {Slug: "valid-anagram"}}}}
	if html = render(full); strings.Contains(html, "Fewer todos") || !strings.Contains(html, "Next new problem") {
		t.Errorf("full plan: %s", html)
	}
	checkFailedNewPicks(t, settings, State{Goals: goals}, now)
	// Off: nothing is shown, whether or not the goal is met.
	settings.NewFromTodos = false
	for _, st := range []State{state, {Goals: goals}} {
		if html = render(st); strings.Contains(html, "new-picks") {
			t.Errorf("off: %s", html)
		}
	}
}

func TestTodosShowEachSetsNextProblem(t *testing.T) {
	done := time.Date(2026, 10, 2, 17, 0, 0, 0, time.UTC)
	sets := []TodoSet{
		{ID: uuid.NewString(), Title: "Blind 75", Items: []TodoItem{
			{ID: "a", Problem: Problem{Slug: "two-sum", Number: 1, Title: "Two Sum", Difficulty: "Easy"}, DoneAt: done},
			{ID: "b", Problem: Problem{Slug: "valid-anagram", Number: 242, Title: "Valid Anagram", Difficulty: "Easy"}},
			{ID: "c", Problem: Problem{Slug: "group-anagrams", Number: 49, Title: "Group Anagrams", Difficulty: "Medium"}},
		}},
		{ID: uuid.NewString(), Title: "Finished", Items: []TodoItem{{ID: "d", Problem: Problem{Slug: "climbing-stairs", Title: "Climbing Stairs"}, DoneAt: done}}},
		{ID: uuid.NewString(), Title: "Empty", Items: []TodoItem{}},
	}
	if next, ok := sets[0].Next(); !ok || next.ID != "b" {
		t.Fatalf("next = %+v, %v; want the oldest entry still to do", next, ok)
	}
	if _, ok := sets[1].Next(); ok {
		t.Fatal("finished set has a next problem")
	}
	var out bytes.Buffer
	if err := Todos(TodosPage{Sets: sets, Location: time.UTC}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{`<a href="/leetgrinder/problem/valid-anagram">Valid Anagram</a>`, `href="https://leetcode.com/problems/valid-anagram/"`, `href="https://neetcode.io/problems/is-anagram"`, "all finished", "No problems in this set."} {
		if !strings.Contains(html, want) {
			t.Errorf("todos page missing %q", want)
		}
	}
	if n := strings.Count(html, "NEXT PROBLEM"); n != 1 {
		t.Errorf("next problem shown %d times, want once (only the unfinished set)", n)
	}
	if strings.Contains(html, `href="/leetgrinder/problem/group-anagrams"`) {
		t.Error("todos page shows more than the next problem")
	}

	out.Reset()
	if err := TodoSetView(NewTodoSetPage(sets[0], TodoFilter{}, time.UTC)).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "NEXT PROBLEM") {
		t.Error("set page does not name the next problem")
	}
}

func TestOverviewShowsNextTodosBesideTodaysReview(t *testing.T) {
	now := time.Date(2026, 10, 2, 17, 0, 0, 0, time.UTC)
	settings := DefaultSettings()
	settings.Timezone = "UTC"
	items := []TodoItem{
		{ID: "a", SetID: "s1", SetTitle: "Blind 75", Problem: Problem{Slug: "two-sum", Number: 1, Title: "Two Sum", Difficulty: "Easy", Topics: []string{"array", "hash-table", "sorting", "math"}}},
		{ID: "b", Problem: Problem{Slug: "clone-graph", Number: 133, Title: "Clone Graph", Difficulty: "Medium"}},
	}
	var out bytes.Buffer
	if err := Overview(OverviewPage{Today: NewToday(settings, State{}, now), NextTodos: items}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	reviews, todos, side := strings.Index(html, `id="reviews-title"`), strings.Index(html, `id="next-todos-title"`), strings.Index(html, `id="due-title"`)
	if reviews < 0 || todos < reviews || side < todos {
		t.Fatalf("next todos must follow today's review in the main column: reviews=%d todos=%d due=%d", reviews, todos, side)
	}
	section := html[todos:side]
	for _, want := range []string{`<a href="/leetgrinder/problem/two-sum">Two Sum</a>`, "#1", "Blind 75", "Individual", ">Sorting</span>", "+1</span>", `href="https://leetcode.com/problems/clone-graph/"`, `href="https://neetcode.io/problems/two-integer-sum"`, "todo-card todo-card-first"} {
		if !strings.Contains(section, want) {
			t.Errorf("next todos missing %q", want)
		}
	}
	if strings.Count(section, "todo-card-first") != 1 {
		t.Error("only the first todo is highlighted")
	}
	if strings.Contains(section, ">Math</span>") {
		t.Error("more than three topics shown")
	}

	out.Reset()
	if err := Overview(OverviewPage{Today: NewToday(settings, State{}, now)}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No todo problems yet.") {
		t.Error("empty queue has no prompt")
	}
}

func TestHistoryTab(t *testing.T) {
	for _, c := range []struct {
		name      string
		form      AttemptForm
		attempted bool
		want      string
	}{
		{"new problem", AttemptForm{}, false, "record"},
		{"attempted", AttemptForm{}, true, "attempts"},
		{"form error", AttemptForm{Error: "Please retry"}, true, "record"},
		{"correction draft", AttemptForm{Revision: "r"}, true, "record"},
		{"re-estimated", AttemptForm{OptimalNotice: "cleared"}, true, "optimal"},
	} {
		if got := HistoryTab(c.form, c.attempted); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	var out bytes.Buffer
	if err := ProblemHistory(Problem{Slug: "two-sum"}, State{}, NewForm(uuid.NewString()), AnalysisAvailability{}, ProblemReview{}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{`data-tabs="record"`, `role="tablist"`, `id="tab-attempts"`, `aria-controls="tab-panel-record"`, `id="tab-panel-optimal" role="tabpanel"`, `id="optimal"`} {
		if !strings.Contains(html, want) {
			t.Errorf("tabs missing %q", want)
		}
	}
	// Without the script every panel stays visible and the tablist stays
	// hidden, which needs a [hidden] rule because .tab-list sets display.
	if strings.Count(html, `role="tabpanel"`) != 3 || strings.Contains(html, `class="tab-panel" hidden`) || !strings.Contains(html, `role="tablist" aria-label="Problem sections" hidden`) {
		t.Error("server HTML does not degrade to stacked panels")
	}
	if !strings.Contains(Styles, ".tab-list[hidden] {\n  display: none;") {
		t.Error("style.css lets .tab-list display override hidden")
	}
}
