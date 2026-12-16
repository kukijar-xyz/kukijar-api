# Agent instructions for kukijar

kukijar is a backend-only Go REST API on Postgres, with images in an S3-compatible bucket, deployed
to Railway. People keep learning tracks and post short "kukis" to them; readers follow tracks, react
and save. The JSON API under `/api/v1/` serves Next.js and mobile clients. Read [README.md](README.md) for setup.

These rules apply to every coding agent. They depend on no tool, plugin or editor.

## Design principles

Treat this as your codebase: you will maintain it for a long time, and many changes will land on top
of yours. For every change, ask what the code would look like after a hundred more changes like it.
Keep the design clean and the complexity low; that matters more than finishing fast.

**New features.** Don't bolt new behaviour onto the side of the existing structure. Find the
cleanest, least invasive place for it. Is there something similar you can generalize, or two things
you can unify? A kuki, a draft and a track share more than they first seem to. Add an abstraction
only when it clearly pays for itself, usually once a third case appears.

**Core paths.** Be far more careful in the code every request or every kuki goes through:

- `internal/feature/posts/` (posting and the block content model in `content.go`)
- `internal/feature/feed/` (what a reader sees)
- `internal/platform/auth/` and `internal/adapter/api/oauth.go` (who the viewer is)
- `internal/adapter/api/router.go` (every request)
- `migrations/` (real data; see below)

A rare or optional feature adds no code to these files, or only a call into its own package. Keep
its logic in its own feature package or handler file.

**Every change.**

- **Reuse before adding.** Look for an existing service method, query, helper or query first. Follow how the neighbouring code does the same thing.
- **Smallest complete change.** No options, flags, abstractions or "for later" code nobody asked
  for. Do finish every caller, test and fixture the change touches.
- **Bug fixes** fix the root cause once, in the shared code, after checking every caller. Don't
  patch the symptom in one handler.
- **Deleting beats adding.** If a change makes code unused, remove it in the same pull request.

## Production holds real data

The deployed database holds real users' kukis, tracks and accounts.

- Change the schema only with a new goose migration in `migrations/` (next number, `-- +goose Up`
  and `-- +goose Down`). Never edit a migration that has shipped.
- A schema change to existing data migrates the existing rows in the same migration. Never plan to
  drop and re-seed.
- `make seed` is for local demo data only; it refuses non-local databases. Don't work around that.

## Layout

| Path | What lives there |
|---|---|
| `internal/feature/<name>/` | The rules. One package per feature: `service.go` (a `Service` built with `NewService(pool, ...)`), `queries.sql` for sqlc, and tests against Postgres. |
| `internal/adapter/api/` | Thin REST handlers calling feature services. Contract: `api/openapi.yaml`. |
| `internal/adapter/cron/` | Endpoints the daily `cron` GitHub workflow calls. |
| `internal/platform/` | Shared plumbing: config, auth, db, markdown, storage, logging, analytics, telemetry. |
| `cmd/web`, `cmd/seed` | The server and the local demo-data seeder. |
| `migrations/` | goose SQL migrations; also sqlc's schema source. The app migrates itself on startup. |

## How the code is written

- **Rules belong in services.** Validation, permissions and limits go in `internal/feature`, never in
  a handler. Handlers in `api` stay thin and call feature services.
- **Errors**: services return `apperr` values (`apperr.Invalid(field, msg)`, `ErrNotFound`,
  `ErrForbidden`, `ErrConflict`, ...); adapters map them to status codes. Don't invent status codes
  in services. User-facing messages are plain, short English sentences.
- **SQL**: write queries in the feature's `queries.sql` and run `make generate`. Don't hand-edit sqlc
  output (`store_*.go`, `queries.sql.go`); regenerate it and commit the result. A new feature package
  needs its own entry in `sqlc.yaml`.
- **No new dependencies** for what the standard library, an installed module or a few lines can do.
  Tools run through `go tool` (sqlc, goose), pinned in `go.mod`.
- **Comments** say why, not what, in one line. Package docs say what the feature is for.

## The API

Next.js and mobile clients share `/api/v1/`. Change handlers and `api/openapi.yaml` together.
Keep production user data compatible; schema changes still need migrations (see above).

## Commands

```bash
make dev        # start Postgres, generate code, run the app on :8080
make test       # start Postgres and run every test (each test gets its own schema)
make generate   # sqlc
make seed       # local demo people, tracks and kukis
```

Before calling a change done, run what CI runs (`.github/workflows/ci.yml`):

```bash
go vet ./... && make test && CGO_ENABLED=0 go build ./cmd/web
```

A plain `go test ./...` without `TEST_DATABASE_URL` skips the database tests; don't count that as
passing. Database tests use `dbtest.Pool(t)` from `internal/platform/db/dbtest`.

## Tests

- New behaviour in a feature gets a test in that package, against Postgres, through the `Service`.
- Test what a user could break: permissions, limits, validation, edge cases. Skip tests for
  trivial code.
- A bug fix comes with a test that fails without the fix.

## Git and pull requests

- Branch from `main`. Commits use Conventional Commits with a scope:
  `feat(posts): ...`, `fix(feed): ...`, `refactor(drafts): ...`, `ci(cron): ...`. The subject says
  what changed for a person, in plain English.
- One change per pull request; keep separate commits inside it. PRs are merged with
  **Rebase and merge** only (linear history), so a PR stacked on another needs a rebase onto `main`
  once its parent lands.
- Never commit `.env`, secrets, `bin/`, `tmp/`, `.claude/` or `todo.md` (a local planning file).
- Deploys are manual (Actions → **deploy**). Pushing to `main` deploys nothing; don't trigger a deploy
  unless asked.
