package database

import (
	"context"
	"testing"
)

func TestWeekTargetWithoutTargetsPresent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	week := Entity{"slug": "2030/week-02", "week": 2.0, "year": 2030.0, "dates": "2030-01-07 to 2030-01-13", "tags": []any{}, "body": "", "hours": map[string]any{"study": 2.0}}
	if _, err := s.Save(ctx, kindWeek, week, nil); err != nil {
		t.Fatal(err)
	}
	// A target on a week saved without targets: older data and hand edits can leave this row shape.
	if _, err := s.DB.ExecContext(ctx, "UPDATE journal_week_metrics SET target=5 WHERE week_slug='2030/week-02'"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Detail(ctx, kindWeek, "2030/week-02")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Entry["targets"]; ok {
		t.Fatalf("targets %v on a week without targets", r.Entry["targets"])
	}
	if hours := as[map[string]any](t, r.Entry["hours"]); hours["study"] != 2.0 {
		t.Fatalf("hours %v", hours)
	}
}
