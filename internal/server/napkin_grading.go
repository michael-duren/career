package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/napkin/grader"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// napkinKicker wakes the grading worker after Done or Re-grade, so grading starts right away
// instead of on its next tick. The worker in cmd/api implements it; tests leave it nil.
type napkinKicker interface {
	Kick()
}

// napkinGrading reads whether Claude grades design answers right now.
func (s *Server) napkinGrading(ctx context.Context) (grader.Status, error) {
	return grader.LoadStatus(ctx, s.db, grader.Config{
		KeyConfigured: s.config.AnthropicAPIKey.Reveal() != "",
		Model:         s.config.NapkinGraderModel,
		DailyLimit:    s.config.NapkinGradingDailyLimit,
	}, s.clock())
}

func (s *Server) kickNapkinGrader() {
	if s.napkinGrader != nil {
		s.napkinGrader.Kick()
	}
}

// waitingDesign reports whether any of reveals is a pending or failed design step, whose note
// depends on the current grading status.
func waitingDesign(reveals []*play.Reveal) bool {
	for _, r := range reveals {
		if r == nil || r.Design == nil {
			continue
		}
		switch r.Design.Status {
		case play.DesignPending, play.DesignFailed:
			return true
		case play.DesignShown, play.DesignSelf, play.DesignGraded:
		}
	}
	return false
}

// holdNapkinReveals notes on pending and failed design reveals why grading waits. The grading
// status is read only when one is there.
func (s *Server) holdNapkinReveals(ctx context.Context, reveals ...*play.Reveal) error {
	if !waitingDesign(reveals) {
		return nil
	}
	status, err := s.napkinGrading(ctx)
	if err != nil {
		return err
	}
	hold, reason := status.Hold(), status.HoldReason()
	for _, r := range reveals {
		if r != nil {
			r.SetHold(hold, reason)
		}
	}
	return nil
}

// napkinView projects a round with its grading notes.
func (s *Server) napkinView(ctx context.Context, round napkinRound) (play.View, error) {
	v := play.NewView(round.saved, round.round)
	reveals := make([]*play.Reveal, 0, len(v.Steps))
	for _, step := range v.Steps {
		reveals = append(reveals, step.Reveal)
	}
	return v, s.holdNapkinReveals(ctx, reveals...)
}

// napkinGradingView is the Napkin settings panel's grading section. It reports only whether a
// key is configured, never the key.
type napkinGradingView struct {
	KeyConfigured bool   `json:"keyConfigured"`
	Enabled       bool   `json:"enabled"`
	Model         string `json:"model"`
	DailyLimit    int    `json:"dailyLimit"`
	UsedToday     int    `json:"usedToday"`
	// PausedUntil is set while requests are held back after an error that would hit every
	// request; PauseReason is that error, redacted.
	PausedUntil *time.Time `json:"pausedUntil"`
	PauseReason *string    `json:"pauseReason"`
	// Fallback is why a new design answer would be self-checked, null when Claude grades it.
	Fallback *play.Fallback `json:"fallback"`
}

func newNapkinGradingView(st grader.Status) napkinGradingView {
	v := napkinGradingView{
		KeyConfigured: st.KeyConfigured, Enabled: st.Enabled, Model: st.Model,
		DailyLimit: st.DailyLimit, UsedToday: st.Used,
	}
	if st.Paused() {
		v.PausedUntil, v.PauseReason = new(st.PausedUntil), new(st.PauseReason)
	}
	if f := st.Fallback(); f != play.FallbackNone {
		v.Fallback = &f
	}
	return v
}

func (s *Server) napkinSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.napkinGrading(r.Context())
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]any{"grading": newNapkinGradingView(st)})
}

func (s *Server) saveNapkinSettings(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		Grading *struct {
			Enabled *bool `json:"enabled"`
		} `json:"grading"`
	}
	if !decode(w, r, napkinBodyLimit, &input) {
		return
	}
	if input.Grading == nil || input.Grading.Enabled == nil {
		respondError(w, 400, "Send grading.enabled as true or false")
		return
	}
	if err := s.db.SetNapkinGradingEnabled(r.Context(), *input.Grading.Enabled); err != nil {
		failure(w, err)
		return
	}
	if *input.Grading.Enabled {
		// Answers left pending while grading was off are due now.
		s.kickNapkinGrader()
	}
	s.napkinSettings(w, r)
}

// napkinHoldMessage says why Re-grade cannot run now.
func napkinHoldMessage(h play.Hold) string {
	switch h {
	case play.HoldNoKey:
		return "AI grading needs ANTHROPIC_API_KEY on the server"
	case play.HoldOff:
		return "AI grading is off in the Napkin settings"
	case play.HoldLimit:
		return "Today's AI grading limit is used up"
	case play.HoldPaused, play.HoldNone:
	}
	return ""
}

func (s *Server) regradeNapkinStep(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	round, n, ok := s.napkinStepParam(w, r)
	if !ok {
		return
	}
	if n >= len(round.saved.Answers) {
		respondError(w, 409, "Step "+strconv.Itoa(n)+" is not answered yet")
		return
	}
	st, err := s.napkinGrading(r.Context())
	if err != nil {
		failure(w, err)
		return
	}
	// A pause only delays the queued grade, so it does not refuse Re-grade.
	if message := napkinHoldMessage(st.Hold()); message != "" {
		respondError(w, 409, message+", so it cannot grade again now.")
		return
	}
	err = s.db.RegradeNapkinAnswer(r.Context(), round.saved.ID, n)
	if errors.Is(err, database.ErrConflict) {
		respondError(w, 409, "Only a failed AI grade can be graded again")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	s.kickNapkinGrader()
	s.respondNapkinStep(w, r, round.saved.ID, n)
}

// respondNapkinStep reloads round id and answers with step n as GET steps/{n} would.
func (s *Server) respondNapkinStep(w http.ResponseWriter, r *http.Request, id int64, n int) {
	round, err := s.loadNapkinRound(r.Context(), id)
	if err != nil {
		napkinFailure(w, err)
		return
	}
	view := napkinStepView(round, n)
	if err = s.holdNapkinReveals(r.Context(), view.Reveal); err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, view)
}
