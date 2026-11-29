package server

import (
	"database/sql"
	"encoding/json"
	"testing"
)

// exportSlug decodes an object by its slug alone.
type exportSlug struct {
	Slug string `json:"slug"`
}

// goalCounts decodes a daily goal or progress of new and review problems.
type goalCounts struct {
	New    int `json:"new"`
	Review int `json:"review"`
}

// as returns v as a T, failing the test when it is not one.
func as[T any](t *testing.T, v any) T {
	t.Helper()
	out, ok := v.(T)
	if !ok {
		t.Fatalf("got %T (%v), want %T", v, v, out)
	}
	return out
}

// noErr fails the test when err is not nil.
func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fatalIfNegative fails the test with message when a string index i is -1.
func fatalIfNegative(t *testing.T, i int, message string) {
	t.Helper()
	if i < 0 {
		t.Fatal(message)
	}
}

// mustUnmarshal decodes data into v, failing the test on error.
func mustUnmarshal(t *testing.T, data []byte, v any) {
	t.Helper()
	noErr(t, json.Unmarshal(data, v))
}

// dropSchema drops a test schema and reports a failure to drop it.
func dropSchema(t *testing.T, db *sql.DB, schema string) {
	t.Helper()
	if _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
		t.Error(err)
	}
}

// mustJSON marshals v, failing the test on error.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
