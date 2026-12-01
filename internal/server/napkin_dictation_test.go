package server

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/modules"
)

// fakeDictationWhisper stands in for the homelab whisper.cpp server: it records each clip it is sent
// and answers with status and text.
type fakeDictationWhisper struct {
	mu       sync.Mutex
	status   int
	text     string
	calls    int
	filename string
	audio    []byte
}

func (f *fakeDictationWhisper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if r.URL.Path != "/inference" || r.ParseMultipartForm(4<<20) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }() // test-only temp files; nothing to report
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "no file", http.StatusBadRequest)
		return
	}
	defer file.Close()
	f.audio, _ = io.ReadAll(file) // a short read shows up as a mismatched clip in the test
	f.filename = header.Filename
	w.WriteHeader(f.status)
	if f.status == http.StatusOK {
		_, _ = io.WriteString(w, `{"text":" `+f.text+` "}`) // the test checks the transcript it gets back
	}
}

// newDictationClient serves the Napkin API with transcription on or off, pointed at fake.
func newDictationClient(t *testing.T, fake *fakeDictationWhisper, enabled bool) (*napkinClient, *database.Store) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	db := testDB(t)
	return &napkinClient{t: t, h: newOAuthHarnessWith(t, db, func(s *Server) {
		s.config.RunningTranscribeEnabled = enabled
		s.config.WhisperURL = server.URL
	})}, db
}

