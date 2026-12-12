package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func (s *Server) registerLeetgrinder(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(s.private)
		redirectLegacy := func(w http.ResponseWriter, r *http.Request) {
			target := "/leetgrinder" + strings.TrimPrefix(r.URL.Path, "/bootcamp")
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
		}
		r.HandleFunc("/bootcamp", redirectLegacy)
		r.HandleFunc("/bootcamp/*", redirectLegacy)
		r.Get("/leetgrinder", s.leetgrinderOverview)
		r.Get("/leetgrinder/", s.leetgrinderOverview)
		r.Get("/leetgrinder/style.css", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			_, _ = w.Write([]byte(leetgrinder.Styles))
		})
		// The 84-day curriculum's pages are retired.
		retired := func(w http.ResponseWriter, r *http.Request) {
			renderLeetgrinder(w, r, http.StatusGone, leetgrinder.Retired())
		}
		r.HandleFunc("/leetgrinder/day/*", retired)
		r.HandleFunc("/leetgrinder/about", retired)
		r.Get("/leetgrinder/log", s.leetgrinderLog)
		r.Get("/leetgrinder/problem/{slug}", s.leetgrinderProblem)
		r.Get("/leetgrinder/problem/{slug}/compare", s.leetgrinderCompareCode)
		r.Post("/leetgrinder/problem/{slug}/attempts", s.leetgrinderAttempt)
		r.Post("/leetgrinder/problem/{slug}/attempts/{id}/delete", s.leetgrinderDeleteAttempt)
		r.Post("/leetgrinder/problem/{slug}/review/remove", s.leetgrinderRemoveReview)
		r.Post("/leetgrinder/problem/{slug}/review/restore", s.leetgrinderRestoreReview)
		r.Get("/leetgrinder/problems", s.leetgrinderProblems)
		r.Get("/leetgrinder/todos", s.leetgrinderTodos)
		r.Get("/leetgrinder/todos/add", s.leetgrinderTodoAddProblem)
		r.Get("/leetgrinder/todos/sets/new", s.leetgrinderTodoAddSet)
		r.Post("/leetgrinder/todos/sets", s.leetgrinderCreateTodoSet)
		r.Get("/leetgrinder/todos/sets/{id}", s.leetgrinderTodoSet)
		r.Post("/leetgrinder/todos/items", s.leetgrinderAddTodoItem)
		r.Post("/leetgrinder/todos/sets/{id}/delete", s.leetgrinderDeleteTodoSet)
		r.Post("/leetgrinder/todos/items/{id}/delete", s.leetgrinderDeleteTodoItem)
		r.Get("/leetgrinder/reviews", s.leetgrinderReviews)
		r.Get("/leetgrinder/stats", s.leetgrinderStats)
		r.Get("/leetgrinder/settings", s.leetgrinderSettings)
		r.Post("/leetgrinder/settings/general", s.leetgrinderSaveGeneral)
		s.registerLeetgrinderNotify(r)
		s.registerLeetgrinderAnalysis(r)
		s.registerLeetgrinderOptimal(r)
		s.registerLeetgrinderQuick(r)
		r.Get("/leetgrinder/export", s.leetgrinderExport)
	})
}

func renderLeetgrinder(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	var body bytes.Buffer
	if err := component.Render(r.Context(), &body); err != nil {
		http.Error(w, "Unable to render this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}
func (s *Server) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}
func reviewIDs(ids map[string]string, today leetgrinder.Today) map[string]string {
	for _, item := range today.Reviews {
		ids[leetgrinder.ReviewKey(item.Problem.Slug)] = uuid.NewString()
	}
	return ids
}
func (s *Server) leetgrinderOverview(w http.ResponseWriter, r *http.Request) {
	// The log form lived on this page; old links with a problem go to the LOG tab.
	if r.URL.Query().Has("problem") {
		http.Redirect(w, r, "/leetgrinder/log?"+url.Values{"problem": {r.URL.Query().Get("problem")}}.Encode(), http.StatusSeeOther)
		return
	}
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your saved progress is unavailable. Please retry."))
		return
	}
	nextTodos, err := s.db.LeetgrinderNextTodoItems(r.Context(), 5)
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your todos are unavailable. Please retry."))
		return
	}
	page := leetgrinder.OverviewPage{Today: today, IDs: reviewIDs(map[string]string{}, today), NextTodos: nextTodos}
	renderLeetgrinder(w, r, 200, leetgrinder.Overview(page))
}

