package scheduler

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GoogleScopes are the OAuth scopes the scheduler asks Google for.
const GoogleScopes = "openid https://www.googleapis.com/auth/calendar.calendarlist.readonly https://www.googleapis.com/auth/calendar.events.freebusy https://www.googleapis.com/auth/calendar.app.created"

// ErrGoogleEventDeleted means the calendar event is gone and must be recreated under a new ID.
var ErrGoogleEventDeleted = errors.New("google event was deleted and needs a new identity")

// ErrGoogleReconnect means the Google authorization was revoked or expired.
var ErrGoogleReconnect = errors.New("google authorization expired; reconnect your account")

// Errors from Google calendar calls. UserMessage gives the text the UI shows for each.
var (
	errGoogleUnavailable     = errors.New("google calendar is unavailable; retry your saved draft")
	errGoogleAuthUnavailable = errors.New("google authorization is unavailable")
	errGoogleInvalidAuth     = errors.New("google returned an invalid authorization")
	errGoogleNoIdentity      = errors.New("google account identity is missing")
	errGoogleTooManyCals     = errors.New("google calendar list exceeds supported size")
	errGoogleNoCalendar      = errors.New("google did not return a destination calendar")
	errGoogleIncomplete      = errors.New("google availability is incomplete; check selected calendars and retry")
	errGoogleInvalidBusy     = errors.New("google returned invalid busy times")
)

// errTooManyBusyCalendars rejects a busy calendar selection over the limit;
// its text is already user-facing.
var errTooManyBusyCalendars = errors.New("select at most 50 busy calendars")

// Errors from sealing and opening stored Google credentials.
var (
	errSecretKeySize = errors.New("SCHEDULER_SECRET_KEY must be 32 bytes")
	errInvalidSealed = errors.New("invalid encrypted Google credentials")
)

// userMessages maps each Google error to the text the UI shows for it.
var userMessages = []struct {
	err  error
	text string
}{
	{ErrGoogleEventDeleted, "Google event was deleted and needs a new identity"},
	{ErrGoogleReconnect, "Google authorization expired; reconnect your account"},
	{errGoogleUnavailable, "Google Calendar is unavailable; retry your saved draft"},
	{errGoogleAuthUnavailable, "Google authorization is unavailable"},
	{errGoogleInvalidAuth, "Google returned an invalid authorization"},
	{errGoogleNoIdentity, "Google account identity is missing"},
	{errGoogleTooManyCals, "Google calendar list exceeds supported size"},
	{errGoogleNoCalendar, "Google did not return a destination calendar"},
	{errGoogleIncomplete, "Google availability is incomplete; check selected calendars and retry"},
	{errGoogleInvalidBusy, "Google returned invalid busy times"},
}

// UserMessage returns the text to show the user for err. For each Google
// error that err matches with errors.Is, the error text is replaced by its
// user-facing text, keeping any context wrapped around it; any other error
// reads as err.Error().
func UserMessage(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, m := range userMessages {
		if errors.Is(err, m.err) {
			msg = strings.ReplaceAll(msg, m.err.Error(), m.text)
		}
	}
	return msg
}

// GoogleToken is an OAuth token response, with Expiry computed on receipt.
type GoogleToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresIn    int       `json:"expires_in"`
	Expiry       time.Time `json:"expiry"`
}

// GoogleClient calls the Google OAuth and Calendar APIs; empty URLs use the Google defaults.
type GoogleClient struct {
	HTTP                           *http.Client
	APIBase, TokenURL, UserInfoURL string
}

// GoogleCalendar is one entry of the calendar list.
type GoogleCalendar struct {
	ID       string `json:"id"`
	Summary  string `json:"summary"`
	Primary  bool   `json:"primary,omitempty"`
	Selected bool   `json:"selected"`
}

// GoogleInterval is a busy interval on one calendar.
type GoogleInterval struct {
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	CalendarID string    `json:"calendarId"`
}

// GoogleEventTime is an event start or end time.
type GoogleEventTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone,omitempty"`
}

// GoogleReminder is one event reminder override.
type GoogleReminder struct {
	Method  string `json:"method"`
	Minutes int    `json:"minutes"`
}

