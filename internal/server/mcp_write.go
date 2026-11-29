package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/michael-duren/career-strategy/internal/database"
)

// mcpWritableKinds are the entry kinds MCP clients with career:write may edit.
var mcpWritableKinds = map[string]bool{kindGoal: true, kindCompany: true, kindNote: true, kindBook: true, kindConnection: true}

// managedFields are set by the server and cannot be written through MCP.
var managedFields = map[string]bool{"id": true, "slug": true, "createdAt": true, "updatedAt": true, "photo": true}

var errNeedsWrite = errors.New("this connection is read-only; reconnect the connector and choose \"Allow read and edit\" to change saved data")

func canWrite(req *mcp.CallToolRequest) bool {
	return req != nil && req.Extra != nil && req.Extra.TokenInfo != nil && slices.Contains(req.Extra.TokenInfo.Scopes, mcpWriteScope)
}

func writableKind(name string) (string, error) {
	if !mcpWritableKinds[name] {
		return "", invalidInput("kind must be goal, company, note, book or connection")
	}
	return mcpKinds[name], nil
}

// fillChildren gives new goal steps/notes and note todos the IDs and defaults
// the website would create, so clients only need to send titles and bodies.
// Goal notes re-sent without createdAt keep their time from previousNotes.
func fillChildren(kind string, e database.Entity, previousNotes any) error {
	keys := map[string][]string{kindGoal: {"steps", keyNotes}, kindNote: {"todos"}}[kind]
	now := time.Now().UTC().Format(time.RFC3339Nano)
	created := map[string]any{}
	old, _ := previousNotes.([]any)
	for _, raw := range old {
		if note, ok := raw.(map[string]any); ok {
			created[fmt.Sprint(note["id"])] = note["createdAt"]
		}
	}
	for _, key := range keys {
		items, _ := e[key].([]any)
		for _, raw := range items {
			item, ok := raw.(map[string]any)
			if !ok {
				continue // rejected by validation
			}
			if err := fillChild(key, item, created, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// fillChild gives one child of key its ID and, for notes, its creation time
// (from created when the note existed) or, for other children, done=false.
func fillChild(key string, item map[string]any, created map[string]any, now string) error {
	id, present := item["id"]
	if _, isString := id.(string); present && !isString {
		return invalidInput("%s id must be a string", key)
	}
	if id == nil || id == "" {
		item["id"] = uuid.NewString()
	}
	if key == keyNotes {
		if _, ok := item["createdAt"]; !ok {
			if at, ok := created[fmt.Sprint(item["id"])]; ok {
				item["createdAt"] = at
			} else {
				item["createdAt"] = now
			}
		}
	} else if _, ok := item["done"]; !ok {
		item["done"] = false
	}
	return nil
}

func setDefault(e database.Entity, key string, value any) {
	if _, ok := e[key]; !ok {
		e[key] = value
	}
}

// newEntry applies creation defaults and assigns the entry's key.
func newEntry(kind string, input map[string]any) (database.Entity, error) {
	e := database.Entity{}
	for k, v := range input {
		if managedFields[k] {
			continue
		}
		e[k] = v
	}
	setDefault(e, "tags", []any{})
	switch kind {
	case kindGoal:
		now := time.Now().UTC().Format(time.RFC3339Nano)
		e["id"], e["createdAt"], e["updatedAt"] = uuid.NewString(), now, now
		setDefault(e, "color", "#67e8f9")
		setDefault(e, "steps", []any{})
		setDefault(e, keyNotes, []any{})
		setDefault(e, "metadata", map[string]any{})
		if tags, _ := e["tags"].([]any); len(tags) > 0 {
			return nil, invalidInput("goals have no tags")
		}
		delete(e, "tags")
	case kindNote:
		e["id"] = uuid.NewString()
		setDefault(e, "description", "")
		setDefault(e, "body", "")
	case kindCompany:
		e["slug"] = uuid.NewString()
		setDefault(e, "type", kindCompany)
		setDefault(e, "featured", false)
		setDefault(e, "priority", "medium")
		setDefault(e, keyStatus, "not_started")
		setDefault(e, "body", "")
	case kindBook:
		e["slug"] = uuid.NewString()
		setDefault(e, "type", kindBook)
		setDefault(e, "featured", false)
		setDefault(e, "priority", "medium")
		setDefault(e, keyStatus, "backlog")
		setDefault(e, "authors", []any{})
		setDefault(e, "body", "")
	case kindConnection:
		e["id"] = uuid.NewString()
		setDefault(e, "role", "")
		setDefault(e, "companyName", "")
		setDefault(e, "email", "")
		setDefault(e, keyNotes, "")
		setDefault(e, "queued", false)
	}
	if err := fillChildren(kind, e, nil); err != nil {
		return nil, err
	}
	return e, nil
}

type createInput struct {
	Kind  string         `json:"kind" jsonschema:"goal, company, note, book or connection"`
	Entry map[string]any `json:"entry" jsonschema:"fields of the new entry; IDs, slugs and timestamps are generated"`
}

type updateInput struct {
	Kind     string         `json:"kind" jsonschema:"goal, company, note, book or connection"`
	ID       string         `json:"id" jsonschema:"entry ID or slug"`
	Revision string         `json:"revision" jsonschema:"revision returned by read_career_entry; the save fails if the entry changed since"`
	Fields   map[string]any `json:"fields" jsonschema:"only the fields to change; arrays such as steps, notes, todos, tags and dependsOn replace the whole array; null removes an optional field"`
}

type deleteInput struct {
	Kind     string `json:"kind" jsonschema:"goal, company, note, book or connection"`
	ID       string `json:"id" jsonschema:"entry ID or slug"`
	Revision string `json:"revision" jsonschema:"revision returned by read_career_entry; the delete fails if the entry changed since"`
}

func writeSchema[T any]() any {
	schema := inputSchema[T]()
	schema.Properties[keyKind].Enum = []any{kindBook, kindCompany, kindConnection, kindGoal, kindNote}
	return schema
}

var createAnnotations = &mcp.ToolAnnotations{Title: "Create career entry", DestructiveHint: new(bool), OpenWorldHint: new(bool)}
var updateAnnotations = &mcp.ToolAnnotations{Title: "Update career entry", OpenWorldHint: new(bool)}
var deleteIsDestructive = true
var deleteAnnotations = &mcp.ToolAnnotations{Title: "Delete career entry", DestructiveHint: &deleteIsDestructive, OpenWorldHint: new(bool)}

const fieldGuide = "Fields — goal: title, status (planned|active|done|dropped), startDate, endDate (YYYY-MM-DD), color (#rrggbb), dailyHours, selectedWeekdays (ISO weekdays 1=Monday through 7=Sunday; omitted means every day), dependsOn (goal IDs), steps [{title, done}] (mini goals: ordered, dateless sub-goals), notes [{body}], metadata {string: string}. " +
	"company: title, category, url, status (not_started|applied|interviewing|offer|rejected|passed), priority (high|medium|low), featured, tags, body (markdown). " +
	"note: title, topic, description, tags, body (markdown), todos [{title, done}]. " +
	"bookshelf: use kind=book for books, video courses, and papers (including articles and blog posts). Set entry.type to book, course, or paper when creating; update and delete by kind=book and ID. Fields: title, type, category (Computer Science|Networking|OS|Systems|Distributed Systems|Languages|Career|Online Course), status (backlog|reading|paused|completed|reference), priority (high|medium|low), authors [string], edition, isbn, url, cover, started, finished (YYYY-MM-DD), rating (0-5), featured, tags, body (markdown; optional chapter or module checklist). " +
	"connection: name, role, companyName, companySlug (linked company's ID: the trackedSlug from list_connection_companies, or a company's ID from search_career_context), email, url, connectedOn, lastContactedOn (YYYY-MM-DD), cadenceDays (check-in reminder interval), queued (manual flag in the cadence reminder list), stage (catch-up queue stage: to_contact|messaged|follow_up|referral_ask; an empty string takes the person out of the queue), snoozedUntil (YYYY-MM-DD; hidden from the catch-up queue until then; needs a stage and is dropped when the stage is cleared), notes, tags. Changing stage here does not count toward the weekly message target; only marking a message sent in the catch-up queue does."

func (s *Server) addWriteTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_career_entry",
		Description: "Create a goal, company, note, bookshelf item or connection. Confirm with the user first. " + fieldGuide + " Returns the new ID and revision.",
		InputSchema: writeSchema[createInput](),
		Annotations: createAnnotations,
	}, s.createCareerEntryTool)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_career_entry",
		Description: "Change fields of a goal, company, note, bookshelf item or connection. Confirm the change with the user first. Call read_career_entry first and pass its revision; send only changed fields. Existing steps, notes and todos keep their IDs; new ones may omit IDs. " + fieldGuide,
		InputSchema: writeSchema[updateInput](),
		Annotations: updateAnnotations,
	}, s.updateCareerEntryTool)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "delete_career_entry",
		Description: "Delete a goal, company, note, bookshelf item or connection. Books, video courses, and papers all use kind=book. Confirm with the user first; this cannot be undone. Call read_career_entry first and pass its revision.",
		InputSchema: writeSchema[deleteInput](),
		Annotations: deleteAnnotations,
	}, s.deleteCareerEntryTool)
}

