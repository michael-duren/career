package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/scheduler"
)

var (
	errWorkspaceNotEmpty   = errors.New("import requires an empty workspace")
	errWorkspaceObject     = errors.New("workspace object required")
	errDuplicateCollection = errors.New("duplicate collection/marker")
	errNotArray            = errors.New("must be an array")
	errTrailingJSON        = errors.New("unexpected trailing JSON")
	errMissing             = errors.New("missing")
)

// Source records where an imported archive came from.
type Source struct{ Store, Key, Revision, Checksum, Archive string }

// Import streams one entity at a time. The caller enforces a separate archive byte limit.
// Dry runs exercise SQL constraints and projections and always roll back.
func (s *Store) Import(ctx context.Context, r io.Reader, source Source, dry bool) (map[string]int, error) {
	counts := map[string]int{}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return counts, err
	}
	defer rollback(tx)
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724193602)"); err != nil {
		return counts, err
	}
	if err = lockGoals(ctx, tx); err != nil {
		return counts, err
	}
	// Exclude writers during the empty-workspace check and all inserts.
	if _, err = tx.ExecContext(ctx, "LOCK TABLE workspace_metadata,notes,documents,personal_journal_entries,journal_weeks,books,companies,goals,running_notes,connections IN EXCLUSIVE MODE"); err != nil {
		return counts, err
	}
	if err = checkEmptyWorkspace(ctx, tx); err != nil {
		return counts, err
	}
	d := json.NewDecoder(r)
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return counts, errWorkspaceObject
	}
	im := newImporter(d, counts)
	for d.More() {
		if err = im.field(ctx, tx); err != nil {
			return counts, err
		}
	}
	if err = im.end(); err != nil {
		return counts, err
	}
	for id, deps := range im.pending {
		if err = writeDependencies(ctx, tx, id, deps); err != nil {
			return counts, err
		}
	}
	if err = im.record(ctx, tx, source); err != nil {
		return counts, err
	}
	if im.schedule != nil {
		if err = restoreSchedule(ctx, tx, im.schedule); err != nil {
			return counts, err
		}
	}
	if dry {
		return counts, nil
	}
	return counts, tx.Commit()
}

func checkEmptyWorkspace(ctx context.Context, tx *sql.Tx) error {
	for _, table := range []string{"workspace_metadata", tableNotes, tableDocuments, "personal_journal_entries", "journal_weeks", tableBooks, tableCompanies, tableGoals, "running_notes", tableConnections} {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("%w (%s is populated)", errWorkspaceNotEmpty, table)
		}
	}
	return nil
}

// importer holds the state of one Import while it reads the archive's fields.
type importer struct {
	d            *json.Decoder
	counts       map[string]int
	pending      map[string][]any
	seen         map[string]bool
	markers      map[string]any
	byCollection map[string]string
	legacy       legacyContacts
	schedule     *scheduler.Document
}

func newImporter(d *json.Decoder, counts map[string]int) *importer {
	im := &importer{
		d:            d,
		counts:       counts,
		pending:      map[string][]any{},
		seen:         map[string]bool{},
		markers:      map[string]any{},
		byCollection: map[string]string{},
		legacy:       legacyContacts{urls: map[string]bool{}, ids: map[string]bool{}},
	}
	for k, m := range models {
		im.byCollection[m.Collection] = k
	}
	return im
}

// field reads one top-level field of the archive: a collection, the
// scheduler document or a version marker.
func (im *importer) field(ctx context.Context, tx *sql.Tx) error {
	token, err := im.d.Token()
	if err != nil {
		return err
	}
	// Inside an object the decoder returns every key as a string.
	key, _ := token.(string)
	if im.seen[key] {
		return fmt.Errorf("%w %s", errDuplicateCollection, key)
	}
	im.seen[key] = true
	if kind, ok := im.byCollection[key]; ok {
		return im.collection(ctx, tx, kind, key)
	}
	switch {
	case key == "scheduler":
		var value scheduler.Document
		if err = im.d.Decode(&value); err != nil {
			return err
		}
		if err = value.Validate(); err != nil {
			return err
		}
		im.schedule = &value
		return nil
	case allowed(key, "version|catalogVersion|journalsVersion"):
		var v any
		if err = im.d.Decode(&v); err != nil {
			return err
		}
		expected := map[string]float64{"version": 2, "catalogVersion": 1, "journalsVersion": 2}[key]
		if v != expected {
			return fmt.Errorf("%w %s: normalize an archived copy using legacy migration rules", errUnsupported, key)
		}
		im.markers[key] = v
		return nil
	default:
		return fmt.Errorf("%w workspace field %s", errUnsupported, key)
	}
}

