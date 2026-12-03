package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

func (s *Server) registerLeetgrinderAnalysis(r chi.Router) {
	r.Post("/leetgrinder/settings/analysis", s.leetgrinderSaveAnalysis)
	r.Post("/leetgrinder/problem/{slug}/attempts/{id}/analysis", s.leetgrinderReanalyse)
	r.Post("/leetgrinder/problem/{slug}/attempts/{id}/complexity", s.leetgrinderReviseComplexity)
}

// analysisPanel builds the settings section. It reports only whether a key
// is configured, never the key.
func (s *Server) analysisPanel(ctx context.Context, settings leetgrinder.Settings) leetgrinder.AnalysisPanel {
	p := leetgrinder.AnalysisPanel{
		KeyConfigured: s.config.AnthropicAPIKey.Reveal() != "",
		Enabled:       settings.AnalysisEnabled,
		Model:         s.config.AnalysisModel,
		Limit:         s.config.AnalysisDailyLimit,
		Revision:      settings.Revision,
		Location:      settings.Location(),
	}
	if pause, err := s.db.LeetgrinderAnalysisPause(ctx); err == nil {
		p.Pause, p.PausedNow = pause, s.clock().Before(pause.Until)
	} else {
		p.PauseError = true
	}
	var err error
	p.Used, err = s.db.LeetgrinderAnalysisUsage(ctx, leetgrinder.Date(s.clock(), settings.Location()))
	p.UsageError = err != nil
	p.Queue, err = s.db.LeetgrinderAnalysisQueueCounts(ctx)
	p.QueueError = err != nil
	return p
}

// rejectAnalysisSettings re-renders settings with the submitted toggle and revision.
func (s *Server) rejectAnalysisSettings(w http.ResponseWriter, r *http.Request, enabled bool, revision string, status int, message string) {
	settings, err := s.db.LeetgrinderSettings(r.Context())
	if err != nil {
		message += " Your settings could not be reloaded; your draft is retained below."
	}
	page := s.withNotify(r.Context(), leetgrinder.SettingsPage{Settings: settings, Now: s.clock(), General: leetgrinder.NewGeneralForm(settings), Error: message})
	page.Analysis.Enabled, page.Analysis.Revision = enabled, revision
	renderLeetgrinder(w, r, status, leetgrinder.SettingsView(s.withAPITokens(r, page)))
}

func (s *Server) leetgrinderSaveAnalysis(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	enabled, revision := r.PostForm.Get("enabled"), r.PostForm.Get(keyRevision)
	reject := func(status int, message string) {
		s.rejectAnalysisSettings(w, r, enabled == formTrue, revision, status, message)
	}
	if enabled != "" && enabled != formTrue {
		reject(400, "Choose whether to analyse captured code.")
		return
	}
	_, err := s.db.UpdateLeetgrinderSettings(r.Context(), revision, func(settings *leetgrinder.Settings) error {
		settings.AnalysisEnabled = enabled == formTrue
		return nil
	})
	switch {
	case err == nil:
		http.Redirect(w, r, "/leetgrinder/settings?saved=analysis#analysis", http.StatusSeeOther)
	case errors.Is(err, database.ErrConflict):
		reject(409, "Settings changed since you opened this page. Reload settings to see the current values, then reapply your analysis choice shown below.")
	case errors.Is(err, database.ErrInvalid):
		reject(400, "Reload the settings page and try again.")
	default:
		reject(503, "The analysis setting could not be saved. Please retry.")
	}
}