// leetgrinderLog is the LOG tab. With a problem reference (a LeetCode or
// NeetCode URL, or a LeetCode slug) it opens that problem's page; a rejected
// reference is kept on the tab with a message.
func (s *Server) leetgrinderLog(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if !query.Has("problem") {
		s.renderLog(w, r, 200, "", "")
		return
	}
	ref := query.Get("problem")
	slug, err := leetgrinder.ResolveProblemRef(ref)
	if err != nil {
		if utf8.RuneCountInString(ref) > 300 {
			ref = string([]rune(ref)[:300])
		}
		message := "Enter a LeetCode or NeetCode problem link, such as https://leetcode.com/problems/two-sum/, or a LeetCode slug such as two-sum."
		s.renderLog(w, r, 400, ref, message)
		return
	}
	http.Redirect(w, r, leetgrinder.ProblemURL(url.PathEscape(slug)), http.StatusSeeOther)
}

func (s *Server) renderLog(w http.ResponseWriter, r *http.Request, status int, ref, message string) {
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your saved progress is unavailable. Please retry."))
		return
	}
	page := leetgrinder.LogPage{Today: today, Ref: ref, Error: message}
	renderLeetgrinder(w, r, status, leetgrinder.LogView(page))
}

func (s *Server) leetgrinderProblems(w http.ResponseWriter, r *http.Request) {
	state, err := s.db.LeetgrinderStateWithoutCode(r.Context())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your saved progress is unavailable. Please retry."))
		return
	}
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your settings are unavailable. Please retry."))
		return
	}
	now, loc := s.clock(), settings.Location()
	rows := leetgrinder.ProblemRows(state, leetgrinder.BuildCards(state, loc), now, loc)
	filter := leetgrinder.ParseProblemFilter(r.URL.Query())
	renderLeetgrinder(w, r, 200, leetgrinder.Problems(leetgrinder.ProblemsPage{Rows: leetgrinder.FilterProblems(rows, filter), Total: len(rows), Topics: leetgrinder.ProblemTopics(rows), Filter: filter, Location: loc}))
}
func (s *Server) leetgrinderReviews(w http.ResponseWriter, r *http.Request) {
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your review queue is unavailable. Please retry."))
		return
	}
	renderLeetgrinder(w, r, 200, leetgrinder.Reviews(leetgrinder.ReviewsPage{Today: today, IDs: reviewIDs(map[string]string{}, today)}))
}

// statsWeeks is how many weeks the goal calendar and weekly trends cover.
const statsWeeks = 12

func (s *Server) leetgrinderStats(w http.ResponseWriter, r *http.Request) {
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your stats are unavailable. Please retry."))
		return
	}
	renderLeetgrinder(w, r, 200, leetgrinder.Stats(leetgrinder.NewStatsPage(today, leetgrinder.ParseStatsFilter(r.URL.Query()), statsWeeks)))
}

// leetgrinderRouteProblem validates the route's slug and returns its catalog
// row, or a bare problem for a slug not in the catalog. Only saving an
// attempt adds a row, so a GET never queues a LeetCode fetch.
func (s *Server) leetgrinderRouteProblem(w http.ResponseWriter, r *http.Request) (leetgrinder.Problem, bool) {
	slug := chi.URLParam(r, "slug")
	if !leetgrinder.ValidSlug(slug) {
		http.NotFound(w, r)
		return leetgrinder.Problem{}, false
	}
	problem, err := s.db.LeetgrinderProblem(r.Context(), slug)
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("This problem is unavailable. Please retry."))
		return leetgrinder.Problem{}, false
	}
	return problem, true
}

func (s *Server) leetgrinderProblem(w http.ResponseWriter, r *http.Request) {
	problem, ok := s.leetgrinderRouteProblem(w, r)
	if !ok {
		return
	}
	state, err := s.db.LeetgrinderProblemState(r.Context(), problem.Slug)
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your attempt history is unavailable. Please retry."))
		return
	}
	form := leetgrinder.NewForm(uuid.NewString())
	if r.URL.Query().Get("reestimated") != "" && !problem.HasOptimal() {
		form.OptimalNotice = "Claude's estimate was cleared. The next analysed attempt, or Re-analyse on an attempt with captured code, estimates it again."
	}
	renderLeetgrinder(w, r, 200, leetgrinder.ProblemHistory(problem, state, form, s.historyAnalysis(r), s.problemReview(r, state, problem.Slug)))
}