func (im *importer) collection(ctx context.Context, tx *sql.Tx, kind, key string) error {
	token, err := im.d.Token()
	if err != nil || token != json.Delim('[') {
		return fmt.Errorf("%s %w", key, errNotArray)
	}
	for im.d.More() {
		if err = im.entry(ctx, tx, kind, key); err != nil {
			return err
		}
	}
	_, err = im.d.Token()
	return err
}

func (im *importer) entry(ctx context.Context, tx *sql.Tx, kind, key string) error {
	var e Entity
	if err := im.d.Decode(&e); err != nil {
		return err
	}
	goalDefaults(kind, e)

	if err := Validate(kind, e); err != nil {
		return fmt.Errorf("%s[%d]: %w", key, im.counts[key], err)
	}
	if kind == kindGoal {
		deps, _ := e["dependsOn"].([]any)
		im.pending[checkedString(e, "id")] = deps
	}
	contacts, _ := e["contacts"].([]any)
	delete(e, "contacts")
	if _, err := saveTx(ctx, tx, kind, e, nil, true); err != nil {
		return fmt.Errorf("%s[%d]: %w", key, im.counts[key], err)
	}
	for _, v := range contacts {
		// Validate checked that every contact is an object.
		contact, _ := v.(map[string]any)
		if err := im.legacy.save(ctx, tx, e, contact); err != nil {
			return fmt.Errorf("%s[%d] contact: %w", key, im.counts[key], err)
		}
		im.counts[tableConnections]++
	}
	im.counts[key]++
	return nil
}

// end reads the archive's closing brace and checks nothing follows it and
// every required field was present.
func (im *importer) end() error {
	if _, err := im.d.Token(); err != nil {
		return err
	}
	var trailing any
	if err := im.d.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errTrailingJSON
	}
	for _, key := range []string{"version", tableNotes, "weeks", tableBooks, tableCompanies, tableDocuments} {
		if !im.seen[key] {
			return fmt.Errorf("%w %s", errMissing, key)
		}
	}
	return nil
}

// record writes the workspace metadata and the import's provenance.
func (im *importer) record(ctx context.Context, tx *sql.Tx, source Source) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO workspace_metadata(id,version,catalog_version,journals_version,personal_journal_present,goals_present,change_sequence) VALUES(1,2,$1,$2,$3,$4,1)", im.markers["catalogVersion"], im.markers["journalsVersion"], im.seen["personalJournal"], im.seen[tableGoals]); err != nil {
		return err
	}
	var revision any
	if source.Revision != "" {
		revision = source.Revision
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO migration_imports(id,source_store,source_key,source_revision,source_checksum,archive_path,version,catalog_version,journals_version) VALUES($1,$2,$3,$4,$5,$6,2,$7,$8)", uuid.NewString(), source.Store, source.Key, revision, source.Checksum, source.Archive, im.markers["catalogVersion"], im.markers["journalsVersion"])
	return err
}

func restoreSchedule(ctx context.Context, tx *sql.Tx, schedule *scheduler.Document) error {
	importedAt := time.Now()
	schedule.Revision = uuid.NewString()
	schedule.Busy = nil
	// The reconcile watermark isn't exported with the document, so it
	// starts at import time rather than zero: a zero watermark would
	// disable the anti-fabrication guard in Generate for the very first
	// reconcile after restore, letting it invent history the export had
	// deliberately skipped. This trades backfilling the gap between
	// export and import for never fabricating time on restore.
	if err := schedulerSave(ctx, tx, *schedule, importedAt); err != nil {
		return err
	}
	return schedulerReconcileTx(ctx, tx, importedAt)
}

type writeFunc func(s string) error