// dictationBody is a multipart body with one part named field of media type mimeType.
func dictationBody(t *testing.T, field, mimeType string, audio []byte) (string, string) {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="`+field+`"; filename="dictation"`)
	header.Set("Content-Type", mimeType)
	part, err := m.CreatePart(header)
	noErr(t, err)
	_, err = part.Write(audio)
	noErr(t, err)
	noErr(t, m.Close())
	return b.String(), m.FormDataContentType()
}

// dictate posts audio as the "audio" part, as the Dictate button does.
func (c *napkinClient) dictate(mimeType string, audio []byte) *httptest.ResponseRecorder {
	body, contentType := dictationBody(c.t, "audio", mimeType, audio)
	return c.h.do("POST", "/api/napkin/dictation", body, map[string]string{"Origin": testOrigin, "Content-Type": contentType}, true)
}

func TestNapkinDictation(t *testing.T) {
	fake := &fakeDictationWhisper{status: http.StatusOK, text: "Reads dominate, so cache by region."}
	c, db := newDictationClient(t, fake, true)
	var status struct {
		Enabled bool `json:"enabled"`
	}
	c.want(c.get("/api/napkin/dictation"), 200, &status)
	if !status.Enabled {
		t.Fatal("dictation off while transcription is set up")
	}
	clip := []byte("fake opus audio")
	var out struct {
		Text string `json:"text"`
	}
	c.want(c.dictate("audio/webm;codecs=opus", clip), 200, &out)
	if out.Text != "Reads dominate, so cache by region." {
		t.Fatalf("transcript %q", out.Text)
	}
	if fake.calls != 1 || fake.filename != "dictation.webm" || !bytes.Equal(fake.audio, clip) {
		t.Fatalf("whisper got calls=%d filename=%q audio=%q", fake.calls, fake.filename, fake.audio)
	}
	c.want(c.dictate("audio/mp4", clip), 200, nil)
	if fake.filename != "dictation.m4a" {
		t.Fatalf("mp4 sent as %q", fake.filename)
	}
	// The audio is not stored: no clip lands in the Audio thoughts table.
	var clips int
	noErr(t, db.DB.QueryRow("SELECT count(*) FROM running_note_clips").Scan(&clips))
	if clips != 0 {
		t.Fatalf("%d clips stored", clips)
	}
}

func TestNapkinDictationRejects(t *testing.T) {
	fake := &fakeDictationWhisper{status: http.StatusOK, text: "never"}
	c, _ := newDictationClient(t, fake, true)
	tests := []struct {
		name string
		do   func() *httptest.ResponseRecorder
		code int
	}{
		{"over 3 MiB", func() *httptest.ResponseRecorder {
			return c.dictate("audio/webm", bytes.Repeat([]byte{1}, napkinDictationMaxBytes+1))
		}, 413},
		{"body over the limit", func() *httptest.ResponseRecorder {
			body, contentType := dictationBody(t, "padding", "text/plain", bytes.Repeat([]byte{1}, napkinDictationMaxBytes+napkinDictationOverhead))
			return c.h.do("POST", "/api/napkin/dictation", body, map[string]string{"Origin": testOrigin, "Content-Type": contentType}, true)
		}, 413},
		{"empty clip", func() *httptest.ResponseRecorder { return c.dictate("audio/webm", nil) }, 400},
		{"not audio", func() *httptest.ResponseRecorder { return c.dictate("text/plain", []byte("hello")) }, 400},
		{"no audio part", func() *httptest.ResponseRecorder {
			body, contentType := dictationBody(t, "file", "audio/webm", []byte("x"))
			return c.h.do("POST", "/api/napkin/dictation", body, map[string]string{"Origin": testOrigin, "Content-Type": contentType}, true)
		}, 400},
		{"json", func() *httptest.ResponseRecorder {
			return c.post("/api/napkin/dictation", map[string]string{"audio": "x"})
		}, 415},
		{"cross origin", func() *httptest.ResponseRecorder {
			body, contentType := dictationBody(t, "audio", "audio/webm", []byte("x"))
			return c.h.do("POST", "/api/napkin/dictation", body, map[string]string{"Origin": "https://evil.example", "Content-Type": contentType}, true)
		}, 403},
		{"no session", func() *httptest.ResponseRecorder {
			body, contentType := dictationBody(t, "audio", "audio/webm", []byte("x"))
			return c.h.do("POST", "/api/napkin/dictation", body, map[string]string{"Origin": testOrigin, "Content-Type": contentType}, false)
		}, 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if w := tt.do(); w.Code != tt.code {
				t.Fatalf("status %d, want %d: %s", w.Code, tt.code, w.Body.String())
			}
		})
	}
	if fake.calls != 0 {
		t.Fatalf("whisper called %d times for rejected clips", fake.calls)
	}
}

func TestNapkinDictationWhisperFailures(t *testing.T) {
	tests := []struct {
		status int
		code   int
	}{
		{http.StatusServiceUnavailable, 503},
		{http.StatusBadRequest, 502},
	}
	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			c, _ := newDictationClient(t, &fakeDictationWhisper{status: tt.status}, true)
			w := c.dictate("audio/webm", []byte("x"))
			if w.Code != tt.code || !strings.Contains(w.Body.String(), "type your answer") {
				t.Fatalf("status %d, want %d: %s", w.Code, tt.code, w.Body.String())
			}
		})
	}
}

func TestNapkinDictationNeedsTranscription(t *testing.T) {
	fake := &fakeDictationWhisper{status: http.StatusOK, text: "never"}
	c, _ := newDictationClient(t, fake, false)
	var status struct {
		Enabled bool `json:"enabled"`
	}
	c.want(c.get("/api/napkin/dictation"), 200, &status)
	if status.Enabled {
		t.Fatal("dictation on without transcription")
	}
	w := c.dictate("audio/webm", []byte("x"))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "Dictation needs transcription set up") {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if fake.calls != 0 {
		t.Fatal("audio sent while transcription is off")
	}
}

func TestNapkinDictationModuleOff(t *testing.T) {
	fake := &fakeDictationWhisper{status: http.StatusOK, text: "never"}
	c, db := newDictationClient(t, fake, true)
	if _, err := db.UpdateAppSettings(context.Background(), modules.Patch{Modules: map[string]bool{"napkin": false}}); err != nil {
		t.Fatal(err)
	}
	if w := c.get("/api/napkin/dictation"); w.Code != 404 {
		t.Fatalf("GET while off: %d", w.Code)
	}
	if w := c.dictate("audio/webm", []byte("x")); w.Code != 404 {
		t.Fatalf("POST while off: %d", w.Code)
	}
	if fake.calls != 0 {
		t.Fatal("audio sent while Napkin is off")
	}
}
