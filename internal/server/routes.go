package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	otelchimetric "github.com/riandyrn/otelchi/metric"

	"github.com/michael-duren/career-strategy/internal/database"
)

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("respond: encode: %v", err)
	}
}

// respondError sends {"error": message} with status.
func respondError(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil {
		var extra any
		err = d.Decode(&extra)
		if err == io.EOF {
			return true
		}
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		respondError(w, 413, "Request too large")
	} else {
		respondError(w, 400, "Invalid JSON request")
	}
	return false
}
func failure(w http.ResponseWriter, err error) {
	code := 503
	switch {
	case errors.Is(err, database.ErrConflict):
		code = 409
	case errors.Is(err, database.ErrNotFound):
		code = 404
	case errors.Is(err, database.ErrInvalid):
		code = 400
	case errors.Is(err, database.ErrCore):
		code = 400
	}
	message := "Storage operation failed; please retry. Your draft is kept."
	if code != 503 {
		message = err.Error()
	} else {
		log.Printf("storage operation failed: %v", err)
	}
	respondError(w, code, message)
}

// RegisterRoutes builds the router with every API, page and static route.
func (s *Server) RegisterRoutes() http.Handler {
	r := chi.NewRouter()
	metricConfig := otelchimetric.NewBaseConfig(s.config.OTelServiceName, otelchimetric.WithAttributesFunc(httpAttributes))
	r.Use(
		captureStatus,
		otelchimetric.NewServerRequestDuration(metricConfig),
		otelchimetric.NewServerActiveRequests(metricConfig),
		otelchimetric.NewServerRequestBodySize(metricConfig),
		otelchimetric.NewServerResponseBodySize(metricConfig),
	)
	r.Use(middleware.Recoverer)
	r.Use(s.pageAccess)
	r.Use(s.moduleGuard)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { respond(w, 200, map[string]string{keyStatus: "up"}) })
	r.Get("/readyz", s.healthHandler)
	r.Get("/health", s.healthHandler)
	r.Post("/api/auth/login", s.login)
	s.registerOAuth(r)
	r.Handle("/api/mcp", s.mcpHandler())
	r.Group(func(r chi.Router) {
		r.Use(s.private)
		r.Get("/api/auth/verify", func(w http.ResponseWriter, _ *http.Request) {
			respond(w, 200, map[string]any{"authenticated": true, "username": s.config.Username})
		})
		r.Post("/api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
			if !s.mutation(w, r) {
				return
			}
			s.cookie(w, "", -1)
			respond(w, 200, map[string]bool{"authenticated": false})
		})
		r.Get("/api/entries/{kind}", s.readEntries)
		r.Post("/api/entries/{kind}", s.saveEntry)
		r.Delete("/api/entries/{kind}", s.deleteEntry)
		r.Post("/api/entries/{kind}/toggle", s.toggle)
		r.Post("/api/running/clips", s.uploadRunningClip)
		r.Get("/api/running/clips/{noteId}/{clipId}/audio", s.runningAudio)
		r.Post("/api/running/clips/{noteId}/{clipId}/retranscribe", s.retranscribe)
		r.Get("/api/running/{noteId}/status", s.runningStatus)
		r.Get("/api/connections", s.readConnections)
		r.Post("/api/connections/import", s.importConnections)
		r.Get("/api/connections/photo", s.connectionPhoto)
		r.Post("/api/connections/photo", s.uploadConnectionPhoto)
		r.Delete("/api/connections/photo", s.deleteConnectionPhoto)
		// The catch-up queue is part of the Companies outreach flow, so it
		// also needs Companies; the rest of /api/connections only needs People.
		r.With(s.requireModule("companies")).Route("/api/connections/queue", func(r chi.Router) {
			r.Get("/", s.readConnectionQueue)
			r.Post("/", s.setConnectionStage)
			r.Delete("/", s.removeFromQueue)
			r.Post("/sent", s.markConnectionSent)
			r.Post("/snooze", s.snoozeConnection)
			r.Patch("/settings", s.setCatchUpTarget)
		})
		r.Get("/api/companies/logo", s.companyLogo)
		r.Get("/api/goals", s.readGoals)
		r.Post("/api/goals", s.saveGoal)
		r.Delete("/api/goals", s.deleteGoal)
		r.Post("/api/goals/steps/move", s.moveGoalStep)
		r.Get("/api/agent-context", s.agentContext)
		r.Get("/api/counts", s.readCounts)
		r.Get("/api/search", s.search)
		r.Get("/api/settings", s.readSettings)
		r.Patch("/api/settings", s.patchSettings)
		r.Get("/api/summaries/progress", func(w http.ResponseWriter, r *http.Request) {
			entries, err := s.db.ProgressSummary(r.Context())
			if err != nil {
				failure(w, err)
				return
			}
			respond(w, 200, map[string]any{"entries": entries})
		})
		r.Get("/api/export", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if err := s.db.Export(r.Context(), w); err != nil {
				panic(http.ErrAbortHandler)
			}
		})
	})
	s.registerScheduler(r)
	s.registerSchedulerGoogle(r)
	s.registerLeetgrinder(r)
	s.registerLeetgrinderExtension(r)
	s.registerNapkin(r)
	s.registerStatic(r)
	return r
}