// Export writes the whole workspace as one JSON archive that Import accepts,
// from a single repeatable-read snapshot.
func (s *Store) Export(ctx context.Context, w io.Writer) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer rollback(tx)
	var version int
	var catalog, journals sql.NullInt64
	var personal, goals bool
	var sequence int64
	err = tx.QueryRowContext(ctx, "SELECT version,catalog_version,journals_version,personal_journal_present,goals_present,change_sequence FROM workspace_metadata WHERE id=1").Scan(&version, &catalog, &journals, &personal, &goals, &sequence)
	if err != nil {
		return err
	}
	write := func(s string) error { _, e := io.WriteString(w, s); return e }
	if err = write(fmt.Sprintf(`{"version":%d`, version)); err != nil {
		return err
	}
	if catalog.Valid {
		if err = write(fmt.Sprintf(`,"catalogVersion":%d`, catalog.Int64)); err != nil {
			return err
		}
	}
	if journals.Valid {
		if err = write(fmt.Sprintf(`,"journalsVersion":%d`, journals.Int64)); err != nil {
			return err
		}
	}
	for _, kind := range []string{kindNote, kindWeek, kindBook, kindCompany, kindDocument, kindPersonal, kindGoal, kindRun, kindConnection} {
		if kind == kindPersonal && !personal || kind == kindGoal && !goals {
			continue
		}
		if err = exportCollection(ctx, tx, w, write, kind); err != nil {
			return err
		}
	}
	if err = exportSchedule(ctx, tx, write); err != nil {
		return err
	}
	if err = write("}\n"); err != nil {
		return err
	}
	return tx.Commit()
}

// exportCollection writes kind's collection. Runs and connections are left
// out when there are none.
func exportCollection(ctx context.Context, tx *sql.Tx, w io.Writer, write writeFunc, kind string) error {
	if kind == kindRun || kind == kindConnection {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+models[kind].Table).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
	}
	m := models[kind]
	if err := write(`,"` + m.Collection + `":[`); err != nil {
		return err
	}
	first := true
	offset := 0
	for {
		ids, err := exportPage(ctx, tx, m, offset)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			r, err := readOne(ctx, tx, kind, id)
			if err != nil {
				return err
			}
			// Photo bytes are not exported, so a revision would dangle on import.
			delete(r.Entry, "photo")
			if !first {
				if err = write(","); err != nil {
					return err
				}
			}
			first = false
			if err = json.NewEncoder(w).Encode(r.Entry); err != nil {
				return err
			}
		}
		offset += len(ids)
	}
	return write("]")
}

func (m model) exportPageSQL() string {
	return "SELECT " + m.Key + " FROM " + m.Table + " ORDER BY position," + m.Key + " LIMIT 100 OFFSET $1"
}

// exportPage returns the keys of the next 100 rows of m from offset.
func exportPage(ctx context.Context, tx *sql.Tx, m model, offset int) ([]string, error) {
	rows, err := tx.QueryContext(ctx, m.exportPageSQL(), offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// exportSchedule writes the scheduler document, without busy times, when one
// is saved.
func exportSchedule(ctx context.Context, tx *sql.Tx, write writeFunc) error {
	var scheduleRaw []byte
	e := tx.QueryRowContext(ctx, "SELECT document FROM scheduler_state WHERE id=1").Scan(&scheduleRaw)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	var exportDoc scheduler.Document
	if err := json.Unmarshal(scheduleRaw, &exportDoc); err != nil {
		return err
	}
	exportDoc.Busy = nil
	scheduleRaw, err := json.Marshal(exportDoc)
	if err != nil {
		return err
	}
	return write(`,"scheduler":` + string(scheduleRaw))
}

// legacyContacts converts company contacts from old archives into linked
// connections. Contacts were already URL- and email-validated, so only the
// migration 004 duplicate repairs apply: a repeated profile URL stays on its
// first row, and a UUID reused across companies gets a new id.
type legacyContacts struct{ urls, ids map[string]bool }

func (l legacyContacts) save(ctx context.Context, tx *sql.Tx, company Entity, contact map[string]any) error {
	rawID, _ := contact["id"].(string)
	rawURL, _ := contact[fieldURL].(string)
	id, url := strings.ToLower(rawID), strings.ToLower(rawURL)
	e := Entity{"id": contact["id"], fieldName: contact[fieldName], "role": contact["role"], "companyName": company[fieldTitle], "companySlug": company["slug"], fieldEmail: contact[fieldEmail], "queued": false, fieldNotes: contact[fieldNotes], "tags": []any{}}
	if l.ids[id] {
		e["id"] = uuid.NewString()
	}
	l.ids[id] = true
	if url != "" && !l.urls[url] {
		l.urls[url] = true
		e[fieldURL] = contact[fieldURL]
	}
	if err := Validate(kindConnection, e); err != nil {
		return err
	}
	_, err := saveTx(ctx, tx, kindConnection, e, nil, true)
	return err
}
