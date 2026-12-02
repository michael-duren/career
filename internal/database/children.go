package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// writeChildren replaces the child rows of entry id. Callers validate e first,
// so the children asserted here have the shapes Validate checked.
func writeChildren(ctx context.Context, tx *sql.Tx, kind, id string, e Entity) error {
	exec := func(q string, a ...any) error { _, err := tx.ExecContext(ctx, q, a...); return err }
	switch kind {
	case kindWeek:
		return writeWeekMetrics(exec, id, e)
	case kindNote:
		if err := exec("DELETE FROM note_todos WHERE note_id=$1", id); err != nil {
			return err
		}
		todos, _ := e["todos"].([]any)
		for i, v := range todos {
			o, _ := v.(map[string]any)
			if err := exec("INSERT INTO note_todos(note_id,id,position,title,done) VALUES($1,$2,$3,$4,$5)", id, o["id"], i, o[fieldTitle], o["done"]); err != nil {
				return err
			}
		}
	case kindGoal:
		return writeGoalChildren(exec, id, e)
	}
	return nil
}

type execFunc func(q string, a ...any) error

func writeWeekMetrics(exec execFunc, id string, e Entity) error {
	if err := exec("DELETE FROM journal_week_metrics WHERE week_slug=$1", id); err != nil {
		return err
	}
	hours, _ := e["hours"].(map[string]any)
	targets, _ := e["targets"].(map[string]any)
	keys := map[string]bool{}
	for k := range hours {
		keys[k] = true
	}
	for k := range targets {
		keys[k] = true
	}
	for k := range keys {
		if err := exec("INSERT INTO journal_week_metrics(week_slug,track,hours,target) VALUES($1,$2,$3,$4)", id, k, hours[k], targets[k]); err != nil {
			return err
		}
	}
	return nil
}

func writeGoalChildren(exec execFunc, id string, e Entity) error {
	for _, t := range []string{"goal_notes", "goal_steps", "goal_metadata"} {
		if err := exec("DELETE FROM "+t+" WHERE goal_id=$1", id); err != nil {
			return err
		}
	}
	notes, _ := e[fieldNotes].([]any)
	for i, v := range notes {
		o, _ := v.(map[string]any)
		if err := exec("INSERT INTO goal_notes(goal_id,id,position,body,created_at) VALUES($1,$2,$3,$4,$5)", id, o["id"], i, o[fieldBody], o["createdAt"]); err != nil {
			return err
		}
	}
	steps, _ := e[fieldSteps].([]any)
	for i, v := range steps {
		o, _ := v.(map[string]any)
		if err := exec("INSERT INTO goal_steps(goal_id,id,position,title,done) VALUES($1,$2,$3,$4,$5)", id, o["id"], i, o[fieldTitle], o["done"]); err != nil {
			return err
		}
	}
	metadata, _ := e["metadata"].(map[string]any)
	for k, v := range metadata {
		if err := exec("INSERT INTO goal_metadata(goal_id,key,value) VALUES($1,$2,$3)", id, k, v); err != nil {
			return err
		}
	}
	return nil
}

func readChildren(ctx context.Context, q queryer, kind string, e Entity) error {
	id := e[models[kind].Key]
	switch kind {
	case kindWeek:
		return readWeekMetrics(ctx, q, id, e)
	case kindNote:
		todos, err := childJSON(ctx, q, "SELECT json_build_object('id',id,'title',title,'done',done) FROM note_todos WHERE note_id=$1 ORDER BY position", id)
		if err != nil {
			return err
		}
		// Omit when empty so exports of notes without todos stay unchanged.
		if len(todos) > 0 {
			e["todos"] = todos
		}
	case kindGoal:
		return readGoalChildren(ctx, q, id, e)
	}
	return nil
}

func readWeekMetrics(ctx context.Context, q queryer, id any, e Entity) error {
	hours := map[string]any{}
	e["hours"] = hours
	// targets is nil unless the week has targets; stray target values on a
	// week without targets are dropped so its export stays unchanged.
	var targets map[string]any
	if e["_targetsPresent"] == true {
		targets = map[string]any{}
		e["targets"] = targets
	}
	delete(e, "_targetsPresent")
	rows, err := q.QueryContext(ctx, "SELECT track,hours::double precision,target::double precision FROM journal_week_metrics WHERE week_slug=$1 ORDER BY track", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var h, t sql.NullFloat64
		if err := rows.Scan(&k, &h, &t); err != nil {
			return err
		}
		if h.Valid {
			hours[k] = h.Float64
		}
		if t.Valid && targets != nil {
			targets[k] = t.Float64
		}
	}
	return rows.Err()
}

func readGoalChildren(ctx context.Context, q queryer, id any, e Entity) error {
	for key, query := range map[string]string{fieldNotes: "SELECT json_build_object('id',id,'body',body,'createdAt',to_char(created_at AT TIME ZONE 'UTC','YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"')) FROM goal_notes WHERE goal_id=$1 ORDER BY position", fieldSteps: "SELECT json_build_object('id',id,'title',title,'done',done) FROM goal_steps WHERE goal_id=$1 ORDER BY position"} {
		a, err := childJSON(ctx, q, query, id)
		if err != nil {
			return err
		}
		e[key] = a
	}
	rows, err := q.QueryContext(ctx, "SELECT key,value FROM goal_metadata WHERE goal_id=$1 ORDER BY key", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	m := map[string]any{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return err
		}
		m[k] = v
	}
	e["metadata"] = m
	return rows.Err()
}

func childJSON(ctx context.Context, q queryer, query string, id any) ([]any, error) {
	rows, err := q.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	a := []any{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("child decode: %w", err)
		}
		a = append(a, v)
	}
	return a, rows.Err()
}
