// Package whisper transcribes audio through the configured local whisper.cpp server. It is the only
// place audio leaves the app, and it goes nowhere but WHISPER_URL: no browser speech API or
// third-party service is used.
package whisper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// DefaultTimeout bounds one transcription when the Client sets no Timeout.
const DefaultTimeout = 4 * time.Minute

// maxResponse caps the JSON read back from the server.
const maxResponse = 250000

var (
	// ErrStatus reports a non-200 response from the whisper server.
	ErrStatus = errors.New("whisper status")
	// ErrUnavailable marks a failure of the server rather than of the audio: it could not be reached,
	// or it answered 5xx. Retrying later may work.
	ErrUnavailable = errors.New("whisper unavailable")
)

// Client sends audio to a whisper.cpp server's /inference endpoint.
type Client struct {
	// URL is the server's base URL, such as http://whisper:8080.
	URL string
	// HTTP sends the request; nil uses a client that never follows redirects.
	HTTP *http.Client
	// Timeout bounds the whole request; zero uses DefaultTimeout.
	Timeout time.Duration
}

// Transcribe sends audio of MIME type mimeType as the multipart field "file", named name plus an
// extension whisper's converter recognizes, and returns the trimmed transcript.
func (c *Client) Transcribe(ctx context.Context, name, mimeType string, audio []byte) (string, error) {
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	f, err := m.CreateFormFile("file", name+Extension(mimeType))
	if err != nil {
		return "", err
	}
	if _, err = f.Write(audio); err != nil {
		return "", err
	}
	if err = m.WriteField("response_format", "json"); err != nil {
		return "", err
	}
	if err = m.Close(); err != nil {
		return "", err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/inference", &b)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", m.FormDataContentType())
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	response, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 {
		return "", fmt.Errorf("%w %d: %w", ErrStatus, response.StatusCode, ErrUnavailable)
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w %d", ErrStatus, response.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, maxResponse)).Decode(&out); err != nil {
		return "", fmt.Errorf("whisper response: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}

// Extension is the file extension whisper's ffmpeg conversion expects for a browser audio MIME
// type; anything unknown is sent as WebM, what most browsers record.
func Extension(mimeType string) string {
	switch strings.TrimSpace(strings.Split(mimeType, ";")[0]) {
	case "audio/mp4", "audio/x-m4a":
		return ".m4a"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/mpeg":
		return ".mp3"
	case "audio/ogg":
		return ".ogg"
	case "audio/flac":
		return ".flac"
	default:
		return ".webm"
	}
}
