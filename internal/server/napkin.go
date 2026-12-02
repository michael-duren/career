package server

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
)

// Napkin request limits.
const (
	napkinBodyLimit    = 16 << 10
	napkinHistoryLimit = 20
	napkinHistoryMax   = 100
)

// registerNapkin adds the Napkin math API (docs/napkin/spec.md, "API"). The module guard answers
// 404 for all of it while the module is off.
func (s *Server) registerNapkin(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(s.private)
		r.Post("/api/napkin/rounds", s.startNapkinRound)
		r.Get("/api/napkin/rounds/current", s.currentNapkinRound)
		r.Get("/api/napkin/rounds/{id}", s.readNapkinRound)
		r.Get("/api/napkin/rounds/{id}/steps/{n}", s.readNapkinStep)
		r.Post("/api/napkin/rounds/{id}/steps/{n}", s.answerNapkinStep)
		r.Post("/api/napkin/rounds/{id}/steps/{n}/ticks", s.tickNapkinStep)
		r.Post("/api/napkin/rounds/{id}/steps/{n}/regrade", s.regradeNapkinStep)
		r.Get("/api/napkin/settings", s.napkinSettings)
		r.Post("/api/napkin/settings", s.saveNapkinSettings)
		r.Get("/api/napkin/summary", s.napkinSummary)
		r.Get("/api/napkin/history", s.napkinHistory)
		r.Get("/api/napkin/numbers", s.napkinNumbers)
		r.Get("/api/napkin/dictation", s.napkinDictationStatus)
		r.Post("/api/napkin/dictation", s.napkinDictation)
	})
}

// errNapkinRebuild means a stored round cannot be regenerated from its template, seed and sheet
// version, which a retry will not fix.
var errNapkinRebuild = errors.New("this round can no longer be rebuilt from its seed; start a new round")

// napkinFailure answers a failure to load or regenerate a round: 500 when the round cannot be
// rebuilt, otherwise as failure does.
func napkinFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, errNapkinRebuild) {
		log.Printf("napkin: %v", err)
		respondError(w, 500, "This round can no longer be rebuilt, so it can't be shown. Start a new round.")
		return
	}
	failure(w, err)
}

// napkinRound is a stored round and its regenerated steps.
type napkinRound struct {
	saved play.Saved
	round play.Round
}

// loadNapkinRound reads round id and regenerates its steps.
func (s *Server) loadNapkinRound(ctx context.Context, id int64) (napkinRound, error) {
	saved, err := s.db.NapkinRound(ctx, id)
	if err != nil {
		return napkinRound{}, err
	}
	return s.regenerate(ctx, saved)
}

// regenerate rebuilds a stored round from its template and seed, weighting a drill by the answers
// stored before its progress cutoff. A round that cannot be rebuilt is errNapkinRebuild.
func (s *Server) regenerate(ctx context.Context, saved play.Saved) (napkinRound, error) {
	t, err := play.ParseTemplate(saved.Kind, saved.Template)
	if err != nil {
		return napkinRound{}, fmt.Errorf("%w: round %d: %w", errNapkinRebuild, saved.ID, err)
	}
	var before play.Progress
	if t.NeedsProgress() {
		answers, answersErr := s.db.NapkinAnswers(ctx, &saved.ProgressCutoff)
		if answersErr != nil {
			return napkinRound{}, answersErr
		}
		before = play.Compute(answers)
	}
	round, err := play.Build(t, uint64(saved.Seed), saved.SheetVersion, before)
	if err != nil {
		return napkinRound{}, fmt.Errorf("%w: round %d: %w", errNapkinRebuild, saved.ID, err)
	}
	return napkinRound{saved: saved, round: round}, nil
}

func (s *Server) startNapkinRound(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		Kind     string `json:"kind"`
		Template string `json:"template"`
	}
	if !decode(w, r, napkinBodyLimit, &input) {
		return
	}
	t, err := play.ParseTemplate(input.Kind, input.Template)
	if err != nil {
		respondError(w, 400, "Unknown round: kind must be drill or scenario, with a scenario id, tier:1–4, skill:id or mixed")
		return
	}
	cutoff, err := s.db.NapkinProgressCutoff(r.Context())
	if err != nil {
		failure(w, err)
		return
	}
	answers, err := s.db.NapkinAnswers(r.Context(), &cutoff)
	if err != nil {
		failure(w, err)
		return
	}
	progress := play.Compute(answers)
	if tier := t.RequiredTier(); tier != 0 && !progress.Unlocked(tier) {
		respondError(w, 403, "Tier "+strconv.Itoa(tier)+" is locked: average 75 over the last 5 answers of tier "+strconv.Itoa(tier-1)+" to open it")
		return
	}
	var seedBytes [8]byte
	if _, err = rand.Read(seedBytes[:]); err != nil {
		failure(w, err)
		return
	}
	seed := binary.LittleEndian.Uint64(seedBytes[:])
	built, err := play.Build(t, seed, napkin.SheetVersion, progress)
	if err != nil {
		// A generator failure is not a storage hiccup: a retry would not help.
		log.Printf("napkin: build %s round: %v", t.String(), err)
		respondError(w, 500, "This round can't be built. Start another round.")
		return
	}
	saved, err := s.db.CreateNapkinRound(r.Context(), string(t.Kind), t.String(), int64(seed), napkin.SheetVersion, len(built.Steps), cutoff)
	if err != nil {
		failure(w, err)
		return
	}
	round, err := s.regenerate(r.Context(), saved)
	if err != nil {
		napkinFailure(w, err)
		return
	}
	view, err := s.napkinView(r.Context(), round)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 201, view)
}

