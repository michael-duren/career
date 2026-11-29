# Working in this repo

Rules for anyone changing this code, human or agent. Tools enforce most of them; the rest are for review.
Setup, configuration and the full test suite are in [docs/developer.md](docs/developer.md).

## Before you push

`make check` must pass. It runs, in order: templ generate, format checks (gofmt, templ fmt, Prettier), go mod
tidy checks, strict lint (golangci-lint, ESLint and `tsc`), `go vet`, Go tests with `-race`, `npm test` and
`npm run tc`. `tsconfig.json` extends Astro's strictest preset, so ESLint, `tsc` and editors share one config. CI runs the same checks; a PR with a red check is not reviewed.

- `make fmt` fixes formatting. `make lint-go` and `make lint-ts` run one half of the lint.
- `lint/pending/` lists areas whose existing code does not pass a newly added rule yet; `make lint` skips them
  and `make lint-all` does not. New code is never in a pending area. A cleanup PR fixes its area and deletes
  that area's file.
- Never add `//nolint`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error` or a skipped test to get a change
  through. If a rule is wrong for a real case, change `.golangci.yml` or `eslint.config.mjs` in its own PR with
  the reason written next to the rule.
- Database-backed Go tests need `TEST_DATABASE_URL` (see docs/developer.md); CI fails if they skip.

## Commits and pull requests

- Conventional commits: `feat(scope): …`, `fix(scope): …`, `docs`, `chore`, `refactor`, `test`, `perf`, `ci`,
  `build`, `style`, `revert`. CI checks the PR title.
- Never add AI attribution (`Co-Authored-By` lines naming an AI, "Generated with …"). CI fails on it.
- One issue per PR. The body says what changed, why, how it was tested, and `Closes #N`.
- Add or update tests for every behavior change, and update the docs the change makes wrong (README, the
  feature doc in `docs/`, the developer guide).

## Go

Follow [Effective Go](https://go.dev/doc/effective_go), [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments),
the [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md) and
[Peter Bourgon's formatting and style](https://peter.bourgon.org/go-in-production/#formatting-and-style). In this repo:

- Every exported identifier has a doc comment that starts with its name (lint enforces it). Keep it short.
- Inline comments only where the code cannot say why: a constraint, a non-obvious invariant, a workaround with its
  reason. Never narrate what the next line does.
- Errors: return them, wrap with `%w` when you add context, compare with `errors.Is`/`errors.As`. Sentinel errors
  are package-level `errors.New` values (`ErrNotFound`), not strings built inline. Never ignore an error; if one
  truly cannot matter, assign it to `_` with the reason.
- `context.Context` is the first parameter of anything that does I/O, and requests use it
  (`http.NewRequestWithContext`, `QueryContext`).
- No panics in request paths. No package-level mutable state outside registries and embedded data.
- Tests sit next to the code in the same package, table-driven where cases vary by input. Database tests make
  and drop their own schema (see existing `_test.go` files).

## TypeScript, React and Astro

- Strict types: no `any`, no non-null `!`, no unchecked casts. Narrow `unknown` with checks or zod.
- Every promise is awaited, returned, or explicitly handled with `void` and a catch.
- `import type` for type-only imports. Follow the React hooks rules; effects do not set state they derive.
- Accessibility rules are strict: every control has a name, every image a text alternative, no autofocus.
- Use the shared formatters (`src/lib/format.ts` in the frontend, `internal/timefmt` in templ) for dates and
  times: 12-hour, as the design system says.

## UI

- The Architect design system ([docs/redesign/design-system.md](docs/redesign/design-system.md)) applies to every
  page: tokens only, never raw colors (`tests/no-raw-colors.test.ts` enforces it), the shared primitives in
  `src/components/ui/` and `public/ui/primitives.css`, thin line icons in `src/components/ui/icons.tsx` (16 viewBox,
  1px stroke, `currentColor`, never filled).
- Every page works in all four themes (Dark, Vellum, Cobalt, Concrete) and at 390px wide. Visual tests cover
  each page; update the baselines with `scripts/visual-tests.sh` when a change is intended.
- Features are modules ([docs/redesign/modules.md](docs/redesign/modules.md)): register a new one in both
  `src/lib/modules.ts` and `internal/modules/modules.go`; a disabled module's pages and API return 404.
