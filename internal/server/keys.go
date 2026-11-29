package server

// Strings that recur across handlers: JSON keys, entry kinds, form values and
// OAuth parameters. Each value is part of an API contract and must not change.
const (
	keyCode     = "code"
	keyDeleted  = "deleted"
	keyError    = "error"
	keyGoals    = "goals"
	keyKind     = "kind"
	keyNew      = "new"
	keyNotes    = "notes"
	keyRevision = "revision"
	keyStatus   = "status"
	keyTitle    = "title"

	kindBook        = "book"
	kindCompany     = "company"
	kindConnection  = "connection"
	kindGoal        = "goal"
	kindNote        = "note"
	kindWeek        = "week"
	journalPersonal = "personal"
	journalRunning  = "running"
	journalWork     = "work"

	formTrue   = "true"
	schemeHTTP = "http"

	paramClientID          = "client_id"
	grantAuthorizationCode = "authorization_code"
	grantRefreshToken      = "refresh_token"

	careerStudyPlanPath = "/2026/career-study-plan"
)
