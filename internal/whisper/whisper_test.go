package whisper

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeWhisper answers /inference like whisper.cpp's server, recording what it received.
type fakeWhisper struct {
	status   int
	body     string
	path     string
	filename string
	format   string
	audio    string
}

func (f *fakeWhisper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.path = r.URL.Path
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }() // test-only temp files; nothing to report
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()
	audio, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.filename, f.format, f.audio = header.Filename, r.FormValue("response_format"), string(audio)
	w.WriteHeader(f.status)
	_, _ = io.WriteString(w, f.body) // the client sees a short body as a decode error, which the test checks
}

func TestTranscribe(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		body        string
		want        string
		unavailable bool
		failed      bool
	}{
		{name: "transcript", status: 200, body: `{"text":"  hello from local whisper \n"}`, want: "hello from local whisper"},
		{name: "server error", status: 503, unavailable: true, failed: true},
		{name: "bad audio", status: 400, failed: true},
		{name: "bad json", status: 200, body: `{"text":`, failed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeWhisper{status: tt.status, body: tt.body}
			server := httptest.NewServer(fake)
			defer server.Close()
			c := Client{URL: server.URL + "/"}
			got, err := c.Transcribe(context.Background(), "clip", "audio/mp4;codecs=mp4a.40.2", []byte("fake audio"))
			if (err != nil) != tt.failed {
				t.Fatalf("err = %v, want failure %v", err, tt.failed)
			}
			if errors.Is(err, ErrUnavailable) != tt.unavailable {
				t.Fatalf("unavailable = %v, want %v (%v)", errors.Is(err, ErrUnavailable), tt.unavailable, err)
			}
			if tt.status != 200 && !errors.Is(err, ErrStatus) {
				t.Fatalf("err = %v, want ErrStatus", err)
			}
			if got != tt.want {
				t.Fatalf("text = %q, want %q", got, tt.want)
			}
			if fake.path != "/inference" || fake.filename != "clip.m4a" || fake.format != "json" || fake.audio != "fake audio" {
				t.Fatalf("request: %+v", fake)
			}
		})
	}
}

func TestTranscribeUnreachable(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	c := Client{URL: url, Timeout: 5 * time.Second}
	if _, err := c.Transcribe(context.Background(), "clip", "audio/webm", []byte("x")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestTranscribeDoesNotFollowRedirects(t *testing.T) {
	elsewhere := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		elsewhere++
		_, _ = io.WriteString(w, `{"text":"leaked"}`) // the test fails on the call count, not this write
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/inference", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	c := Client{URL: redirect.URL}
	if _, err := c.Transcribe(context.Background(), "clip", "audio/webm", []byte("x")); !errors.Is(err, ErrStatus) {
		t.Fatalf("err = %v, want ErrStatus for the redirect", err)
	}
	if elsewhere != 0 {
		t.Fatalf("audio followed a redirect %d times", elsewhere)
	}
}

func TestExtension(t *testing.T) {
	tests := map[string]string{
		"audio/webm;codecs=opus": ".webm",
		"audio/mp4":              ".m4a",
		"audio/x-m4a":            ".m4a",
		"audio/wav":              ".wav",
		"audio/x-wav":            ".wav",
		"audio/mpeg":             ".mp3",
		"audio/ogg;codecs=opus":  ".ogg",
		"audio/flac":             ".flac",
		"":                       ".webm",
	}
	for mimeType, want := range tests {
		if got := Extension(mimeType); got != want {
			t.Errorf("Extension(%q) = %q, want %q", mimeType, got, want)
		}
	}
}
