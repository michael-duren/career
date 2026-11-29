package server

import (
	"bytes"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/linkedin"
)

const maxPhotoBytes = 2 << 20

var errPhotoSize = errors.New("photo size")

// readConnections returns every matching connection in one response; the
// connections page filters and queues client-side.
func (s *Server) readConnections(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	company := q.Get(kindCompany)
	if company != "" && !database.ValidID(kindCompany, company) {
		failure(w, database.ErrInvalid)
		return
	}
	connections := []database.Entity{}
	revisions := map[string]string{}
	for offset := 0; ; {
		page, err := s.db.List(r.Context(), kindConnection, database.Filter{Limit: 100, Offset: offset, Company: company, Linked: q.Get("linked") == "1"})
		if err != nil {
			failure(w, err)
			return
		}
		for _, item := range page.Entries {
			connections = append(connections, item.Entry)
			id, _ := item.Entry["id"].(string) // stored entries always have a string id
			revisions[id] = item.Revision
		}
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	respond(w, 200, map[string]any{"connections": connections, "revisions": revisions})
}

func multipartForm(w http.ResponseWriter, r *http.Request, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			respondError(w, 413, "Upload too large")
		} else {
			failure(w, database.ErrInvalid)
		}
		return false
	}
	return true
}

// removeMultipart deletes the temporary files of a parsed multipart form.
func removeMultipart(r *http.Request) {
	if err := r.MultipartForm.RemoveAll(); err != nil {
		log.Printf("multipart cleanup: %v", err)
	}
}

func (s *Server) importConnections(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r, "multipart/form-data") || !multipartForm(w, r, 64<<20) {
		return
	}
	defer removeMultipart(r)
	f, _, err := r.FormFile("connections")
	if err != nil {
		respondError(w, 400, "Choose the Connections.csv file from your LinkedIn export.")
		return
	}
	defer f.Close()
	rows, err := linkedin.ParseConnections(f)
	if err != nil {
		respondError(w, 400, "Connections.csv could not be read: "+err.Error())
		return
	}
	messages := map[string]string{}
	if m, _, fileErr := r.FormFile("messages"); fileErr == nil {
		defer m.Close()
		if messages, err = linkedin.ParseLastMessages(m); err != nil {
			respondError(w, 400, "messages.csv could not be read: "+err.Error())
			return
		}
	} else if !errors.Is(fileErr, http.ErrMissingFile) {
		failure(w, database.ErrInvalid)
		return
	}
	summary, err := s.db.ImportConnections(r.Context(), rows, messages)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, summary)
}

var photoTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true}

func (s *Server) uploadConnectionPhoto(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r, "multipart/form-data") || !multipartForm(w, r, maxPhotoBytes+(64<<10)) {
		return
	}
	defer removeMultipart(r)
	f, _, err := r.FormFile("photo")
	if err != nil {
		failure(w, database.ErrInvalid)
		return
	}
	defer f.Close()
	data, err := readPhoto(f)
	if err != nil {
		respondError(w, 413, "Photo exceeds 2 MiB")
		return
	}
	// Trust the bytes, not the client's declared type.
	kind := http.DetectContentType(data)
	if !photoTypes[kind] {
		respondError(w, 400, "Use a JPEG, PNG, WebP or GIF image")
		return
	}
	rev, err := s.db.SetConnectionPhoto(r.Context(), r.FormValue("id"), kind, data)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]string{"photo": rev})
}

func readPhoto(f multipart.File) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(f, maxPhotoBytes+1))
	if err == nil && (len(data) == 0 || len(data) > maxPhotoBytes) {
		err = errPhotoSize
	}
	return data, err
}

func (s *Server) connectionPhoto(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	p, err := s.db.ConnectionPhoto(r.Context(), id)
	if err != nil {
		failure(w, err)
		return
	}
	w.Header().Set("Content-Type", p.MIME)
	// Clients request ?v=<revision>, so a new upload changes the URL.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	http.ServeContent(w, r, id, time.Time{}, bytes.NewReader(p.Data))
}

func (s *Server) deleteConnectionPhoto(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		ID string `json:"id"`
	}
	if !decode(w, r, 2000, &input) {
		return
	}
	if err := s.db.DeleteConnectionPhoto(r.Context(), input.ID); err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]bool{keyDeleted: true})
}

// readConnectionQueue returns the catch-up queue and this week's counter.
func (s *Server) readConnectionQueue(w http.ResponseWriter, r *http.Request) {
	queue, err := s.db.ConnectionQueue(r.Context(), time.Now())
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, queue)
}

// queueRef names the connection a queue request changes and the revision it
// was read at.
type queueRef struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

// decodeQueue reads a queue request body into v, which embeds ref.
func decodeQueue(w http.ResponseWriter, r *http.Request, ref *queueRef, v any) bool {
	if !decode(w, r, 2000, v) {
		return false
	}
	if ref.ID == "" || ref.Revision == "" {
		respondError(w, 400, "id and revision are required")
		return false
	}
	return true
}

// setConnectionStage adds a connection to the queue or moves it to a stage.
func (s *Server) setConnectionStage(w http.ResponseWriter, r *http.Request) {
	var input struct {
		queueRef

		Stage string `json:"stage"`
	}
	if !s.mutation(w, r) || !decodeQueue(w, r, &input.queueRef, &input) {
		return
	}
	if !database.ValidStage(input.Stage) {
		respondError(w, 400, "stage must be one of "+database.StageList())
		return
	}
	saved, err := s.db.SetConnectionStage(r.Context(), input.ID, input.Revision, input.Stage)
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, saved)
}

// removeFromQueue takes a connection out of the catch-up queue.
func (s *Server) removeFromQueue(w http.ResponseWriter, r *http.Request) {
	var input queueRef
	if !s.mutation(w, r) || !decodeQueue(w, r, &input, &input) {
		return
	}
	saved, err := s.db.SetConnectionStage(r.Context(), input.ID, input.Revision, "")
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, saved)
}

// markConnectionSent records a sent message and advances the stage.
func (s *Server) markConnectionSent(w http.ResponseWriter, r *http.Request) {
	var input queueRef
	if !s.mutation(w, r) || !decodeQueue(w, r, &input, &input) {
		return
	}
	saved, week, err := s.db.MarkConnectionSent(r.Context(), input.ID, input.Revision, time.Now())
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]any{"entry": saved.Entry, keyRevision: saved.Revision, kindWeek: week})
}

// snoozeConnection hides a queued connection until a date.
func (s *Server) snoozeConnection(w http.ResponseWriter, r *http.Request) {
	var input struct {
		queueRef

		Until string `json:"until"`
	}
	if !s.mutation(w, r) || !decodeQueue(w, r, &input.queueRef, &input) {
		return
	}
	saved, err := s.db.SnoozeConnection(r.Context(), input.ID, input.Revision, input.Until, time.Now())
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, saved)
}

// setCatchUpTarget changes the weekly message target.
func (s *Server) setCatchUpTarget(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r) {
		return
	}
	var input struct {
		WeeklyTarget int `json:"weeklyTarget"`
	}
	if !decode(w, r, 200, &input) {
		return
	}
	week, err := s.db.SetCatchUpTarget(r.Context(), input.WeeklyTarget, time.Now())
	if err != nil {
		failure(w, err)
		return
	}
	respond(w, 200, map[string]any{kindWeek: week})
}
