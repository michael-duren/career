package database

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/linkedin"
)

// ConnectionImport counts what ImportConnections did.
type ConnectionImport struct {
	Parsed          int `json:"parsed"`
	Created         int `json:"created"`
	Updated         int `json:"updated"`
	Unchanged       int `json:"unchanged"`
	Skipped         int `json:"skipped"`
	Linked          int `json:"linked"`
	MessagesMatched int `json:"messagesMatched"`
}

// clip truncates s to limit UTF-16 code units, matching Validate's length rules.
func clip(s string, limit int) string {
	s = strings.TrimSpace(s)
	units := 0
	for i, r := range s {
		if units += utf16.RuneLen(r); units > limit {
			return s[:i]
		}
	}
	return s
}

type existingConnection struct {
	id, name, role, companyName, email           string
	url, companySlug, connectedOn, lastContacted sql.NullString
}

// ImportConnections upserts LinkedIn connections by profile URL. LinkedIn owns
// name, role, company, email and connection date; notes, tags, cadence, the
// queue flag, the catch-up stage and any snooze stay as the user left them.
// The company link is only recomputed when the LinkedIn company name changes,
// so manual links and deliberate unlinks survive re-imports. People imported
// before their company was tracked are linked when that company is saved (see
// linkUnlinkedConnections).
func (s *Store) ImportConnections(ctx context.Context, rows []linkedin.Connection, lastMessages map[string]string) (ConnectionImport, error) {
	summary := ConnectionImport{Parsed: len(rows)}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return summary, err
	}
	defer rollback(tx)
	// Serialize imports so concurrent uploads cannot race on the URL index.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724193603)"); err != nil {
		return summary, err
	}
	// Hold off interactive saves until commit; updates below are based on this snapshot.
	if _, err = tx.ExecContext(ctx, "LOCK TABLE connections IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return summary, err
	}
	matcher, err := companyMatcher(ctx, tx)
	if err != nil {
		return summary, err
	}
	existing, withoutURL, err := existingConnections(ctx, tx)
	if err != nil {
		return summary, err
	}
	ci := &connectionImporter{summary: &summary, matcher: matcher, existing: existing, withoutURL: withoutURL, seen: map[string]bool{}, lastMessages: lastMessages}
	for _, row := range rows {
		if err = ci.row(ctx, tx, row); err != nil {
			return summary, err
		}
	}
	// Message history also refreshes people who were not in this Connections.csv.
	for key, old := range existing {
		if ci.seen[key] {
			continue
		}
		if message, ok := lastMessages[key]; ok && validDate(message) && message > old.lastContacted.String {
			summary.MessagesMatched++
			next := *old
			next.lastContacted = sql.NullString{String: message, Valid: true}
			if err = updateImported(ctx, tx, &next); err != nil {
				return summary, err
			}
			summary.Updated++
		}
	}
	if summary.Created+summary.Updated > 0 {
		if err = bump(ctx, tx, kindConnection); err != nil {
			return summary, err
		}
	}
	return summary, tx.Commit()
}

// existingConnections reads every connection, keyed by lowercased canonical
// URL, and those without a URL by lowercased name. People added by hand or
// migrated from company contacts may lack a URL; they are matched by name so
// an import does not duplicate them.
func existingConnections(ctx context.Context, tx *sql.Tx) (map[string]*existingConnection, map[string][]*existingConnection, error) {
	existing := map[string]*existingConnection{}
	withoutURL := map[string][]*existingConnection{}
	rows, err := tx.QueryContext(ctx, "SELECT id::text,url,name,role,company_name,email,company_slug,to_char(connected_on,'YYYY-MM-DD'),to_char(last_contacted_on,'YYYY-MM-DD') FROM connections")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		c := &existingConnection{}
		if err = rows.Scan(&c.id, &c.url, &c.name, &c.role, &c.companyName, &c.email, &c.companySlug, &c.connectedOn, &c.lastContacted); err != nil {
			return nil, nil, err
		}
		if c.url.Valid {
			// Manually entered URLs may use another LinkedIn spelling.
			existing[strings.ToLower(linkedin.CanonicalURL(c.url.String))] = c
		} else {
			key := strings.ToLower(c.name)
			withoutURL[key] = append(withoutURL[key], c)
		}
	}
	return existing, withoutURL, rows.Err()
}

// connectionImporter holds the state of one ImportConnections run.
type connectionImporter struct {
	summary      *ConnectionImport
	matcher      *linkedin.Matcher
	existing     map[string]*existingConnection
	withoutURL   map[string][]*existingConnection
	seen         map[string]bool
	lastMessages map[string]string
}

