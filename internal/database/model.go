package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// Entity is one entry as JSON-shaped data, keyed by its field names.
type Entity = map[string]any
type field struct {
	Name, Column, Type string
	Optional           bool
	Max                int
	Values             string
}
type model struct {
	Table, Key, Collection string
	Fields                 []field
}

var models = buildModels()

func fields(spec string) []field {
	var out []field
	for s := range strings.FieldsSeq(spec) {
		p := strings.Split(s, ":")
		f := field{Name: p[0], Column: p[0], Type: p[1]}
		if strings.HasSuffix(f.Name, "?") {
			f.Optional = true
			f.Name = strings.TrimSuffix(f.Name, "?")
			f.Column = f.Name
		}
		if len(p) > 2 {
			f.Column = p[2]
		}
		out = append(out, f)
	}
	return out
}
func buildModels() map[string]model {
	base := "title:string description:string tags:array body:string updatedAt?:timestamp:updated_at"
	cat := "title:string category:string type:string url?:url cover?:url status:string featured:bool priority:string tags:array body:string updatedAt?:timestamp:updated_at"
	return map[string]model{
		kindRun:        {"running_notes", "id", "runningNotes", fields("id:id title:string runDate:date:run_date startedAt:timestamp:started_at distanceKm?:number:distance_km durationMin?:number:duration_min tags:array body:string updatedAt?:timestamp:updated_at")},
		kindNote:       {tableNotes, "id", tableNotes, fields("id:id topic:string createdAt?:timestamp:created_at " + base)},
		kindDocument:   {tableDocuments, "id", tableDocuments, fields("id:id " + base)},
		kindPersonal:   {"personal_journal_entries", "id", "personalJournal", fields("id:id date:undated:entry_date " + base)},
		kindWeek:       {"journal_weeks", "slug", "weeks", fields("slug:id week:int year:int dates:range tags:array body:string updatedAt?:timestamp:updated_at")},
		kindBook:       {tableBooks, "slug", tableBooks, fields("slug:id " + cat + " edition?:string authors:array isbn?:string started?:date finished?:date rating?:number")},
		kindCompany:    {tableCompanies, "slug", tableCompanies, fields("slug:id " + strings.Replace(cat, "url?:url", "url:url", 1))},
		kindConnection: {tableConnections, "id", tableConnections, fields("id:uuid name:string role:string companyName:string:company_name companySlug?:id:company_slug email:string url?:url connectedOn?:date:connected_on lastContactedOn?:date:last_contacted_on cadenceDays?:int:cadence_days queued:bool stage?:string snoozedUntil?:date:snoozed_until notes:string tags:array updatedAt?:timestamp:updated_at")},
		kindGoal:       {tableGoals, "id", tableGoals, fields("id:uuid status:string title:string startDate:date:start_date endDate:date:end_date color:color dailyHours?:number:daily_hours selectedWeekdays?:weekdays:selected_weekdays createdAt:timestamp:created_at updatedAt:timestamp:updated_at")},
	}
}

