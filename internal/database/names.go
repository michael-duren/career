package database

// Entry kinds, as models keys them.
const (
	kindBook       = "book"
	kindCompany    = "company"
	kindConnection = "connection"
	kindGoal       = "goal"
	kindDocument   = "document"
	kindNote       = "note"
	kindPersonal   = "personal"
	kindRun        = "run"
	kindWeek       = "week"
)

// Tables that projections and exports treat specially.
const (
	tableBooks       = "books"
	tableCompanies   = "companies"
	tableConnections = "connections"
	tableDocuments   = "documents"
	tableGoals       = "goals"
	tableNotes       = "notes"
)

// Entity and child field names shared by validation, storage and import.
const (
	fieldBody  = "body"
	fieldEmail = "email"
	fieldName  = "name"
	fieldNotes = "notes"
	fieldSteps = "steps"
	fieldTitle = "title"
	fieldURL   = "url"
	fieldWeek  = "week"
)

// Scheduler mutation actions that create or record a session.
const (
	actionSession = "session"
	actionActual  = "actual"
	actionRule    = "rule"
)

// searchKindSession is the SiteSearch kind of an upcoming schedule session.
const searchKindSession = "session"

// typeUndated is the field type of a date that may be empty.
const typeUndated = "undated"