func (s *Server) currentNapkinRound(w http.ResponseWriter, r *http.Request) {
	saved, err := s.db.CurrentNapkinRound(r.Context())
	if errors.Is(err, database.ErrNotFound) {
		respond(w, 200, map[string]any{"round": nil})
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	round, err := s.regenerate(r.Context(), saved)
	if err != nil {
		napkinFailure(w, err)
		return
	}
	view, err := s.napkinView(r.Context(), round)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]any{"round": view})
}

// napkinRoundParam reads the {id} route parameter and loads that round, answering 404 itself.
func (s *Server) napkinRoundParam(w http.ResponseWriter, r *http.Request) (napkinRound, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		respondError(w, 404, "Round not found")
		return napkinRound{}, false
	}
	round, err := s.loadNapkinRound(r.Context(), id)
	if errors.Is(err, database.ErrNotFound) {
		respondError(w, 404, "Round not found")
		return napkinRound{}, false
	}
	if err != nil {
		napkinFailure(w, err)
		return napkinRound{}, false
	}
	return round, true
}

// napkinStepParam reads the {id} and {n} route parameters, answering 404 itself for a round or
// step that does not exist.
func (s *Server) napkinStepParam(w http.ResponseWriter, r *http.Request) (napkinRound, int, bool) {
	round, ok := s.napkinRoundParam(w, r)
	if !ok {
		return napkinRound{}, 0, false
	}
	n, err := strconv.Atoi(chi.URLParam(r, "n"))
	if err != nil || n < 0 || n >= len(round.round.Steps) {
		respondError(w, 404, "Step not found")
		return napkinRound{}, 0, false
	}
	return round, n, true
}

func (s *Server) readNapkinRound(w http.ResponseWriter, r *http.Request) {
	round, ok := s.napkinRoundParam(w, r)
	if !ok {
		return
	}
	view, err := s.napkinView(r.Context(), round)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, view)
}

func (s *Server) readNapkinStep(w http.ResponseWriter, r *http.Request) {
	round, n, ok := s.napkinStepParam(w, r)
	if !ok {
		return
	}
	answered := len(round.saved.Answers)
	if n >= answered {
		respondError(w, 409, "Step "+strconv.Itoa(n)+" is not answered yet")
		return
	}
	view := napkinStepView(round, n)
	if err := s.holdNapkinReveals(r.Context(), view.Reveal); err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, view)
}

func napkinStepView(round napkinRound, n int) play.StepView {
	answered := len(round.saved.Answers)
	return play.StepView{Question: round.round.Question(n, answered), Reveal: new(round.round.Reveal(n, round.saved.Answers[n]))}
}

// napkinAnswer is what answering a step returns: the reveal, the next step's question, and the
// summary once the round is finished.
type napkinAnswer struct {
	Reveal   play.Reveal        `json:"reveal"`
	Next     *play.Question     `json:"next"`
	Finished bool               `json:"finished"`
	Summary  *play.RoundSummary `json:"summary"`
}

