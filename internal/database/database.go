// Package database stores the workspace in PostgreSQL: entries, their children
// and projections, the scheduler, connections and Leetgrinder.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	// Registers the "pgx" driver that Open uses.
	_ "github.com/jackc/pgx/v5/stdlib"
)

var errSchemaVersion = errors.New("run migrate")

// Service is the health and lifecycle surface of the database.
type Service interface {
	Health() map[string]string
	Close() error
}

// Store reads and writes the workspace through DB.
type Store struct{ DB *sql.DB }

// Open returns a Store backed by a pooled pgx connection to url.
func Open(url string) (*Store, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	return &Store{DB: db}, nil
}

// Close closes the connection pool.
func (s *Store) Close() error { return s.DB.Close() }

// Health reports "up" when the schema is current and "down" otherwise.
func (s *Store) Health() map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.CheckSchema(ctx); err != nil {
		return map[string]string{"status": "down"}
	}
	return map[string]string{"status": "up"}
}

// CheckSchema fails unless the database is reachable and at SchemaVersion.
func (s *Store) CheckSchema(ctx context.Context) error {
	var n int
	if err := s.DB.QueryRowContext(ctx, "SELECT COALESCE(max(version),0) FROM schema_migrations").Scan(&n); err != nil {
		return fmt.Errorf("database/schema unavailable: %w", err)
	}
	if n != SchemaVersion {
		return fmt.Errorf("schema version %d; %w (expected %d)", n, errSchemaVersion, SchemaVersion)
	}
	return nil
}

// rollback ends tx if it is still open. The error is dropped on purpose: after
// a commit it is always sql.ErrTxDone, and a failed rollback leaves nothing to undo.
func rollback(tx *sql.Tx) { _ = tx.Rollback() }
