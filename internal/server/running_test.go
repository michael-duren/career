package server

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/database"
)

func TestRunningAPI(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL")
	}
	base, err := database.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := "running_api_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = base.DB.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer dropSchema(t, base.DB, schema)
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	db, err := database.Open(url + sep + "search_path=" + schema)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
	s := Server{db: db, config: config.Config{Username: "admin", PasswordHash: string(hash), JWTSecret: "test-secret", PublicOrigin: "https://example.com"}, attempts: map[string]attempt{}}
	handler := s.RegisterRoutes()
	login := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"admin","password":"password"}`))
	login.Header.Set("Origin", "https://example.com")
	login.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, login)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	cookie := w.Result().Cookies()[0]
	id := uuid.NewString()
	upload := func(auth bool, origin string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="audio"; filename="memo.webm"`)
		h.Set("Content-Type", "audio/webm")
		f, _ := m.CreatePart(h)
		_, writeErr := f.Write([]byte("testaudio"))
		noErr(t, writeErr)
		noErr(t, m.WriteField("clientId", id))
		noErr(t, m.WriteField("durationMs", "1000"))
		noErr(t, m.WriteField("recordedAt", time.Now().Format(time.RFC3339)))
		m.Close()
		r := httptest.NewRequest(http.MethodPost, "/api/running/clips", &body)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Origin", origin)
		if auth {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	if w = upload(false, "https://example.com"); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w = upload(true, "https://evil.com"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = upload(true, "https://example.com")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var clip database.RunningClip
	mustUnmarshal(t, w.Body.Bytes(), &clip)
	w = upload(true, "https://example.com")
	var duplicate database.RunningClip
	mustUnmarshal(t, w.Body.Bytes(), &duplicate)
	if duplicate.ID != clip.ID || duplicate.NoteID != clip.NoteID {
		t.Fatal(w.Body.String())
	}
	r := httptest.NewRequest(http.MethodGet, "/api/running/clips/"+clip.NoteID+"/"+clip.ID+"/audio", nil)
	r.AddCookie(cookie)
	r.Header.Set("Range", "bytes=0-3")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "test" || w.Header().Get("Content-Type") != "audio/webm" {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, explicit := range []bool{false, true} {
		path := "/api/agent-context"
		if explicit {
			path += "?journal=running"
		}
		r = httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(cookie)
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		contains := strings.Contains(w.Body.String(), clip.NoteID)
		if contains != explicit {
			t.Fatal("running context privacy", w.Body.String())
		}
	}
	// Deleting a thought from its card removes the note and its recordings.
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	del := func(revision string) *httptest.ResponseRecorder {
		body := mustJSON(t, map[string]string{"id": clip.NoteID, "revision": revision})
		r := httptest.NewRequest(http.MethodDelete, "/api/entries/run", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "https://example.com")
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	w = get("/api/running/" + clip.NoteID + "/status")
	var status struct {
		Clips         []database.RunningClip `json:"clips"`
		GroupWindowMs int64                  `json:"groupWindowMs"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &status) != nil || len(status.Clips) != 1 || status.GroupWindowMs != database.RunningGroupWindow.Milliseconds() {
		t.Fatal(w.Code, w.Body.String())
	}
	w = get("/api/entries/run?id=" + clip.NoteID)
	var detail struct {
		Revision string `json:"revision"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.Revision == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = del("stale"); w.Code != 409 {
		t.Fatal("stale revision deleted thought", w.Code, w.Body.String())
	}
	if w = del(detail.Revision); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = get("/api/entries/run?id=" + clip.NoteID); w.Code != 404 {
		t.Fatal("deleted thought still readable", w.Code)
	}
	if w = get("/api/running/clips/" + clip.NoteID + "/" + clip.ID + "/audio"); w.Code != 404 {
		t.Fatal("deleted thought audio still served", w.Code)
	}
	if clips, err := db.RunningClips(context.Background(), clip.NoteID); err != nil || len(clips) != 0 {
		t.Fatal("deleted thought kept clips", clips, err)
	}
}
