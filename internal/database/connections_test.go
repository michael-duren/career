package database

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/michael-duren/career-strategy/internal/linkedin"
)

func TestLegacyContactsImportAsConnections(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	var workspace Entity
	mustUnmarshal(t, fixture(t), &workspace)
	connections := as[[]any](t, workspace["connections"])
	delete(workspace, "connections")
	company := as[map[string]any](t, as[[]any](t, workspace["companies"])[0])
	company["contacts"] = []any{map[string]any{"id": "11111111-1111-4111-8111-111111111111", "name": "Zoë", "role": "", "email": "", "url": "", "notes": "Markdown **ok**"}}
	raw := mustMarshal(t, workspace)
	counts, err := s.Import(ctx, bytes.NewReader(raw), Source{Store: "fixture", Key: "legacy", Checksum: uuid.NewString(), Archive: "test"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if counts["connections"] != 1 {
		t.Fatalf("counts %v", counts)
	}
	var out bytes.Buffer
	if err = s.Export(ctx, &out); err != nil {
		t.Fatal(err)
	}
	var got Entity
	mustUnmarshal(t, out.Bytes(), &got)
	if !reflect.DeepEqual(got["connections"], connections) {
		t.Fatalf("legacy contacts exported as %v", got["connections"])
	}
	c, _ := s.Detail(ctx, "company", "company/nested")
	if _, err = s.Save(ctx, "company", company, &c.Revision); err == nil {
		t.Fatal("interactive save accepted legacy contacts")
	}
}

func TestConnectionSaveAndPhoto(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	id := uuid.NewString()
	e := Entity{"id": id, "name": " Ada ", "role": "SRE", "companyName": "Example", "companySlug": "company/nested", "email": "", "url": "", "connectedOn": "", "lastContactedOn": "2026-09-01", "cadenceDays": float64(30), "queued": true, "notes": "", "tags": []any{}, "photo": "stale"}
	saved, err := s.Save(ctx, "connection", e, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Entry["name"] != "Ada" || saved.Entry["url"] != nil || saved.Entry["photo"] != nil {
		t.Fatalf("saved %v", saved.Entry)
	}
	page, err := s.List(ctx, "connection", Filter{Limit: 100, Company: "company/nested"})
	if err != nil || len(page.Entries) != 2 {
		t.Fatalf("company filter %v %v", page, err)
	}
	if _, err = s.List(ctx, "book", Filter{Limit: 10, Linked: true}); !errors.Is(err, ErrInvalid) {
		t.Fatal("company filter accepted for books")
	}
	bad := Entity{}
	maps.Copy(bad, saved.Entry)
	bad["companySlug"] = "missing"
	if _, err = s.Save(ctx, "connection", bad, &saved.Revision); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing company: %v", err)
	}
	bad["cadenceDays"] = float64(0)
	if _, err = PrepareSave("connection", bad); err == nil {
		t.Fatal("zero cadence accepted")
	}

	rev, err := s.SetConnectionPhoto(ctx, id, "image/png", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetConnectionPhoto(ctx, uuid.NewString(), "image/png", []byte("png")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("photo for missing connection: %v", err)
	}
	detail, _ := s.Detail(ctx, "connection", id)
	if detail.Entry["photo"] != rev {
		t.Fatalf("photo revision %v", detail.Entry["photo"])
	}
	// The projection is read-only: saving the entity back keeps the photo.
	if _, err = s.Save(ctx, "connection", detail.Entry, &detail.Revision); err != nil {
		t.Fatal(err)
	}
	p, err := s.ConnectionPhoto(ctx, id)
	if err != nil || string(p.Data) != "png" {
		t.Fatalf("photo %v %v", p, err)
	}
	detail, _ = s.Detail(ctx, "connection", id)
	if err = s.Delete(ctx, "connection", id, &detail.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConnectionPhoto(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatal("photo survived connection delete")
	}
}

func TestImportConnections(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	manual := uuid.NewString()
	if _, err := s.Save(ctx, "connection", Entity{"id": manual, "name": "Manual", "role": "", "companyName": "", "email": "", "url": "https://linkedin.com/in/Manual/", "queued": false, "notes": "keep", "tags": []any{}}, nil); err != nil {
		t.Fatal(err)
	}
	rows := []linkedin.Connection{
		{Name: "Ada", Role: "SRE", Company: "Example, Inc.", URL: "https://www.linkedin.com/in/ada", ConnectedOn: "2026-01-02"},
		{Name: "Bob", Company: "Elsewhere", Email: "not an email", URL: "https://www.linkedin.com/in/bob"},
		{Name: "Dup", URL: "https://www.linkedin.com/in/ADA/"},
		{Name: "No URL"},
		{Name: "Manual Person", URL: "https://www.linkedin.com/in/manual"},
	}
	messages := map[string]string{"https://www.linkedin.com/in/ada": "2026-05-01", "https://www.linkedin.com/in/manual": "2026-04-01"}
	got, err := s.ImportConnections(ctx, rows, messages)
	if err != nil {
		t.Fatal(err)
	}
	want := ConnectionImport{Parsed: 5, Created: 2, Updated: 1, Skipped: 2, Linked: 1, MessagesMatched: 2}
	if got != want {
		t.Fatalf("summary %+v", got)
	}
	all := connectionEntriesByName(t, s)
	if all["Ada"]["companySlug"] != "company/nested" || all["Ada"]["lastContactedOn"] != "2026-05-01" || all["Ada"]["connectedOn"] != "2026-01-02" {
		t.Fatalf("ada %v", all["Ada"])
	}
	if all["Bob"]["email"] != "" || all["Bob"]["companySlug"] != nil {
		t.Fatalf("bob %v", all["Bob"])
	}
	if all["Manual Person"]["id"] != manual || all["Manual Person"]["notes"] != "keep" || all["Manual Person"]["lastContactedOn"] != "2026-04-01" {
		t.Fatalf("manual %v", all["Manual Person"])
	}

	checkConnectionReimport(t, s, rows, as[string](t, all["Bob"]["id"]))
}

// connectionsByName returns every connection keyed by name.
func connectionsByName(t *testing.T, s *Store) map[string]Result {
	t.Helper()
	page, err := s.List(context.Background(), "connection", Filter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Result{}
	for _, r := range page.Entries {
		out[as[string](t, r.Entry["name"])] = r
	}
	return out
}

// connectionEntriesByName returns every connection's entry keyed by name.
func connectionEntriesByName(t *testing.T, s *Store) map[string]Entity {
	t.Helper()
	out := map[string]Entity{}
	for name, r := range connectionsByName(t, s) {
		out[name] = r.Entry
	}
	return out
}

// checkConnectionReimport checks a manual link on Bob survives a re-import
// with the same LinkedIn company, and a changed company re-matches Ada.
func checkConnectionReimport(t *testing.T, s *Store, rows []linkedin.Connection, bobID string) {
	t.Helper()
	ctx := context.Background()
	bob, err := s.Detail(ctx, "connection", bobID)
	if err != nil {
		t.Fatal(err)
	}
	bob.Entry["companySlug"] = "company/nested"
	bob.Entry["notes"] = "mine"
	if _, err = s.Save(ctx, "connection", bob.Entry, &bob.Revision); err != nil {
		t.Fatal(err)
	}
	rows[0].Company = "Other Co"
	got, err := s.ImportConnections(ctx, rows, map[string]string{"https://www.linkedin.com/in/ada": "2026-03-01"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Updated != 1 || got.Unchanged != 2 || got.Created != 0 {
		t.Fatalf("reimport %+v", got)
	}
	all := connectionEntriesByName(t, s)
	if all["Bob"]["companySlug"] != "company/nested" || all["Bob"]["notes"] != "mine" {
		t.Fatalf("bob after reimport %v", all["Bob"])
	}
	if all["Ada"]["companySlug"] != nil || all["Ada"]["lastContactedOn"] != "2026-05-01" {
		t.Fatalf("ada after reimport %v", all["Ada"])
	}
}

func TestCompanySaveLinksUnlinkedConnections(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	rows := []linkedin.Connection{
		{Name: "Nia", Company: "Newco, Inc.", URL: "https://www.linkedin.com/in/nia"},
		{Name: "Sub", Company: "Newco Labs", URL: "https://www.linkedin.com/in/sub"},
		{Name: "Pat", Company: "Renamed Corp", URL: "https://www.linkedin.com/in/pat"},
		{Name: "Out", Company: "Unrelated", URL: "https://www.linkedin.com/in/out"},
	}
	if got, err := s.ImportConnections(ctx, rows, nil); err != nil || got.Linked != 0 {
		t.Fatalf("import %+v %v", got, err)
	}
	checkNewCompaniesLink(t, s)
	checkRenameLinks(t, s)
}

// connectionSlugs returns every connection's company link and revision, keyed
// by name.
func connectionSlugs(t *testing.T, s *Store) (map[string]any, map[string]string) {
	t.Helper()
	slugs, revisions := map[string]any{}, map[string]string{}
	for name, r := range connectionsByName(t, s) {
		slugs[name] = r.Entry["companySlug"]
		revisions[name] = r.Revision
	}
	return slugs, revisions
}

// checkNewCompaniesLink creates companies and checks they link the best
// matching people, with new revisions and change counter bumps.
func checkNewCompaniesLink(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	company, _ := s.Detail(ctx, "company", "company/nested")
	create := func(slug, title string) {
		e := Entity{}
		maps.Copy(e, company.Entry)
		e["slug"], e["title"] = slug, title
		if _, err := s.Save(ctx, "company", e, nil); err != nil {
			t.Fatal(err)
		}
	}
	_, revisions := connectionSlugs(t, s)
	before, niaRevision, outRevision := changeSequence(t, s), revisions["Nia"], revisions["Out"]
	// "Newco Labs" goes to the more specific company, not "Newco".
	create("newco-labs", "Newco Labs")
	create("newco", "Newco")
	got, revisions := connectionSlugs(t, s)
	if got["Nia"] != "newco" || got["Sub"] != "newco-labs" || got["Pat"] != nil || got["Out"] != nil || got["Zoë"] != "company/nested" {
		t.Fatalf("after create %v", got)
	}
	// Linked rows get a new revision so stale edits conflict; each company save
	// that linked someone also bumps the change counter for connections.
	if revisions["Nia"] == niaRevision || revisions["Out"] != outRevision {
		t.Fatalf("revisions %v (nia was %s, out was %s)", revisions, niaRevision, outRevision)
	}
	if after := changeSequence(t, s); after != before+4 {
		t.Fatalf("change sequence %d -> %d, want +4", before, after)
	}
	create("nobody", "Nobody Here")
	if after := changeSequence(t, s); after != before+5 {
		t.Fatalf("change sequence bumped for a company that linked no one: %d -> %d", before, after)
	}
}

// checkRenameLinks checks only a real rename links unlinked people, and a
// deliberate unlink survives a cosmetic rename.
func checkRenameLinks(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	slugs := func() map[string]any { got, _ := connectionSlugs(t, s); return got }
	// Saving without a rename leaves unlinked people alone; a rename links them.
	company, _ := s.Detail(ctx, "company", "company/nested")
	company.Entry["status"] = "applied"
	saved, err := s.Save(ctx, "company", company.Entry, &company.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if got := slugs(); got["Pat"] != nil {
		t.Fatalf("linked without rename %v", got)
	}
	saved.Entry["title"] = "Renamed"
	if saved, err = s.Save(ctx, "company", saved.Entry, &saved.Revision); err != nil {
		t.Fatal(err)
	}
	if got := slugs(); got["Pat"] != "company/nested" || got["Out"] != nil {
		t.Fatalf("after rename %v", got)
	}

	// A deliberate unlink survives a cosmetic rename.
	page, _ := s.List(ctx, "connection", Filter{Limit: 100, Company: "company/nested"})
	for _, r := range page.Entries {
		if r.Entry["name"] == "Pat" {
			delete(r.Entry, "companySlug")
			if _, err = s.Save(ctx, "connection", r.Entry, &r.Revision); err != nil {
				t.Fatal(err)
			}
		}
	}
	saved.Entry["title"] = "Renamed, Inc."
	if _, err = s.Save(ctx, "company", saved.Entry, &saved.Revision); err != nil {
		t.Fatal(err)
	}
	if got := slugs(); got["Pat"] != nil {
		t.Fatalf("cosmetic rename re-linked %v", got)
	}
}

func TestLinkUnlinkedConnectionsBatch(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	company, _ := s.Detail(ctx, "company", "company/nested")
	for slug, title := range map[string]string{"alpha": "Alpha", "beta": "Beta", "gamma": "Gamma"} {
		e := Entity{}
		maps.Copy(e, company.Entry)
		e["slug"], e["title"] = slug, title
		if _, err := s.Save(ctx, "company", e, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows := []linkedin.Connection{
		{Name: "A", Company: "Alpha", URL: "https://www.linkedin.com/in/a"},
		{Name: "B", Company: "Beta LLC", URL: "https://www.linkedin.com/in/b"},
		{Name: "G", Company: "Gamma", URL: "https://www.linkedin.com/in/g"},
	}
	if _, err := s.ImportConnections(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	// Simulate people imported before these companies were tracked.
	if _, err := s.DB.Exec("UPDATE connections SET company_slug=NULL WHERE name IN ('A','B','G')"); err != nil {
		t.Fatal(err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx)
	n, err := linkUnlinkedConnections(ctx, tx, nil)
	if err != nil || n != 0 {
		t.Fatalf("empty batch %d %v", n, err)
	}
	n, err = linkUnlinkedConnections(ctx, tx, []string{"alpha", "beta"})
	if err != nil || n != 2 {
		t.Fatalf("batch linked %d %v", n, err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	page, _ := s.List(ctx, "connection", Filter{Limit: 100})
	for _, r := range page.Entries {
		want := map[string]any{"A": "alpha", "B": "beta", "G": nil}[as[string](t, r.Entry["name"])]
		if name := as[string](t, r.Entry["name"]); (name == "A" || name == "B" || name == "G") && r.Entry["companySlug"] != want {
			t.Fatalf("%s linked to %v, want %v", name, r.Entry["companySlug"], want)
		}
	}
}

func TestMigration004RepairsLegacyContacts(t *testing.T) {
	s := emptyStore(t)
	ctx := context.Background()
	// Apply 001-003 by hand so 004 runs against populated company_contacts.
	migrateThrough(t, s, 3)
	if _, err := s.DB.Exec(`INSERT INTO companies(slug,title,category,type,url,status,featured,priority,tags,body,revision,position,contacts_present) VALUES
		('a','Acme','X','company','https://a.co','applied',false,'high','{}','','r1',1,true),('b','Beta','X','company','https://b.co','applied',false,'high','{}','','r2',2,true)`); err != nil {
		t.Fatal(err)
	}
	shared := "11111111-1111-4111-8111-111111111111"
	if _, err := s.DB.Exec(`INSERT INTO company_contacts VALUES
		('a',$1,0,'Sam','Eng','sam@a.co','https://www.linkedin.com/in/sam','hi'),
		('b',$1,0,'Sam again','','','https://WWW.linkedin.com/in/sam','second job'),
		('a','21111111-1111-4111-8111-111111111111',1,'Bad','','not an email','linkedin.com/in/bad','')`, shared); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	byName := connectionsByName(t, s)
	if len(byName) != 3 {
		t.Fatalf("migrated %v", byName)
	}
	if byName["Sam"].Entry["id"] != shared || byName["Sam"].Entry["url"] != "https://www.linkedin.com/in/sam" {
		t.Fatalf("first Sam %v", byName["Sam"].Entry)
	}
	again := byName["Sam again"].Entry
	if again["id"] == shared || again["url"] != nil || again["notes"] != "second job" || again["companySlug"] != "b" {
		t.Fatalf("second Sam %v", again)
	}
	bad := byName["Bad"]
	if bad.Entry["url"] != nil || bad.Entry["email"] != "" || bad.Entry["notes"] != "Profile: linkedin.com/in/bad\nEmail: not an email" {
		t.Fatalf("bad %v", bad.Entry)
	}
	// Repaired rows stay editable through the normal save path.
	bad.Entry["queued"] = true
	if _, err := s.Save(ctx, "connection", bad.Entry, &bad.Revision); err != nil {
		t.Fatal(err)
	}
}

// Contacts were URL- and email-validated on save, so archives only need the
// duplicate URL and reused-id repairs.
func TestLegacyArchiveRepairsContacts(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	var workspace Entity
	mustUnmarshal(t, fixture(t), &workspace)
	delete(workspace, "connections")
	company := as[map[string]any](t, as[[]any](t, workspace["companies"])[0])
	other := map[string]any{}
	maps.Copy(other, company)
	other["slug"] = "company/other"
	shared := "11111111-1111-4111-8111-111111111111"
	contact := func(name, email, url string) map[string]any {
		return map[string]any{"id": shared, "name": name, "role": "", "email": email, "url": url, "notes": ""}
	}
	company["contacts"] = []any{contact("Zoë", "", "https://www.linkedin.com/in/zoe")}
	other["contacts"] = []any{contact("Zoë elsewhere", "", "https://www.linkedin.com/in/ZOE")}
	workspace["companies"] = []any{company, other}
	raw := mustMarshal(t, workspace)
	counts, err := s.Import(ctx, bytes.NewReader(raw), Source{Store: "fixture", Key: "legacy-dirty", Checksum: uuid.NewString(), Archive: "test"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if counts["connections"] != 2 {
		t.Fatalf("counts %v", counts)
	}
	page, _ := s.List(ctx, "connection", Filter{Limit: 100})
	for _, r := range page.Entries {
		e := r.Entry
		if e["name"] == "Zoë elsewhere" && (e["id"] == shared || e["url"] != nil) {
			t.Fatalf("duplicate not repaired %v", e)
		}
	}
}

func TestImportRespectsUnlinkAndAdoptsURLlessRows(t *testing.T) {
	s := imported(t)
	ctx := context.Background()
	// The fixture's migrated contact "Zoë" at Example has no URL.
	rows := []linkedin.Connection{{Name: "Zoë", Company: "Example", URL: "https://www.linkedin.com/in/zoe"}, {Name: "Ada", Company: "Example", URL: "https://www.linkedin.com/in/ada"}}
	got, err := s.ImportConnections(ctx, rows, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Created != 1 || got.Updated != 1 {
		t.Fatalf("summary %+v", got)
	}
	zoe, _ := s.Detail(ctx, "connection", "11111111-1111-4111-8111-111111111111")
	if zoe.Entry["url"] != "https://www.linkedin.com/in/zoe" || zoe.Entry["notes"] != "Markdown **ok**" {
		t.Fatalf("zoe not adopted %v", zoe.Entry)
	}
	delete(zoe.Entry, "companySlug")
	if _, err = s.Save(ctx, "connection", zoe.Entry, &zoe.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ImportConnections(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	zoe, _ = s.Detail(ctx, "connection", "11111111-1111-4111-8111-111111111111")
	if zoe.Entry["companySlug"] != nil {
		t.Fatal("deliberate unlink was re-linked")
	}
}

func TestClipIsLinear(t *testing.T) {
	if got := clip(" "+strings.Repeat("é", 300)+"😀", 201); size(got) > 201 || !strings.HasPrefix(got, "é") {
		t.Fatalf("clip %q", got)
	}
	if got := clip("ab😀", 3); got != "ab" {
		t.Fatalf("clip splits surrogate pair: %q", got)
	}
	start := time.Now()
	if got := clip(strings.Repeat("x", 5<<20), 200); len(got) != 200 {
		t.Fatalf("clip kept %d bytes", len(got))
	}
	if time.Since(start) > time.Second {
		t.Fatal("clip is not linear")
	}
}