// GoogleReminders sets the reminders of an event.
type GoogleReminders struct {
	UseDefault bool             `json:"useDefault"`
	Overrides  []GoogleReminder `json:"overrides"`
}

// GoogleEvent is a calendar event the scheduler writes.
type GoogleEvent struct {
	ID                 string          `json:"id,omitempty"`
	Summary            string          `json:"summary"`
	Description        string          `json:"description"`
	Start              GoogleEventTime `json:"start"`
	End                GoogleEventTime `json:"end"`
	Reminders          GoogleReminders `json:"reminders"`
	ExtendedProperties struct {
		Private map[string]string `json:"private"`
	} `json:"extendedProperties"`
}
type googleError struct{ Status int }

func (e googleError) Error() string {
	return fmt.Sprintf("Google Calendar request failed (HTTP %d)", e.Status)
}

// Token exchanges or refreshes an OAuth token at the token endpoint.
func (c GoogleClient) Token(ctx context.Context, values url.Values) (GoogleToken, error) {
	endpoint := c.TokenURL
	if endpoint == "" {
		endpoint = "https://oauth2.googleapis.com/token"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return GoogleToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client().Do(req)
	if err != nil {
		return GoogleToken{}, errGoogleAuthUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
		return GoogleToken{}, ErrGoogleReconnect
	}
	if resp.StatusCode != http.StatusOK {
		return GoogleToken{}, googleError{resp.StatusCode}
	}
	var token GoogleToken
	if err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&token); err != nil {
		return token, err
	}
	if token.AccessToken == "" || token.ExpiresIn <= 0 {
		return token, errGoogleInvalidAuth
	}
	token.Expiry = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	return token, nil
}

// Account returns the stable subject ID of the Google account.
func (c GoogleClient) Account(ctx context.Context, token string) (string, error) {
	endpoint := c.UserInfoURL
	if endpoint == "" {
		endpoint = "https://openidconnect.googleapis.com/v1/userinfo"
	}
	var profile struct {
		Sub string `json:"sub"`
	}
	err := c.request(ctx, http.MethodGet, endpoint, token, nil, &profile)
	if err == nil && profile.Sub == "" {
		err = errGoogleNoIdentity
	}
	return profile.Sub, err
}

// Calendars lists every calendar on the account.
func (c GoogleClient) Calendars(ctx context.Context, token string) ([]GoogleCalendar, error) {
	result := []GoogleCalendar{}
	page := ""
	for {
		var response struct {
			Items []GoogleCalendar `json:"items"`
			Next  string           `json:"nextPageToken"`
		}
		err := c.request(ctx, http.MethodGet, c.api()+"/users/me/calendarList?maxResults=250&pageToken="+url.QueryEscape(page), token, nil, &response)
		if err != nil {
			return nil, err
		}
		result = append(result, response.Items...)
		page = response.Next
		if page == "" {
			return result, nil
		}
		if len(result) > 10000 {
			return nil, errGoogleTooManyCals
		}
	}
}

// CreateCalendar creates the calendar the scheduler writes events to and returns its ID.
func (c GoogleClient) CreateCalendar(ctx context.Context, token string) (string, error) {
	var response GoogleCalendar
	err := c.request(ctx, http.MethodPost, c.api()+"/calendars", token, map[string]string{"summary": "Career Weekly Scheduler", "description": "Managed by Career. Edit plans in the Weekly Scheduler; changes here are overwritten."}, &response)
	if err == nil && response.ID == "" {
		err = errGoogleNoCalendar
	}
	return response.ID, err
}

