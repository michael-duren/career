# Career MCP server

The Go service serves an MCP endpoint at `https://career.duckgc.com/api/mcp`
(`PUBLIC_ORIGIN` + `/api/mcp`). It uses stateless Streamable HTTP with JSON responses and
reads the same PostgreSQL workspace as the website.

## Authorization

The server is its own single-owner OAuth 2.1 authorization server. No external provider or
extra secret is needed:

- Discovery: `/.well-known/oauth-protected-resource[/api/mcp]` (RFC 9728) and
  `/.well-known/oauth-authorization-server` (RFC 8414).
- Dynamic client registration at `/oauth/register` (RFC 7591). Clients are public
  (`token_endpoint_auth_method: none`); redirect URIs must be HTTPS or loopback HTTP.
  Loopback callbacks may use any port (RFC 8252).
- `/oauth/authorize` requires the website login, then shows a consent page where you choose
  **Allow read only** (`career:read`) or **Allow read and edit** (`career:read career:write`).
  The client's requested scope does not decide this. Authorization Code with PKCE `S256` only.
- `/oauth/token` issues 1-hour access tokens and 30-day rotating refresh tokens with the
  chosen scope, audience `/api/mcp`. Refreshing keeps the scope; to change it, reconnect.

Client IDs, codes and tokens are HMAC-signed claim sets keyed from `JWT_SECRET` with a
separate key per purpose, so every replica verifies them without shared sessions. Codes and
refresh tokens are single use: their IDs are recorded in `oauth_consumed_tokens`
(migration 007), so replay fails on every replica. Website session cookies and website JWTs
cannot authenticate MCP, and MCP tokens cannot call website APIs.

**Revoke everything:** rotate `JWT_SECRET` and restart. This signs out the website too and
invalidates every MCP client registration and token; reconnect clients afterwards.
Individual grants cannot be revoked; an issued access token stays valid for up to one hour.
Refresh tokens are single use: if a client loses a refresh response, it must reconnect.

## Connect clients

**Claude (web, desktop, mobile):** Settings → Connectors → Add custom connector, URL
`https://career.duckgc.com/api/mcp`. Leave the OAuth client ID/secret fields empty. Claude
registers itself, opens the consent page (sign in to the website if asked) and returns.
Enable the connector in a chat from the tools menu.

**Claude Code:**

```sh
claude mcp add --transport http career https://career.duckgc.com/api/mcp
```

Then run `/mcp` in Claude Code and authenticate `career`.

Other clients that support remote MCP with OAuth discovery and dynamic registration (Codex,
Gemini CLI, Cursor) use the same URL.

The endpoint must be reachable from the client. Claude's hosted connectors call it from
Anthropic's servers, so it must be publicly reachable through the Cloudflare tunnel. An
access policy in front of `/api/mcp`, `/oauth/*` or `/.well-known/*` that requires a browser
login blocks the connector.

## Tools

- `get_career_overview`: current timeline goals with status, dates and step progress,
  entry counts per kind, and interpretation rules. Start here.
- `list_career_entries`: page through one kind without bodies.
- `search_career_context`: case-insensitive phrase search with excerpts.
- `read_career_entry`: one entry with all metadata and body as JSON, in chunks.
- `list_connection_companies`: employers of your LinkedIn connections, grouped by
  normalized company name (case and suffixes like Inc ignored), with people count, most
  recent conversation date, a few people with roles and catch-up `stage` (when queued), and `trackedSlug` when the company is
  already on the companies board. Filter by `query`, `role` (count only matching people),
  `minConnections` and `untracked`; sort by `connections`, `recent` or `name`; page with
  `offset`/`limit` (1-100).
- `list_leetgrinder_todos`: named problem sets and individual problems. Returns set and
  item IDs for removal. A problem is done once a solved or struggled attempt is logged.
  Sets keep done problems with `done: true` and report `problemCount` and
  `remainingCount`; individual problems leave the list once done. Set problems come in
  the set's saved order with their 0-based `position`. Optional: `setID` lists one set
  (individual problems are then left out); `fields: "compact"` returns only `id`,
  `title`, `number`, `difficulty`, `done`, `position`, `pattern` and `neetcode150`
  (from `metadata`); `done` and `pattern` (matches `metadata.pattern`, ignoring case)
  filter; `limit` and `cursor` page. With any of these, each list reports
  `matchingCount` and, while more remain, `nextCursor` (`individualMatchingCount` and
  `individualNextCursor` for individual problems). Without them the output is unchanged.