// createCareerEntryTool handles the create_career_entry tool.
func (s *Server) createCareerEntryTool(ctx context.Context, req *mcp.CallToolRequest, in createInput) (*mcp.CallToolResult, any, error) {
	if !canWrite(req) {
		return nil, nil, errNeedsWrite
	}
	kind, err := writableKind(in.Kind)
	if err != nil {
		return nil, nil, err
	}
	entry, err := newEntry(kind, in.Entry)
	if err != nil {
		return nil, nil, err
	}
	return s.saveFromMCP(ctx, in.Kind, kind, entry, nil)
}

// updateCareerEntryTool handles the update_career_entry tool.
func (s *Server) updateCareerEntryTool(ctx context.Context, req *mcp.CallToolRequest, in updateInput) (*mcp.CallToolResult, any, error) {
	if !canWrite(req) {
		return nil, nil, errNeedsWrite
	}
	kind, err := writableKind(in.Kind)
	if err != nil {
		return nil, nil, err
	}
	if !database.ValidID(kind, in.ID) || in.Revision == "" {
		return nil, nil, invalidInput("valid id and revision are required")
	}
	if len(in.Fields) == 0 {
		return nil, nil, invalidInput("no fields to change")
	}
	current, err := s.db.Detail(ctx, kind, in.ID)
	if err != nil {
		return nil, nil, toolError(err)
	}
	entry := current.Entry
	previousNotes := entry[keyNotes]
	for k, v := range in.Fields {
		if managedFields[k] {
			return nil, nil, invalidInput("%s cannot be changed", k)
		}
		if v == nil {
			delete(entry, k)
		} else {
			entry[k] = v
		}
	}
	if err := fillChildren(kind, entry, previousNotes); err != nil {
		return nil, nil, err
	}
	return s.saveFromMCP(ctx, in.Kind, kind, entry, &in.Revision)
}