// FreeBusy returns busy intervals on the input calendars, skipping the output
// calendar. It fails if Google reports an error for any calendar.
func (c GoogleClient) FreeBusy(ctx context.Context, token string, inputs []string, output string, from, to time.Time) ([]GoogleInterval, error) {
	items := []map[string]string{}
	seen := map[string]bool{}
	for _, id := range inputs {
		if id != "" && id != output && !seen[id] {
			items = append(items, map[string]string{"id": id})
			seen[id] = true
		}
	}
	if len(items) > 50 {
		return nil, errTooManyBusyCalendars
	}
	result := []GoogleInterval{}
	if len(items) == 0 {
		return result, nil
	}
	var response struct {
		Calendars map[string]struct {
			Errors []json.RawMessage `json:"errors"`
			Busy   []struct {
				Start time.Time `json:"start"`
				End   time.Time `json:"end"`
			} `json:"busy"`
		} `json:"calendars"`
	}
	err := c.request(ctx, http.MethodPost, c.api()+"/freeBusy", token, map[string]any{"timeMin": from.Format(time.RFC3339), "timeMax": to.Format(time.RFC3339), "items": items}, &response)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		id := item["id"]
		entry, ok := response.Calendars[id]
		if !ok || len(entry.Errors) > 0 {
			return nil, errGoogleIncomplete
		}
		for _, b := range entry.Busy {
			if b.Start.IsZero() || !b.End.After(b.Start) {
				return nil, errGoogleInvalidBusy
			}
			result = append(result, GoogleInterval{b.Start, b.End, id})
		}
	}
	return result, nil
}

// GoogleEventID derives a stable event ID from the account and session, so retries never duplicate events.
func GoogleEventID(account, session string) string {
	hash := sha256.Sum256([]byte(account + "\x00" + session))
	return "career" + hex.EncodeToString(hash[:])
}

// UpsertEvent writes the event under its stable ID, creating it if missing.
// It returns ErrGoogleEventDeleted when Google keeps the ID for a deleted event.
func (c GoogleClient) UpsertEvent(ctx context.Context, token, calendar string, event GoogleEvent) error {
	endpoint := c.api() + "/calendars/" + url.PathEscape(calendar) + "/events"
	err := c.request(ctx, http.MethodPut, endpoint+"/"+url.PathEscape(event.ID), token, event, nil)
	var apierr googleError
	if errors.As(err, &apierr) && (apierr.Status == http.StatusNotFound || apierr.Status == http.StatusGone) {
		err = c.request(ctx, http.MethodPost, endpoint, token, event, nil)
		if errors.As(err, &apierr) && apierr.Status == http.StatusConflict {
			err = c.request(ctx, http.MethodPut, endpoint+"/"+url.PathEscape(event.ID), token, event, nil)
			if errors.As(err, &apierr) && (apierr.Status == http.StatusNotFound || apierr.Status == http.StatusGone) {
				return ErrGoogleEventDeleted
			}
		}
	}
	return err
}

// DeleteEvent deletes the event; an already missing event is not an error.
func (c GoogleClient) DeleteEvent(ctx context.Context, token, calendar, id string) error {
	err := c.request(ctx, http.MethodDelete, c.api()+"/calendars/"+url.PathEscape(calendar)+"/events/"+url.PathEscape(id), token, nil, nil)
	var apierr googleError
	if errors.As(err, &apierr) && (apierr.Status == http.StatusNotFound || apierr.Status == http.StatusGone) {
		return nil
	}
	return err
}
func (c GoogleClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}
func (c GoogleClient) api() string {
	if c.APIBase != "" {
		return c.APIBase
	}
	return "https://www.googleapis.com/calendar/v3"
}
func (c GoogleClient) request(ctx context.Context, method, target, token string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client().Do(req)
	if err != nil {
		return errGoogleUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrGoogleReconnect
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return googleError{resp.StatusCode}
	}
	if out == nil {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 2<<20))
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}
func googleCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errSecretKeySize
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SealGoogleSecret encrypts Google credentials with AES-GCM under key.
func SealGoogleSecret(key, plain []byte) ([]byte, error) {
	a, err := googleCipher(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, plain, []byte("career-scheduler-google-v1")), nil
}

// OpenGoogleSecret decrypts credentials sealed by SealGoogleSecret.
func OpenGoogleSecret(key, sealed []byte) ([]byte, error) {
	a, err := googleCipher(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < a.NonceSize()+a.Overhead() {
		return nil, errInvalidSealed
	}
	return a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], []byte("career-scheduler-google-v1"))
}
