package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/linkedin"
)

func newCompany(title string) Entity {
	return Entity{"slug": uuid.NewString(), "title": title, "category": "Test", "type": "company", "url": "https://example.com", "status": "not_started", "featured": false, "priority": "medium", "tags": []any{}, "body": "## Log\n"}
}

func TestConnectionCompaniesAndAddCompanies(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.Save(ctx, "company", Entity{"slug": "tracked/globex", "title": "Globex", "category": "Test", "type": "company", "url": "https://globex.example", "status": "applied", "featured": false, "priority": "high", "tags": []any{}, "body": ""}, nil); err != nil {
		t.Fatal(err)
	}
	rows := []linkedin.Connection{
		{Name: "Ada", Role: "Staff Engineer", Company: "Acme, Inc.", URL: "https://linkedin.com/in/ada"},
		{Name: "Bob", Role: "Recruiter", Company: "ACME", URL: "https://linkedin.com/in/bob"},
		{Name: "Cy", Role: "Engineering Manager", Company: "Acme Inc", URL: "https://linkedin.com/in/cy"},
		{Name: "Dee", Role: "SRE", Company: "Globex Corporation", URL: "https://linkedin.com/in/dee"},
		{Name: "Eve", Role: "Engineer", Company: "Initech", URL: "https://linkedin.com/in/eve"},
		{Name: "Fay", Role: "Founder", Company: "", URL: "https://linkedin.com/in/fay"},
	}
	if _, err := s.ImportConnections(ctx, rows, map[string]string{"https://www.linkedin.com/in/bob": "2026-08-01", "https://www.linkedin.com/in/eve": "2026-09-01"}); err != nil {
		t.Fatal(err)
	}
	checkConnectionCompanyPages(t, s)
	checkAddCompanies(t, s)
}

// checkConnectionCompanyPages checks paging, people order, tracked matches,
// filters and sorts of ConnectionCompanies.
func checkConnectionCompanyPages(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	page, err := s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 2, People: 2})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Companies) != 2 || page.NextOffset == nil || *page.NextOffset != 2 {
		t.Fatalf("page %+v", page)
	}
	acme := page.Companies[0]
	if acme.Name != "ACME" || acme.Connections != 3 || acme.TrackedSlug != "" || acme.LastContactedOn != "2026-08-01" {
		t.Fatalf("acme %+v", acme)
	}
	if len(acme.People) != 2 || acme.People[0].Name != "Bob" {
		t.Fatalf("recently contacted people should come first: %+v", acme.People)
	}
	if globex := page.Companies[1]; globex.TrackedSlug != "tracked/globex" || globex.TrackedTitle != "Globex" {
		t.Fatalf("globex should match the tracked company: %+v", globex)
	}
	checkConnectionCompanyFilters(t, s)
}

// checkConnectionCompanyFilters checks the role, query and tracked filters
// and the sorts of ConnectionCompanies.
func checkConnectionCompanyFilters(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	page, _ := s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 50, Untracked: true, Role: "engineer"})
	if page.Total != 2 || page.Companies[0].Connections != 2 || page.Companies[1].Name != "Initech" {
		t.Fatalf("role filter %+v", page)
	}
	page, _ = s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 50, Sort: "recent", MinConnections: 1, Query: "cme"})
	if page.Total != 1 || page.Companies[0].Connections != 3 {
		t.Fatalf("query/recent %+v", page)
	}
	page, _ = s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 50, Sort: "recent"})
	if page.Companies[0].Name != "Initech" {
		t.Fatalf("recent sort %+v", page)
	}
	if _, err := s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 50, Sort: "size"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad sort accepted", err)
	}
}

// checkAddCompanies adds companies over the imported connections and checks
// links, retries and that an invalid batch saves nothing.
func checkAddCompanies(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	added, err := s.AddCompanies(ctx, []Entity{newCompany("Acme"), newCompany("GLOBEX, Inc."), newCompany("acme inc"), newCompany("Initech")})
	if err != nil {
		t.Fatal(err)
	}
	results := added.Companies
	if added.Linked != 4 || !results[0].Created || results[1].Created || results[1].Slug != "tracked/globex" || results[1].Title != "Globex" || results[2].Created || results[2].Slug != results[0].Slug || !results[3].Created {
		t.Fatalf("results %+v", results)
	}
	bob, _ := s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 50, Query: "acme", People: 20})
	if bob.Companies[0].TrackedSlug != results[0].Slug || bob.Companies[0].LastContactedOn != "2026-08-01" {
		t.Fatalf("linking changed contact dates or missed the link: %+v", bob)
	}
	c, err := s.Detail(ctx, "company", results[0].Slug)
	if err != nil || c.Revision != results[0].Revision || c.Entry["status"] != "not_started" {
		t.Fatal(c, err)
	}
	checkAddCompaniesRetry(t, s, results[3].Slug)
}

// checkAddCompaniesRetry checks retrying an add is a no-op and an invalid
// batch saves nothing.
func checkAddCompaniesRetry(t *testing.T, s *Store, initech string) {
	t.Helper()
	ctx := context.Background()
	// Retrying is a no-op.
	again, err := s.AddCompanies(ctx, []Entity{newCompany("Initech")})
	if err != nil || again.Companies[0].Created || again.Companies[0].Slug != initech || again.Linked != 0 {
		t.Fatal(again, err)
	}
	// Invalid input saves nothing.
	bad := newCompany("Hooli")
	bad["url"] = "not a url"
	if _, err = s.AddCompanies(ctx, []Entity{newCompany("Pied Piper"), bad}); !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid company accepted", err)
	}
	if page, _ := s.List(ctx, "company", Filter{Limit: 100}); len(page.Entries) != 3 {
		t.Fatalf("partial batch saved: %d companies", len(page.Entries))
	}
}