func (s *Server) leetgrinderDeleteAttempt(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	if r.PostForm.Get("confirm") != "yes" {
		http.Error(w, "Confirm deletion using the Delete attempt button.", http.StatusBadRequest)
		return
	}
	slug := chi.URLParam(r, "slug")
	err := s.db.DeleteLeetgrinderAttempt(r.Context(), slug, chi.URLParam(r, "id"))
	if errors.Is(err, database.ErrInvalid) || errors.Is(err, database.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		renderLeetgrinder(w, r, http.StatusServiceUnavailable, leetgrinder.Unavailable("The attempt could not be deleted. Please retry."))
		return
	}
	http.Redirect(w, r, leetgrinder.ProblemURL(url.PathEscape(slug)), http.StatusSeeOther)
}

// returnReviews is a form's return value that sends it back to the reviews
// page.
const returnReviews = "reviews"

// leetgrinderRemoveReview takes a problem out of the review queue. Only a
// problem in the queue, or already removed, can be removed: any other is
// ErrNotFound, so it never shows as removed without having been queued.
func (s *Server) leetgrinderRemoveReview(w http.ResponseWriter, r *http.Request) {
	s.leetgrinderReviewRemoval(w, r, func(ctx context.Context, slug string) error {
		now := s.clock()
		today, err := s.db.LeetgrinderToday(ctx, now)
		if err != nil {
			return err
		}
		if card, ok := today.Card(slug); !ok || !card.Removable() && !card.Removed {
			return database.ErrNotFound
		}
		return s.db.RemoveLeetgrinderReview(ctx, slug, now)
	})
}

// leetgrinderRestoreReview puts a removed problem back in the review queue.
func (s *Server) leetgrinderRestoreReview(w http.ResponseWriter, r *http.Request) {
	s.leetgrinderReviewRemoval(w, r, s.db.RestoreLeetgrinderReview)
}

// leetgrinderReviewRemoval applies change to the route's problem and goes
// back to the reviews page when the form's return is returnReviews,
// otherwise to the problem's page.
func (s *Server) leetgrinderReviewRemoval(w http.ResponseWriter, r *http.Request, change func(ctx context.Context, slug string) error) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	slug := chi.URLParam(r, "slug")
	err := change(r.Context(), slug)
	if errors.Is(err, database.ErrInvalid) || errors.Is(err, database.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		renderLeetgrinder(w, r, http.StatusServiceUnavailable, leetgrinder.Unavailable("Your review queue could not be changed. Please retry."))
		return
	}
	target := leetgrinder.ProblemURL(url.PathEscape(slug))
	if r.PostForm.Get("return") == returnReviews {
		target = "/leetgrinder/reviews"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// leetgrinderCompareCode shows a line diff between two attempts' code on one
// problem, chosen by the from and to query parameters (attempt IDs).
func (s *Server) leetgrinderCompareCode(w http.ResponseWriter, r *http.Request) {
	problem, ok := s.leetgrinderRouteProblem(w, r)
	if !ok {
		return
	}
	state, err := s.db.LeetgrinderProblemState(r.Context(), problem.Slug)
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your attempt history is unavailable. Please retry."))
		return
	}
	choices := leetgrinder.CodeAttempts(state.ProblemAttempts(problem.Slug))
	find := func(id string) (leetgrinder.Attempt, bool) {
		for _, a := range choices {
			if a.ID == id {
				return a, true
			}
		}
		return leetgrinder.Attempt{}, false
	}
	from, okFrom := find(r.URL.Query().Get("from"))
	to, okTo := find(r.URL.Query().Get("to"))
	if !okFrom || !okTo {
		http.NotFound(w, r)
		return
	}
	page := leetgrinder.CompareCodePage{Problem: problem, From: from, To: to, Choices: choices, Review: s.problemReview(r, state, problem.Slug)}
	page.Lines, ok = leetgrinder.DiffLines(from.Code, to.Code)
	page.TooLarge = !ok
	renderLeetgrinder(w, r, 200, leetgrinder.CompareCode(page))
}