var idRE = regexp.MustCompile(`^[a-zA-Z0-9_/-]{1,200}$`)
var uuidRE = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Validation errors. Several are wrapped with the field or kind they concern,
// so the message reads as before, for example "title too long".
var (
	errUnknownKind            = errors.New("unknown entry kind")
	errNullRequired           = errors.New("is required (null is unsupported)")
	errNotBoolean             = errors.New("must be boolean")
	errNotString              = errors.New("must be a string")
	errInvalidValue           = errors.New("invalid")
	errExceeds                = errors.New("exceeds")
	errTooLong                = errors.New("too long")
	errEmpty                  = errors.New("is empty")
	errUnsupported            = errors.New("unsupported")
	errWeekNotPositive        = errors.New("week must be positive")
	errYearBefore2000         = errors.New("year before 2000")
	errCadenceNotPositive     = errors.New("cadenceDays must be positive")
	errInvalidWeekdays        = errors.New("invalid selectedWeekdays")
	errDuplicateWeekdays      = errors.New("invalid or duplicate selectedWeekdays")
	errInvalidID              = errors.New("invalid ID")
	errInvalidUUID            = errors.New("invalid UUID")
	errInvalidColor           = errors.New("invalid color")
	errInvalidWeekRange       = errors.New("invalid week date range")
	errInvalidPriority        = errors.New("invalid priority")
	errInvalidBookEnum        = errors.New("invalid book enum")
	errInvalidProgress        = errors.New("invalid progress")
	errInvalidCompanyEnum     = errors.New("invalid company enum")
	errInvalidConnectionEmail = errors.New("invalid connection email")
	errInvalidStage           = errors.New("stage must be one of")
	errSnoozeNeedsStage       = errors.New("snoozedUntil needs a stage")
	errInvalidGoalStatus      = errors.New("invalid goal status")
	errDependsOnNotArray      = errors.New("dependsOn must be an array")
	errInvalidPrerequisite    = errors.New("invalid or duplicate prerequisite")
	errInvalidGoalRange       = errors.New("invalid goal range")
	errInvalidMetadata        = errors.New("invalid metadata")
	errInvalidMetadataItem    = errors.New("invalid metadata item")
	errInvalidChild           = errors.New("invalid child")
	errInvalidChildUUID       = errors.New("invalid/duplicate child UUID")
	errUnsupportedChildFields = errors.New("unsupported child fields")
	errEmptyChild             = errors.New("empty child")
	errInvalidContactURL      = errors.New("invalid contact URL")
	errInvalidContactEmail    = errors.New("invalid contact email")
	errObjectRequired         = errors.New("object required")
	errContactsMoved          = errors.New("contacts moved to connections; reload before saving")
	errTooManyAuthors         = errors.New("too many authors")
	errAuthorTooLong          = errors.New("author too long")
)

func size(s string) int { return len(utf16.Encode([]rune(s))) }
func validDate(s string) bool {
	t, e := time.Parse("2006-01-02", s)
	return e == nil && t.Format("2006-01-02") == s
}
func number(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok && !math.IsNaN(n) && !math.IsInf(n, 0)
}
func allowed(s, values string) bool {
	return slices.Contains(strings.Split(values, "|"), s)
}
func validURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// checkedString returns e[key] for a field the field loop in Validate has
// already checked is a string, so the assertion cannot fail.
func checkedString(e Entity, key string) string {
	s, _ := e[key].(string)
	return s
}

// Validate checks e against the model of kind: every field's type and bounds,
// the kind's own rules, and that e has no fields the kind does not know.
func Validate(kind string, e Entity) error {
	m, ok := models[kind]
	if !ok {
		return errUnknownKind
	}
	known := map[string]bool{}
	for _, f := range m.Fields {
		known[f.Name] = true
		v, exists := e[f.Name]
		if !exists && f.Optional {
			continue
		}
		if !exists || v == nil {
			return fmt.Errorf("%s %w", f.Name, errNullRequired)
		}
		if err := validateField(f, v); err != nil {
			return err
		}
	}
	if err := validateKind(kind, e, known); err != nil {
		return err
	}
	for k := range e {
		if !known[k] {
			return fmt.Errorf("%w %s field %s", errUnsupported, kind, k)
		}
	}
	return nil
}

func validateField(f field, v any) error {
	switch f.Type {
	case "bool":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s %w", f.Name, errNotBoolean)
		}
		return nil
	case "int", "number":
		return validateNumber(f, v)
	case "array":
		return validateArray(f, v)
	case "weekdays":
		return validateWeekdays(v)
	default:
		str, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s %w", f.Name, errNotString)
		}
		return validateString(f, str)
	}
}

func validateNumber(f field, v any) error {
	n, ok := number(v)
	if !ok || n < 0 || (f.Type == "int" && n != math.Trunc(n)) {
		return fmt.Errorf("%w %s", errInvalidValue, f.Name)
	}
	switch {
	case f.Name == fieldWeek && n < 1:
		return errWeekNotPositive
	case f.Name == "year" && n < 2000:
		return errYearBefore2000
	case f.Name == "cadenceDays" && n < 1:
		return errCadenceNotPositive
	}
	if limit := numberLimit(f.Name); n > limit {
		return fmt.Errorf("%s %w %v", f.Name, errExceeds, limit)
	}
	return nil
}

