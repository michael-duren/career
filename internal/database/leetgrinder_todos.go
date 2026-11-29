package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

// CreateLeetgrinderTodoSet creates a set holding slugs, in order.
func (s *Store) CreateLeetgrinderTodoSet(ctx context.Context, title string, slugs []string) (leetgrinder.TodoSet, error) {
	problems := make([]leetgrinder.TodoProblemInput, 0, len(slugs))
	for _, slug := range slugs {
		problems = append(problems, leetgrinder.TodoProblemInput{Slug: slug})
	}
	return s.CreateLeetgrinderTodoSetDetailed(ctx, leetgrinder.TodoSet{Title: title}, problems)
}

// CreateLeetgrinderTodoSetDetailed copies a source set and its problem metadata
// atomically. Catalog metadata remains after the todo set is deleted.
func (s *Store) CreateLeetgrinderTodoSetDetailed(ctx context.Context, set leetgrinder.TodoSet, problems []leetgrinder.TodoProblemInput) (leetgrinder.TodoSet, error) {
	set.Title = strings.TrimSpace(set.Title)
	set.Description = strings.TrimSpace(set.Description)
	if set.Title == "" || utf8.RuneCountInString(set.Title) > 120 || !utf8.ValidString(set.Title) || strings.IndexFunc(set.Title, unicode.IsControl) >= 0 ||
		!utf8.ValidString(set.Description) || strings.ContainsRune(set.Description, 0) || utf8.RuneCountInString(set.Description) > 2000 || len(problems) > leetgrinder.MaxTodoSetProblems {
		return leetgrinder.TodoSet{}, ErrInvalid
	}
	setMetadata, err := todoMetadataJSON(set.Metadata)
	if err != nil {
		return leetgrinder.TodoSet{}, err
	}
	seen := map[string]bool{}
	for _, problem := range problems {
		if !leetgrinder.ValidSlug(problem.Slug) || seen[problem.Slug] || validateTodoProblem(problem) != nil {
			return leetgrinder.TodoSet{}, ErrInvalid
		}
		seen[problem.Slug] = true
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return leetgrinder.TodoSet{}, err
	}
	defer rollback(tx)
	set.ID = uuid.NewString()
	if _, err = tx.ExecContext(ctx, "INSERT INTO leetgrinder_todo_sets(id,title,description,metadata) VALUES($1,$2,$3,$4::jsonb)", set.ID, set.Title, set.Description, setMetadata); err != nil {
		return leetgrinder.TodoSet{}, err
	}
	for position, problem := range problems {
		if err = saveTodoProblem(ctx, tx, problem); err != nil {
			return leetgrinder.TodoSet{}, err
		}
		itemID := uuid.NewString()
		source, _ := todoSourceJSON(problem)
		if _, err = tx.ExecContext(ctx, "INSERT INTO leetgrinder_todo_items(id,set_id,problem_slug,source_data,position) VALUES($1,$2,$3,$4::jsonb,$5)", itemID, set.ID, problem.Slug, source, position); err != nil {
			return leetgrinder.TodoSet{}, err
		}
		if err = recordTodoSource(ctx, tx, problem.Slug, itemID, source); err != nil {
			return leetgrinder.TodoSet{}, err
		}
	}
	return set, tx.Commit()
}

func todoMetadataJSON(metadata map[string]any) ([]byte, error) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	data, err := json.Marshal(metadata)
	if err != nil || len(data) > 8192 {
		return nil, ErrInvalid
	}
	return data, nil
}

func validateTodoProblem(problem leetgrinder.TodoProblemInput) error {
	if !leetgrinder.ValidSlug(problem.Slug) {
		return ErrInvalid
	}
	topics := make([]leetgrinder.TopicTag, 0, len(problem.Topics))
	for _, slug := range problem.Topics {
		topics = append(topics, leetgrinder.TopicTag{Slug: slug})
	}
	meta := leetgrinder.ProblemMetadata{Number: problem.Number, Title: problem.Title, Difficulty: problem.Difficulty, Topics: topics}
	if meta.Normalize() != nil {
		return ErrInvalid
	}
	_, err := todoMetadataJSON(problem.ImportMetadata)
	if err != nil {
		return err
	}
	_, err = todoSourceJSON(problem)
	return err
}

