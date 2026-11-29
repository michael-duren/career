package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
)

const leetgrinderProblemColumns = "slug,COALESCE(number,0),title,difficulty,array_to_json(topics)::text,optimal_time,optimal_space,optimal_note,optimal_source,metadata_source,(fetched_at IS NOT NULL AND title=''),fetch_attempts,import_metadata::text"

func scanLeetgrinderProblem(row interface{ Scan(dest ...any) error }) (leetgrinder.Problem, error) {
	var p leetgrinder.Problem
	var topics string
	var imported string
	if err := row.Scan(&p.Slug, &p.Number, &p.Title, &p.Difficulty, &topics, &p.OptimalTime, &p.OptimalSpace, &p.OptimalNote, &p.OptimalSource, &p.MetadataSource, &p.NotFound, &p.FetchAttempts, &imported); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(topics), &p.Topics); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(imported), &p.ImportMetadata); err != nil {
		return p, err
	}
	p.InCatalog = true
	return p, nil
}

func loadLeetgrinderProblems(ctx context.Context, q queryer) (map[string]leetgrinder.Problem, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+leetgrinderProblemColumns+" FROM leetgrinder_problems")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	problems := map[string]leetgrinder.Problem{}
	for rows.Next() {
		p, scanErr := scanLeetgrinderProblem(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		problems[p.Slug] = p
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Close before the topic query below, which may run on the same transaction.
	if err = rows.Close(); err != nil {
		return nil, err
	}
	names, err := loadLeetgrinderTopicNames(ctx, q, nil)
	if err != nil {
		return nil, err
	}
	for slug, p := range problems {
		problems[slug] = withTopicNames(p, names)
	}
	return problems, nil
}

// loadLeetgrinderTopicNames reads stored topic display names by slug: every
// name when slugs is nil, otherwise only those slugs'.
func loadLeetgrinderTopicNames(ctx context.Context, q queryer, slugs []string) (map[string]string, error) {
	query, args := "SELECT slug,name FROM leetgrinder_topics", []any{}
	if slugs != nil {
		query, args = query+" WHERE slug = ANY($1::text[])", []any{slugs}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var slug, name string
		if err := rows.Scan(&slug, &name); err != nil {
			return nil, err
		}
		names[slug] = name
	}
	return names, rows.Err()
}

// withTopicNames sets p.TopicNames to the names known for p's topics.
func withTopicNames(p leetgrinder.Problem, names map[string]string) leetgrinder.Problem {
	p.TopicNames = nil
	for _, slug := range p.Topics {
		if name := names[slug]; name != "" {
			if p.TopicNames == nil {
				p.TopicNames = map[string]string{}
			}
			p.TopicNames[slug] = name
		}
	}
	return p
}

// withStoredTopicNames loads the names for a single problem.
func withStoredTopicNames(ctx context.Context, q queryer, p leetgrinder.Problem) (leetgrinder.Problem, error) {
	if len(p.Topics) == 0 {
		return p, nil
	}
	names, err := loadLeetgrinderTopicNames(ctx, q, p.Topics)
	return withTopicNames(p, names), err
}

// LeetgrinderProblem returns the catalog row for slug, or a bare problem
// when the slug is not in the catalog.
func (s *Store) LeetgrinderProblem(ctx context.Context, slug string) (leetgrinder.Problem, error) {
	p, err := scanLeetgrinderProblem(s.DB.QueryRowContext(ctx, "SELECT "+leetgrinderProblemColumns+" FROM leetgrinder_problems WHERE slug=$1", slug))
	if errors.Is(err, sql.ErrNoRows) {
		return leetgrinder.Problem{Slug: slug}, nil
	}
	if err != nil {
		return p, err
	}
	return withStoredTopicNames(ctx, s.DB, p)
}

// seedLeetgrinderProblems inserts the curated catalog and a bare row for
// every attempted slug. Existing rows are left alone, so it runs after every
// migration.
func seedLeetgrinderProblems(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO leetgrinder_problems(slug,number,title,difficulty,optimal_time,optimal_space,optimal_note,optimal_source,metadata_source)
SELECT x.slug, NULLIF(x.number,0), x.title, x.difficulty, x."optimalTime", x."optimalSpace", COALESCE(x."optimalNote",''), 'curated', 'seed'
FROM jsonb_to_recordset($1::jsonb) AS x(slug text, number int, title text, difficulty text, "optimalTime" text, "optimalSpace" text, "optimalNote" text)
ON CONFLICT (slug) DO NOTHING`, string(leetgrinder.CatalogSeedJSON())); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO leetgrinder_problems(slug) SELECT DISTINCT problem_slug FROM leetgrinder_attempts
WHERE char_length(problem_slug) <= 100 ON CONFLICT (slug) DO NOTHING`)
	return err
}

// ensureLeetgrinderProblem adds a bare catalog row for slug if it has none.
func ensureLeetgrinderProblem(ctx context.Context, tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, slug string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO leetgrinder_problems(slug) VALUES($1) ON CONFLICT (slug) DO NOTHING", slug)
	return err
}