func numberLimit(name string) float64 {
	switch name {
	case "distanceKm":
		return 500
	case "durationMin":
		return 1440
	case fieldWeek:
		return 10000
	case "year":
		return 2200
	case "rating":
		return 5
	case "dailyHours":
		return 24
	case "cadenceDays":
		return 3650
	}
	return 168.0
}

func validateArray(f field, v any) error {
	a, ok := v.([]any)
	if !ok || len(a) > 30 {
		return fmt.Errorf("%w %s", errInvalidValue, f.Name)
	}
	limit := 80
	if f.Name == "authors" {
		limit = 200
	}
	for _, item := range a {
		s, ok := item.(string)
		if !ok || size(s) > limit || (f.Name == "tags" && strings.TrimSpace(s) == "") {
			return fmt.Errorf("%w %s item", errInvalidValue, f.Name)
		}
	}
	return nil
}

func validateWeekdays(v any) error {
	days, ok := v.([]any)
	if !ok || len(days) > 7 {
		return errInvalidWeekdays
	}
	seen := map[int]bool{}
	for _, day := range days {
		n, ok := number(day)
		i := int(n)
		if !ok || n != math.Trunc(n) || i < 1 || i > 7 || seen[i] {
			return errDuplicateWeekdays
		}
		seen[i] = true
	}
	return nil
}

func validateString(f field, str string) error {
	switch f.Type {
	case "id", "uuid", "color":
		return validatePattern(f.Type, str)
	case "date", typeUndated:
		if (f.Type != typeUndated || str != "") && !validDate(str) {
			return fmt.Errorf("%w %s", errInvalidValue, f.Name)
		}
	case "timestamp":
		if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
			return fmt.Errorf("%w timestamp %s", errInvalidValue, f.Name)
		}
	case fieldURL:
		if !validURL(str) {
			return fmt.Errorf("%w %s URL", errInvalidValue, f.Name)
		}
	case "range":
		p := strings.Split(str, " to ")
		if len(p) != 2 || !validDate(p[0]) || !validDate(p[1]) || p[1] < p[0] {
			return errInvalidWeekRange
		}
	case "string":
		return validateText(f.Name, str)
	}
	return nil
}

func validatePattern(typ, str string) error {
	switch typ {
	case "id":
		if !idRE.MatchString(str) {
			return errInvalidID
		}
	case "uuid":
		if !uuidRE.MatchString(str) {
			return errInvalidUUID
		}
	case "color":
		if !colorRE.MatchString(str) {
			return errInvalidColor
		}
	}
	return nil
}

func validateText(name, str string) error {
	if size(str) > textLimit(name) {
		return fmt.Errorf("%s %w", name, errTooLong)
	}
	if allowed(name, "title|topic|category|name") && strings.TrimSpace(str) == "" {
		return fmt.Errorf("%s %w", name, errEmpty)
	}
	return nil
}

func textLimit(name string) int {
	switch name {
	case fieldTitle, "category", fieldName, "role", "companyName":
		return 200
	case fieldEmail:
		return 254
	case fieldNotes:
		return 5000
	case "topic":
		return 100
	case fieldBody:
		return 100000
	}
	return 1000
}

// validateKind applies the rules of one kind after every field has passed, and
// marks the extra fields the kind accepts as known.
func validateKind(kind string, e Entity, known map[string]bool) error {
	switch kind {
	case kindBook:
		return validateBook(e, known)
	case kindCompany:
		return validateCompany(e, known)
	case kindConnection:
		return validateConnection(e, known)
	case kindWeek:
		return validateWeekMetrics(e, known)
	case kindNote:
		// Older clients and archives have no todos; absence means none.
		known["todos"] = true
		if v, exists := e["todos"]; exists {
			return validateChildren("todos", v, 200)
		}
	case kindGoal:
		return validateGoal(e, known)
	}
	return nil
}