func todoSourceJSON(problem leetgrinder.TodoProblemInput) ([]byte, error) {
	source := map[string]any{}
	if problem.Reference != "" && problem.Reference != problem.Slug {
		source["reference"] = problem.Reference
	}
	if problem.Number != 0 {
		source["number"] = problem.Number
	}
	if problem.Title != "" {
		source["title"] = problem.Title
	}
	if problem.Difficulty != "" {
		source["difficulty"] = problem.Difficulty
	}
	if len(problem.Topics) != 0 {
		source["topics"] = problem.Topics
	}
	if len(problem.ImportMetadata) != 0 {
		source["metadata"] = problem.ImportMetadata
	}
	data, err := json.Marshal(source)
	if err != nil || len(data) > 8192 {
		return nil, ErrInvalid
	}
	return data, nil
}

func saveTodoProblem(ctx context.Context, tx *sql.Tx, problem leetgrinder.TodoProblemInput) error {
	if err := validateTodoProblem(problem); err != nil {
		return err
	}
	problem.Title = strings.TrimSpace(problem.Title)
	if err := ensureLeetgrinderProblem(ctx, tx, problem.Slug); err != nil {
		return err
	}
	var number any
	if problem.Number > 0 {
		number = problem.Number
	}
	source := ""
	if number != nil || problem.Title != "" || problem.Difficulty != "" || len(problem.Topics) > 0 {
		source = "mcp"
	}
	_, err := tx.ExecContext(ctx, `UPDATE leetgrinder_problems SET
number=COALESCE(number,$2),
title=COALESCE(NULLIF(title,''),$3),
difficulty=COALESCE(NULLIF(difficulty,''),$4),
topics=CASE WHEN cardinality(topics)=0 AND cardinality($5::text[])>0 THEN $5::text[] ELSE topics END,
metadata_source=CASE WHEN metadata_source='' AND $6='mcp' THEN 'mcp' ELSE metadata_source END
WHERE slug=$1`, problem.Slug, number, problem.Title, problem.Difficulty, problem.Topics, source)
	return err
}

// maxImportMetadataBytes bounds a problem's archived source snapshots.
const maxImportMetadataBytes = 64 << 10

// recordTodoSource archives a todo's source snapshot under its item ID. A
// snapshot already archived under any item, for example by an earlier add of
// the same problem that was then removed, is not stored again, and nothing is
// added once the column is full. The item's own source_data still holds it.
func recordTodoSource(ctx context.Context, tx *sql.Tx, slug, itemID string, source []byte) error {
	if string(source) == "{}" {
		return nil
	}
	// One statement reads the size and whether the snapshot is archived,
	// adds it when it fits, and reports which case applied.
	var archived, over bool
	err := tx.QueryRowContext(ctx, `WITH cur AS (
  SELECT slug,
    octet_length(import_metadata::text)+octet_length($3::jsonb::text) > $4 AS over,
    EXISTS (
      SELECT 1 FROM jsonb_each(import_metadata) AS entry(key,versions), jsonb_array_elements(entry.versions) AS prior(value)
      WHERE prior.value=$3::jsonb
    ) AS archived
  FROM leetgrinder_problems WHERE slug=$1
), added AS (
  UPDATE leetgrinder_problems p SET import_metadata=jsonb_set(import_metadata,ARRAY[$2::text],
    COALESCE(import_metadata->$2,'[]'::jsonb) || jsonb_build_array($3::jsonb),true)
  FROM cur WHERE p.slug=cur.slug AND NOT cur.over AND NOT cur.archived
)
SELECT archived, over FROM cur`, slug, itemID, source, maxImportMetadataBytes).Scan(&archived, &over)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if over && !archived {
		log.Printf("leetgrinder: import metadata for %s is at its %d byte cap; snapshot for todo %s not archived", slug, maxImportMetadataBytes, itemID)
	}
	return nil
}

