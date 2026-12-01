package server

import (
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/michael-duren/career-strategy/internal/whisper"
)

// Dictation limits (docs/napkin/spec.md, "Dictation"). The recorder stops at 3 minutes and 3 MiB; a
// 3-minute clip at the recorder's 24 kbps is under 600 KB, and 3 MiB leaves room for browsers that
// record AAC at 128 kbps. The body limit is what holds the line: the server cannot trust a duration
// the client reports.
const (
	napkinDictationMaxBytes = 3 << 20
	napkinDictationOverhead = 64 << 10
	// napkinDictationTimeout keeps transcription inside the server's 3-minute write timeout.
	napkinDictationTimeout = 2 * time.Minute
)

var (
	errDictationTooLarge = errors.New("dictation takes one clip of up to 3 minutes")
	errDictationNoAudio  = errors.New("send the recording as the audio field")
	errDictationEmpty    = errors.New("no audio was captured")
	errDictationType     = errors.New("the recording must be audio")
)

// napkinDictationStatus says whether dictation can be used: only when transcription is set up.
func (s *Server) napkinDictationStatus(w http.ResponseWriter, _ *http.Request) {
	respond(w, 200, map[string]bool{"enabled": s.config.RunningTranscribeEnabled})
}

// napkinDictation sends one recorded clip straight to the local whisper server and returns its
// transcript. The audio is held in memory for the request only: it is never written to disk or the
// database, and it goes nowhere but WHISPER_URL.
func (s *Server) napkinDictation(w http.ResponseWriter, r *http.Request) {
	if !s.mutation(w, r, "multipart/form-data") {
		return
	}
	if !s.config.RunningTranscribeEnabled {
		respondError(w, 503, "Dictation needs transcription set up")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, napkinDictationMaxBytes+napkinDictationOverhead)
	audio, mimeType, err := readDictationClip(r)
	switch {
	case errors.Is(err, errDictationTooLarge):
		respondError(w, 413, "Dictation takes one clip of up to 3 minutes")
		return
	case err != nil:
		respondError(w, 400, "Could not read the recording: "+err.Error())
		return
	}
	client := whisper.Client{URL: s.config.WhisperURL, Timeout: napkinDictationTimeout}
	text, err := client.Transcribe(r.Context(), "dictation", mimeType, audio)
	if errors.Is(err, whisper.ErrUnavailable) {
		log.Printf("napkin dictation: %v", err)
		respondError(w, 503, "The transcriber is not answering. Try again, or type your answer.")
		return
	}
	if err != nil {
		log.Printf("napkin dictation: %v", err)
		respondError(w, 502, "Transcription failed. Try again, or type your answer.")
		return
	}
	respond(w, 200, map[string]string{"text": text})
}

// readDictationClip streams the multipart body and returns the first "audio" part and its media
// type, read into memory up to the clip limit. Streaming keeps the audio off disk, where
// ParseMultipartForm would spill a large part.
func readDictationClip(r *http.Request) ([]byte, string, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, "", err
	}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, "", errDictationNoAudio
		}
		if err != nil {
			return nil, "", tooLarge(err)
		}
		if part.FormName() != "audio" {
			continue
		}
		mimeType, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil || !strings.HasPrefix(mimeType, "audio/") {
			return nil, "", errDictationType
		}
		audio, err := io.ReadAll(io.LimitReader(part, napkinDictationMaxBytes+1))
		if err != nil {
			return nil, "", tooLarge(err)
		}
		if len(audio) > napkinDictationMaxBytes {
			return nil, "", errDictationTooLarge
		}
		if len(audio) == 0 {
			return nil, "", errDictationEmpty
		}
		return audio, mimeType, nil
	}
}

// tooLarge turns a body over the request limit into errDictationTooLarge.
func tooLarge(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errDictationTooLarge
	}
	return err
}