func validatePriority(e Entity) error {
	if !allowed(checkedString(e, "priority"), "high|medium|low") {
		return errInvalidPriority
	}
	return nil
}

func validateBook(e Entity, known map[string]bool) error {
	if err := validatePriority(e); err != nil {
		return err
	}
	if !allowed(checkedString(e, "category"), "Computer Science|Networking|OS|Systems|Distributed Systems|Languages|Career|Online Course") || !allowed(checkedString(e, "status"), "backlog|reading|paused|completed|reference") || !allowed(checkedString(e, "type"), "book|course|paper") {
		return errInvalidBookEnum
	}
	known["progress"] = true
	p, exists := e["progress"]
	if !exists {
		return nil
	}
	v, ok := p.(map[string]any)
	if !ok || len(v) != 3 {
		return errInvalidProgress
	}
	u, _ := v["unit"].(string)
	t, tok := number(v["total"])
	c, cok := number(v["completed"])
	if !allowed(u, "chapter|page|module|section|lecture") || !tok || !cok || t < 0 || t > 100000 || c < 0 || c > t || t != math.Trunc(t) || c != math.Trunc(c) {
		return errInvalidProgress
	}
	return nil
}

func validateCompany(e Entity, known map[string]bool) error {
	if err := validatePriority(e); err != nil {
		return err
	}
	if e["type"] != kindCompany || !allowed(checkedString(e, "status"), "not_started|applied|interviewing|offer|rejected|passed") {
		return errInvalidCompanyEnum
	}
	// Legacy archives embed contacts; Import converts them to connections.
	known["contacts"] = true
	if v, exists := e["contacts"]; exists {
		return validateChildren("contacts", v, 200)
	}
	return nil
}

func validateConnection(e Entity, known map[string]bool) error {
	// photo is a read-only projection of connection_photos.
	known["photo"] = true
	if s := checkedString(e, fieldEmail); s != "" {
		if a, err := mail.ParseAddress(s); err != nil || a.Address != s {
			return errInvalidConnectionEmail
		}
	}
	if _, exists := e["stage"]; exists && !allowed(checkedString(e, "stage"), ConnectionStages) {
		return fmt.Errorf("%w %s", errInvalidStage, StageList())
	}
	// A snooze only hides someone in the queue.
	if _, snoozed := e["snoozedUntil"]; snoozed {
		if _, staged := e["stage"]; !staged {
			return errSnoozeNeedsStage
		}
	}
	return nil
}

func validateWeekMetrics(e Entity, known map[string]bool) error {
	for _, key := range []string{"hours", "targets"} {
		known[key] = true
		v, exists := e[key]
		if !exists && key == "targets" {
			continue
		}
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%w %s", errInvalidValue, key)
		}
		for k, v := range obj {
			n, ok := number(v)
			if size(k) > 80 || !ok || n < 0 || n > 168 {
				return fmt.Errorf("%w %s metric", errInvalidValue, key)
			}
		}
	}
	return nil
}

func validateGoal(e Entity, known map[string]bool) error {
	if !allowed(checkedString(e, "status"), "planned|active|done|dropped") {
		return errInvalidGoalStatus
	}
	known["dependsOn"] = true
	if err := validateDependsOn(e["dependsOn"]); err != nil {
		return err
	}
	start, end := checkedString(e, "startDate"), checkedString(e, "endDate")
	if start < "1900-01-01" || end > "2200-12-31" || end < start {
		return errInvalidGoalRange
	}
	for key, limit := range map[string]int{fieldNotes: 500, fieldSteps: 200} {
		known[key] = true
		if err := validateChildren(key, e[key], limit); err != nil {
			return err
		}
	}
	known["metadata"] = true
	return validateMetadata(e["metadata"])
}

func validateDependsOn(v any) error {
	deps, ok := v.([]any)
	if !ok {
		return errDependsOnNotArray
	}
	seen := map[string]bool{}
	for _, dep := range deps {
		id, ok := dep.(string)
		if !ok || !uuidRE.MatchString(id) || seen[id] {
			return errInvalidPrerequisite
		}
		seen[id] = true
	}
	return nil
}