// problemReview is slug's review state for its page. It reads today without
// freezing today's goal or plan; a settings failure only hides it.
func (s *Server) problemReview(r *http.Request, state leetgrinder.State, slug string) leetgrinder.ProblemReview {
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		return leetgrinder.ProblemReview{}
	}
	return leetgrinder.NewProblemReview(leetgrinder.NewToday(settings, state, s.clock()), slug)
}

// historyAnalysis reports whether analysis runs, for the history page. A
// settings failure is reported as an unknown status on the cards.
func (s *Server) historyAnalysis(r *http.Request) leetgrinder.AnalysisAvailability {
	a := leetgrinder.AnalysisAvailability{KeyConfigured: s.config.AnthropicAPIKey.Reveal() != "", ZeroLimit: s.config.AnalysisDailyLimit <= 0}
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		a.Unknown = true
		return a
	}
	a.Enabled = settings.AnalysisEnabled
	if !a.On() {
		return a
	}
	now := s.clock()
	// A failed read is an unknown status, so re-analyse is refused rather
	// than clearing a result while analysis may be on hold.
	pause, err := s.db.LeetgrinderAnalysisPause(r.Context())
	if err != nil {
		a.Unknown = true
		return a
	}
	a.Paused = now.Before(pause.Until)
	used, err := s.db.LeetgrinderAnalysisUsage(r.Context(), leetgrinder.Date(now, settings.Location()))
	if err != nil {
		a.Unknown = true
		return a
	}
	a.LimitReached = used >= s.config.AnalysisDailyLimit
	return a
}

func (s *Server) leetgrinderForm(w http.ResponseWriter, r *http.Request) bool {
	return s.leetgrinderFormLimit(w, r, 32<<10, "Invalid or oversized form. Notes must be 2,000 characters or fewer.")
}

// leetgrinderFormLimit parses a same-origin form of at most limit bytes,
// answering 400 with message otherwise.
func (s *Server) leetgrinderFormLimit(w http.ResponseWriter, r *http.Request, limit int64, message string) bool {
	if !s.mutation(w, r, "application/x-www-form-urlencoded") {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, message, http.StatusBadRequest)
		return false
	}
	return true
}

// attemptFormLimit fits 64 KiB of pasted code even when URL encoding grows
// it sixfold (a CRLF line break is %0D%0A), plus six correctness answers
// and notes containing up to 2,000 four-byte characters each.
const attemptFormLimit = 640 << 10

