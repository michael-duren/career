package leetgrinder

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Settings defaults and limits.
const (
	// DefaultTimezone is the zone for a new install.
	DefaultTimezone = "America/Chicago"
	// DefaultNtfyURL is the public ntfy server.
	DefaultNtfyURL = "https://ntfy.sh"
	// ReviewSlotMinutes is the time an unassisted solve may take to rate Easy.
	ReviewSlotMinutes = 25
	// MaxGoal caps each daily target.
	MaxGoal = 10
)

// NotificationPref configures one notification kind. Unused fields stay zero.
type NotificationPref struct {
	Enabled   bool   `json:"enabled"`
	Time      string `json:"time,omitempty"`
	Threshold int    `json:"threshold,omitempty"`
	Priority  string `json:"priority,omitempty"`
}

// Settings is the singleton Leetgrinder settings row. The ntfy token is only
// ever held encrypted here; see SecretBox.
type Settings struct {
	Timezone string
	// Goal is the daily target: new problems and reviews.
	Goal                DailyGoal
	NtfyURL             string
	NtfyTopic           string
	NtfyTokenCiphertext []byte
	Notifications       map[string]NotificationPref
	// AnalysisEnabled turns LLM complexity analysis on or off. It defaults
	// to on; analysis also needs ANTHROPIC_API_KEY.
	AnalysisEnabled bool
	// NewFromTodos picks each day's new problems from the oldest todos still
	// to do. It defaults to off; todos and the goal work without it.
	NewFromTodos bool
	// SpotCheckRate is the share of recalled quick reviews, in percent from
	// 0 to MaxSpotCheckRate, picked for a full re-solve at their next
	// review. Failing spot checks raise it for a while (see SpotChecks).
	SpotCheckRate int
	Revision      string
}

// DefaultSettings are the settings before the learner changes any.
func DefaultSettings() Settings {
	return Settings{Timezone: DefaultTimezone, Goal: DefaultGoal, NtfyURL: DefaultNtfyURL, Notifications: map[string]NotificationPref{}, AnalysisEnabled: true, SpotCheckRate: DefaultSpotCheckRate}
}

// LoadTimezone accepts IANA names only; "Local" would depend on the host.
func LoadTimezone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || strings.EqualFold(name, "local") {
		return nil, errTimezone
	}
	return time.LoadLocation(name)
}

// Location falls back to the default zone if the stored name stopped loading.
func (s Settings) Location() *time.Location {
	if loc, err := LoadTimezone(s.Timezone); err == nil {
		return loc
	}
	loc, _ := time.LoadLocation(DefaultTimezone)
	return loc
}

// TokenSet reports whether an ntfy token is stored.
func (s Settings) TokenSet() bool { return len(s.NtfyTokenCiphertext) > 0 }

var ntfyTopic = regexp.MustCompile(`^[A-Za-z0-9_-]{0,64}$`)

// Errors for invalid settings.
var (
	errTimezone      = errors.New("choose an IANA time zone such as America/Chicago")
	errSpotCheckRate = errors.New("spot-check rate must be 0 to 25%")
	errNtfyURL       = errors.New("ntfy server must be an absolute http(s) URL")
	errNtfyTopic     = errors.New("ntfy topic may use up to 64 letters, digits, - and _")
)

// Validate checks every setting; its errors are shown on the settings page.
func (s Settings) Validate() error {
	if _, err := LoadTimezone(s.Timezone); err != nil {
		return fmt.Errorf("time zone: %w", err)
	}
	if err := s.Goal.Validate(); err != nil {
		return err
	}
	if s.SpotCheckRate < 0 || s.SpotCheckRate > MaxSpotCheckRate {
		return errSpotCheckRate
	}
	if u, err := url.Parse(s.NtfyURL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errNtfyURL
	}
	if !ntfyTopic.MatchString(s.NtfyTopic) {
		return errNtfyTopic
	}
	return validNotificationPrefs(s.Notifications)
}

// zone is the name of the zone Location loads.
func (s Settings) zone() string {
	if _, err := LoadTimezone(s.Timezone); err == nil {
		return s.Timezone
	}
	return DefaultTimezone
}
