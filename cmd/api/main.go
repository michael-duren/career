// Command api runs the career server and its maintenance commands: serve,
// migrate, check-db, seed, import, export, rebuild-projections and hash-password.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	_ "github.com/joho/godotenv/autoload"
	otelapi "go.opentelemetry.io/otel"
	"golang.org/x/crypto/bcrypt"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/leetgrinder/analysis"
	"github.com/michael-duren/career-strategy/internal/leetgrinder/leetcode"
	"github.com/michael-duren/career-strategy/internal/leetgrinder/notify"
	"github.com/michael-duren/career-strategy/internal/napkin/grader"
	"github.com/michael-duren/career-strategy/internal/otel"
	"github.com/michael-duren/career-strategy/internal/running"
	"github.com/michael-duren/career-strategy/internal/server"
)

// Errors for bad command input.
var (
	errPasswordTooLong = errors.New("bcrypt password must be at most 72 bytes (use printf without newline)")
	errImportFlags     = errors.New("--file and --source-store required")
	errArchiveTooLarge = errors.New("archive exceeds 256 MiB import limit")
	errUnknownCommand  = errors.New("unknown command")
)

// maxArchive is the largest workspace archive import accepts.
const maxArchive = 256 << 20

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if command == "hash-password" {
		return hashPassword()
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	db, err := database.Open(c.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	switch command {
	case "migrate":
		return db.Migrate(ctx)
	case "check-db":
		if err = db.CheckSchema(ctx); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "PostgreSQL is ready; schema version", database.SchemaVersion)
		return nil
	case "rebuild-projections":
		return db.Rebuild(ctx)
	case "export":
		return db.Export(ctx, os.Stdout)
	case "import", "seed":
		return importArchive(ctx, db, command)
	case "serve":
		return serve(ctx, c, db)
	default:
		return fmt.Errorf("%w %q: serve, migrate, check-db, seed, import, export, rebuild-projections, hash-password", errUnknownCommand, command)
	}
}

// hashPassword prints the bcrypt hash of the password read from stdin.
func hashPassword() error {
	password, err := io.ReadAll(io.LimitReader(os.Stdin, 73))
	if err != nil {
		return err
	}
	if len(password) > 72 {
		return errPasswordTooLong
	}
	hash, err := bcrypt.GenerateFromPassword(password, bcrypt.DefaultCost)
	if err == nil {
		fmt.Fprintln(os.Stdout, string(hash))
	}
	return err
}

// importArchive copies a workspace archive into .migration-private and imports it.
func importArchive(ctx context.Context, db *database.Store, command string) error {
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	path := f.String("file", "", "version 2 workspace JSON")
	dry := f.Bool("dry-run", false, "validate and roll back")
	store := f.String("source-store", "", "source identity (required)")
	key := f.String("source-key", "content", "source key")
	revision := f.String("source-revision", "", "source ETag")
	if err := f.Parse(os.Args[2:]); err != nil {
		return err
	}
	if *path == "" || *store == "" {
		return errImportFlags
	}
	file, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > maxArchive {
		return errArchiveTooLarge
	}
	dir := ".migration-private/archives"
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err = os.Chmod(".migration-private", 0700); err != nil {
		return err
	}
	archive, err := os.CreateTemp(dir, "source-*.json")
	if err != nil {
		return err
	}
	defer archive.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(archive, h), io.LimitReader(file, maxArchive+1))
	if err != nil {
		return err
	}
	if n > maxArchive {
		return errArchiveTooLarge
	}
	if err = archive.Sync(); err != nil {
		return err
	}
	if _, err = archive.Seek(0, 0); err != nil {
		return err
	}
	absolute, _ := filepath.Abs(archive.Name())
	counts, err := db.Import(ctx, archive, database.Source{Store: *store, Key: *key, Revision: *revision, Checksum: hex.EncodeToString(h.Sum(nil)), Archive: absolute}, *dry)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "dry_run=%v counts=%v archive=%s\n", *dry, counts, absolute)
	return nil
}

// serve starts the workers and the HTTP server and runs until ctx is done
// or the server fails.
func serve(ctx context.Context, c config.Config, db *database.Store) error {
	// Readiness owns database/schema availability. Keep the process alive
	// during database outages, including when a pod starts during one.
	if c.PasswordHash != "" {
		if _, err := bcrypt.Cost([]byte(c.PasswordHash)); err != nil {
			return fmt.Errorf("invalid AUTH_PASSWORD_HASH: %w", err)
		}
	}
	if err := checkLeetgrinderSecret(ctx, c, db); err != nil {
		return err
	}
	shutdownOtel, err := otel.Setup(ctx, otel.Options{Endpoint: c.OTelEndpoint, ServiceName: c.OTelServiceName, ExportInterval: c.OTelExportInterval})
	if err != nil {
		return fmt.Errorf("setup opentelemetry: %w", err)
	}
	defer func() {
		flush, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if shutdownErr := shutdownOtel(flush); shutdownErr != nil {
			log.Printf("shutdown opentelemetry: %v", shutdownErr)
		}
	}()
	dbMetrics, err := db.RegisterMetrics(otelapi.GetMeterProvider())
	if err != nil {
		return fmt.Errorf("register database metrics: %w", err)
	}
	defer func() {
		// The process is exiting, so the meter provider goes away either way.
		_ = dbMetrics.Unregister()
	}()
	napkinGrader := startWorkers(ctx, c, db)
	srv := server.NewServer(c, db, napkinGrader)
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	log.Printf("Go API listening at %s", c.ListenAddr)
	select {
	case err = <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if err = srv.Shutdown(shutdown); err != nil {
			return err
		}
		err = <-done
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	return nil
}

// checkLeetgrinderSecret refuses to serve without a key when an encrypted
// ntfy token is stored. The database may be down at startup; readiness
// reports that, so a failed check is only logged.
func checkLeetgrinderSecret(ctx context.Context, c config.Config, db *database.Store) error {
	if len(c.LeetgrinderSecretKey) != 0 {
		return nil
	}
	check, stop := context.WithTimeout(ctx, time.Second)
	stored, err := db.LeetgrinderNtfyTokenStored(check)
	stop()
	if err != nil {
		log.Printf("leetgrinder: could not check for a stored ntfy token: %v", err)
		return nil
	}
	return c.RequireLeetgrinderSecret(stored)
}

// startWorkers starts the background workers as goroutines that stop when ctx is done. It
// returns the Napkin grading worker, which the server wakes after each design answer.
func startWorkers(ctx context.Context, c config.Config, db *database.Store) *grader.Worker {
	if c.RunningTranscribeEnabled {
		worker := &running.Worker{Store: db, URL: c.WhisperURL, Model: c.WhisperModel}
		go worker.Run(ctx)
	}
	notifier := &notify.Worker{Store: db, SecretKey: c.LeetgrinderSecretKey, Origin: c.PublicOrigin}
	go notifier.Run(ctx)
	analyser := &analysis.Worker{Store: db, Key: c.AnthropicAPIKey.Reveal(), Model: c.AnalysisModel, DailyLimit: c.AnalysisDailyLimit}
	go analyser.Run(ctx)
	napkinGrader := &grader.Worker{Store: db, Key: c.AnthropicAPIKey.Reveal(), Model: c.NapkinGraderModel, DailyLimit: c.NapkinGradingDailyLimit}
	go napkinGrader.Run(ctx)
	fetcher := &leetcode.Worker{Store: db, Client: &leetcode.Client{}}
	go fetcher.Run(ctx)
	go server.RunScheduler(ctx, c, db)
	return napkinGrader
}