// upsertLeetgrinderMetadata stores LeetCode metadata for slug. Empty values
// never replace known ones, and the optimal columns are never touched. An
// extension save without topics (NeetCode pages have none) does not mark the
// row fetched, so the fetcher still asks LeetCode for its topics.
func upsertLeetgrinderMetadata(ctx context.Context, tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, slug string, m leetgrinder.ProblemMetadata, source string, now time.Time) error {
	var number any
	if m.Number > 0 {
		number = m.Number
	}
	var fetchedAt any = now
	if source == "extension" && len(m.Topics) == 0 {
		fetchedAt = nil
	}
	if err := upsertLeetgrinderTopicNames(ctx, tx, m.Topics); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO leetgrinder_problems(slug,number,title,difficulty,topics,metadata_source,fetched_at) VALUES($1,$2,$3,$4,$5::text[],$6,$7)
ON CONFLICT (slug) DO UPDATE SET
	number=COALESCE(EXCLUDED.number,leetgrinder_problems.number),
	title=COALESCE(NULLIF(EXCLUDED.title,''),leetgrinder_problems.title),
	difficulty=COALESCE(NULLIF(EXCLUDED.difficulty,''),leetgrinder_problems.difficulty),
	topics=CASE WHEN cardinality(EXCLUDED.topics)>0 THEN EXCLUDED.topics ELSE leetgrinder_problems.topics END,
	metadata_source=EXCLUDED.metadata_source,
	fetched_at=COALESCE(EXCLUDED.fetched_at,leetgrinder_problems.fetched_at)`, slug, number, m.Title, m.Difficulty, m.TopicSlugs(), source, fetchedAt)
	return err
}

// upsertLeetgrinderTopicNames stores the display names LeetCode sent for
// topic tags in one statement. A tag without a name is skipped, so an empty
// name never replaces a good one, and rows are written in slug order so
// concurrent saves lock them in the same order. A row whose name is unchanged
// is not rewritten.
func upsertLeetgrinderTopicNames(ctx context.Context, tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, topics []leetgrinder.TopicTag) error {
	byslug := map[string]string{}
	for _, t := range topics {
		if name := strings.TrimSpace(t.Name); t.Slug != "" && name != "" {
			byslug[t.Slug] = name
		}
	}
	if len(byslug) == 0 {
		return nil
	}
	slugs := slices.Sorted(maps.Keys(byslug))
	names := make([]string, len(slugs))
	for i, slug := range slugs {
		names[i] = byslug[slug]
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO leetgrinder_topics(slug,name)
SELECT slug,name FROM unnest($1::text[],$2::text[]) AS t(slug,name) ORDER BY slug
ON CONFLICT (slug) DO UPDATE SET name=EXCLUDED.name
WHERE leetgrinder_topics.name IS DISTINCT FROM EXCLUDED.name`, slugs, names)
	return err
}

