package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/michael-duren/career-strategy/internal/linkedin"
)

// ErrConflict means the entry changed since the caller read it.
var ErrConflict = errors.New("content changed; reload before saving; your draft is kept")

// ErrNotFound means the entry or kind does not exist.
var ErrNotFound = errors.New("entry not found")

// ErrInvalid marks a malformed request; wrapped errors add the reason.
var ErrInvalid = errors.New("invalid query")

// ErrCore refuses to delete a core document.
var ErrCore = errors.New("edit this core page instead of deleting it")

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Result is one entry with the revision a later save must quote.
type Result struct {
	Entry    Entity `json:"entry"`
	Revision string `json:"revision"`
}

// Page is one page of a listing; NextOffset is nil on the last page.
type Page struct {
	Entries    []Result `json:"entries"`
	NextOffset *int     `json:"nextOffset"`
}

// Filter narrows and pages a listing.
type Filter struct {
	Limit, Offset                               int
	Topic, Status, Category, Priority, From, To string
	// Company and Linked narrow connections to one company or to any company.
	Company string
	Linked  bool
}

func projection(m model, detail bool) string {
	var pairs []string
	for _, f := range m.Fields {
		if !detail && f.Name == fieldBody {
			continue
		}
		col := f.Column
		if f.Type == "date" || f.Type == typeUndated {
			col = "to_char(" + col + ", 'YYYY-MM-DD')"
		}
		if f.Type == "timestamp" {
			col = "to_char(" + col + " AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"')"
		}
		pairs = append(pairs, "'"+f.Name+"',"+col)
	}
	if m.Table == tableGoals {
		pairs = append(pairs, "'dependsOn',COALESCE((SELECT json_agg(depends_on_id ORDER BY position) FROM goal_dependencies WHERE goal_id=goals.id),'[]'::json)")
	}
	if m.Table == tableBooks {
		pairs = append(pairs, "'progress', CASE WHEN progress_unit IS NULL THEN NULL ELSE json_build_object('unit',progress_unit,'total',progress_total,'completed',progress_completed) END")
	}
	if m.Table == tableConnections {
		pairs = append(pairs, "'photo',(SELECT revision FROM connection_photos WHERE connection_id=connections.id)")
	}
	if !detail && m.Table == tableBooks {
		pairs = append(pairs, "'summary',(SELECT json_build_object('chapterCount',chapter_count,'completedCount',completed_count,'excerpt',excerpt,'sourceRevision',source_revision,'parserVersion',parser_version) FROM book_summaries WHERE book_slug=books.slug)")
	}
	if !detail && m.Table == tableCompanies {
		pairs = append(pairs, "'summary',(SELECT json_build_object('why',why,'stepCount',step_count,'completedCount',completed_count,'sourceRevision',source_revision,'parserVersion',parser_version) FROM company_summaries WHERE company_slug=companies.slug)")
	}
	if !detail && m.Table == tableNotes {
		// Cards show length and todo progress without shipping every body.
		// Postgres \s is the locale's [[:space:]] while JS \s is a fixed Unicode
		// set, so countWords in src/lib/note-card.ts may differ on unusual whitespace.
		pairs = append(pairs, `'summary',(SELECT json_build_object('wordCount',COALESCE(array_length(regexp_split_to_array(NULLIF(regexp_replace(body,'^\s+|\s+$','','g'),''),'\s+'),1),0),'todoCount',count(*),'todoDone',count(*) FILTER (WHERE done)) FROM note_todos WHERE note_id=notes.id)`)
	}

	if !detail && m.Table == "running_notes" {
		// Cards show the opening of the transcript instead of the whole body.
		pairs = append(pairs, `'excerpt',left(btrim(regexp_replace(body,'\s+',' ','g')),240)`)
	}
	if m.Table == "journal_weeks" {
		pairs = append(pairs, "'_targetsPresent',targets_present")
	}
	return "json_build_object(" + strings.Join(pairs, ",") + ")"
}

// The SQL builders below splice in only identifiers from the fixed models
// table and placeholders; every value is a bound argument.

// listSQL selects one page of m's rows; limitArg is the placeholder number of
// the limit, and the offset follows it.
func (m model) listSQL(where []string, order string, limitArg int) string {
	return "SELECT " + projection(m, false) + ",revision FROM " + m.Table + " WHERE " + strings.Join(where, " AND ") + " ORDER BY " + order + fmt.Sprintf(" LIMIT $%d OFFSET $%d", limitArg, limitArg+1)
}

func (m model) insertSQL(cols, vals []string) string {
	return "INSERT INTO " + m.Table + " (" + strings.Join(cols, ",") + ") VALUES (" + strings.Join(vals, ",") + ")"
}