func (s *Server) leetgrinderAttempt(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderFormLimit(w, r, attemptFormLimit, "Invalid or oversized form. Notes must be 2,000 characters or fewer and code 64 KiB or less.") {
		return
	}
	problem, ok := s.leetgrinderRouteProblem(w, r)
	if !ok {
		return
	}
	form := leetgrinder.AttemptForm{
		Claim: r.PostForm.Get("claim"), Invariant: r.PostForm.Get("invariant"),
		Initially: r.PostForm.Get("initially"), AfterStep: r.PostForm.Get("afterStep"),
		Therefore: r.PostForm.Get("therefore"), Termination: r.PostForm.Get("termination"),
		ID: r.PostForm.Get("id"), Revision: r.PostForm.Get(keyRevision), Outcome: r.PostForm.Get("outcome"), Minutes: r.PostForm.Get("minutes"), Assisted: r.PostForm.Get("assisted") == formTrue, Notes: r.PostForm.Get(keyNotes), Review: r.PostForm.Get("review") == formTrue,
		WantsReview: r.PostForm.Get("wantsReview") == formTrue, Approach: r.PostForm.Get("approach"),
		Time:  leetgrinder.ComplexityInput{Choice: r.PostForm.Get("timeComplexity"), Other: r.PostForm.Get("timeComplexityOther")},
		Space: leetgrinder.ComplexityInput{Choice: r.PostForm.Get("spaceComplexity"), Other: r.PostForm.Get("spaceComplexityOther")}}
	// Pasted code is only taken on a new attempt; corrections keep the code
	// the attempt was saved with.
	if form.Revision == "" && strings.TrimSpace(r.PostForm.Get(keyCode)) != "" {
		form.Code, form.CodeLanguage = strings.ReplaceAll(r.PostForm.Get(keyCode), "\r\n", "\n"), r.PostForm.Get("codeLanguage")
	}
	switch ret := r.PostForm.Get("return"); ret {
	case "overview", returnReviews:
		form.Return = ret
	}
	reject := func(status int, message string) { s.rejectAttempt(w, r, problem, form, status, message) }
	if _, err := uuid.Parse(form.ID); err != nil {
		form.ID = uuid.NewString()
		reject(400, "Invalid attempt identifier. Your draft now has a new identifier; please save again.")
		return
	}
	minutes, message := validateAttemptForm(r, form)
	if message != "" {
		reject(400, message)
		return
	}
	attempt := leetgrinder.Attempt{Correctness: form.Correctness, ID: form.ID, ProblemSlug: problem.Slug, Outcome: form.Outcome, Minutes: minutes, Assisted: form.Assisted, Notes: form.Notes, Source: "web", WantsReview: form.WantsReview, Approach: form.Approach, TimeComplexity: form.Time.Value(), SpaceComplexity: form.Space.Value(), Code: form.Code, CodeLanguage: form.CodeLanguage}
	if form.Code != "" && !slices.Contains(leetgrinder.CodeLanguages, form.CodeLanguage) {
		reject(400, "Choose the language of your code.")
		return
	}
	if message := attemptDetailsError(attempt.NormalizeDetails()); message != "" {
		reject(400, message)
		return
	}
	if form.Revision == "" {
		// Freeze today's goal and picks first, as the extension API does.
		_ = s.db.PlanLeetgrinderToday(r.Context(), s.clock())
	}
	if _, err := s.db.SaveLeetgrinderAttempt(r.Context(), attempt, form.Revision); err != nil {
		if errors.Is(err, database.ErrConflict) && form.Revision == "" {
			// The ID already belongs to a different saved attempt, so retrying with it can never succeed.
			form.ID = uuid.NewString()
		}
		reject(attemptSaveError(err, form.Revision == ""))
		return
	}
	anchor := problem.Slug
	if form.Review {
		anchor = leetgrinder.ReviewKey(problem.Slug)
	}
	target := leetgrinder.ProblemURL(problem.Slug)
	switch form.Return {
	case "overview":
		target = "/leetgrinder#" + anchor
	case returnReviews:
		target = "/leetgrinder/reviews#" + anchor
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// rejectAttempt shows the problem's history again with form and message.
func (s *Server) rejectAttempt(w http.ResponseWriter, r *http.Request, problem leetgrinder.Problem, form leetgrinder.AttemptForm, status int, message string) {
	form.Error = message
	state, err := s.db.LeetgrinderProblemState(r.Context(), problem.Slug)
	review := leetgrinder.ProblemReview{}
	if err != nil {
		form.Error += " Your history could not be loaded; your draft is retained below."
	} else {
		review = s.problemReview(r, state, problem.Slug)
	}
	renderLeetgrinder(w, r, status, leetgrinder.ProblemHistory(problem, state, form, s.historyAnalysis(r), review))
}

// validateAttemptForm checks the attempt form's fields in display order. It
// returns the minutes, or a message for the first field that is wrong.
func validateAttemptForm(r *http.Request, form leetgrinder.AttemptForm) (int, string) {
	if form.Revision != "" {
		if _, err := uuid.Parse(form.Revision); err != nil {
			return 0, "Invalid revision. Reload the current attempt before applying your correction."
		}
	}
	minutes, err := strconv.Atoi(form.Minutes)
	switch {
	case err != nil || minutes < 1 || minutes > 240:
		return 0, "Enter a duration between 1 and 240 minutes."
	case form.Outcome != "solved" && form.Outcome != "struggled" && form.Outcome != "unfinished":
		return 0, "Choose solved, struggled, or unfinished."
	case utf8.RuneCountInString(form.Notes) > 2000:
		return 0, "Keep notes to 2,000 characters or fewer."
	case !validFormBool(r.PostForm.Get("assisted")):
		return 0, "Choose whether you used hints or a solution."
	case !validFormBool(r.PostForm.Get("wantsReview")):
		return 0, "Choose whether you want to review this problem."
	case !leetgrinder.ValidApproach(form.Approach):
		return 0, "Choose whether you reached the optimal solution or took a simpler approach."
	}
	if err := form.Validate(); err != nil {
		return 0, err.Error() + "."
	}
	return minutes, ""
}

// validFormBool reports whether v is an absent, "true" or "false" checkbox value.
func validFormBool(v string) bool { return v == "" || v == formTrue || v == "false" }

// attemptDetailsError is the message for an Attempt.NormalizeDetails error, or
// "" when err is nil.
func attemptDetailsError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, leetgrinder.ErrCodeTooLarge):
		return "Keep the code to 64 KiB or less."
	case errors.Is(err, leetgrinder.ErrCodeInvalid):
		return "The code must be text without null characters."
	case errors.Is(err, leetgrinder.ErrComplexityRequired):
		return "Choose the time and space complexity of your solution. They are required for solved and struggled attempts."
	default:
		return "Write complexity in big-O notation, such as O(m·n): start with O( and end with ), in 40 characters or fewer."
	}
}