// deleteCareerEntryTool handles the delete_career_entry tool.
func (s *Server) deleteCareerEntryTool(ctx context.Context, req *mcp.CallToolRequest, in deleteInput) (*mcp.CallToolResult, any, error) {
	if !canWrite(req) {
		return nil, nil, errNeedsWrite
	}
	kind, err := writableKind(in.Kind)
	if err != nil {
		return nil, nil, err
	}
	if !database.ValidID(kind, in.ID) || in.Revision == "" {
		return nil, nil, invalidInput("valid id and revision are required")
	}
	if err := s.db.Delete(ctx, kind, in.ID, &in.Revision); err != nil {
		switch {
		case errors.Is(err, database.ErrCore):
			return nil, nil, invalidInput("this is a core page; edit it instead of deleting it")
		case errors.Is(err, database.ErrConflict):
			return nil, nil, invalidInput("the entry changed since it was read; read it again and retry with the new revision")
		default:
			return nil, nil, toolError(err)
		}
	}
	return nil, map[string]any{keyKind: in.Kind, "id": in.ID, keyDeleted: true}, nil
}

// saveFromMCP validates like the website and saves with an optimistic
// revision check, so a stale read can never overwrite newer edits.
func (s *Server) saveFromMCP(ctx context.Context, name, kind string, entry database.Entity, revision *string) (*mcp.CallToolResult, any, error) {
	prepared, err := database.PrepareSave(kind, entry)
	if err != nil {
		return nil, nil, invalidInput("%v", err)
	}
	saved, err := s.db.Save(ctx, kind, prepared, revision)
	switch {
	case errors.Is(err, database.ErrConflict) && revision == nil:
		return nil, nil, invalidInput("an entry with this ID already exists; update it instead or choose another title")
	case errors.Is(err, database.ErrConflict):
		return nil, nil, invalidInput("the entry changed since it was read; read it again, reapply the change, and retry")
	case err != nil:
		return nil, nil, toolError(err)
	}
	id, _ := saved.Entry[database.KeyField(kind)].(string)
	return nil, map[string]any{keyKind: name, "id": id, keyRevision: saved.Revision, "updatedAt": saved.Entry["updatedAt"]}, nil
}