// leetgrinderReanalyse queues an attempt's analysis again from scratch.
func (s *Server) leetgrinderReanalyse(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	slug := chi.URLParam(r, "slug")
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if !leetgrinder.ValidSlug(slug) || err != nil {
		http.NotFound(w, r)
		return
	}
	problem, err := s.db.LeetgrinderProblem(r.Context(), slug)
	if err != nil {
		renderLeetgrinder(w, r, http.StatusServiceUnavailable, leetgrinder.ReanalyseError(leetgrinder.Problem{Slug: slug}, id.String(), "The problem could not be loaded, so nothing was changed. Please retry."))
		return
	}
	// Requeueing clears the current result, so it is refused whenever the
	// worker would not pick the attempt up soon (as the hidden button implies).
	if avail := s.historyAnalysis(r); !avail.On() || avail.Waiting() {
		if avail.Unknown {
			renderLeetgrinder(w, r, http.StatusServiceUnavailable, leetgrinder.ReanalyseError(problem, id.String(), "The analysis status could not be loaded, so nothing was changed. Please retry."))
			return
		}
		reason := "Analysis is not running right now"
		switch {
		case !avail.KeyConfigured:
			reason = "Analysis needs an Anthropic API key on the server"
		case avail.ZeroLimit:
			reason = "The server's daily analysis limit is 0"
		case !avail.Enabled:
			reason = "Analysis is turned off"
		case avail.Paused:
			reason = "Analysis is paused after an error that affects every attempt"
		case avail.LimitReached:
			reason = "Today's analysis limit is used up"
		}
		renderLeetgrinder(w, r, http.StatusConflict, leetgrinder.ReanalyseError(problem, id.String(), reason+", so nothing was changed."))
		return
	}
	err = s.db.RequeueLeetgrinderAnalysis(r.Context(), problem.Slug, id.String(), s.clock())
	switch {
	case errors.Is(err, database.ErrNotFound):
		renderLeetgrinder(w, r, http.StatusNotFound, leetgrinder.ReanalyseError(problem, id.String(), "This attempt was not found, or it needs captured code and a stated time or space complexity before it can be analysed."))
	case err != nil:
		renderLeetgrinder(w, r, http.StatusServiceUnavailable, leetgrinder.ReanalyseError(problem, id.String(), "The analysis could not be queued. Please retry."))
	default:
		http.Redirect(w, r, leetgrinder.ProblemURL(url.PathEscape(problem.Slug))+"#"+leetgrinder.AttemptAnchor(url.PathEscape(id.String())), http.StatusSeeOther)
	}
}

// leetgrinderReviseComplexity stores the learner's own complexity on the
// problem's latest attempt in answer to its assessment, so the problem need
// not be solved again to leave the review queue. It sends nothing to the
// model and keeps the stated values.
func (s *Server) leetgrinderReviseComplexity(w http.ResponseWriter, r *http.Request) {
	if !s.leetgrinderForm(w, r) {
		return
	}
	slug := chi.URLParam(r, "slug")
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if !leetgrinder.ValidSlug(slug) || err != nil {
		http.NotFound(w, r)
		return
	}
	problem, err := s.db.LeetgrinderProblem(r.Context(), slug)
	if err != nil {
		log.Printf("leetgrinder: revise complexity: load problem: %v", err)
		renderLeetgrinder(w, r, http.StatusServiceUnavailable, leetgrinder.ReviseError(leetgrinder.Problem{Slug: slug}, id.String(), "The problem could not be loaded, so nothing was saved. Please retry."))
		return
	}
	reject := func(status int, message string) {
		renderLeetgrinder(w, r, status, leetgrinder.ReviseError(problem, id.String(), message))
	}
	timeInput := leetgrinder.ComplexityInput{Choice: r.PostForm.Get("timeComplexity"), Other: r.PostForm.Get("timeComplexityOther")}
	spaceInput := leetgrinder.ComplexityInput{Choice: r.PostForm.Get("spaceComplexity"), Other: r.PostForm.Get("spaceComplexityOther")}
	timeComplexity, timeErr := leetgrinder.NormalizeComplexity(timeInput.Value())
	spaceComplexity, spaceErr := leetgrinder.NormalizeComplexity(spaceInput.Value())
	switch {
	case timeErr != nil || spaceErr != nil:
		reject(http.StatusBadRequest, "Write complexity in big-O notation, such as O(m·n): start with O( and end with ), in 40 characters or fewer.")
		return
	case timeComplexity == "" || spaceComplexity == "":
		reject(http.StatusBadRequest, "Choose both your time and your space complexity.")
		return
	}
	_, err = s.db.ReviseLeetgrinderComplexity(r.Context(), problem.Slug, id.String(), r.PostForm.Get(keyRevision), timeComplexity, spaceComplexity)
	switch {
	case err == nil:
		http.Redirect(w, r, leetgrinder.ProblemURL(url.PathEscape(problem.Slug))+"#"+leetgrinder.AttemptAnchor(url.PathEscape(id.String())), http.StatusSeeOther)
	case errors.Is(err, database.ErrNotFound):
		reject(http.StatusNotFound, "This attempt was not found.")
	case errors.Is(err, database.ErrConflict):
		reject(http.StatusConflict, "This attempt changed since you opened the page, is no longer the problem's latest attempt, or its assessment no longer flags it, so nothing was saved. Reload the problem to see its current state.")
	case errors.Is(err, database.ErrInvalid):
		reject(http.StatusBadRequest, "Write complexity in big-O notation, such as O(m·n): start with O( and end with ), in 40 characters or fewer.")
	default:
		log.Printf("leetgrinder: revise complexity: %v", err)
		reject(http.StatusServiceUnavailable, "The revision could not be saved. Please retry.")
	}
}