// importedConnection is one cleaned Connections.csv row.
type importedConnection struct {
	url, name, role, company, email, match string
	connectedOn, lastContacted             sql.NullString
}

// row creates, updates or skips the connection of one Connections.csv row.
func (ci *connectionImporter) row(ctx context.Context, tx *sql.Tx, row linkedin.Connection) error {
	url := linkedin.CanonicalURL(row.URL)
	key := strings.ToLower(url)
	name, role, company := clip(row.Name, 200), clip(row.Role, 200), clip(row.Company, 200)
	if url == "" || name == "" || ci.seen[key] || size(url) > 2000 {
		ci.summary.Skipped++
		return nil
	}
	ci.seen[key] = true
	email := clip(row.Email, 254)
	if a, err := mail.ParseAddress(email); email != "" && (err != nil || a.Address != email) {
		email = ""
	}
	connectedOn := sql.NullString{String: row.ConnectedOn, Valid: validDate(row.ConnectedOn)}
	message, hasMessage := ci.lastMessages[key]
	if hasMessage {
		ci.summary.MessagesMatched++
	}
	in := importedConnection{url: url, name: name, role: role, company: company, email: email, connectedOn: connectedOn,
		lastContacted: sql.NullString{String: message, Valid: hasMessage && validDate(message)}, match: ci.matcher.Match(company)}
	old := ci.existing[key]
	if old == nil {
		old = adoptWithoutURL(ci.withoutURL, name, company, in.match)
	}
	if old == nil {
		return ci.create(ctx, tx, in)
	}
	next := mergeImported(old, in)
	if next.companySlug.Valid {
		ci.summary.Linked++
	}
	if next == *old {
		ci.summary.Unchanged++
		return nil
	}
	if err := updateImported(ctx, tx, &next); err != nil {
		return err
	}
	ci.summary.Updated++
	return nil
}