// updateSQL updates one row of m; keyArg is the placeholder number of the key,
// and the expected revision follows it.
func (m model) updateSQL(sets []string, keyArg int) string {
	return "UPDATE " + m.Table + " SET " + strings.Join(sets, ",") + fmt.Sprintf(" WHERE %s=$%d AND revision=$%d", m.Key, keyArg, keyArg+1)
}

func (m model) deleteSQL() string {
	return "DELETE FROM " + m.Table + " WHERE " + m.Key + "=$1 AND revision=$2"
}

func scanResult(raw []byte, rev string) (Result, error) {
	e, err := Decode(raw)
	if err != nil {
		return Result{}, err
	}
	for k, v := range e {
		if v == nil {
			if k == "date" {
				e[k] = ""
			} else {
				delete(e, k)
			}
		}
	}
	return Result{e, rev}, nil
}
func readOne(ctx context.Context, q queryer, kind, id string) (Result, error) {
	m, ok := models[kind]
	if !ok {
		return Result{}, ErrNotFound
	}
	if !ValidID(kind, id) {
		return Result{}, ErrInvalid
	}
	var raw []byte
	var rev string
	err := q.QueryRowContext(ctx, "SELECT "+projection(m, true)+",revision FROM "+m.Table+" WHERE "+m.Key+"=$1", id).Scan(&raw, &rev)
	if errors.Is(err, sql.ErrNoRows) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, err
	}
	r, err := scanResult(raw, rev)
	if err != nil {
		return r, err
	}
	err = readChildren(ctx, q, kind, r.Entry)
	if err != nil {
		return r, err
	}
	rows, err := q.QueryContext(ctx, "SELECT field,value FROM source_timestamps WHERE kind=$1 AND entity_id=$2", kind, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var field, value string
		if err = rows.Scan(&field, &value); err != nil {
			return r, err
		}
		parts := strings.Split(field, ".")
		if len(parts) == 3 && parts[0] == fieldNotes {
			setNoteCreatedAt(r.Entry, parts[1], value)
		} else {
			r.Entry[field] = value
		}
	}
	return r, rows.Err()
}

// setNoteCreatedAt restores the archived creation time of goal note id.
// readChildren has already loaded the notes as a list of objects.
func setNoteCreatedAt(e Entity, id, value string) {
	notes, _ := e[fieldNotes].([]any)
	for _, v := range notes {
		n, _ := v.(map[string]any)
		if n["id"] == id {
			n["createdAt"] = value
		}
	}
}

// Detail reads one entry with its children in a read-only snapshot.
func (s *Store) Detail(ctx context.Context, kind, id string) (Result, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Result{}, err
	}
	defer rollback(tx)
	r, err := readOne(ctx, tx, kind, id)
	if err != nil {
		return r, err
	}
	return r, tx.Commit()
}

