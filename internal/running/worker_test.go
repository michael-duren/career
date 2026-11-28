package running

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/database"
)

// openTestStore opens a migrated store in a fresh schema that is dropped when the test ends.
func openTestStore(t *testing.T) *database.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to disposable PostgreSQL")
	}
	base, err := database.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { base.Close() })
	schema := "running_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = base.DB.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, dropErr := base.DB.Exec("DROP SCHEMA " + schema + " CASCADE"); dropErr != nil {
			t.Error(dropErr)
		}
	})
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	s, err := database.Open(url + sep + "search_path=" + schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWorkerFakeWhisper(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	status := http.StatusServiceUnavailable
	calls := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/inference" {
			t.Error(r.URL.Path)
		}
		if parseErr := r.ParseMultipartForm(1 << 20); parseErr != nil {
			t.Error(parseErr)
		}
		defer func() {
			if removeErr := r.MultipartForm.RemoveAll(); removeErr != nil {
				t.Error(removeErr)
			}
		}()
		f, _, fileErr := r.FormFile("file")
		if fileErr != nil {
			t.Error(fileErr)
		} else {
			f.Close()
		}
		w.WriteHeader(status)
		if status == http.StatusOK {
			if _, writeErr := w.Write([]byte(`{"text":"hello from local whisper"}`)); writeErr != nil {
				t.Error(writeErr)
			}
		}
	}))
	defer fake.Close()
	c, err := s.AddRunningClip(ctx, database.RunningClip{ID: uuid.NewString(), RecordedAt: time.Now(), DurationMs: 60000, MIME: "audio/mp4", Audio: []byte("fake audio")})
	if err != nil {
		t.Fatal(err)
	}
	worker := Worker{Store: s, URL: fake.URL, Model: "ggml-base.en"}
	if err = worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	clips, _ := s.RunningClips(ctx, c.NoteID)
	if clips[0].Status != "pending" || clips[0].Attempts != 0 {
		t.Fatal(clips)
	}
	status = http.StatusOK
	if _, err = s.DB.Exec("UPDATE running_note_clips SET next_attempt_at=now()"); err != nil {
		t.Fatal(err)
	}
	if err = worker.Step(ctx); err != nil {
		t.Fatal(err)
	}
	clips, _ = s.RunningClips(ctx, c.NoteID)
	if clips[0].Status != "done" || clips[0].Model != "ggml-base.en" || calls != 2 {
		t.Fatal(clips, calls)
	}
}