// LeetgrinderTodoSets lists every set with its entries. Sets and entries are
// read in one query each, inside one snapshot, so an entry never refers to a
// set the list lacks.
func (s *Store) LeetgrinderTodoSets(ctx context.Context) ([]leetgrinder.TodoSet, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx)
	sets, index, err := loadTodoSets(ctx, tx, "SELECT id,title,description,metadata::text FROM leetgrinder_todo_sets ORDER BY created_at,id", func(rows *sql.Rows, set *leetgrinder.TodoSet) error {
		var metadata string
		if scanErr := rows.Scan(&set.ID, &set.Title, &set.Description, &metadata); scanErr != nil {
			return scanErr
		}
		return json.Unmarshal([]byte(metadata), &set.Metadata)
	})
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,set_id,slug,number,title,difficulty,topics,source_data,position,done_at
FROM (`+leetgrinderTodoRows+`) todo
WHERE set_key IS NOT NULL
ORDER BY position,id`)
	if err != nil {
		return nil, err
	}
	items, err := scanLeetgrinderTodoItems(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if i, ok := index[item.SetID]; ok {
			sets[i].Items = append(sets[i].Items, item)
		}
	}
	return sets, tx.Commit()
}

// loadTodoSets runs query and scans each row into a set with scan, returning
// the sets with empty item lists and their index by ID. The rows are closed
// before it returns, so the caller can query the same transaction again.
func loadTodoSets(ctx context.Context, q queryer, query string, scan func(*sql.Rows, *leetgrinder.TodoSet) error) ([]leetgrinder.TodoSet, map[string]int, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	sets := []leetgrinder.TodoSet{}
	index := map[string]int{}
	for rows.Next() {
		var set leetgrinder.TodoSet
		if err = scan(rows, &set); err != nil {
			return nil, nil, err
		}
		set.Items = []leetgrinder.TodoItem{}
		index[set.ID] = len(sets)
		sets = append(sets, set)
	}
	return sets, index, rows.Err()
}

// LeetgrinderTodoSet returns one set with all its entries.
func (s *Store) LeetgrinderTodoSet(ctx context.Context, id string) (leetgrinder.TodoSet, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return leetgrinder.TodoSet{}, ErrInvalid
	}
	var set leetgrinder.TodoSet
	var metadata string
	err = s.DB.QueryRowContext(ctx, "SELECT id,title,description,metadata::text FROM leetgrinder_todo_sets WHERE id=$1", u.String()).Scan(&set.ID, &set.Title, &set.Description, &metadata)
	if errors.Is(err, sql.ErrNoRows) {
		return leetgrinder.TodoSet{}, ErrNotFound
	}
	if err != nil {
		return leetgrinder.TodoSet{}, err
	}
	if err = json.Unmarshal([]byte(metadata), &set.Metadata); err != nil {
		return leetgrinder.TodoSet{}, err
	}
	set.Items, err = s.LeetgrinderTodoItems(ctx, set.ID)
	return set, err
}

// leetgrinderTodoRows selects todo entries with queued_at and done_at.
// queued_at is when the entry's set was made, or for an individual entry when
// it was added; with position it orders entries across sets, so a set is
// worked in its saved order. done_at is the latest solved or
// struggled attempt that completes the entry. Any such attempt completes a set
// entry, so a set shows problems done before it was made. An individual entry
// counts only attempts since it was added, so adding a done problem again
// queues it for another pass. Windows compare when an attempt was logged, so
// correcting an older attempt to solved does not complete an individual entry.
const leetgrinderTodoRows = `SELECT i.id,COALESCE(i.set_id::text,'') AS set_id,i.set_id AS set_key,p.slug,
  COALESCE(p.number,0) AS number,p.title,p.difficulty,array_to_json(p.topics)::text AS topics,
  i.source_data::text AS source_data,i.created_at,COALESCE(i.position,0) AS position,
  COALESCE((SELECT s.created_at FROM leetgrinder_todo_sets s WHERE s.id=i.set_id),i.created_at) AS queued_at,
  (SELECT max(a.created_at) FROM leetgrinder_attempts a
   WHERE a.problem_slug=i.problem_slug AND a.outcome IN ('solved','struggled')
     AND (i.set_id IS NOT NULL OR a.created_at>=i.created_at)) AS done_at
FROM leetgrinder_todo_items i JOIN leetgrinder_problems p ON p.slug=i.problem_slug`

// leetgrinderTodoQueueOrder orders leetgrinderTodoRows oldest first: sets and
// individual entries by queued_at, and a set's entries by position.
const leetgrinderTodoQueueOrder = `queued_at,set_key,position,id`

// LeetgrinderTodoItems lists a set's entries, done or not, or with setID ""
// the individual entries still to do. A done individual entry leaves the list.
func (s *Store) LeetgrinderTodoItems(ctx context.Context, setID string) ([]leetgrinder.TodoItem, error) {
	if setID != "" {
		if _, err := uuid.Parse(setID); err != nil {
			return nil, ErrInvalid
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,set_id,slug,number,title,difficulty,topics,source_data,position,done_at
FROM (`+leetgrinderTodoRows+`) todo
WHERE set_key IS NOT DISTINCT FROM $1::uuid AND (set_key IS NOT NULL OR done_at IS NULL)
ORDER BY position,created_at,id`, nullableUUID(setID))
	if err != nil {
		return nil, err
	}
	return scanLeetgrinderTodoItems(ctx, s.DB, rows)
}