func validateMetadata(v any) error {
	obj, ok := v.(map[string]any)
	if !ok || len(obj) > 50 {
		return errInvalidMetadata
	}
	for k, v := range obj {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(k) == "" || size(k) > 80 || size(s) > 2000 {
			return errInvalidMetadataItem
		}
	}
	return nil
}

func validateChildren(kind string, v any, limit int) error {
	a, ok := v.([]any)
	if !ok || len(a) > limit {
		return fmt.Errorf("%w %s", errInvalidValue, kind)
	}
	seen := map[string]bool{}
	for _, raw := range a {
		o, ok := raw.(map[string]any)
		if !ok {
			return errInvalidChild
		}
		if err := validateChild(kind, o, seen); err != nil {
			return err
		}
	}
	return nil
}

// childSpec maps each string field of a child of kind to its maximum size.
func childSpec(kind string) map[string]int {
	spec := map[string]int{"id": 36}
	switch kind {
	case "contacts":
		spec[fieldName] = 200
		spec["role"] = 200
		spec[fieldEmail] = 254
		spec[fieldURL] = 100000
		spec[fieldNotes] = 5000
	case fieldNotes:
		spec[fieldBody] = 20000
		spec["createdAt"] = 100
	case fieldSteps, "todos":
		spec[fieldTitle] = 500
	}
	return spec
}

func validateChild(kind string, o map[string]any, seen map[string]bool) error {
	id, _ := o["id"].(string)
	if !uuidRE.MatchString(id) || seen[id] {
		return errInvalidChildUUID
	}
	seen[id] = true
	spec := childSpec(kind)
	hasDone := allowed(kind, "steps|todos")
	want := len(spec)
	if hasDone {
		want++
	}
	if len(o) != want {
		return errUnsupportedChildFields
	}
	for k, limit := range spec {
		if err := validateChildField(k, o[k], limit); err != nil {
			return err
		}
	}
	if hasDone {
		if _, ok := o["done"].(bool); !ok {
			return fmt.Errorf("%w %s done", errInvalidValue, kind)
		}
	}
	return nil
}

func validateChildField(k string, v any, limit int) error {
	s, ok := v.(string)
	if !ok || size(s) > limit {
		return fmt.Errorf("%w %s", errInvalidChild, k)
	}
	if allowed(k, "name|title|body") && strings.TrimSpace(s) == "" {
		return fmt.Errorf("%w %s", errEmptyChild, k)
	}
	if k == "createdAt" {
		if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
			return err
		}
	}
	if k == fieldURL && s != "" && !validURL(s) {
		return errInvalidContactURL
	}
	if k == fieldEmail && s != "" {
		a, err := mail.ParseAddress(s)
		if err != nil || a.Address != s {
			return errInvalidContactEmail
		}
	}
	return nil
}

// Decode parses raw as a JSON object.
func Decode(raw []byte) (Entity, error) {
	var e Entity
	err := json.Unmarshal(raw, &e)
	if e == nil && err == nil {
		err = errObjectRequired
	}
	return e, err
}

// NormalizeForSave normalizes interactive saves like the existing Zod schemas.
// Imports deliberately bypass this function so a dry run never silently changes
// source data.
func NormalizeForSave(kind string, input Entity) Entity {
	e := Entity{}
	maps.Copy(e, input)
	trimStrings(e, fieldTitle, "topic")
	if kind == kindCompany {
		trimStrings(e, "category")
	}
	normalizeTags(e)
	if kind == kindBook {
		normalizeBook(e)
	}
	if kind == kindCompany && e["cover"] == "" {
		delete(e, "cover")
	}
	if kind == kindConnection {
		normalizeConnection(e)
	}
	normalizeChildren(kind, e)
	if kind == kindGoal {
		if metadata, ok := e["metadata"].(map[string]any); ok {
			out := Entity{}
			for k, v := range metadata {
				out[strings.TrimSpace(k)] = v
			}
			e["metadata"] = out
		}
	}
	return e
}