// attemptSaveError is the status and message for a failed attempt save; isNew
// is true when the form was not correcting a saved attempt.
func attemptSaveError(err error, isNew bool) (int, string) {
	switch {
	case errors.Is(err, database.ErrConflict) && isNew:
		return 409, "This form was already used to save a different attempt. Your draft now has a new identifier; please save again."
	case errors.Is(err, database.ErrQuickCorrection):
		return 400, "Quick reviews can't be corrected. Delete the quick review and review the problem again."
	case errors.Is(err, database.ErrConflict):
		return 409, "This attempt changed since you opened it. Compare your draft with the current history before correcting it again."
	case errors.Is(err, database.ErrNotFound):
		return 404, "This attempt no longer exists. Your draft is retained below."
	case errors.Is(err, database.ErrInvalid):
		return 400, "Check the attempt fields and try again."
	default:
		return 503, "The attempt could not be saved. Your draft is retained; please retry."
	}
}
func (s *Server) leetgrinderSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your settings are unavailable. Please retry."))
		return
	}
	page := s.withNotify(r.Context(), leetgrinder.SettingsPage{Settings: settings, Now: s.clock(), General: leetgrinder.NewGeneralForm(settings), Saved: r.URL.Query().Get("saved") != ""})
	page.TodayGoal = s.todayGoal(r, settings)
	page.Notify.TestSent = r.URL.Query().Get("tested") != ""
	renderLeetgrinder(w, r, 200, leetgrinder.SettingsView(s.withAPITokens(r, page)))
}

// settingsError carries a message that is safe to show next to the form.
type settingsError string

func (e settingsError) Error() string { return string(e) }

// todayGoal is today's frozen goal, or nil when today has none yet or it
// cannot be read.
func (s *Server) todayGoal(r *http.Request, settings leetgrinder.Settings) *leetgrinder.DailyGoal {
	if settings.Revision == "" {
		return nil
	}
	goal, ok, err := s.db.LeetgrinderDailyGoal(r.Context(), leetgrinder.Date(s.clock(), settings.Location()))
	if err != nil || !ok {
		return nil
	}
	return &goal
}

// zoneChange is a pending time zone change and what it would recount.
type zoneChange struct {
	leetgrinder.ZoneImpact

	settings leetgrinder.Settings
}

// zoneImpact previews form's time zone when it differs from the saved one,
// reading state without saving or freezing anything. needed is false when the
// zone is unchanged or invalid, or the revision is stale (the save then
// answers with the conflict). A read failure is an error: the change must not
// be saved without its confirmation.
func (s *Server) zoneImpact(r *http.Request, form leetgrinder.GeneralForm, goal leetgrinder.DailyGoal) (zoneChange, bool, error) {
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		return zoneChange{}, false, err
	}
	if form.Timezone == settings.Timezone || form.Revision != settings.Revision || !validTimezone(form.Timezone) {
		return zoneChange{}, false, nil
	}
	state, err := s.db.LeetgrinderStateWithoutCode(r.Context())
	if err != nil {
		return zoneChange{}, false, err
	}
	return zoneChange{leetgrinder.NewZoneImpact(settings, state, s.clock(), form.Timezone, goal), settings}, true, nil
}

// validTimezone reports whether tz is a time zone that leetgrinder can load.
func validTimezone(tz string) bool {
	_, err := leetgrinder.LoadTimezone(tz)
	return err == nil
}

// rejectGeneralSettings re-renders settings with the submitted general form.
func (s *Server) rejectGeneralSettings(w http.ResponseWriter, r *http.Request, form leetgrinder.GeneralForm, status int, message string) {
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		message += " Your settings could not be reloaded; your draft is retained below."
	}
	page := leetgrinder.SettingsPage{Settings: settings, Now: s.clock(), General: form, Error: message, TodayGoal: s.todayGoal(r, settings)}
	renderLeetgrinder(w, r, status, leetgrinder.SettingsView(s.withAPITokens(r, s.withNotify(r.Context(), page))))
}

