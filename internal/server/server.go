// Package server serves the career app: the JSON API, the MCP endpoint, the
// server-rendered Leetgrinder pages and the static frontend.
package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/michael-duren/career-strategy/internal/config"
	"github.com/michael-duren/career-strategy/internal/database"
	"github.com/michael-duren/career-strategy/internal/scheduler"
)

type attempt struct {
	count int
	until time.Time
}

// Server holds the dependencies shared by every HTTP handler.
type Server struct {
	db       *database.Store
	config   config.Config
	mu       sync.Mutex
	attempts map[string]attempt
	// now overrides the clock in tests.
	now func() time.Time
	// rand overrides the spot-check draw in [0, 1) in tests.
	rand func() float64
	// ntfyClient sends Leetgrinder test notifications; nil uses the default.
	ntfyClient            *http.Client
	schedulerGoogleClient *scheduler.GoogleClient
	// schedulerTick overrides the scheduler worker's tick in tests.
	schedulerTick func(context.Context, time.Time) error
	// logos caches company logo masks; logoUpstream and logoClient override
	// the favicon service in tests.
	logos        logoCache
	logoUpstream string
	logoClient   *http.Client
}

// NewServer returns an http.Server that serves the app with configuration c and store db.
func NewServer(c config.Config, db *database.Store) *http.Server {
	s := &Server{db: db, config: c, attempts: map[string]attempt{}}
	return &http.Server{Addr: c.ListenAddr, Handler: s.RegisterRoutes(), IdleTimeout: time.Minute, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 3 * time.Minute, MaxHeaderBytes: 32 << 10}
}
