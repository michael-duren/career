package server

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func TestMCPLeetgrinderTodos(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	clientID := h.register(testCallback)
	verifier := strings.Repeat("todo", 12)
	code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), "write").Query().Get("code")
	status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
	if status != 200 {
		t.Fatal(status, tokens)
	}
	call := connectMCP(t, h, as[string](t, tokens["access_token"]))
	set, failed := call("create_leetgrinder_todo_set", map[string]any{"title": "Graphs", "problems": []string{"https://leetcode.com/problems/number-of-islands/", "clone-graph"}})
	if failed || set["problemCount"] != float64(2) {
		t.Fatal(set)
	}
	setID := as[string](t, set["id"])
	item, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "two-sum", "setID": setID})
	if failed || item["problemSlug"] != "two-sum" {
		t.Fatal(item)
	}
	if duplicate, callFailed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "two-sum", "setID": setID}); callFailed || duplicate["id"] != item["id"] {
		t.Fatal("duplicate entry", duplicate)
	}
	standalone, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "valid-parentheses"})
	if failed {
		t.Fatal(standalone)
	}
	if _, err := db.SaveLeetgrinderAttempt(context.Background(), leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "clone-graph", Outcome: "solved", Minutes: 15, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, ""); err != nil {
		t.Fatal(err)
	}
	listed, failed := call("list_leetgrinder_todos", nil)
	if failed {
		t.Fatal(listed)
	}
	sets := as[[]any](t, listed["sets"])
	listedSet := as[map[string]any](t, sets[0])
	problems := as[[]any](t, listedSet["problems"])
	if len(sets) != 1 || len(problems) != 3 || len(as[[]any](t, listed["individualProblems"])) != 1 {
		t.Fatal(listed)
	}
	if listedSet["problemCount"] != float64(3) || listedSet["remainingCount"] != float64(2) || as[map[string]any](t, problems[1])["done"] != true || as[map[string]any](t, problems[0])["done"] != false {
		t.Fatal("set progress", listedSet)
	}
	if out, callFailed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "https://example.com/problems/bad/"}); !callFailed || !strings.Contains(as[string](t, out["error"]), "invalid") {
		t.Fatal(out)
	}
	neet, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "https://neetcode.io/problems/valid-sudoku"})
	if failed || neet["problemSlug"] != "valid-sudoku" {
		t.Fatal("neetcode link", neet)
	}
	if out, callFailed := call("remove_leetgrinder_todo_problem", map[string]any{"id": neet["id"]}); callFailed || out["removed"] != true {
		t.Fatal(out)
	}
	only, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "https://neetcode.io/problems/heap", "title": "Design Min Heap"})
	if failed || only["problemSlug"] != "neetcode-heap" {
		t.Fatal("NeetCode-only link", only)
	}
	if out, callFailed := call("remove_leetgrinder_todo_problem", map[string]any{"id": only["id"]}); callFailed || out["removed"] != true {
		t.Fatal(out)
	}
	if out, callFailed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "https://example.com/" + strings.Repeat("x", 500)}); !callFailed || len(as[string](t, out["error"])) > 200 {
		t.Fatal("long rejected ref should be truncated", out)
	}
	if out, callFailed := call("remove_leetgrinder_todo_problem", map[string]any{"id": standalone["id"]}); callFailed || out["removed"] != true {
		t.Fatal(out)
	}
	if out, callFailed := call("remove_leetgrinder_todo_set", map[string]any{"id": setID}); callFailed || out["removed"] != true {
		t.Fatal(out)
	}
	listed, failed = call("list_leetgrinder_todos", nil)
	if failed || len(as[[]any](t, listed["sets"])) != 0 || len(as[[]any](t, listed["individualProblems"])) != 0 {
		t.Fatal(listed)
	}
	imported, failed := call("create_leetgrinder_todo_set", map[string]any{
		"title": "Dynamic programming", "description": "Work through these in order", "metadata": map[string]any{"source": "study-plan", "week": 2},
		"problemDetails": []any{map[string]any{
			"problem": "unique-paths", "number": 62, "title": "Unique Paths", "difficulty": "Medium",
			"topics": []string{"dynamic-programming", "math"}, "metadata": map[string]any{"reason": "grid recurrence", "sourceID": "dp-4"},
		}},
	})
	if failed || imported["problemCount"] != float64(1) {
		t.Fatal(imported)
	}
	listed, failed = call("list_leetgrinder_todos", nil)
	if failed {
		t.Fatal(listed)
	}
	importedSet := as[map[string]any](t, as[[]any](t, listed["sets"])[0])
	importedProblem := as[map[string]any](t, as[[]any](t, importedSet["problems"])[0])
	if importedSet["description"] != "Work through these in order" || as[map[string]any](t, importedSet["metadata"])["source"] != "study-plan" ||
		importedProblem["title"] != "Unique Paths" || importedProblem["number"] != float64(62) || as[map[string]any](t, importedProblem["metadata"])["sourceID"] != "dp-4" {
		t.Fatal("imported metadata missing", listed)
	}
	if out, callFailed := call("remove_leetgrinder_todo_set", map[string]any{"id": imported["id"]}); callFailed || out["removed"] != true {
		t.Fatal(out)
	}
	problem, err := db.LeetgrinderProblem(context.Background(), "unique-paths")
	if err != nil || problem.Title != "Unique Paths" || problem.Number != 62 || len(problem.ImportMetadata) != 1 {
		t.Fatal("problem metadata removed with todo", problem, err)
	}
	for _, raw := range problem.ImportMetadata {
		versions := as[[]any](t, raw)
		if as[map[string]any](t, as[map[string]any](t, versions[0])["metadata"])["sourceID"] != "dp-4" {
			t.Fatal("catalog source snapshot missing", problem.ImportMetadata)
		}
	}
	if out, callFailed := call("create_leetgrinder_todo_set", map[string]any{
		"title": "Invalid import", "problemDetails": []any{
			map[string]any{"problem": "custom-first-problem", "title": "First"},
			map[string]any{"problem": "custom-second-problem", "difficulty": "Extreme"},
		},
	}); !callFailed || !strings.Contains(as[string](t, out["error"]), "invalid") {
		t.Fatal(out)
	}
	if p, lookupErr := db.LeetgrinderProblem(context.Background(), "custom-first-problem"); lookupErr != nil || p.InCatalog {
		t.Fatal("invalid bulk import saved a problem", p, lookupErr)
	}
	for _, sourceID := range []string{"first", "second"} {
		out, callFailed := call("create_leetgrinder_todo_set", map[string]any{
			"title": sourceID, "problemDetails": []any{map[string]any{
				"problem": "two-sum", "title": "Source " + sourceID, "topics": []string{"source-topic"},
				"metadata": map[string]any{"sourceID": sourceID},
			}},
		})
		if callFailed {
			t.Fatal(out)
		}
	}
	listed, failed = call("list_leetgrinder_todos", nil)
	if failed || len(as[[]any](t, listed["sets"])) != 2 {
		t.Fatal(listed)
	}
	for i, sourceID := range []string{"first", "second"} {
		entry := as[map[string]any](t, as[[]any](t, as[map[string]any](t, as[[]any](t, listed["sets"])[i])["problems"])[0])
		if entry["title"] != "Two Sum" || as[map[string]any](t, entry["sourceProblem"])["title"] != "Source "+sourceID || as[map[string]any](t, entry["metadata"])["sourceID"] != sourceID {
			t.Fatal("source set metadata changed", entry)
		}
	}
	if p, lookupErr := db.LeetgrinderProblem(context.Background(), "two-sum"); lookupErr != nil || len(p.ImportMetadata) != 2 {
		t.Fatal("catalog did not keep both source snapshots", p, lookupErr)
	}
	firstVersion, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "source-version-problem", "metadata": map[string]any{"foo": 1, "bar": 2}})
	if failed {
		t.Fatal(firstVersion)
	}
	for _, metadata := range []map[string]any{{"foo": 1}, {"foo": 1}} {
		version, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "source-version-problem", "metadata": metadata})
		if failed || version["id"] != firstVersion["id"] {
			t.Fatal(version)
		}
	}
	versioned, err := db.LeetgrinderProblem(context.Background(), "source-version-problem")
	if err != nil || len(as[[]any](t, versioned.ImportMetadata[as[string](t, firstVersion["id"])])) != 2 {
		t.Fatal("source versions lost or duplicate retry archived", versioned, err)
	}
}