func (s *Server) leetgrinderSaveGeneral(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	form := leetgrinder.GeneralForm{Timezone: strings.TrimSpace(r.PostForm.Get("timezone")), GoalNew: r.PostForm.Get("goalNew"), GoalReview: r.PostForm.Get("goalReview"), Revision: r.PostForm.Get(keyRevision), NewFromTodos: r.PostForm.Get("newFromTodos") == formTrue, SpotCheckRate: r.PostForm.Get("spotCheckRate")}
	reject := func(status int, message string) { s.rejectGeneralSettings(w, r, form, status, message) }
	goalNew, errNew := strconv.Atoi(form.GoalNew)
	goalReview, errReview := strconv.Atoi(form.GoalReview)
	goal := leetgrinder.DailyGoal{New: goalNew, Review: goalReview}
	if errNew != nil || errReview != nil || goal.Validate() != nil {
		reject(400, "Choose daily targets from 0 to 10, with at least one above 0.")
		return
	}
	// An older form without the field keeps the saved rate.
	spotCheckRate := -1
	if form.SpotCheckRate != "" {
		rate, err := strconv.Atoi(form.SpotCheckRate)
		if err != nil || rate < 0 || rate > leetgrinder.MaxSpotCheckRate {
			reject(400, "Choose a spot-check rate from 0 to 25%.")
			return
		}
		spotCheckRate = rate
	}
	if r.PostForm.Get("confirm") != "1" {
		impact, needed, err := s.zoneImpact(r, form, goal)
		if err != nil {
			reject(503, "The time zone change could not be previewed. Your draft is retained; please retry.")
			return
		}
		if needed {
			page := leetgrinder.SettingsPage{Settings: impact.settings, Now: s.clock(), General: form, ZoneImpact: &impact.ZoneImpact, TodayGoal: s.todayGoal(r, impact.settings)}
			renderLeetgrinder(w, r, 200, leetgrinder.SettingsView(s.withAPITokens(r, s.withNotify(r.Context(), page))))
			return
		}
	}
	_, err := s.db.UpdateLeetgrinderSettings(r.Context(), form.Revision, func(settings *leetgrinder.Settings) error {
		if _, err := leetgrinder.LoadTimezone(form.Timezone); err != nil {
			return settingsError("Choose an IANA time zone such as America/Chicago.")
		}
		settings.Timezone, settings.Goal, settings.NewFromTodos = form.Timezone, goal, form.NewFromTodos
		if spotCheckRate >= 0 {
			settings.SpotCheckRate = spotCheckRate
		}
		if err := settings.Validate(); err != nil {
			return settingsError("Check the settings: " + err.Error() + ".")
		}
		return nil
	})
	var invalid settingsError
	switch {
	case err == nil:
		http.Redirect(w, r, "/leetgrinder/settings?saved=general#general", http.StatusSeeOther)
	case errors.As(err, &invalid):
		reject(400, invalid.Error())
	case errors.Is(err, database.ErrConflict):
		reject(409, "Settings changed since you opened this page. Reload settings to see the current values, then reapply your draft shown below.")
	case errors.Is(err, database.ErrInvalid):
		reject(400, "Reload the settings page and try again.")
	default:
		reject(503, "Your settings could not be saved. Your draft is retained; please retry.")
	}
}

// leetgrinderExportVersion is bumped when an export field changes meaning or
// is removed; added fields keep it.
const leetgrinderExportVersion = 2