// SaveLeetgrinderMetadata validates and stores metadata the extension read
// from LeetCode. A title is required: a fetched row without one means
// LeetCode has no such problem.
func (s *Store) SaveLeetgrinderMetadata(ctx context.Context, slug string, m leetgrinder.ProblemMetadata, now time.Time) error {
	if !leetgrinder.ValidSlug(slug) || m.Normalize() != nil || m.Title == "" {
		return ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if err = upsertLeetgrinderMetadata(ctx, tx, slug, m, "extension", now); err != nil {
		return err
	}
	return tx.Commit()
}

// saveLeetgrinderModelOptimal stores Claude's estimate of a problem's
// optimum, only when the problem has none yet: a curated or manual value
// (optimal_source other than empty) is never replaced.
func saveLeetgrinderModelOptimal(ctx context.Context, tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, slug string, r leetgrinder.AnalysisResult) error {
	if r.OptimalTime == "" || r.OptimalSpace == "" {
		return nil
	}
	if err := ensureLeetgrinderProblem(ctx, tx, slug); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE leetgrinder_problems SET optimal_time=$2,optimal_space=$3,optimal_note=$4,optimal_source='model'
WHERE slug=$1 AND optimal_source='' AND optimal_time='' AND optimal_space=''`, slug, r.OptimalTime, r.OptimalSpace, leetgrinder.CleanAnalysisText(r.OptimalNote, leetgrinder.MaxOptimalNote))
	return err
}

// LeetgrinderOptimalProblem returns slug's catalog row for the optimal
// complexity forms. It is ErrNotFound unless the problem has an attempt, since
// the optimum is hidden until the first attempt and a form must never create
// a row (and so queue a LeetCode fetch).
func (s *Store) LeetgrinderOptimalProblem(ctx context.Context, slug string) (leetgrinder.Problem, error) {
	return optimalProblem(ctx, s.DB, slug, "")
}

func optimalProblem(ctx context.Context, q queryer, slug, suffix string) (leetgrinder.Problem, error) {
	if !leetgrinder.ValidSlug(slug) {
		return leetgrinder.Problem{}, ErrNotFound
	}
	p, err := scanLeetgrinderProblem(q.QueryRowContext(ctx, "SELECT "+leetgrinderProblemColumns+" FROM leetgrinder_problems WHERE slug=$1 AND EXISTS (SELECT 1 FROM leetgrinder_attempts WHERE problem_slug=$1)"+suffix, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	return withStoredTopicNames(ctx, q, p)
}

// lockLeetgrinderOptimal returns slug's row locked for update, after checking
// that its optimal values still match the revision the form was rendered from
// (Problem.OptimalRevision).
func lockLeetgrinderOptimal(ctx context.Context, tx *sql.Tx, slug, revision string) (leetgrinder.Problem, error) {
	p, err := optimalProblem(ctx, tx, slug, " FOR UPDATE OF leetgrinder_problems")
	if err != nil {
		return p, err
	}
	if p.OptimalRevision() != revision {
		return p, ErrConflict
	}
	return p, nil
}

// SaveLeetgrinderManualOptimal stores the learner's own optimal time, space
// and note with optimal_source = 'manual', replacing a model estimate, a
// curated value or an earlier manual one. The values are validated with
// leetgrinder.NormalizeOptimal (ErrInvalid otherwise). ErrNotFound means the
// problem has no attempts, and ErrConflict that the values changed since the
// form was rendered. Later model estimates and catalog seeding never replace it.
func (s *Store) SaveLeetgrinderManualOptimal(ctx context.Context, slug, optimalTime, optimalSpace, note, revision string) error {
	optimalTime, optimalSpace, note, err := leetgrinder.NormalizeOptimal(optimalTime, optimalSpace, note)
	if err != nil {
		return ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if _, err = lockLeetgrinderOptimal(ctx, tx, slug, revision); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE leetgrinder_problems SET optimal_time=$2,optimal_space=$3,optimal_note=$4,optimal_source='manual' WHERE slug=$1", slug, optimalTime, optimalSpace, note); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearLeetgrinderModelOptimal removes Claude's estimate so the next analysis
// estimates again. It only ever clears optimal_source = 'model': a curated or
// manual value is ErrInvalid. ErrNotFound means the problem has no attempts,
// and ErrConflict that the values changed since the form was rendered.
// Existing analyses are left as they are.
func (s *Store) ClearLeetgrinderModelOptimal(ctx context.Context, slug, revision string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	p, err := lockLeetgrinderOptimal(ctx, tx, slug, revision)
	if err != nil {
		return err
	}
	if p.OptimalSource != "model" {
		return ErrInvalid
	}
	if _, err = tx.ExecContext(ctx, "UPDATE leetgrinder_problems SET optimal_time='',optimal_space='',optimal_note='',optimal_source='' WHERE slug=$1 AND optimal_source='model'", slug); err != nil {
		return err
	}
	return tx.Commit()
}

// NextLeetgrinderFetch picks one slug whose metadata the server should ask
// LeetCode for: a row with no title, or a seeded or extension-saved row of an
// attempted problem that has no topic tags yet, that LeetCode has not answered for, that is
// under the attempt cap and past its backoff. Newest rows go first.
// NeetCode-only problems are never asked about: LeetCode does not know them.
func (s *Store) NextLeetgrinderFetch(ctx context.Context, now time.Time) (string, bool, error) {
	var slug string
	err := s.DB.QueryRowContext(ctx, `SELECT p.slug FROM leetgrinder_problems p
WHERE p.fetched_at IS NULL AND p.fetch_attempts < $1 AND p.fetch_after <= $2
  AND p.slug NOT LIKE '`+leetgrinder.NeetCodeOnlyPrefix+`%'
  AND (p.title='' OR (p.metadata_source IN ('seed','extension','mcp') AND cardinality(p.topics)=0 AND EXISTS (SELECT 1 FROM leetgrinder_attempts a WHERE a.problem_slug=p.slug)))
ORDER BY p.title='' DESC, p.created_at DESC, p.slug LIMIT 1`, leetgrinder.MaxFetchAttempts, now).Scan(&slug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return slug, err == nil, err
}

// FinishLeetgrinderFetch records a fetch. A nil m with found false means
// LeetCode answered that the problem does not exist; err means the fetch
// failed and is retried after 1, 10, then 60 minutes.
func (s *Store) FinishLeetgrinderFetch(ctx context.Context, slug string, m *leetgrinder.ProblemMetadata, fetchErr error, now time.Time) error {
	if fetchErr != nil {
		_, err := s.DB.ExecContext(ctx, `UPDATE leetgrinder_problems SET fetch_attempts=fetch_attempts+1,
fetch_after=$2::timestamptz + CASE fetch_attempts+1 WHEN 1 THEN interval '1 minute' WHEN 2 THEN interval '10 minutes' ELSE interval '60 minutes' END
WHERE slug=$1`, slug, now)
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if _, err = tx.ExecContext(ctx, "UPDATE leetgrinder_problems SET fetch_attempts=fetch_attempts+1, fetched_at=$2 WHERE slug=$1", slug, now); err != nil {
		return err
	}
	if m != nil {
		if m.Normalize() != nil {
			return ErrInvalid
		}
		if err = upsertLeetgrinderMetadata(ctx, tx, slug, *m, "leetcode", now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
