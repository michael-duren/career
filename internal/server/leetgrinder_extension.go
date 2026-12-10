package server

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

// leetgrinderAPIBodyLimit fits 64 KiB of captured code plus JSON escaping
// and the other fields; the extension checks the encoded size before sending.
const leetgrinderAPIBodyLimit = 128 << 10

// registerLeetgrinderExtension adds token management (cookie session) and the
// extension API (bearer token). /api/ bypasses pageAccess, so the API
// handlers authenticate every request themselves and never accept cookies,
// except GET /api/leetgrinder/today, which Home also reads with the session.
func (s *Server) registerLeetgrinderExtension(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(s.private)
		r.Post("/leetgrinder/settings/tokens", s.leetgrinderCreateToken)
		r.Post("/leetgrinder/settings/tokens/{id}/revoke", s.leetgrinderRevokeToken)
	})
	r.Group(func(r chi.Router) {
		r.Use(s.leetgrinderBearer, s.requireModule("leetgrinder"))
		r.Post("/api/leetgrinder/attempts", s.leetgrinderAPIAttempt)
		r.Get("/api/leetgrinder/problem/{slug}", s.leetgrinderAPIProblem)
		r.Put("/api/leetgrinder/problem/{slug}", s.leetgrinderAPIProblemMetadata)
	})
	// Today only reads (besides freezing today's goal and picks, which any
	// first access does, the dashboard page included), so Home reads it with
	// the session too. Never add a write route to this group.
	r.Group(func(r chi.Router) {
		r.Use(s.leetgrinderBearerOrSession, s.requireModule("leetgrinder"))
		r.Get("/api/leetgrinder/today", s.leetgrinderAPIToday)
	})
}

// withAPITokens loads the token list into the settings page, keeping any
// message or draft already in page.APITokens. A failure only affects the
// token section, not the rest of the page.
func (s *Server) withAPITokens(r *http.Request, page leetgrinder.SettingsPage) leetgrinder.SettingsPage {
	tokens, err := s.db.LeetgrinderTokens(r.Context())
	page.APITokens.Tokens, page.APITokens.Unavailable = tokens, err != nil
	return page
}

func (s *Server) renderTokenSettings(w http.ResponseWriter, r *http.Request, status int, section leetgrinder.APITokensSection) {
	// A settings load failure must not hide the token section: after a
	// create it holds the only copy of the new token.
	settings, err := s.db.LeetgrinderSettings(r.Context())
	page := leetgrinder.SettingsPage{Settings: settings, Now: s.clock(), General: leetgrinder.NewGeneralForm(settings), APITokens: section}
	if err != nil {
		page.Error = "Your other settings could not be loaded. Reload the page before changing them."
	}
	renderLeetgrinder(w, r, status, leetgrinder.SettingsView(s.withAPITokens(r, s.withNotify(r.Context(), page))))
}

func (s *Server) leetgrinderCreateToken(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	name := r.PostForm.Get("name")
	if _, err := leetgrinder.ValidateAPITokenName(name); err != nil {
		s.renderTokenSettings(w, r, 400, leetgrinder.APITokensSection{Name: name, Error: "Name the token in 1 to 64 printable characters."})
		return
	}
	token, plain, err := s.db.CreateLeetgrinderToken(r.Context(), name)
	switch {
	case err == nil:
		// Rendered directly rather than redirected: this response is the only
		// place the plaintext ever appears.
		s.renderTokenSettings(w, r, 200, leetgrinder.APITokensSection{Created: plain, CreatedName: token.Name})
	case errors.Is(err, database.ErrTokenLimit):
		s.renderTokenSettings(w, r, 409, leetgrinder.APITokensSection{Name: name, Error: "You have 20 active tokens. Revoke one before creating another."})
	case errors.Is(err, database.ErrInvalid):
		s.renderTokenSettings(w, r, 400, leetgrinder.APITokensSection{Name: name, Error: "Name the token in 1 to 64 printable characters."})
	default:
		s.renderTokenSettings(w, r, 503, leetgrinder.APITokensSection{Name: name, Error: "The token could not be created. Please retry."})
	}
}