func (ci *connectionImporter) create(ctx context.Context, tx *sql.Tx, in importedConnection) error {
	slug := sql.NullString{String: in.match}
	slug.Valid = slug.String != ""
	if slug.Valid {
		ci.summary.Linked++
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO connections(id,name,role,company_name,company_slug,email,url,connected_on,last_contacted_on,queued,notes,tags,revision,position,updated_at)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,false,'','{}',$10,nextval('entity_position'),now())`,
		uuid.NewString(), in.name, in.role, in.company, slug, in.email, in.url, in.connectedOn, in.lastContacted, uuid.NewString()); err != nil {
		return dbError(err)
	}
	ci.summary.Created++
	return nil
}

// mergeImported applies the fields LinkedIn owns from in to a copy of old.
func mergeImported(old *existingConnection, in importedConnection) existingConnection {
	next := *old
	next.name, next.role = in.name, in.role
	if !old.url.Valid {
		next.url = sql.NullString{String: in.url, Valid: true}
	}
	if in.company != old.companyName {
		next.companyName = in.company
		next.companySlug = sql.NullString{String: in.match, Valid: in.match != ""}
	}
	if in.email != "" {
		next.email = in.email
	}
	if in.connectedOn.Valid {
		next.connectedOn = in.connectedOn
	}
	if in.lastContacted.Valid && in.lastContacted.String > old.lastContacted.String {
		next.lastContacted = in.lastContacted
	}
	return next
}

// adoptWithoutURL returns the single URL-less connection with this name at the
// same company, removing it so no other row adopts it.
func adoptWithoutURL(withoutURL map[string][]*existingConnection, name, company, match string) *existingConnection {
	key := strings.ToLower(name)
	found := -1
	for i, c := range withoutURL[key] {
		if strings.EqualFold(c.companyName, company) || (match != "" && c.companySlug.String == match) {
			if found >= 0 {
				return nil
			}
			found = i
		}
	}
	if found < 0 {
		return nil
	}
	c := withoutURL[key][found]
	withoutURL[key] = append(withoutURL[key][:found], withoutURL[key][found+1:]...)
	return c
}

// trackedCompanies returns every tracked company's slug and title.
func trackedCompanies(ctx context.Context, q queryer) ([]linkedin.Company, error) {
	companies := []linkedin.Company{}
	rows, err := q.QueryContext(ctx, "SELECT slug,title FROM companies ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c linkedin.Company
		if err = rows.Scan(&c.Slug, &c.Title); err != nil {
			return nil, err
		}
		companies = append(companies, c)
	}
	return companies, rows.Err()
}

// companyMatcher matches LinkedIn company names against every tracked company.
func companyMatcher(ctx context.Context, q queryer) (*linkedin.Matcher, error) {
	companies, err := trackedCompanies(ctx, q)
	return linkedin.NewMatcher(companies), err
}

// linkUnlinkedConnections links unlinked connections to whichever of the given
// companies their company name best matches, and returns how many it linked.
// Call it in the transaction that creates or renames those companies. It makes
// one read of companies, one plain read of unlinked connections and one batched
// update. The update only touches rows that are still unlinked and still have
// the name that was read, so it takes no row locks up front and cannot deadlock
// with ImportConnections' table lock.
func linkUnlinkedConnections(ctx context.Context, tx *sql.Tx, slugs []string) (int64, error) {
	if len(slugs) == 0 {
		return 0, nil
	}
	matcher, err := companyMatcher(ctx, tx)
	if err != nil {
		return 0, err
	}
	targets := map[string]bool{}
	for _, slug := range slugs {
		if slug != "" {
			targets[slug] = true
		}
	}
	ids, names, matches, err := unlinkedMatches(ctx, tx, matcher, targets)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	r, err := tx.ExecContext(ctx, `UPDATE connections c SET company_slug=v.slug,revision=gen_random_uuid()::text,updated_at=now()
		FROM unnest($1::uuid[],$2::text[],$3::text[]) AS v(id,name,slug)
		WHERE c.id=v.id AND c.company_name=v.name AND c.company_slug IS NULL`, ids, names, matches)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// unlinkedMatches returns the IDs, company names and target slugs of unlinked
// connections whose company name best matches one of targets.
func unlinkedMatches(ctx context.Context, tx *sql.Tx, matcher *linkedin.Matcher, targets map[string]bool) ([]string, []string, []string, error) {
	var ids, names, matches []string
	rows, err := tx.QueryContext(ctx, "SELECT id::text,company_name FROM connections WHERE company_slug IS NULL AND company_name<>''")
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err = rows.Scan(&id, &name); err != nil {
			return nil, nil, nil, err
		}
		// Use the best match across all companies so a more specific tracked
		// company keeps its people.
		if match := matcher.Match(name); match != "" && targets[match] {
			ids, names, matches = append(ids, id), append(names, name), append(matches, match)
		}
	}
	return ids, names, matches, rows.Err()
}

func updateImported(ctx context.Context, tx *sql.Tx, c *existingConnection) error {
	_, err := tx.ExecContext(ctx, `UPDATE connections SET name=$2,role=$3,company_name=$4,company_slug=$5,email=$6,connected_on=$7,last_contacted_on=$8,url=$9,revision=$10,updated_at=now() WHERE id=$1`,
		c.id, c.name, c.role, c.companyName, c.companySlug, c.email, c.connectedOn, c.lastContacted, c.url, uuid.NewString())
	return err
}

// ConnectionPhoto is a stored connection photo.
type ConnectionPhoto struct {
	MIME, Revision string
	Data           []byte
}

// SetConnectionPhoto stores or replaces a photo and returns its revision.
func (s *Store) SetConnectionPhoto(ctx context.Context, id, mime string, data []byte) (string, error) {
	if !ValidID(kindConnection, id) {
		return "", ErrInvalid
	}
	rev := uuid.NewString()
	r, err := s.DB.ExecContext(ctx, `INSERT INTO connection_photos(connection_id,mime_type,photo,revision) SELECT id,$2,$3,$4 FROM connections WHERE id=$1
		ON CONFLICT(connection_id) DO UPDATE SET mime_type=EXCLUDED.mime_type,photo=EXCLUDED.photo,revision=EXCLUDED.revision`, id, mime, data, rev)
	if err != nil {
		return "", err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return "", ErrNotFound
	}
	return rev, nil
}

// ConnectionPhoto returns the photo of connection id.
func (s *Store) ConnectionPhoto(ctx context.Context, id string) (ConnectionPhoto, error) {
	var p ConnectionPhoto
	if !ValidID(kindConnection, id) {
		return p, ErrInvalid
	}
	err := s.DB.QueryRowContext(ctx, "SELECT mime_type,photo,revision FROM connection_photos WHERE connection_id=$1", id).Scan(&p.MIME, &p.Data, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// DeleteConnectionPhoto removes the photo of connection id, if any.
func (s *Store) DeleteConnectionPhoto(ctx context.Context, id string) error {
	if !ValidID(kindConnection, id) {
		return ErrInvalid
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM connection_photos WHERE connection_id=$1", id)
	return err
}