func TestAddCompaniesAgreesWithTracked(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	datadog := newCompany("Datadog (DDOG)")
	datadog["slug"] = "datadog"
	globex := newCompany("Globex")
	for _, c := range []Entity{datadog, newCompany("Amazon Web Services"), newCompany("Newco Labs"), globex} {
		if _, err := s.Save(ctx, "company", c, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows := []linkedin.Connection{
		{Name: "Ada", Role: "SRE", Company: "Datadog", URL: "https://linkedin.com/in/ada"},
		{Name: "Bob", Role: "SRE", Company: "Umbrella", URL: "https://linkedin.com/in/bob"},
		{Name: "Cy", Role: "SRE", Company: "Amazon Web Services", URL: "https://linkedin.com/in/cy"},
		{Name: "Dee", Role: "SRE", Company: "Amazon", URL: "https://linkedin.com/in/dee"},
		{Name: "Eve", Role: "SRE", Company: "---", URL: "https://linkedin.com/in/eve"},
		{Name: "Fin", Role: "SRE", Company: "Newco Labs", URL: "https://linkedin.com/in/fin"},
	}
	if _, err := s.ImportConnections(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	// Bob was linked by hand to another company; Cy and Fin were deliberately unlinked.
	if _, err := s.DB.ExecContext(ctx, "UPDATE connections SET company_slug=CASE name WHEN 'Bob' THEN $1 END WHERE name IN ('Bob','Cy','Fin')", globex["slug"]); err != nil {
		t.Fatal(err)
	}
	page, err := s.ConnectionCompanies(ctx, ConnectionCompanyFilter{Limit: 50, Sort: "name"})
	if err != nil {
		t.Fatal(err)
	}
	tracked := map[string]string{}
	for _, c := range page.Companies {
		tracked[c.Name] = c.TrackedSlug
	}
	if len(page.Companies) != 5 || tracked["Datadog"] != "datadog" || tracked["Umbrella"] != globex["slug"] || tracked["Amazon"] != "" {
		t.Fatalf("tracked %v", tracked)
	}
	checkAddTrackedNames(t, s)
	checkAddShorterNames(t, s)
}

// changeSequence returns the workspace change counter.
func changeSequence(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRowContext(context.Background(), "SELECT change_sequence FROM workspace_metadata WHERE id=1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// checkAddTrackedNames checks names listed as tracked are not added and a new
// company takes only the connections that best match it.
func checkAddTrackedNames(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	sequence := func() int { return changeSequence(t, s) }
	before := sequence()
	added, err := s.AddCompanies(ctx, []Entity{newCompany("Datadog"), newCompany("umbrella"), newCompany("Amazon")})
	if err != nil {
		t.Fatal(err)
	}
	results := added.Companies
	if results[0].Created || results[0].Slug != "datadog" || results[0].Title != "Datadog (DDOG)" || results[1].Created || results[1].Title != "Globex" {
		t.Fatalf("names listed as tracked were added: %+v", results)
	}
	// Dee joins the new company; Cy still best matches Amazon Web Services and stays unlinked.
	if !results[2].Created || added.Linked != 1 {
		t.Fatalf("amazon %+v", added)
	}
	// Linking someone bumps the change counter for connections as well as companies.
	if after := sequence(); after != before+2 {
		t.Fatalf("change sequence %d -> %d", before, after)
	}
	var cy *string
	if err = s.DB.QueryRowContext(ctx, "SELECT company_slug FROM connections WHERE name='Cy'").Scan(&cy); err != nil || cy != nil {
		t.Fatalf("new shorter name took a connection from an existing company: %v %v", cy, err)
	}
}

// checkAddShorterNames checks shorter names leave better-matched connections
// alone and how duplicates are found within one batch.
func checkAddShorterNames(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	sequence := func() int { return changeSequence(t, s) }
	// Fin best matches the tracked Newco Labs, so a new shorter Newco leaves Fin unlinked.
	before := sequence()
	added, err := s.AddCompanies(ctx, []Entity{newCompany("Newco")})
	if err != nil || !added.Companies[0].Created || added.Linked != 0 || sequence() != before+1 {
		t.Fatal(added, err)
	}
	var fin *string
	if err = s.DB.QueryRowContext(ctx, "SELECT company_slug FROM connections WHERE name='Fin'").Scan(&fin); err != nil || fin != nil {
		t.Fatalf("Newco took a Newco Labs connection: %v %v", fin, err)
	}
	// Leading words of a tracked company count as tracked, like list_connection_companies.
	added, err = s.AddCompanies(ctx, []Entity{newCompany("Datadog Synthetics")})
	if err != nil || added.Companies[0].Created || added.Companies[0].Slug != "datadog" {
		t.Fatal(added, err)
	}
	// Within one batch, only exact names are duplicates, whatever the order.
	for _, batch := range [][]string{{"Hooli", "Hooli Robotics"}, {"Initech Robotics", "Initech"}} {
		added, err = s.AddCompanies(ctx, []Entity{newCompany(batch[0]), newCompany(batch[1]), newCompany(strings.ToUpper(batch[0]))})
		if err != nil || !added.Companies[0].Created || !added.Companies[1].Created || added.Companies[2].Created || added.Companies[2].Slug != added.Companies[0].Slug {
			t.Fatalf("batch %v: %+v %v", batch, added, err)
		}
	}
	if _, err = s.AddCompanies(ctx, []Entity{newCompany("!!!")}); !errors.Is(err, ErrInvalid) {
		t.Fatal("punctuation-only title accepted", err)
	}
}
