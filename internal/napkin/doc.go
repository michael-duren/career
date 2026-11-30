// Package napkin is the engine behind the Napkin math module (docs/napkin/spec.md): the numbers
// sheet, the answer parser and formatters, and the grader. Everything here is a pure function of
// its inputs, with no database or HTTP, so the server can regenerate and grade a round from its
// seed alone.
//
// The behavior reference is the prototype in docs/napkin/reference/poc.html. The parser fixture in
// testdata/parse_cases.json is shared with the TypeScript parser so the two cannot drift.
package napkin