func (s *Server) leetgrinderRevokeToken(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	err := s.db.RevokeLeetgrinderToken(r.Context(), chi.URLParam(r, "id"))
	switch {
	case err == nil:
		http.Redirect(w, r, "/leetgrinder/settings#api-tokens", http.StatusSeeOther)
	case errors.Is(err, database.ErrInvalid), errors.Is(err, database.ErrNotFound):
		s.renderTokenSettings(w, r, 404, leetgrinder.APITokensSection{Error: "That token no longer exists."})
	default:
		s.renderTokenSettings(w, r, 503, leetgrinder.APITokensSection{Error: "The token could not be revoked. Please retry."})
	}
}

// leetgrinderBearer authenticates extension API requests by personal token.
func (s *Server) leetgrinderBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			unauthorized(w)
			return
		}
		_, err := s.db.AuthenticateLeetgrinderToken(r.Context(), strings.TrimSpace(token), s.clock())
		switch {
		case err == nil:
			next.ServeHTTP(w, r)
		case errors.Is(err, database.ErrUnauthorized):
			unauthorized(w)
		default:
			respondError(w, 503, "Authentication is temporarily unavailable; please retry.")
		}
	})
}

// leetgrinderBearerOrSession accepts the session cookie when the request
// carries no Authorization header, and otherwise requires a valid bearer
// token, so a bad token is still refused even with a session. The session
// path is GET/HEAD only, because cookies are not checked for origin here.
func (s *Server) leetgrinderBearerOrSession(next http.Handler) http.Handler {
	bearer := s.leetgrinderBearer(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead
		if safe && r.Header.Get("Authorization") == "" && s.authenticated(r) {
			w.Header().Set("Cache-Control", "private, no-store")
			next.ServeHTTP(w, r)
			return
		}
		bearer.ServeHTTP(w, r)
	})
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="leetgrinder"`)
	respondError(w, 401, "Missing, invalid, or revoked API token.")
}

type leetgrinderAPIAttemptInput struct {
	leetgrinder.Correctness

	ID          string `json:"id"`
	ProblemSlug string `json:"problemSlug"`
	Outcome     string `json:"outcome"`
	Minutes     int    `json:"minutes"`
	Assisted    bool   `json:"assisted"`
	Notes       string `json:"notes"`
	// IsReview is accepted from older extensions and ignored: the server
	// decides whether an attempt is a review.
	IsReview *bool `json:"isReview"`
	// Complexity is required for solved and struggled attempts; code is the
	// judged submission and its LeetCode language slug.
	TimeComplexity  string `json:"timeComplexity"`
	SpaceComplexity string `json:"spaceComplexity"`
	Code            string `json:"code"`
	CodeLanguage    string `json:"codeLanguage"`
	// WantsReview and Approach are the learner's own assessment; Approach is
	// "optimal", "suboptimal", or "" (not stated).
	WantsReview bool   `json:"wantsReview"`
	Approach    string `json:"approach"`
	// Interview is true when the extension timed the attempt as a mock
	// interview.
	Interview bool `json:"interview"`
	// Problem is optional LeetCode metadata read by the extension.
	Problem *leetgrinder.ProblemMetadata `json:"problem"`
	// Mode and Missed come from the MCP tool only; the extension API logs
	// full attempts.
	Mode   string `json:"-"`
	Missed string `json:"-"`
}

// newLeetgrinderAttempt validates an attempt from the extension or MCP and
// returns it with its source, or an HTTP status and message for the
// learner.
func newLeetgrinderAttempt(input leetgrinderAPIAttemptInput, source string) (leetgrinder.Attempt, int, string) {
	if message := attemptInputError(input); message != "" {
		return leetgrinder.Attempt{}, 400, message
	}
	attempt := leetgrinder.Attempt{Correctness: input.Correctness, ID: input.ID, ProblemSlug: input.ProblemSlug, Outcome: input.Outcome, Minutes: input.Minutes, Assisted: input.Assisted, Notes: input.Notes, Source: source,
		TimeComplexity: input.TimeComplexity, SpaceComplexity: input.SpaceComplexity, Code: input.Code, CodeLanguage: input.CodeLanguage, WantsReview: input.WantsReview, Approach: input.Approach,
		Mode: input.Mode, Missed: input.Missed, Interview: input.Interview}
	switch err := attempt.NormalizeDetails(); {
	case errors.Is(err, leetgrinder.ErrComplexityRequired), errors.Is(err, leetgrinder.ErrComplexityFormat):
		return leetgrinder.Attempt{}, 422, err.Error() + "."
	case errors.Is(err, leetgrinder.ErrCodeTooLarge):
		return leetgrinder.Attempt{}, 413, "Code must be 64 KiB or smaller."
	case errors.Is(err, leetgrinder.ErrQuickFields):
		return leetgrinder.Attempt{}, 400, err.Error() + "."
	case err != nil:
		return leetgrinder.Attempt{}, 400, "code must be valid UTF-8 text with a LeetCode language, or both must be empty."
	}
	return attempt, 0, ""
}

// attemptInputError checks an attempt's fields before its details are
// normalized, and returns the message for the first one that is wrong.
func attemptInputError(input leetgrinderAPIAttemptInput) string {
	if _, err := uuid.Parse(input.ID); err != nil {
		return "id must be a UUID."
	}
	switch {
	case input.Mode != "" && input.Mode != leetgrinder.ModeFull && input.Mode != leetgrinder.ModeQuick:
		return "mode must be full or quick."
	case input.Mode == leetgrinder.ModeQuick && !leetgrinder.ValidOutcome(input.Mode, input.Outcome):
		return "outcome of a quick review must be recalled, partial, or forgot."
	case !leetgrinder.ValidOutcome(input.Mode, input.Outcome):
		return "outcome must be solved, struggled, or unfinished."
	case !leetgrinder.ValidMissed(input.Missed) || input.Missed != "" && input.Outcome != leetgrinder.QuickPartial:
		return "missed must be time, space, both or detail, and only on a partial quick review."
	case input.Minutes < 1 || input.Minutes > 240:
		return "minutes must be between 1 and 240."
	case !utf8.ValidString(input.Notes) || strings.ContainsRune(input.Notes, 0) || utf8.RuneCountInString(input.Notes) > 2000:
		return "notes must be 2,000 characters or fewer."
	case !leetgrinder.ValidSlug(input.ProblemSlug):
		return "problemSlug must be a LeetCode problem slug."
	case !leetgrinder.ValidApproach(input.Approach):
		return "approach must be optimal, suboptimal, or empty."
	}
	if err := input.Validate(); err != nil {
		return err.Error() + "."
	}
	return ""
}

func (s *Server) leetgrinderAPIAttempt(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		respondError(w, 415, "application/json required")
		return
	}
	var input leetgrinderAPIAttemptInput
	if !decode(w, r, leetgrinderAPIBodyLimit, &input) {
		return
	}
	attempt, status, message := newLeetgrinderAttempt(input, "extension")
	if status != 0 {
		respondError(w, status, message)
		return
	}
	// Metadata is optional and the server can fetch it itself, so invalid
	// metadata is dropped rather than failing the attempt.
	if input.Problem != nil && (input.Problem.Normalize() != nil || input.Problem.Title == "") {
		input.Problem = nil
	}
	// Freeze today's goal and picks before the attempt, so a first access
	// that is itself a review still plans that review.
	_ = s.db.PlanLeetgrinderToday(r.Context(), s.clock())
	saved, err := s.db.SaveLeetgrinderAttemptWithProblem(r.Context(), attempt, "", input.Problem, s.clock())
	switch {
	case err == nil:
		// The kind is how today counts the problem; "" if today cannot load.
		kind := ""
		if today, todayErr := s.db.LeetgrinderToday(r.Context(), s.clock()); todayErr == nil {
			kind = today.Kind(saved.ProblemSlug)
		}
		respond(w, 200, map[string]any{"attempt": saved, keyKind: kind})
	case errors.Is(err, database.ErrConflict):
		respondError(w, 409, "Saved earlier with different values. Check the history, or save this as a new attempt.")
	case errors.Is(err, database.ErrInvalid):
		respondError(w, 400, "Check the attempt fields and try again.")
	default:
		respondError(w, 503, "The attempt could not be saved; please retry.")
	}
}

// leetgrinderAPIProblem is what the extension learns about a problem.
type leetgrinderAPIProblem struct {
	Slug string `json:"slug"`
	// Known reports whether the app has the problem's metadata.
	Known      bool     `json:"known"`
	Number     int      `json:"number,omitempty"`
	Title      string   `json:"title,omitempty"`
	Difficulty string   `json:"difficulty,omitempty"`
	Topics     []string `json:"topics,omitempty"`
	// Status is "new" (never attempted), "due" (due for review by the end of
	// today), or "notDue".
	Status          string     `json:"status"`
	Recall          *float64   `json:"recall,omitempty"`
	DueDate         string     `json:"dueDate,omitempty"`
	FlagReason      string     `json:"flagReason,omitempty"`
	TodaysPick      bool       `json:"todaysPick"`
	NextDue         string     `json:"nextDue,omitempty"`
	LastAttemptedAt *time.Time `json:"lastAttemptedAt,omitempty"`
	AttemptedToday  bool       `json:"attemptedToday"`
	// TodayKind is how today counts an attempt on the problem: "new",
	// "review" or "practice".
	TodayKind  string               `json:"todayKind"`
	Latest     *leetgrinder.Attempt `json:"latestAttempt"`
	HistoryURL string               `json:"historyUrl"`
}

// setCard fills the review fields from the problem's card.
func (out *leetgrinderAPIProblem) setCard(today leetgrinder.Today, card leetgrinder.Card) {
	loc := today.Settings.Location()
	recall := card.Retrievability(today.Now)
	due := leetgrinder.Date(card.Due, loc).Format(time.DateOnly)
	last := card.Last.CreatedAt
	out.Recall, out.LastAttemptedAt = &recall, &last
	if today.Due(card) || out.TodaysPick {
		out.Status, out.DueDate = "due", due
		if !today.Due(card) {
			// Due only as today's pick: the FSRS date is still ahead.
			out.DueDate = today.Date.Format(time.DateOnly)
		}
		if card.Flag != nil {
			out.FlagReason = card.Flag.Label()
		}
		return
	}
	out.Status = "notDue"
	if card.Reviewable() {
		out.NextDue = due
	} else if card.FSRSDue.Before(leetgrinder.EndOfDate(today.Date, loc)) {
		// Not queued, but a re-solve once FSRS has it due still
		// counts as a review.
		out.TodayKind = leetgrinder.KindReview
	}
}

func (s *Server) leetgrinderAPIProblem(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	if !leetgrinder.ValidSlug(slug) {
		respondError(w, 400, "Invalid problem slug.")
		return
	}
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		log.Printf("leetgrinder: today API: %v", err)
		respondError(w, 503, "Your progress is unavailable; please retry.")
		return
	}
	problem := today.State.Problem(slug)
	out := leetgrinderAPIProblem{Slug: slug, Known: problem.Known(), Number: problem.Number, Title: problem.Title, Difficulty: problem.Difficulty, Topics: problem.Topics, Status: keyNew, HistoryURL: leetgrinder.ProblemURL(slug), AttemptedToday: today.AttemptedOn(slug)}
	out.TodaysPick = today.Picked(slug)
	// Attempts are loaded newest first.
	for _, a := range today.State.Attempts {
		if a.ProblemSlug == slug {
			latest := a
			// The extension never needs the code back; keep the reply small.
			latest.Code = ""
			out.Latest = &latest
			break
		}
	}
	if card, ok := today.Card(slug); ok {
		out.setCard(today, card)
	}
	if kind := today.Kind(slug); kind != "" {
		out.TodayKind = kind
	}
	if out.TodayKind == "" {
		switch out.Status {
		case keyNew:
			out.TodayKind = leetgrinder.KindNew
		case "due":
			out.TodayKind = leetgrinder.KindReview
		default:
			out.TodayKind = leetgrinder.KindPractice
		}
	}
	respond(w, 200, out)
}

// leetgrinderAPIProblemMetadata stores metadata the extension read from
// LeetCode. Curated optimal values are never touched.
func (s *Server) leetgrinderAPIProblemMetadata(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		respondError(w, 415, "application/json required")
		return
	}
	slug := chi.URLParam(r, "slug")
	var input leetgrinder.ProblemMetadata
	if !decode(w, r, 16<<10, &input) {
		return
	}
	if !leetgrinder.ValidSlug(slug) || input.Normalize() != nil || input.Title == "" {
		respondError(w, 400, "Send a valid slug, number, title, difficulty, and at most 20 topics.")
		return
	}
	switch err := s.db.SaveLeetgrinderMetadata(r.Context(), slug, input, s.clock()); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, database.ErrInvalid):
		respondError(w, 400, "Send a valid slug, number, title, difficulty, and at most 20 topics.")
	default:
		respondError(w, 503, "The problem could not be saved; please retry.")
	}
}

type leetgrinderAPIReview struct {
	Slug       string  `json:"slug"`
	Title      string  `json:"title"`
	Difficulty string  `json:"difficulty,omitempty"`
	Recall     float64 `json:"recall"`
	Reason     string  `json:"reason"`
	Done       bool    `json:"done"`
	// Number is LeetCode's frontend id, left out until known.
	Number int `json:"number,omitempty"`
}

// leetgrinderAPINewPick is one of today's new problems picked from todos.
type leetgrinderAPINewPick struct {
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Difficulty string `json:"difficulty,omitempty"`
	Set        string `json:"set,omitempty"`
	Done       bool   `json:"done"`
}

type leetgrinderAPIToday struct {
	Date string                `json:"date"`
	Goal leetgrinder.DailyGoal `json:"goal"`
	Done struct {
		New    int `json:"new"`
		Review int `json:"review"`
		Bonus  int `json:"bonus"`
	} `json:"done"`
	Met       bool `json:"met"`
	Remaining int  `json:"remaining"`
	Streak    int  `json:"streak"`
	// Record is the longest goal-met streak.
	Record   int                     `json:"record"`
	Picks    []leetgrinderAPIReview  `json:"picks"`
	NewPicks []leetgrinderAPINewPick `json:"newPicks"`
	// NewPicksFailed reports that today's new picks could not be planned.
	NewPicksFailed bool                   `json:"newPicksFailed,omitempty"`
	Due            []leetgrinderAPIReview `json:"due"`
	DueCount       int                    `json:"dueCount"`
}

// leetgrinderAPIToday is today's goal, reviews and new picks for the
// extension's badge and popup. Like the dashboard, it freezes today's goal
// and plans.
func (s *Server) leetgrinderAPIToday(w http.ResponseWriter, r *http.Request) {
	today, err := s.db.LeetgrinderToday(r.Context(), s.clock())
	if err != nil {
		log.Printf("leetgrinder: today API: %v", err)
		respondError(w, 503, "Your progress is unavailable; please retry.")
		return
	}
	loc := today.Settings.Location()
	// The review goal is capped at the reviews that can count today.
	out := leetgrinderAPIToday{Date: today.Date.Format(time.DateOnly), Goal: today.Progress.Target(), Met: today.Progress.Met(), Remaining: today.Progress.Remaining(), Streak: today.Streaks.Current, Record: today.Streaks.Longest, Picks: []leetgrinderAPIReview{}, NewPicks: []leetgrinderAPINewPick{}, Due: []leetgrinderAPIReview{}}
	out.Done.New, out.Done.Review, out.Done.Bonus = today.Progress.New(), today.Progress.Reviews(), today.Progress.Bonus()
	for _, item := range today.Reviews {
		// Reason and recall both describe the card before today's review.
		recall := item.Card.Retrievability(today.Now)
		out.Picks = append(out.Picks, leetgrinderAPIReview{item.Problem.Slug, item.Problem.DisplayTitle(), item.Problem.Difficulty, recall, item.Reason, item.Done, item.Problem.Number})
	}
	out.NewPicksFailed = today.NewPicksFailed
	for _, pick := range today.NewPicks {
		out.NewPicks = append(out.NewPicks, leetgrinderAPINewPick{pick.Problem.Slug, pick.Problem.DisplayTitle(), pick.Problem.Difficulty, pick.SetTitle, pick.Done})
	}
	due := today.DueOptional()
	out.DueCount = len(due)
	for _, card := range due[:min(20, len(due))] {
		out.Due = append(out.Due, leetgrinderAPIReview{card.Problem.Slug, card.Problem.DisplayTitle(), card.Problem.Difficulty, card.Retrievability(today.Now), leetgrinder.ReviewReason(card, today.Now, loc), false, card.Problem.Number})
	}
	respond(w, 200, out)
}
