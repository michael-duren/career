package server

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func (s *Server) registerLeetgrinderQuick(r chi.Router) {
	r.Get("/leetgrinder/problem/{slug}/quick", s.leetgrinderQuick)
	r.Post("/leetgrinder/problem/{slug}/quick", s.leetgrinderQuickPost)
	r.Get("/leetgrinder/reviews/backlog", s.leetgrinderBacklog)
}

// randFloat draws from [0, 1) for spot-check picks; tests override it.
func (s *Server) randFloat() float64 {
	if s.rand != nil {
		return s.rand()
	}
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
	return float64(binary.BigEndian.Uint64(b[:])>>11) / (1 << 53)
}

// quickBlockedError carries the learner-facing reason a problem cannot be
// quick-reviewed now.
type quickBlockedError string

func (e quickBlockedError) Error() string { return string(e) }

// prepareQuickReview checks that a's problem can be quick-reviewed now and,
// for a recalled review, decides whether it becomes a spot check at the
// current rate. With deriveMissed, a partial review without Missed gets what
// the complexity check against the optimum found. It plans today first,
// like any attempt. A retry of a saved attempt skips the checks and reuses
// the saved Missed it derived, so saving it again returns the saved attempt
// (or a conflict when the caller's values differ). The check and the save are not
// one transaction: two reviews submitted at the same moment could both
// pass. With a single learner that is accepted rather than locked against.
func (s *Server) prepareQuickReview(ctx context.Context, a leetgrinder.Attempt, deriveMissed bool) (leetgrinder.Attempt, error) {
	today, err := s.db.LeetgrinderToday(ctx, s.clock())
	if err != nil {
		return a, err
	}
	derive := deriveMissed && a.Outcome == leetgrinder.QuickPartial && a.Missed == ""
	if i := slices.IndexFunc(today.State.Attempts, func(saved leetgrinder.Attempt) bool { return saved.ID == a.ID }); i >= 0 {
		if derive && today.State.Attempts[i].Outcome == leetgrinder.QuickPartial {
			a.Missed = today.State.Attempts[i].Missed
		}
		return a, nil
	}
	card, ok := today.Card(a.ProblemSlug)
	if reason := leetgrinder.QuickBlocked(today, card, ok); reason != "" {
		return a, quickBlockedError(reason)
	}
	if derive {
		a.Missed = leetgrinder.CheckQuick(today.State.Problem(a.ProblemSlug), a.TimeComplexity, a.SpaceComplexity).Missed()
	}
	if a.Outcome == leetgrinder.QuickRecalled {
		rate := leetgrinder.SpotChecks(today.State, today.Settings.SpotCheckRate).Rate
		a.SpotCheck = leetgrinder.PickSpotCheck(rate, s.randFloat())
	}
	return a, nil
}

// quickBatch is the batch query or form value, kept only when it parses.
func quickBatch(value string) string {
	if _, ok := leetgrinder.ParseBatch(value); ok {
		return value
	}
	return ""
}

func (s *Server) leetgrinderQuick(w http.ResponseWriter, r *http.Request) {
	problem, ok := s.leetgrinderRouteProblem(w, r)
	if !ok {
		return
	}
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		log.Printf("leetgrinder: quick review %s: %v", problem.Slug, err)
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your review queue is unavailable. Please retry."))
		return
	}
	form := leetgrinder.NewQuickForm(uuid.NewString(), quickBatch(r.URL.Query().Get("batch")))
	renderLeetgrinder(w, r, 200, leetgrinder.QuickReview(leetgrinder.NewQuickReviewPage(today, problem, form)))
}