// healthHandler reports "up" when the schema is current, as database.Store.Health
// does, with the check bounded by the request's context.
func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := s.db.CheckSchema(ctx); err != nil {
		respond(w, 503, map[string]string{keyStatus: "down"})
		return
	}
	respond(w, 200, map[string]string{keyStatus: "up"})
}
func (s *Server) readEntries(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, keyKind)
	q := r.URL.Query()
	if id := q.Get("id"); id != "" {
		if !database.ValidID(kind, id) {
			respondError(w, 400, "Invalid kind or ID")
			return
		}
		v, err := s.db.Detail(r.Context(), kind, id)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, v)
		return
	}
	limit, offset := 50, 0
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			respondError(w, 400, "limit must be 1–100")
			return
		}
	}
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 || offset > 1000000 {
			respondError(w, 400, "invalid offset")
			return
		}
	}
	filter := database.Filter{Limit: limit, Offset: offset, Topic: q.Get("topic"), Status: q.Get(keyStatus), Category: q.Get("category"), Priority: q.Get("priority"), From: q.Get("from"), To: q.Get("to")}
	var v database.Page
	switch {
	case q.Get("view") == "detail" && (kind == kindCompany || kind == kindBook || kind == kindWeek):
		v, err = s.db.ListDetails(r.Context(), kind, filter)
	case q.Has("view"):
		respondError(w, 400, "unsupported view")
		return
	default:
		v, err = s.db.List(r.Context(), kind, filter)
	}
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, v)
}
func (s *Server) saveEntry(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		Entry    database.Entity `json:"entry"`
		Revision json.RawMessage `json:"revision"`
	}
	if !decode(w, r, 150000, &input) {
		return
	}
	rev, ok := parseRevision(input.Revision)
	if !ok {
		respondError(w, 400, "revision must be string or null")
		return
	}
	kind := chi.URLParam(r, keyKind)
	var validationErr error
	input.Entry, validationErr = database.PrepareSave(kind, input.Entry)
	if validationErr != nil {
		err := validationErr
		respondError(w, 400, err.Error())
		return
	}
	v, err := s.db.Save(r.Context(), kind, input.Entry, rev)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, v)
}
func parseRevision(raw json.RawMessage) (*string, bool) {
	if string(raw) == "null" {
		return nil, true
	}
	var v string
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	return &v, true
}
func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		ID       string          `json:"id"`
		Revision json.RawMessage `json:"revision"`
	}
	if !decode(w, r, 2000, &input) {
		return
	}
	rev, ok := parseRevision(input.Revision)
	if !ok || !database.ValidID(chi.URLParam(r, keyKind), input.ID) {
		respondError(w, 400, "ID and revision required")
		return
	}
	if err := s.db.Delete(r.Context(), chi.URLParam(r, keyKind), input.ID, rev); err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]bool{keyDeleted: true})
}
func (s *Server) toggle(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
		Index    *int   `json:"index"`
		Checked  *bool  `json:"checked"`
	}
	if !decode(w, r, 2000, &input) {
		return
	}
	if input.ID == "" || input.Revision == "" || input.Index == nil || input.Checked == nil {
		respondError(w, 400, "id, revision, index and checked required")
		return
	}
	v, err := s.db.Toggle(r.Context(), chi.URLParam(r, keyKind), input.ID, input.Revision, *input.Index, *input.Checked)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, v)
}