// leetgrinderExport is the history download: every attempt, the catalog rows of
// attempted, planned and todo problems, daily goals, review plans, todos and settings, read in one snapshot.
// It never includes the ntfy token or its ciphertext.
func (s *Server) leetgrinderExport(w http.ResponseWriter, r *http.Request) {
	export, err := s.db.LeetgrinderExport(r.Context())
	if err != nil {
		failure(w, err)
		return
	}
	state, settings, sets, standalone := export.State, export.Settings, export.TodoSets, export.TodoItems
	type exportProblem struct {
		Slug          string   `json:"slug"`
		Number        int      `json:"number,omitempty"`
		Title         string   `json:"title"`
		Difficulty    string   `json:"difficulty"`
		Topics        []string `json:"topics"`
		OptimalTime   string   `json:"optimalTime"`
		OptimalSpace  string   `json:"optimalSpace"`
		OptimalNote   string   `json:"optimalNote"`
		OptimalSource string   `json:"optimalSource"`
	}
	// Problems are those attempted, planned for review or referenced by a todo,
	// so an import finds the catalog row of every slug in the file.
	slugs := map[string]bool{}
	for _, a := range state.Attempts {
		slugs[a.ProblemSlug] = true
	}
	for _, picks := range state.Plans {
		for _, slug := range picks {
			slugs[slug] = true
		}
	}
	for _, set := range sets {
		for _, item := range set.Items {
			slugs[item.Problem.Slug] = true
		}
	}
	for _, item := range standalone {
		slugs[item.Problem.Slug] = true
	}
	problems := []exportProblem{}
	for slug := range slugs {
		// Review plans have no foreign key, so a slug may have no catalog row.
		p, ok := state.Problems[slug]
		if !ok {
			continue
		}
		topics := p.Topics
		if topics == nil {
			topics = []string{}
		}
		problems = append(problems, exportProblem{p.Slug, p.Number, p.Title, p.Difficulty, topics, p.OptimalTime, p.OptimalSpace, p.OptimalNote, p.OptimalSource})
	}
	slices.SortFunc(problems, func(a, b exportProblem) int { return strings.Compare(a.Slug, b.Slug) })
	w.Header().Set("Content-Disposition", `attachment; filename="leetgrinder-history.json"`)
	type exportGoal struct {
		Date   string `json:"date"`
		New    int    `json:"new"`
		Review int    `json:"review"`
	}
	goals := []exportGoal{}
	for date, g := range state.Goals {
		goals = append(goals, exportGoal{date.Format(time.DateOnly), g.New, g.Review})
	}
	slices.SortFunc(goals, func(a, b exportGoal) int { return strings.Compare(a.Date, b.Date) })
	// Review plans keep each day's picks in slot order; encoding/json sorts the
	// date keys.
	plans := map[string][]string{}
	for date, picks := range state.Plans {
		plans[date.Format(time.DateOnly)] = append([]string{}, picks...)
	}
	type exportTodoItem struct {
		Slug       string         `json:"slug"`
		SourceData map[string]any `json:"sourceData"`
		CreatedAt  time.Time      `json:"createdAt"`
	}
	type exportTodoSet struct {
		ID          string           `json:"id"`
		Title       string           `json:"title"`
		Description string           `json:"description"`
		Metadata    map[string]any   `json:"metadata"`
		CreatedAt   time.Time        `json:"createdAt"`
		Items       []exportTodoItem `json:"items"`
	}
	exportItem := func(item leetgrinder.TodoItem) exportTodoItem {
		data := item.SourceData
		if data == nil {
			data = map[string]any{}
		}
		return exportTodoItem{item.Problem.Slug, data, item.CreatedAt}
	}
	todoSets := []exportTodoSet{}
	for _, set := range sets {
		metadata := set.Metadata
		if metadata == nil {
			metadata = map[string]any{}
		}
		out := exportTodoSet{set.ID, set.Title, set.Description, metadata, set.CreatedAt, []exportTodoItem{}}
		for _, item := range set.Items {
			out.Items = append(out.Items, exportItem(item))
		}
		todoSets = append(todoSets, out)
	}
	items := []exportTodoItem{}
	for _, item := range standalone {
		items = append(items, exportItem(item))
	}
	notifications := settings.Notifications
	if notifications == nil {
		notifications = map[string]leetgrinder.NotificationPref{}
	}
	respond(w, 200, map[string]any{
		"version":     leetgrinderExportVersion,
		"attempts":    state.Attempts,
		"problems":    problems,
		"dailyGoals":  goals,
		"reviewPlans": plans,
		"todos":       map[string]any{"sets": todoSets, "items": items},
		"settings": map[string]any{
			"timezone":        settings.Timezone,
			kindGoal:          map[string]int{keyNew: settings.Goal.New, "review": settings.Goal.Review},
			"ntfyUrl":         settings.NtfyURL,
			"ntfyTopic":       settings.NtfyTopic,
			"notifications":   notifications,
			"analysisEnabled": settings.AnalysisEnabled,
			"newFromTodos":    settings.NewFromTodos,
			"spotCheckRate":   settings.SpotCheckRate,
		},
	})
}