// LeetgrinderNextTodoItems returns the oldest queued entry for each problem
// still to do, with its set's title. A problem present in several sets
// appears only once on the dashboard.
func (s *Store) LeetgrinderNextTodoItems(ctx context.Context, limit int) ([]leetgrinder.TodoItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,set_id,slug,number,title,difficulty,topics,source_data,position,done_at
FROM (
  SELECT DISTINCT ON (slug) * FROM (`+leetgrinderTodoRows+`) todo
  WHERE done_at IS NULL
  ORDER BY slug,`+leetgrinderTodoQueueOrder+`
) next
ORDER BY `+leetgrinderTodoQueueOrder+` LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	items, err := scanLeetgrinderTodoItems(ctx, s.DB, rows)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, item := range items {
		if item.SetID != "" {
			ids = append(ids, item.SetID)
		}
	}
	if len(ids) == 0 {
		return items, nil
	}
	titles := map[string]string{}
	rows, err = s.DB.QueryContext(ctx, "SELECT id,title FROM leetgrinder_todo_sets WHERE id=ANY($1::uuid[])", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title string
		if err = rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		titles[id] = title
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i := range items {
		items[i].SetTitle = titles[items[i].SetID]
	}
	return items, nil
}

func scanLeetgrinderTodoItems(ctx context.Context, q queryer, rows *sql.Rows) ([]leetgrinder.TodoItem, error) {
	defer rows.Close()
	items := []leetgrinder.TodoItem{}
	for rows.Next() {
		var item leetgrinder.TodoItem
		var topics, metadata string
		var doneAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.SetID, &item.Problem.Slug, &item.Problem.Number, &item.Problem.Title, &item.Problem.Difficulty, &topics, &metadata, &item.Position, &doneAt); err != nil {
			return nil, err
		}
		if doneAt.Valid {
			item.DoneAt = doneAt.Time
		}
		if err := json.Unmarshal([]byte(topics), &item.Problem.Topics); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(metadata), &item.SourceData); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Close before the topic query below, which may run on the same transaction.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}
	slugs := []string{}
	for _, item := range items {
		slugs = append(slugs, item.Problem.Topics...)
	}
	names, err := loadLeetgrinderTopicNames(ctx, q, slugs)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Problem = withTopicNames(items[i].Problem, names)
	}
	return items, nil
}

func nullableUUID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// AddLeetgrinderTodoItem adds problem slug to set setID, or standalone when setID is empty.
func (s *Store) AddLeetgrinderTodoItem(ctx context.Context, setID, slug string) (leetgrinder.TodoItem, error) {
	return s.AddLeetgrinderTodoProblem(ctx, setID, leetgrinder.TodoProblemInput{Slug: slug})
}

// AddLeetgrinderTodoProblem adds problem to set setID at the default place.
func (s *Store) AddLeetgrinderTodoProblem(ctx context.Context, setID string, problem leetgrinder.TodoProblemInput) (leetgrinder.TodoItem, error) {
	return s.AddLeetgrinderTodoProblemAt(ctx, setID, problem, leetgrinder.TodoMove{})
}