func (s *Server) answerNapkinStep(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var sub play.Submission
	if !decode(w, r, napkinBodyLimit, &sub) {
		return
	}
	round, n, ok := s.napkinStepParam(w, r)
	if !ok {
		return
	}
	// Check the order before grading: a grading error on a step not yet shown would say what kind
	// of answer it takes. SaveNapkinAnswer checks again under a row lock.
	if answered := len(round.saved.Answers); n != answered {
		message := database.ErrNapkinOutOfOrder.Error()
		if n < answered {
			message = database.ErrNapkinAnswered.Error()
		}
		respondError(w, 409, message)
		return
	}
	answer, err := round.round.Steps[n].Grade(sub)
	if inputErr, isInput := errors.AsType[*play.InputError](err); isInput {
		respondError(w, 400, inputErr.Message)
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	if answer.Source == play.SourceSelf {
		// A written design answer goes to Claude, or to the self-check with the reason.
		st, statusErr := s.napkinGrading(r.Context())
		if statusErr != nil {
			failure(w, statusErr)
			return
		}
		answer = answer.Route(st.Fallback())
	}
	err = s.db.SaveNapkinAnswer(r.Context(), round.saved.ID, n, answer)
	if errors.Is(err, database.ErrNapkinAnswered) || errors.Is(err, database.ErrNapkinOutOfOrder) {
		respondError(w, 409, err.Error())
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	if answer.Source == play.SourceAI {
		s.kickNapkinGrader()
	}
	answers := append(slices.Clone(round.saved.Answers), answer)
	out := napkinAnswer{Reveal: round.round.Reveal(n, answer)}
	if err = s.holdNapkinReveals(r.Context(), &out.Reveal); err != nil {
		failure(w, err)
		return
	}
	if n+1 < len(round.round.Steps) {
		out.Next = new(round.round.Question(n+1, len(answers)))
	} else {
		out.Finished = true
		out.Summary = new(play.Summarize(answers, round.round.Sketch))
	}
	respond(w, 200, out)
}

func (s *Server) tickNapkinStep(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		Points []string `json:"points"`
		Flags  []string `json:"flags"`
		Save   bool     `json:"save"`
	}
	if !decode(w, r, napkinBodyLimit, &input) {
		return
	}
	round, n, ok := s.napkinStepParam(w, r)
	if !ok {
		return
	}
	// An unanswered step answers 409 before its ticks are checked, so its rubric cannot be probed.
	if n >= len(round.saved.Answers) {
		respondError(w, 409, "Answer the design step before ticking")
		return
	}
	ticks, score, err := round.round.Steps[n].CheckTicks(play.Ticks{Points: input.Points, Flags: input.Flags})
	if inputErr, isInput := errors.AsType[*play.InputError](err); isInput {
		respondError(w, 400, inputErr.Message)
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	err = s.db.SaveNapkinTicks(r.Context(), round.saved.ID, n, ticks, input.Save, score)
	if errors.Is(err, play.ErrTicksLocked) {
		respondError(w, 409, "These ticks are locked: the self-check is saved, the grade is in, or the step was skipped")
		return
	}
	if err != nil {
		failure(w, err)
		return
	}
	s.respondNapkinStep(w, r, round.saved.ID, n)
}

func (s *Server) napkinSummary(w http.ResponseWriter, r *http.Request) {
	answers, err := s.db.NapkinAnswers(r.Context(), nil)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, play.Compute(answers).Summary())
}

// napkinHistoryRound is one finished round in the history list.
type napkinHistoryRound struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"`
	Template   string     `json:"template"`
	Title      string     `json:"title"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	StepCount  int        `json:"stepCount"`
	Score      *int       `json:"score"`
	XP         int        `json:"xp"`
	SelfCheck  *int       `json:"selfCheck"`
	OpenBook   bool       `json:"openBook"`
}

func (s *Server) napkinHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := napkinHistoryLimit, 0
	var err error
	if q.Has("limit") {
		if limit, err = strconv.Atoi(q.Get("limit")); err != nil || limit < 1 || limit > napkinHistoryMax {
			respondError(w, 400, "limit must be 1–100")
			return
		}
	}
	if q.Has("offset") {
		if offset, err = strconv.Atoi(q.Get("offset")); err != nil || offset < 0 || offset > 1000000 {
			respondError(w, 400, "invalid offset")
			return
		}
	}
	rounds, more, err := s.db.NapkinHistory(r.Context(), limit, offset)
	if err != nil {
		failure(w, err)
		return
	}
	out := []napkinHistoryRound{}
	for _, saved := range rounds {
		t, err := play.ParseTemplate(saved.Kind, saved.Template)
		if err != nil {
			failure(w, err)
			return
		}
		sum := play.Summarize(saved.Answers, nil)
		row := napkinHistoryRound{
			ID: saved.ID, Kind: saved.Kind, Template: saved.Template, Title: t.Title(), StepCount: saved.StepCount,
			StartedAt: saved.StartedAt, FinishedAt: saved.FinishedAt, Score: sum.Score, XP: sum.XP, SelfCheck: sum.SelfCheck, OpenBook: sum.OpenBook,
		}
		out = append(out, row)
	}
	var next *int
	if more {
		next = new(offset + limit)
	}
	respond(w, 200, map[string]any{"rounds": out, "nextOffset": next})
}

// napkinSheet is the numbers sheet as GET /api/napkin/numbers sends it.
type napkinSheet struct {
	Version string             `json:"version"`
	Groups  []napkinSheetGroup `json:"groups"`
}

type napkinSheetGroup struct {
	Name string           `json:"name"`
	Icon string           `json:"icon"`
	Rows []napkinSheetRow `json:"rows"`
}

type napkinSheetRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Scale string `json:"scale"`
}

func (s *Server) napkinNumbers(w http.ResponseWriter, _ *http.Request) {
	sheet := napkin.NumbersSheet()
	out := napkinSheet{Version: sheet.Version, Groups: []napkinSheetGroup{}}
	for _, g := range sheet.Groups {
		group := napkinSheetGroup{Name: g.Name, Icon: g.Icon, Rows: []napkinSheetRow{}}
		for _, row := range g.Rows {
			group.Rows = append(group.Rows, napkinSheetRow{Label: row.Label, Value: row.Value, Scale: row.Scale})
		}
		out.Groups = append(out.Groups, group)
	}
	respond(w, 200, out)
}