// trimStrings trims the string values of keys in e.
func trimStrings(e Entity, keys ...string) {
	for _, key := range keys {
		if s, ok := e[key].(string); ok {
			e[key] = strings.TrimSpace(s)
		}
	}
}

// deleteEmpty removes keys whose value is the empty string.
func deleteEmpty(e Entity, keys ...string) {
	for _, key := range keys {
		if e[key] == "" {
			delete(e, key)
		}
	}
}

func normalizeTags(e Entity) {
	tags, ok := e["tags"].([]any)
	if !ok {
		return
	}
	out := make([]any, len(tags))
	for i, v := range tags {
		if s, ok := v.(string); ok {
			out[i] = strings.TrimSpace(s)
		} else {
			out[i] = v
		}
	}
	e["tags"] = out
}

func normalizeBook(e Entity) {
	if authors, ok := e["authors"].([]any); ok {
		out := []any{}
		for _, v := range authors {
			s, ok := v.(string)
			if !ok {
				out = append(out, v)
				continue
			}
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		e["authors"] = out
	}
	deleteEmpty(e, fieldURL, "cover", "started", "finished")
}

func normalizeConnection(e Entity) {
	trimStrings(e, fieldName, "role", "companyName", fieldEmail)
	deleteEmpty(e, fieldURL, "companySlug", "connectedOn", "lastContactedOn", "stage", "snoozedUntil")
	// Leaving the queue ends any snooze, as the queue endpoints do.
	if _, staged := e["stage"]; !staged {
		delete(e, "snoozedUntil")
	}
	delete(e, "photo")
}

// normalizeChildren trims the text fields of goal notes and steps and note todos.
func normalizeChildren(kind string, e Entity) {
	children := map[string][]string{}
	if kind == kindGoal {
		children[fieldNotes] = []string{fieldBody}
		children[fieldSteps] = []string{fieldTitle}
	}
	if kind == kindNote {
		children["todos"] = []string{fieldTitle}
	}
	for key, trim := range children {
		items, ok := e[key].([]any)
		if !ok {
			continue
		}
		out := make([]any, len(items))
		for i, v := range items {
			o, ok := v.(map[string]any)
			if !ok {
				out[i] = v
				continue
			}
			child := Entity{}
			maps.Copy(child, o)
			trimStrings(child, trim...)
			out[i] = child
		}
		e[key] = out
	}
}

// KeyField names the entity field an entry of this kind is identified by
// ("id" or "slug"), so callers don't have to hard-code which kinds use which.
func KeyField(kind string) string {
	return models[kind].Key
}

// ValidID reports whether id has the shape of a key for kind: a UUID for goals
// and connections, a slug-like ID otherwise.
func ValidID(kind, id string) bool {
	if _, ok := models[kind]; !ok {
		return false
	}
	if kind == kindGoal || kind == kindConnection {
		return uuidRE.MatchString(id)
	}
	return idRE.MatchString(id)
}

// PrepareSave normalizes an interactive save, fills goal defaults and
// validates the result.
func PrepareSave(kind string, input Entity) (Entity, error) {
	if _, exists := input["contacts"]; exists && kind == kindCompany {
		return nil, errContactsMoved
	}
	if kind == kindBook {
		if authors, ok := input["authors"].([]any); ok {
			if len(authors) > 30 {
				return nil, errTooManyAuthors
			}
			for _, v := range authors {
				if s, ok := v.(string); ok && size(s) > 200 {
					return nil, errAuthorTooLong
				}
			}
		}
	}
	e := NormalizeForSave(kind, input)
	goalDefaults(kind, e)
	return e, Validate(kind, e)
}

// Older archives and clients have no dependency fields.
func goalDefaults(kind string, e Entity) {
	if kind != kindGoal || e == nil {
		return
	}
	if _, ok := e["status"]; !ok {
		e["status"] = "planned"
	}
	if _, ok := e["dependsOn"]; !ok {
		e["dependsOn"] = []any{}
	}
	if _, ok := e["selectedWeekdays"]; !ok {
		e["selectedWeekdays"] = []any{float64(1), float64(2), float64(3), float64(4), float64(5), float64(6), float64(7)}
	}
}