// List returns one page of entries of kind without bodies or children.
func (s *Store) List(ctx context.Context, kind string, f Filter) (Page, error) {
	m, ok := models[kind]
	if !ok {
		return Page{}, ErrNotFound
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 100 || f.Offset < 0 || f.Offset > 1000000 {
		return Page{}, fmt.Errorf("%w: invalid pagination", ErrInvalid)
	}
	w := &whereBuilder{where: []string{"TRUE"}, args: []any{}}
	if err := w.columnFilters(m, f); err != nil {
		return Page{}, err
	}
	if err := w.companyFilters(kind, f); err != nil {
		return Page{}, err
	}
	if err := w.dateFilters(kind, f); err != nil {
		return Page{}, err
	}
	order := map[string]string{kindRun: "started_at DESC,id", kindNote: "topic,title,id", kindDocument: "title,id", kindPersonal: "entry_date DESC NULLS LAST,id", kindWeek: "start_date DESC,slug", kindBook: "status,category,priority,slug", kindCompany: "status,category,priority,slug", kindGoal: "start_date,end_date,id", kindConnection: "name,id"}[kind]
	w.args = append(w.args, f.Limit+1, f.Offset)
	rows, err := s.DB.QueryContext(ctx, m.listSQL(w.where, order, len(w.args)-1), w.args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	p := Page{Entries: []Result{}}
	for rows.Next() {
		var raw []byte
		var rev string
		if err = rows.Scan(&raw, &rev); err != nil {
			return p, err
		}
		r, scanErr := scanResult(raw, rev)
		if scanErr != nil {
			return p, scanErr
		}
		delete(r.Entry, "_targetsPresent")
		p.Entries = append(p.Entries, r)
	}
	if err = rows.Err(); err != nil {
		return p, err
	}
	if len(p.Entries) > f.Limit {
		p.Entries = p.Entries[:f.Limit]
		n := f.Offset + f.Limit
		p.NextOffset = &n
	}
	return p, nil
}

// whereBuilder collects List's WHERE conditions and their bound arguments.
type whereBuilder struct {
	where []string
	args  []any
}

func (w *whereBuilder) add(col, op string, v any) {
	w.args = append(w.args, v)
	w.where = append(w.where, fmt.Sprintf("%s%s$%d", col, op, len(w.args)))
}

func (w *whereBuilder) columnFilters(m model, f Filter) error {
	for _, x := range []struct{ col, v string }{{"topic", f.Topic}, {"status", f.Status}, {"category", f.Category}, {"priority", f.Priority}} {
		if x.v == "" {
			continue
		}
		found := false
		for _, field := range m.Fields {
			if field.Column == x.col {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%w: unsupported filter %s", ErrInvalid, x.col)
		}
		w.add(x.col, "=", x.v)
	}
	return nil
}

func (w *whereBuilder) companyFilters(kind string, f Filter) error {
	if f.Company == "" && !f.Linked {
		return nil
	}
	if kind != kindConnection {
		return fmt.Errorf("%w: company filters require connections", ErrInvalid)
	}
	if f.Company != "" {
		w.add("company_slug", "=", f.Company)
	} else {
		w.where = append(w.where, "company_slug IS NOT NULL")
	}
	return nil
}

func (w *whereBuilder) dateFilters(kind string, f Filter) error {
	if f.From == "" && f.To == "" {
		return nil
	}
	if kind != kindGoal {
		return fmt.Errorf("%w: date filters require goals", ErrInvalid)
	}
	if f.From != "" {
		if !validDate(f.From) {
			return fmt.Errorf("%w: invalid from date", ErrInvalid)
		}
		w.add("end_date", ">=", f.From)
	}
	if f.To != "" {
		if !validDate(f.To) {
			return fmt.Errorf("%w: invalid to date", ErrInvalid)
		}
		w.add("start_date", "<=", f.To)
	}
	return nil
}

// ListDetails returns a bounded page with bodies and children for views, such as
// the company board, that operate on every visible entity. The browser still
// makes one scoped request rather than one request per card.
func (s *Store) ListDetails(ctx context.Context, kind string, f Filter) (Page, error) {
	page, err := s.List(ctx, kind, f)
	if err != nil {
		return Page{}, err
	}
	for index, item := range page.Entries {
		id, _ := item.Entry[models[kind].Key].(string)
		detail, detailErr := s.Detail(ctx, kind, id)
		if detailErr != nil {
			return Page{}, detailErr
		}
		page.Entries[index] = detail
	}
	return page, nil
}
func dbError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return ErrConflict
	}
	if errors.As(err, &pg) && pg.Code == "23503" && pg.ConstraintName == "connections_company_slug_fkey" {
		return fmt.Errorf("%w: linked company does not exist", ErrInvalid)
	}
	return err
}

// Save validates and stores e. A nil revision creates the entry; otherwise the
// stored revision must match.
func (s *Store) Save(ctx context.Context, kind string, e Entity, revision *string) (Result, error) {
	var validationErr error
	e, validationErr = PrepareSave(kind, e)
	if validationErr != nil {
		err := validationErr
		return Result{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer rollback(tx)
	var oldTitle string
	if kind == kindCompany && revision != nil {
		if err = tx.QueryRowContext(ctx, "SELECT title FROM companies WHERE slug=$1", e["slug"]).Scan(&oldTitle); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Result{}, err
		}
	}
	if kind == kindGoal {
		if err = schedulerReconcileTx(ctx, tx, time.Now()); err != nil {
			return Result{}, err
		}
	}
	r, err := saveTx(ctx, tx, kind, e, revision, false)
	if err != nil {
		return r, dbError(err)
	}
	if err = bump(ctx, tx, kind); err != nil {
		return r, err
	}
	// A new or renamed company picks up people imported before it was tracked.
	// Cosmetic renames ("Acme" to "Acme, Inc.") skip this so deliberate unlinks stay.
	slug, _ := e["slug"].(string)
	title, _ := e[fieldTitle].(string)
	if kind == kindCompany && (revision == nil || linkedin.NormalizeCompany(oldTitle) != linkedin.NormalizeCompany(title)) {
		if err = linkCompanyConnections(ctx, tx, slug); err != nil {
			return r, err
		}
	}
	if kind == kindGoal {
		if err = schedulerReconcileTx(ctx, tx, time.Now()); err != nil {
			return Result{}, err
		}
	}
	return r, tx.Commit()
}

// linkCompanyConnections links unlinked connections to company slug and bumps
// the connection version when any were linked.
func linkCompanyConnections(ctx context.Context, tx *sql.Tx, slug string) error {
	linked, err := linkUnlinkedConnections(ctx, tx, []string{slug})
	if err != nil {
		return err
	}
	if linked > 0 {
		return bump(ctx, tx, kindConnection)
	}
	return nil
}

func bump(ctx context.Context, tx *sql.Tx, kind string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO workspace_metadata(id,version,catalog_version,journals_version,personal_journal_present,goals_present,change_sequence) VALUES(1,2,1,2,$1,$2,1) ON CONFLICT(id) DO UPDATE SET change_sequence=workspace_metadata.change_sequence+1,updated_at=now(),personal_journal_present=workspace_metadata.personal_journal_present OR $1,goals_present=workspace_metadata.goals_present OR $2`, kind == kindPersonal, kind == kindGoal)
	return err
}

// rowWriter collects the columns, placeholders and arguments of one row.
type rowWriter struct {
	cols, vals []string
	args       []any
}

func (w *rowWriter) add(col string, v any, cast string) {
	w.cols = append(w.cols, col)
	w.args = append(w.args, v)
	w.vals = append(w.vals, fmt.Sprintf("$%d%s", len(w.args), cast))
}

// addFields adds a column for every field of m. Interactive saves stamp
// updatedAt and createdAt with now; imports keep the archived values.
func (w *rowWriter) addFields(m model, e Entity, importing bool) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, f := range m.Fields {
		v := e[f.Name]
		if !importing && f.Name == "updatedAt" {
			v = now
		}
		if !importing && f.Name == "createdAt" {
			v = now
		}
		cast := ""
		if f.Type == "weekdays" {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			v = string(b)
			cast = "::jsonb"
		}
		if f.Type == "array" {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			w.cols = append(w.cols, f.Column)
			w.args = append(w.args, string(b))
			w.vals = append(w.vals, fmt.Sprintf("ARRAY(SELECT jsonb_array_elements_text($%d::jsonb))", len(w.args)))
			continue
		}
		if f.Type == typeUndated && v == "" {
			v = nil
		}
		w.add(f.Column, v, cast)
	}
	return nil
}

// addKindColumns adds the columns a kind derives from its fields.
func (w *rowWriter) addKindColumns(kind, id string, e Entity) {
	if kind == kindDocument {
		w.add("is_core", id == "index" || id == "2026/career-study-plan", "")
	}
	if kind == kindWeek {
		p := strings.Split(checkedString(e, "dates"), " to ")
		w.add("start_date", p[0], "")
		w.add("end_date", p[1], "")
		_, present := e["targets"]
		w.add("targets_present", present, "")
	}
	if kind == kindBook {
		p, _ := e["progress"].(map[string]any)
		w.add("progress_unit", p["unit"], "")
		w.add("progress_total", p["total"], "")
		w.add("progress_completed", p["completed"], "")
	}
}

// write inserts the row, or updates it when revision is set, and reports
// ErrConflict unless exactly one row changed.
func (w *rowWriter) write(ctx context.Context, tx *sql.Tx, m model, id string, revision *string) error {
	var result sql.Result
	var err error
	if revision == nil {
		w.cols = append(w.cols, "position")
		w.vals = append(w.vals, "nextval('entity_position')")
		result, err = tx.ExecContext(ctx, m.insertSQL(w.cols, w.vals), w.args...)
	} else {
		sets := []string{"position=nextval('entity_position')"}
		for i, c := range w.cols {
			if c == "created_at" {
				sets = append(sets, c+"=COALESCE(created_at,"+w.vals[i]+"::timestamptz)")
				continue
			}
			sets = append(sets, c+"="+w.vals[i])
		}
		w.args = append(w.args, id, *revision)
		result, err = tx.ExecContext(ctx, m.updateSQL(sets, len(w.args)-1), w.args...)
	}
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return ErrConflict
	}
	return nil
}

// saveTx writes e and its children inside tx. Callers validate e first, so
// the fields asserted here have the types Validate checked.
func saveTx(ctx context.Context, tx *sql.Tx, kind string, e Entity, revision *string, importing bool) (Result, error) {
	m := models[kind]
	if kind == kindGoal {
		if err := lockGoals(ctx, tx); err != nil {
			return Result{}, err
		}
	}
	id := checkedString(e, m.Key)
	rev := uuid.NewString()
	if _, ok := e["createdAt"]; importing && kind == kindNote && !ok && e["updatedAt"] != nil {
		// Archives from before notes tracked creation use their last edit,
		// matching migration 008, so a later edit keeps a real date.
		e["createdAt"] = e["updatedAt"]
	}
	w := &rowWriter{cols: []string{}, vals: []string{}, args: []any{}}
	if err := w.addFields(m, e, importing); err != nil {
		return Result{}, err
	}
	w.addKindColumns(kind, id, e)
	w.add("revision", rev, "")
	if err := w.write(ctx, tx, m, id, revision); err != nil {
		return Result{}, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM source_timestamps WHERE kind=$1 AND entity_id=$2", kind, id); err != nil {
		return Result{}, err
	}
	if importing {
		if err := writeSourceTimestamps(ctx, tx, m, kind, id, e); err != nil {
			return Result{}, err
		}
	}
	if kind == kindGoal && !importing {
		deps, _ := e["dependsOn"].([]any)
		if err := writeDependencies(ctx, tx, id, deps); err != nil {
			return Result{}, err
		}
	}
	if err := writeChildren(ctx, tx, kind, id, e); err != nil {
		return Result{}, err
	}
	if kind == kindBook || kind == kindCompany {
		if err := project(ctx, tx, kind, id, checkedString(e, fieldBody), rev); err != nil {
			return Result{}, err
		}
	}
	return readOne(ctx, tx, kind, id)
}

// writeSourceTimestamps keeps an import's original timestamp strings, which
// PostgreSQL would otherwise normalize, including each goal note's createdAt.
func writeSourceTimestamps(ctx context.Context, tx *sql.Tx, m model, kind, id string, e Entity) error {
	for _, f := range m.Fields {
		if f.Type == "timestamp" && e[f.Name] != nil {
			if _, err := tx.ExecContext(ctx, "INSERT INTO source_timestamps(kind,entity_id,field,value) VALUES($1,$2,$3,$4)", kind, id, f.Name, e[f.Name]); err != nil {
				return err
			}
		}
	}
	if kind != kindGoal {
		return nil
	}
	notes, _ := e[fieldNotes].([]any)
	for _, v := range notes {
		n, _ := v.(map[string]any)
		noteID, _ := n["id"].(string)
		if _, err := tx.ExecContext(ctx, "INSERT INTO source_timestamps(kind,entity_id,field,value) VALUES($1,$2,$3,$4)", kind, id, "notes."+noteID+".createdAt", n["createdAt"]); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes an entry at revision. Deleting a goal also drops it from its
// dependents, which changes their revisions.
func (s *Store) Delete(ctx context.Context, kind, id string, revision *string) error {
	m, ok := models[kind]
	if !ok {
		return ErrNotFound
	}
	if kind == kindDocument && (id == "index" || id == "2026/career-study-plan") {
		return ErrCore
	}
	if revision == nil {
		return ErrConflict
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if kind == kindGoal {
		if err = detachGoal(ctx, tx, id, *revision); err != nil {
			return err
		}
	}
	r, err := tx.ExecContext(ctx, m.deleteSQL(), id, *revision)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM source_timestamps WHERE kind=$1 AND entity_id=$2", kind, id); err != nil {
		return err
	}
	if err = bump(ctx, tx, kind); err != nil {
		return err
	}
	if kind == kindGoal {
		if err = schedulerReconcileTx(ctx, tx, time.Now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// detachGoal prepares goal id for deletion: it reconciles the scheduler and
// gives the goal's dependents new revisions, if id is still at revision.
func detachGoal(ctx context.Context, tx *sql.Tx, id, revision string) error {
	if err := lockGoals(ctx, tx); err != nil {
		return err
	}
	if err := schedulerReconcileTx(ctx, tx, time.Now()); err != nil {
		return err
	}
	// Removing incoming edges changes the dependent's revision too.
	if _, err := tx.ExecContext(ctx, "DELETE FROM source_timestamps WHERE kind='goal' AND field='updatedAt' AND entity_id IN (SELECT goal_id::text FROM goal_dependencies WHERE depends_on_id=$1) AND EXISTS (SELECT 1 FROM goals WHERE id=$1 AND revision=$2)", id, revision); err != nil {
		return err
	}

	_, err := tx.ExecContext(ctx, "UPDATE goals SET revision=$2,updated_at=now() WHERE id IN (SELECT goal_id FROM goal_dependencies WHERE depends_on_id=$1) AND EXISTS (SELECT 1 FROM goals WHERE id=$1 AND revision=$3)", id, uuid.NewString(), revision)
	return err
}