- `get_leetgrinder_today`: today's goal and progress (new, review, bonus, practice, and
  `quick`, the problems quick-reviewed today, which do not count toward the goal), whether
  it is met, the streak, today's review picks with reason and recall, today's new picks
  from todos when that option is on (`newPicksFailed` is true when picking them failed this
  time; it is retried on the next access), and `alsoDue`, the count of other reviews due
  today and not attempted yet. Like the
  dashboard, the first access of a day freezes that day's goal and picks.
- `list_leetgrinder_reviews`: today's review picks in plan order (done or not), then the
  other reviews due by the end of today (flagged first, lowest recall, most overdue), then
  those due within `days` (0-30, default 7; 0 lists only today's), soonest first, up to
  `limit` (1-100, default 30). Each has its due date, `due`, recall, review reason,
  `flagged`, last outcome and `lastMode`, `todaysPick` and `attemptedToday`; `total` counts
  them all. `suggestedMode` is a hint: `full` after a forgotten quick review, on a due spot
  check, or when the last full attempt was struggled or unfinished, else `quick`. `requiredMode: "full"` appears
  when only a full attempt may review the problem (a forgotten quick review, or a spot
  check), and `spotCheck: true` on a spot check, which is listed only once it is due.
- `get_leetgrinder_stats`: per-topic weakness (weakest recall first; problems, solved,
  struggle rate, recall, due), attempted and solved per difficulty, and `weeks` (1-26,
  default 12) of weekly trends: problems solved, independent-solve rate, average minutes
  by difficulty, complexity-check accuracy and quick reviews; `quickReviews: {count,
  recallRate}` (recallRate left out with none) and `spotChecks: {passed, failed,
  currentRate}`. With `create_leetgrinder_todo_set` this
  supports requests such as "build me a two-week set for my weakest topics".

- `get_weekly_schedule`: one week (Monday to Sunday) of the weekly scheduler for any
  `date` in it (default: the current week in the schedule time zone). Returns settings,
  day windows, sessions (plans, recorded actual work, notes, canceled dates), recurring rules,
  goal hour summaries, Google busy time, warnings and the `revision` every schedule write
  needs. Times are RFC 3339 instants; weekday 1 is Monday.

Problem entries in `get_leetgrinder_today`, `list_leetgrinder_reviews` and
`list_leetgrinder_todos` include `url` for LeetCode and `neetcodeUrl` when a
matching NeetCode problem is known. Unmapped problems omit `neetcodeUrl`.
NeetCode-only problems (a NeetCode link with no LeetCode match, such as
`https://neetcode.io/problems/heap`) are accepted and tracked as
`neetcode-{slug}`; their `url` is the NeetCode page and they have no
`neetcodeUrl`.

Kinds: `goal`, `work_journal`, `personal_journal`, `note`, `page`, `book`, `company`,
`connection`, `audio_thought`. Audio thoughts are private and only returned when
requested by kind. Prompt `career_conversation` offers a guided entry point.

Modules that are turned off in Settings → Modules (until that screen lands, with `PATCH /api/settings`) are hidden here too:

- Their tools are not listed, and they return an error if called. These are the Leetgrinder
  tools, the weekly schedule tools (also hidden while Timeline is off, since Schedule depends on
  it), and `list_connection_companies` and `add_companies_to_queue`, which also need Companies.
- Entry tools reject their kinds.
- Search and `get_career_overview` leave their entries out.

Books, video courses, and papers (including short articles and blog posts) all use
`kind: "book"`. The entry's `type` field is `book`, `course`, or `paper`. List, search,
and read use `kind: "book"` for all three. To create a paper, pass
`{"kind":"book","entry":{"title":"...","type":"paper","category":"Systems","url":"https://..."}}`
to `create_career_entry`. For updates and deletes, read the item first and pass its
`id` and returned `revision` with `kind: "book"`.

Write tools (need **Allow read and edit**):

- `create_career_entry`: create a goal, company, note, bookshelf item or connection. IDs, slugs and
  timestamps are generated as random UUIDs, like the website.
- `update_career_entry`: patch a goal, company, note, bookshelf item or connection. Pass the
  `revision` from `read_career_entry` and only changed fields. A stale revision is
  rejected instead of overwriting newer edits. New steps, notes and todos may omit IDs.
- `delete_career_entry`: delete a goal, company, note, bookshelf item or connection. Needs the
  `revision` from `read_career_entry`; a stale revision is rejected instead of deleting
  the wrong version. Cannot be undone.
- `add_companies_to_queue`: batch-add 1-50 companies to the companies board as
  `not_started` with the website's outreach checklist and an empty Log, so no reach-out
  date is recorded. Only `title` is required; `category` defaults to "From connections",
  `url` to a LinkedIn company search link, `priority` to medium, and `why` fills the Why
  section (no `#`/`##` headings or unclosed code fences; `\r`, U+2028 and U+2029 count as
  line breaks). Titles need letters or digits. A name that `list_connection_companies`
  would report as tracked is skipped with `created: false` and the stored title and slug,
  so retries are safe. Tracked means connections at that employer are linked to a
  company, or the name equals a company's title or slug or starts with it as whole words,
  ignoring case and legal suffixes: with "Google" tracked, "Google DeepMind" is skipped.
  Use `create_career_entry` to add such a company deliberately. Within one batch only
  exact name repeats are skipped, so `["Acme", "Acme Robotics"]` creates both. Like a
  company created on the website, new companies pick up unlinked connections whose
  employer best matches them among all companies; the total is returned as
  `linkedConnections` and last-talked dates are not changed. The batch is all or nothing
  if any company fails validation.
- `create_leetgrinder_todo_set`: create a named set with up to 1000 problems, in the
  order given. Pass plain
  links or slugs in `problems`. Pass objects in `problemDetails` to copy each problem's
  `number`, `title`, `difficulty`, `topics`, and `metadata`. The set also accepts a
  `description` and `metadata`. Omit both problem arrays to create an empty set.
- `add_leetgrinder_todo_problem`: add a problem to a set with `setID`, or to the individual
  list without it. It accepts the same problem fields. Adding the same problem twice to one
  list keeps one entry; adding a done individual problem again queues it for another
  pass. A new set entry goes last unless `position` (0-based index), `beforeId` or
  `afterId` places it; these also move an entry already in the set, and need `setID`.
  `list_leetgrinder_todos` returns each entry's `sourceProblem` snapshot and
  catalog fields. Imported source snapshots stay on the catalog problem if
  a todo is removed.
- `reorder_leetgrinder_set`: change a set's saved order. Pass `setID` and exactly one of
  `orderedIds` (entry IDs to put first, in that order; the rest keep their relative
  order after them; repeated IDs are ignored), `moves` (`[{id, beforeId | afterId |
  toIndex}]`, applied in turn), or `orderBy`, sort keys applied in turn with ties keeping
  the current order. A key's `field` is `title`, `number`, `difficulty`, `done`, `slug`
  or `metadata.<key>`; with `values` matching entries come first in that order, without
  them entries sort by value (`descending` to flip) and those lacking it go last. For
  example `[{"field":"metadata.pattern","values":["Trees","Graphs"]},
  {"field":"metadata.neetcode150","values":[true]},{"field":"metadata.positionInPattern"}]`.
  IDs not in the set are rejected by name and nothing changes; done status, attempts and
  metadata are untouched. Returns `moved`, `problemCount` and the first 20 entries (`id`,
  `title`, `done`, `position`). Daily new picks from todos follow each set's order.
- `remove_leetgrinder_todo_problem`: remove one todo entry by its ID; later entries in its
  set move up.
- `remove_leetgrinder_todo_set`: remove a set and its todo entries by set ID. These tools
  do not delete attempt history or problem metadata.
- `log_leetgrinder_attempt`: log an attempt from chat, for a problem solved on a
  whiteboard, in an IDE or a mock interview. Takes a problem link or slug, `outcome`
  (solved, struggled, unfinished), `minutes` (1-240), and optionally `assisted`, `notes`,
  `timeComplexity` and `spaceComplexity` (required for solved and struggled), `code` with
  `codeLanguage`, `wantsReview` and `approach`. It is checked like an extension attempt,
  dated now, counted as new, review or practice like any attempt (returned as `kind`, left
  out if today cannot be read after saving), and
  recorded with source `mcp`. Pass the same `id` to retry without logging twice (the
  tool generates one when omitted, so Claude should pass its own); the same `id` with
  different values is refused. A problem whose LeetCode details are not known yet is
  logged with a `warning`, in case the slug is a typo, including on a retry. `historyUrl` is the problem's page in the app.
  `mode` is `full` (default) or `quick`. A quick review takes `outcome` recalled, partial
  or forgot, the recalled approach in `notes`, `timeComplexity` and `spaceComplexity`
  (required unless forgot), `minutes` (default 3) and, for partial, `missed` (time,
  space, both or detail; by default what the complexity check against the optimum found,
  else detail); `assisted`, code, `wantsReview`, `approach` and correctness answers are
  refused. It is refused for a problem that is not due or flagged, that needs a full
  attempt (a forgotten quick review or a due spot check), or that already has a full
  attempt today. The response has `mode`,
  `missed` when set, and `quickReviewsToday` instead of `kind`; it never says whether the
  review was picked for a spot check.

- Weekly schedule writes take the `revision` from `get_weekly_schedule` and return the
  updated week; a stale revision is rejected. They go through the same scheduler rules as
  the website: planning changes check Google availability fresh, and overlaps, day
  windows and goal eligibility are validated. Times accept RFC 3339 or a local
  `YYYY-MM-DDTHH:MM` in the schedule time zone.
  - `save_schedule_session`: create a one-off future session, or edit any existing
    session's plan, past ones included. Assign `goalId` (optional `stepId`, or
    `newStepTitle` to add a subgoal) or a `title` for a fixed commitment such as lunch.
    Editing a recurring occurrence changes that date only. A checked-off or skipped
    session keeps that outcome at its new time, unless it moves to a later day or off a
    goal; explicit recorded times are edited with `record_schedule_actual`.
    Optional `notes` is plain text for that session (up to 5,000 characters, also shown
    in its Google Calendar event): leave it out to keep the saved notes, send an empty
    string to clear them. To change only the notes, resend the session's date, times and
    assignment unchanged; nothing else about it changes. `record_schedule_actual` takes `notes` the same way. Rules have
    no notes; add them per occurrence. Changing a rule moves notes to the new occurrence
    in the same week, and removes them when that week has none.
  - `remove_schedule_session`: cancel a session, past or future. It stays listed with
    `state: canceled` and any check-off or skip is cleared. `scope: "future"` also ends
    its rule from that occurrence (from today for a past one, keeping the occurrences in
    between as history). An unplanned log is
    deleted; sessions with explicit recorded times are kept.
  - `save_schedule_rule`: create or change a weekly rule (`weekday`, `localStart`,
    `durationMinutes`, `effectiveFrom`, optional `effectiveTo`). A change with `id` ends
    the old rule the day before `effectiveFrom` and starts a replacement with a new ID.
  - `end_schedule_rule`: delete a rule from `from` (today or later). Later sessions that
    have not started or recorded work are removed; earlier history is kept. A rule
    that already ended before `from` is rejected; one ended on or before its first date
    is removed.
  - `record_schedule_actual`: with `sessionId`, `status` `explicit` (with `start`/`end`),
    `assumed` (done as planned, allowed from its scheduled date) or `skipped`. Without
    `sessionId`, logs unplanned explicit work for `goalId`.
  - `update_schedule_settings`: replace the IANA `timeZone`, `defaultDay` window and
    optional `weekdays`/`dates` overrides (`start`, `end`, `nextDay`).

Saves and deletes use the website's validation. Claude clients ask before
running write tools unless you allow them permanently. Request
bodies are limited to 64 KiB.

## Verify

```sh
make test-postgres   # includes the OAuth flow and MCP tool tests
```

`internal/server/mcp_test.go` covers discovery, registration, login redirect, consent,
cross-origin approval rejection, PKCE, code replay, refresh rotation, read tools, and write
tools (scope enforcement, revision conflicts, validation) and the connection company tools
through the Go MCP client. `internal/server/mcp_scheduler_test.go` covers weekly schedule
reads and writes. `internal/database/connection_companies_test.go` covers grouping,
filters, duplicate detection and linking.

## History

An earlier TypeScript MCP (Netlify Functions with an external OAuth provider) lives in
`src/lib/mcp-*.ts` and `scripts/career-mcp.mjs`. It is not deployed. The Go server replaces it.
`npm test` still runs its tests (`tests/mcp.test.ts`, `tests/mcp-oauth.test.ts`, `tests/mcp-bridge.test.mjs`).