func TestMCPLeetgrinderTodoOrder(t *testing.T) {
	db := testDB(t)
	h := newOAuthHarness(t, db)
	clientID := h.register(testCallback)
	verifier := strings.Repeat("order", 10)
	code := h.approve(h.consent(clientID, testCallback, pkce(verifier)), "write").Query().Get("code")
	status, tokens := h.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback}, "client_id": {clientID}, "code_verifier": {verifier}})
	if status != 200 {
		t.Fatal(status, tokens)
	}
	call := connectMCP(t, h, as[string](t, tokens["access_token"]))
	detail := func(slug, pattern string, neetcode150 bool, index int) map[string]any {
		return map[string]any{"problem": slug, "title": slug, "metadata": map[string]any{"pattern": pattern, "neetcode150": neetcode150, "positionInPattern": index}}
	}
	set, failed := call("create_leetgrinder_todo_set", map[string]any{"title": "NeetCode", "problemDetails": []any{
		detail("two-sum", "Arrays & Hashing", true, 1),
		detail("number-of-islands", "Graphs", true, 1),
		detail("clone-graph", "Graphs", false, 2),
		detail("invert-binary-tree", "Trees", true, 2),
		detail("maximum-depth-of-binary-tree", "Trees", true, 1),
	}})
	if failed {
		t.Fatal(set)
	}
	setID := as[string](t, set["id"])
	order := func() []string {
		t.Helper()
		listed, callFailed := call("list_leetgrinder_todos", map[string]any{"setID": setID})
		if callFailed {
			t.Fatal(listed)
		}
		problems := as[[]any](t, as[map[string]any](t, as[[]any](t, listed["sets"])[0])["problems"])
		slugs := make([]string, 0, len(problems))
		for i, p := range problems {
			problem := as[map[string]any](t, p)
			if problem["position"] != float64(i) {
				t.Fatal("positions not dense", listed)
			}
			slugs = append(slugs, as[string](t, problem["slug"]))
		}
		return slugs
	}
	ids := map[string]string{}
	listed, _ := call("list_leetgrinder_todos", nil)
	for _, p := range as[[]any](t, as[map[string]any](t, as[[]any](t, listed["sets"])[0])["problems"]) {
		problem := as[map[string]any](t, p)
		ids[as[string](t, problem["slug"])] = as[string](t, problem["id"])
	}

	sorted, failed := call("reorder_leetgrinder_set", map[string]any{"setID": setID, "orderBy": []any{
		map[string]any{"field": "metadata.pattern", "values": []any{"Trees", "Graphs"}},
		map[string]any{"field": "metadata.neetcode150", "values": []any{true}},
		map[string]any{"field": "metadata.positionInPattern"},
	}})
	if failed || sorted["moved"] != float64(5) || len(as[[]any](t, sorted["problems"])) != 5 {
		t.Fatal(sorted)
	}
	want := []string{"maximum-depth-of-binary-tree", "invert-binary-tree", "number-of-islands", "clone-graph", "two-sum"}
	if got := order(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatal("orderBy", got)
	}

	if out, callFailed := call("reorder_leetgrinder_set", map[string]any{"setID": setID, "orderedIds": []string{ids["two-sum"], ids["clone-graph"], ids["two-sum"]}}); callFailed || out["moved"] != float64(5) {
		t.Fatal(out)
	}
	want = []string{"two-sum", "clone-graph", "maximum-depth-of-binary-tree", "invert-binary-tree", "number-of-islands"}
	if got := order(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatal("orderedIds", got)
	}

	if out, callFailed := call("reorder_leetgrinder_set", map[string]any{"setID": setID, "moves": []any{map[string]any{"id": ids["number-of-islands"], "beforeId": ids["two-sum"]}}}); callFailed || as[map[string]any](t, as[[]any](t, out["problems"])[0])["id"] != ids["number-of-islands"] {
		t.Fatal(out)
	}

	other, _ := call("create_leetgrinder_todo_set", map[string]any{"title": "Other", "problems": []string{"lru-cache"}})
	otherListed, _ := call("list_leetgrinder_todos", map[string]any{"setID": other["id"]})
	otherID := as[string](t, as[map[string]any](t, as[[]any](t, as[map[string]any](t, as[[]any](t, otherListed["sets"])[0])["problems"])[0])["id"])
	before := order()
	out, failed := call("reorder_leetgrinder_set", map[string]any{"setID": setID, "orderedIds": []string{ids["clone-graph"], otherID, "not-an-id"}})
	if !failed || !strings.Contains(as[string](t, out["error"]), otherID) || !strings.Contains(as[string](t, out["error"]), "not-an-id") {
		t.Fatal("foreign IDs not rejected by name", out)
	}
	if got := order(); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatal("rejected reorder changed the set", got)
	}
	for _, bad := range []map[string]any{
		{"setID": setID},
		{"setID": setID, "orderedIds": []string{ids["two-sum"]}, "moves": []any{map[string]any{"id": ids["two-sum"], "toIndex": 0}}},
		{"setID": setID, "moves": []any{map[string]any{"id": ids["two-sum"]}}},
		{"setID": setID, "orderBy": []any{map[string]any{"field": "sourceProblem"}}},
	} {
		if out, callFailed := call("reorder_leetgrinder_set", bad); !callFailed {
			t.Fatal("bad reorder accepted", bad, out)
		}
	}

	added, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "valid-anagram", "setID": setID, "afterId": ids["number-of-islands"]})
	if failed || added["position"] != float64(1) {
		t.Fatal(added)
	}
	appended, failed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "group-anagrams", "setID": setID})
	if failed || appended["position"] != float64(6) {
		t.Fatal(appended)
	}
	if moved, callFailed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "group-anagrams", "setID": setID, "position": 0}); callFailed || moved["id"] != appended["id"] || moved["position"] != float64(0) {
		t.Fatal("re-adding with a position should move the entry", moved)
	}
	if out, callFailed := call("add_leetgrinder_todo_problem", map[string]any{"problem": "valid-anagram", "position": 0}); !callFailed || !strings.Contains(as[string](t, out["error"]), "setID") {
		t.Fatal(out)
	}
	if out, callFailed := call("remove_leetgrinder_todo_problem", map[string]any{"id": added["id"]}); callFailed {
		t.Fatal(out)
	}
	want = []string{"group-anagrams", "number-of-islands", "two-sum", "clone-graph", "maximum-depth-of-binary-tree", "invert-binary-tree"}
	if got := order(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatal("after add and remove", got)
	}

	if _, err := db.SaveLeetgrinderAttempt(context.Background(), leetgrinder.Attempt{ID: uuid.NewString(), ProblemSlug: "clone-graph", Outcome: "solved", Minutes: 15, TimeComplexity: "O(n)", SpaceComplexity: "O(n)"}, ""); err != nil {
		t.Fatal(err)
	}
	page, failed := call("list_leetgrinder_todos", map[string]any{"setID": setID, "fields": "compact", "pattern": "graphs", "done": false})
	pageSet := as[map[string]any](t, as[[]any](t, page["sets"])[0])
	if failed || pageSet["matchingCount"] != float64(1) || pageSet["problemCount"] != float64(6) || pageSet["remainingCount"] != float64(5) {
		t.Fatal(page)
	}
	compact := as[map[string]any](t, as[[]any](t, pageSet["problems"])[0])
	if compact["title"] != "Number of Islands" || compact["pattern"] != "Graphs" || compact["neetcode150"] != true || compact["sourceProblem"] != nil || compact["metadata"] != nil {
		t.Fatal("compact entry", compact)
	}
	if _, ok := page["individualProblems"]; ok {
		t.Fatal("setID listing should leave out individual problems", page)
	}
	var paged []string
	cursor := ""
	for range 4 {
		page, failed = call("list_leetgrinder_todos", map[string]any{"setID": setID, "limit": 4, "cursor": cursor})
		if failed {
			t.Fatal(page)
		}
		pageSet = as[map[string]any](t, as[[]any](t, page["sets"])[0])
		for _, p := range as[[]any](t, pageSet["problems"]) {
			paged = append(paged, as[string](t, as[map[string]any](t, p)["slug"]))
		}
		next, ok := pageSet["nextCursor"].(string)
		if !ok {
			break
		}
		cursor = next
	}
	if strings.Join(paged, ",") != strings.Join(want, ",") {
		t.Fatal("paging", paged)
	}
	if out, callFailed := call("list_leetgrinder_todos", map[string]any{"cursor": "-1"}); !callFailed {
		t.Fatal("bad cursor accepted", out)
	}
}