// leetgrinderQuickPost handles both steps of a quick review: step=reveal
// checks the answer and shows the last solution without saving anything;
// step=grade saves the quick review.
func (s *Server) leetgrinderQuickPost(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	problem, ok := s.leetgrinderRouteProblem(w, r)
	if !ok {
		return
	}
	form := leetgrinder.QuickForm{
		ID: r.PostForm.Get("id"), Approach: r.PostForm.Get("approach"), Grade: r.PostForm.Get("grade"), Missed: r.PostForm.Get("missed"),
		Minutes: r.PostForm.Get("minutes"), Batch: quickBatch(r.PostForm.Get("batch")),
		Time:  leetgrinder.ComplexityInput{Choice: r.PostForm.Get("timeComplexity"), Other: r.PostForm.Get("timeComplexityOther")},
		Space: leetgrinder.ComplexityInput{Choice: r.PostForm.Get("spaceComplexity"), Other: r.PostForm.Get("spaceComplexityOther")},
	}
	grading := r.PostForm.Get("step") == "grade"
	render := func(status int, message string, revealed bool) {
		s.renderQuick(w, r, problem, form, status, message, revealed)
	}
	if _, err := uuid.Parse(form.ID); err != nil {
		form.ID = uuid.NewString()
		render(400, "Invalid review identifier. Your answer now has a new identifier; please submit again.", false)
		return
	}
	timeC, spaceC, message := quickAnswerError(form)
	if message != "" {
		render(400, message, false)
		return
	}
	if !grading {
		form.Missed = ""
		render(200, "", true)
		return
	}
	minutes, missed, message := quickGradeError(form)
	if message != "" {
		render(400, message, true)
		return
	}
	attempt := leetgrinder.Attempt{ID: form.ID, ProblemSlug: problem.Slug, Mode: leetgrinder.ModeQuick, Outcome: form.Grade, Missed: missed, Minutes: minutes, Notes: strings.TrimSpace(form.Approach), Source: "web", TimeComplexity: timeC, SpaceComplexity: spaceC}
	if err := attempt.NormalizeDetails(); err != nil {
		render(400, "Check your answer and try again.", true)
		return
	}
	attempt, err := s.prepareQuickReview(r.Context(), attempt, false)
	var blocked quickBlockedError
	switch {
	case errors.As(err, &blocked):
		render(409, "", false)
		return
	case err != nil:
		log.Printf("leetgrinder: quick review check %s: %v", strconv.Quote(problem.Slug), err)
		render(503, "The quick review could not be saved. Your answer is retained; please retry.", true)
		return
	}
	if _, err = s.db.SaveLeetgrinderAttempt(r.Context(), attempt, ""); err != nil {
		switch {
		case errors.Is(err, database.ErrConflict):
			form.ID = uuid.NewString()
			render(409, "This form was already used to save a different review. Your answer now has a new identifier; please save again.", true)
		case errors.Is(err, database.ErrInvalid):
			render(400, "Check your answer and try again.", true)
		default:
			log.Printf("leetgrinder: save quick review %s: %v", strconv.Quote(problem.Slug), err)
			render(503, "The quick review could not be saved. Your answer is retained; please retry.", true)
		}
		return
	}
	target := "/leetgrinder/reviews#" + leetgrinder.ReviewKey(problem.Slug)
	if form.Batch != "" {
		target = leetgrinder.BacklogURL(form.Batch)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// renderQuick shows the quick review form again: the answer step, or after
// Reveal the grade step with the last solution.
func (s *Server) renderQuick(w http.ResponseWriter, r *http.Request, problem leetgrinder.Problem, form leetgrinder.QuickForm, status int, message string, revealed bool) {
	form.Error = message
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		log.Printf("leetgrinder: quick review %s: %v", strconv.Quote(problem.Slug), err)
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your review queue is unavailable. Please retry."))
		return
	}
	page := leetgrinder.NewQuickReviewPage(today, problem, form)
	if revealed && page.Blocked == "" {
		state, err := s.db.LeetgrinderProblemState(r.Context(), problem.Slug)
		if err != nil {
			log.Printf("leetgrinder: quick review history %s: %v", strconv.Quote(problem.Slug), err)
			renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your attempt history is unavailable. Please retry."))
			return
		}
		timeC, _ := leetgrinder.NormalizeComplexity(form.Time.Value())
		spaceC, _ := leetgrinder.NormalizeComplexity(form.Space.Value())
		page.Reveal(state.ProblemAttempts(problem.Slug), timeC, spaceC)
	}
	renderLeetgrinder(w, r, status, leetgrinder.QuickReview(page))
}

// quickAnswerError checks the answer step of a quick review. It returns the
// normalized complexities, or a message for the first field that is wrong.
func quickAnswerError(form leetgrinder.QuickForm) (string, string, string) {
	if utf8.RuneCountInString(form.Approach) > 2000 || !utf8.ValidString(form.Approach) || strings.ContainsRune(form.Approach, 0) {
		return "", "", "Keep the approach to 2,000 characters or fewer."
	}
	timeC, errT := leetgrinder.NormalizeComplexity(form.Time.Value())
	spaceC, errS := leetgrinder.NormalizeComplexity(form.Space.Value())
	switch {
	case errT != nil || errS != nil:
		return "", "", "Write complexity in big-O notation, such as O(m·n): start with O( and end with ), in 40 characters or fewer."
	case timeC == "" || spaceC == "":
		return "", "", "Choose the time and space complexity before revealing your solution."
	}
	return timeC, spaceC, ""
}

// quickGradeError checks the grade step of a quick review. It returns the
// minutes and what was missed, or a message for the first field that is wrong.
func quickGradeError(form leetgrinder.QuickForm) (int, string, string) {
	minutes, err := strconv.Atoi(form.Minutes)
	if err != nil || minutes < 1 || minutes > 240 {
		return 0, "", "Enter a duration between 1 and 240 minutes."
	}
	if !leetgrinder.ValidOutcome(leetgrinder.ModeQuick, form.Grade) {
		return 0, "", "Choose recalled, partial, or forgot."
	}
	if form.Grade != leetgrinder.QuickPartial {
		return minutes, "", ""
	}
	if form.Missed == "" || !leetgrinder.ValidMissed(form.Missed) {
		return 0, "", "Choose what you missed."
	}
	return minutes, form.Missed, ""
}

// leetgrinderBacklog shows a Clear backlog batch. Without a batch it starts
// one with today's counts and redirects to it, so the counts at the start
// travel in the URL.
func (s *Server) leetgrinderBacklog(w http.ResponseWriter, r *http.Request) {
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		log.Printf("leetgrinder: clear backlog: %v", err)
		renderLeetgrinder(w, r, 503, leetgrinder.Unavailable("Your review queue is unavailable. Please retry."))
		return
	}
	batch, ok := leetgrinder.ParseBatch(r.URL.Query().Get("batch"))
	if !ok {
		http.Redirect(w, r, leetgrinder.BacklogURL(leetgrinder.StartBatch(today).String()), http.StatusSeeOther)
		return
	}
	renderLeetgrinder(w, r, 200, leetgrinder.Backlog(leetgrinder.NewBacklogPage(today, batch)))
}