// AddLeetgrinderTodoProblemAt adds a problem and, in a set, places its entry
// as place says, ignoring place.ID. With no target in place a new set entry
// goes last and an existing one stays where it is.
func (s *Store) AddLeetgrinderTodoProblemAt(ctx context.Context, setID string, problem leetgrinder.TodoProblemInput, place leetgrinder.TodoMove) (leetgrinder.TodoItem, error) {
	if validateTodoProblem(problem) != nil {
		return leetgrinder.TodoItem{}, ErrInvalid
	}
	placed := place.BeforeID != "" || place.AfterID != "" || place.ToIndex != nil
	if setID != "" {
		if _, err := uuid.Parse(setID); err != nil {
			return leetgrinder.TodoItem{}, ErrInvalid
		}
	} else if placed {
		return leetgrinder.TodoItem{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return leetgrinder.TodoItem{}, err
	}
	defer rollback(tx)
	if setID != "" {
		if err = lockLeetgrinderTodoSet(ctx, tx, setID); err != nil {
			return leetgrinder.TodoItem{}, err
		}
	}
	if err = saveTodoProblem(ctx, tx, problem); err != nil {
		return leetgrinder.TodoItem{}, err
	}
	source, _ := todoSourceJSON(problem)
	item := leetgrinder.TodoItem{ID: uuid.NewString(), SetID: setID, Problem: leetgrinder.Problem{Slug: problem.Slug}}
	if setID == "" {
		err = tx.QueryRowContext(ctx, `INSERT INTO leetgrinder_todo_items(id,problem_slug,source_data) VALUES($1,$2,$3::jsonb)
ON CONFLICT (problem_slug) WHERE set_id IS NULL DO UPDATE SET source_data=CASE WHEN EXCLUDED.source_data='{}'::jsonb THEN leetgrinder_todo_items.source_data ELSE EXCLUDED.source_data END,
created_at=CASE WHEN EXISTS (SELECT 1 FROM leetgrinder_attempts a WHERE a.problem_slug=EXCLUDED.problem_slug AND a.outcome IN ('solved','struggled') AND a.created_at>=leetgrinder_todo_items.created_at)
  THEN clock_timestamp() ELSE leetgrinder_todo_items.created_at END RETURNING id`, item.ID, problem.Slug, source).Scan(&item.ID)
	} else {
		err = tx.QueryRowContext(ctx, `INSERT INTO leetgrinder_todo_items(id,set_id,problem_slug,source_data,position)
VALUES($1,$2,$3,$4::jsonb,(SELECT count(*) FROM leetgrinder_todo_items WHERE set_id=$2))
ON CONFLICT (set_id,problem_slug) DO UPDATE SET source_data=CASE WHEN EXCLUDED.source_data='{}'::jsonb THEN leetgrinder_todo_items.source_data ELSE EXCLUDED.source_data END RETURNING id,position`, item.ID, setID, problem.Slug, source).Scan(&item.ID, &item.Position)
	}
	if err != nil {
		return leetgrinder.TodoItem{}, err
	}
	if err = recordTodoSource(ctx, tx, problem.Slug, item.ID, source); err != nil {
		return leetgrinder.TodoItem{}, err
	}
	if placed {
		place.ID = item.ID
		items, _, err := reorderLeetgrinderTodoSet(ctx, tx, setID, func(items []leetgrinder.TodoItem) ([]string, error) {
			return leetgrinder.MoveTodos(setID, items, []leetgrinder.TodoMove{place})
		})
		if err != nil {
			return leetgrinder.TodoItem{}, err
		}
		item.Position = slices.IndexFunc(items, func(i leetgrinder.TodoItem) bool { return i.ID == item.ID })
	}
	return item, tx.Commit()
}

// lockLeetgrinderTodoSet locks a set's row until the transaction ends, so
// changes to its entries' positions do not interleave.
func lockLeetgrinderTodoSet(ctx context.Context, tx *sql.Tx, setID string) error {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM leetgrinder_todo_sets WHERE id=$1 FOR UPDATE", setID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ReorderLeetgrinderTodoSet saves a new order for a set's entries in one
// transaction. order receives the entries in their saved order and returns
// every entry ID in the new order; its error aborts the reorder. It returns
// the entries in the new order and how many changed position.
func (s *Store) ReorderLeetgrinderTodoSet(ctx context.Context, setID string, order func([]leetgrinder.TodoItem) ([]string, error)) ([]leetgrinder.TodoItem, int, error) {
	if _, err := uuid.Parse(setID); err != nil {
		return nil, 0, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer rollback(tx)
	if err = lockLeetgrinderTodoSet(ctx, tx, setID); err != nil {
		return nil, 0, err
	}
	items, moved, err := reorderLeetgrinderTodoSet(ctx, tx, setID, order)
	if err != nil {
		return nil, 0, err
	}
	return items, moved, tx.Commit()
}

// reorderLeetgrinderTodoSet rewrites a locked set's positions in the order
// returned, which must hold each entry exactly once.
func reorderLeetgrinderTodoSet(ctx context.Context, tx *sql.Tx, setID string, order func([]leetgrinder.TodoItem) ([]string, error)) ([]leetgrinder.TodoItem, int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,set_id,slug,number,title,difficulty,topics,source_data,position,done_at
FROM (`+leetgrinderTodoRows+`) todo
WHERE set_key=$1
ORDER BY position,id`, setID)
	if err != nil {
		return nil, 0, err
	}
	items, err := scanLeetgrinderTodoItems(ctx, tx, rows)
	if err != nil {
		return nil, 0, err
	}
	ids, err := order(items)
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[string]leetgrinder.TodoItem, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	reordered := make([]leetgrinder.TodoItem, 0, len(ids))
	moved := 0
	for position, id := range ids {
		item, ok := byID[id]
		if !ok {
			return nil, 0, ErrInvalid
		}
		delete(byID, id)
		if item.Position != position {
			moved++
		}
		item.Position = position
		reordered = append(reordered, item)
	}
	if len(byID) != 0 {
		return nil, 0, ErrInvalid
	}
	if _, err = tx.ExecContext(ctx, `UPDATE leetgrinder_todo_items i SET position=o.n-1
FROM unnest($2::uuid[]) WITH ORDINALITY AS o(id,n)
WHERE i.set_id=$1 AND i.id=o.id AND i.position<>o.n-1`, setID, ids); err != nil {
		return nil, 0, err
	}
	return reordered, moved, nil
}

// DeleteLeetgrinderTodoItem removes an entry; later entries in its set move
// up one place.
func (s *Store) DeleteLeetgrinderTodoItem(ctx context.Context, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	var setID sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT set_id FROM leetgrinder_todo_items WHERE id=$1", id).Scan(&setID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if setID.Valid {
		if err = lockLeetgrinderTodoSet(ctx, tx, setID.String); err != nil {
			return err
		}
	}
	var position sql.NullInt64
	err = tx.QueryRowContext(ctx, "DELETE FROM leetgrinder_todo_items WHERE id=$1 RETURNING position", id).Scan(&position)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if position.Valid {
		if _, err = tx.ExecContext(ctx, "UPDATE leetgrinder_todo_items SET position=position-1 WHERE set_id=$1 AND position>$2", setID.String, position.Int64); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteLeetgrinderTodoSet deletes set id and its entries.
func (s *Store) DeleteLeetgrinderTodoSet(ctx context.Context, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	// The planner reads a set's ID before saving it on a new pick; its lock
	// keeps a delete from removing the set in between.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", leetgrinderPlannerLock); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM leetgrinder_todo_sets WHERE id=$1", id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// loadLeetgrinderTodoExport returns every todo set with all its entries, and
// the standalone entries, done or not, sets' entries in saved order and the
// standalone entries in creation order. Entries carry only
// the problem slug, source data and CreatedAt.
func loadLeetgrinderTodoExport(ctx context.Context, tx queryer) ([]leetgrinder.TodoSet, []leetgrinder.TodoItem, error) {
	sets, index, err := loadTodoSets(ctx, tx, "SELECT id,title,description,metadata::text,created_at FROM leetgrinder_todo_sets ORDER BY created_at,id", func(rows *sql.Rows, set *leetgrinder.TodoSet) error {
		var metadata string
		if err := rows.Scan(&set.ID, &set.Title, &set.Description, &metadata, &set.CreatedAt); err != nil {
			return err
		}
		return json.Unmarshal([]byte(metadata), &set.Metadata)
	})
	if err != nil {
		return nil, nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,COALESCE(set_id::text,''),problem_slug,source_data::text,created_at FROM leetgrinder_todo_items ORDER BY position,created_at,id")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	standalone := []leetgrinder.TodoItem{}
	for rows.Next() {
		var item leetgrinder.TodoItem
		var source string
		if err = rows.Scan(&item.ID, &item.SetID, &item.Problem.Slug, &source, &item.CreatedAt); err != nil {
			return nil, nil, err
		}
		if err = json.Unmarshal([]byte(source), &item.SourceData); err != nil {
			return nil, nil, err
		}
		if i, ok := index[item.SetID]; ok {
			sets[i].Items = append(sets[i].Items, item)
		} else if item.SetID == "" {
			standalone = append(standalone, item)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	return sets, standalone, nil
}
