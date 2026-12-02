package napkin

import "testing"

func TestNumbersSheet(t *testing.T) {
	s := NumbersSheet()
	if s.Version != SheetVersion || SheetVersion != "2026.2" {
		t.Fatalf("version = %q; want 2026.2", s.Version)
	}
	want := []string{"Conventions", "Latency", "Cache (Redis)", "Database (Postgres / MySQL)", "App server", "Kafka broker"}
	if len(s.Groups) != len(want) {
		t.Fatalf("got %d groups; want %d", len(s.Groups), len(want))
	}
	for i, g := range s.Groups {
		if g.Name != want[i] {
			t.Errorf("group %d = %q; want %q", i, g.Name, want[i])
		}
		if g.Icon == "" || len(g.Rows) == 0 {
			t.Errorf("group %q needs an icon and rows", g.Name)
		}
		for _, r := range g.Rows {
			if r.Label == "" || r.Value == "" {
				t.Errorf("group %q has an empty row %+v", g.Name, r)
			}
		}
	}
}

func TestKnownSheetVersion(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{SheetV1, true},
		{SheetV2, true},
		{SheetVersion, true},
		{"1999", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := KnownSheetVersion(tt.version); got != tt.want {
			t.Errorf("KnownSheetVersion(%q) = %v; want %v", tt.version, got, tt.want)
		}
	}
}

func TestNumbersSheetIsACopy(t *testing.T) {
	a := NumbersSheet()
	a.Groups[0].Rows[0].Value = "changed"
	if b := NumbersSheet(); b.Groups[0].Rows[0].Value == "changed" {
		t.Fatal("NumbersSheet shares state between calls")
	}
}

func TestLatencyMidpoints(t *testing.T) {
	// The midpoints the POC's LAT table adds up; a change needs a new SheetVersion.
	tests := []struct {
		name string
		got  float64
		want float64
	}{
		{"same AZ", LatSameAZ, 0.5},
		{"cross AZ", LatCrossAZ, 1.5},
		{"cross region", LatCrossRegion, 100},
		{"cache", LatCache, 1},
		{"DB in memory", LatDBMem, 3},
		{"DB from disk", LatDBDisk, 15},
		{"commit", LatCommit, 10},
		{"Kafka", LatKafka, 3},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %v; want %v", tt.name, tt.got, tt.want)
		}
	}
	if DBStorageBytes != 70_368_744_177_664 {
		t.Errorf("DBStorageBytes = %d; want 64 TiB", int64(DBStorageBytes))
	}
}
