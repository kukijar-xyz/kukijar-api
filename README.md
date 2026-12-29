# kukijar REST API

Go REST backend for a separate Next.js frontend. It preserves kukijar's production
services, PostgreSQL schema and all 30 migrations: accounts, probation, trust, tracks, kukis,
roadmaps, book clubs, follows, reactions, saves, drafts, notifications, invites and image storage.
There are no HTML pages, HTMX assets or template build steps.

The contract is [api/openapi.yaml](api/openapi.yaml). The frontend integration guide and feature
mapping are in [docs/frontend.md](docs/frontend.md). This repository has independent history;
the source baseline was `orkhan-huseyn/kukijar` at `05f54d5`.

## Run locally

Requires Go (version in `go.mod`) and Docker.

```sh
cp .env.example .env
# Set SESSION_COOKIE_SECRET (openssl rand -hex 32).
# Set all four GitHub/Google OAuth values to enable browser sign-in.
make dev
```

The API listens on `http://localhost:8080`; the example frontend origin is `http://localhost:3000`.
`GET /healthz` checks liveness; `GET /healthz?db=1` checks PostgreSQL. `make seed` adds demo data to a
local database only. Without bucket settings, image uploads are unavailable. `docker compose up
--build` runs the API and PostgreSQL together.

Compose uses the `kukijar` database and role on the `kukijar_pgdata` volume. If you used
the earlier local setup, update your local database URL from `.env.example`. The previous
`pgdata` volume stays intact and can be used to restore local data.

## Configuration and authentication

- `APP_URL`: public API origin, such as `https://api.example.com`. OAuth provider callbacks and
  absolute media URLs use this origin.
- `FRONTEND_URL`: Next.js origin, such as `https://example.com`. Shared links and browser OAuth
  return URLs use it; CORS allows this exact origin. Defaults to `APP_URL` for same-origin proxies.
- `MCP_URL`: optional MCP server origin, such as `https://mcp.kukijar.xyz`. A sign-in started with
  `?return=mcp` returns its code to `{MCP_URL}/oauth/callback`. Empty turns this off. Set it on Railway.
- `SESSION_COOKIE_SECRET`: existing signing secret; keep it unchanged to preserve valid tokens.
  Despite the legacy environment variable name, API authentication uses Bearer tokens only.
- `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`: set all
  four or none. Register `{APP_URL}/auth/github/callback` and `{APP_URL}/auth/google/callback` with
  the providers. Accounts continue to use the existing identities and verified-email linking.
- `DATABASE_URL`, `BUCKET_*`, `CRON_SECRET`, and OpenTelemetry settings retain their
  production meanings. See `.env.example`.

For Next.js, generate a PKCE verifier/challenge, navigate to
`{APP_URL}/auth/github?code_challenge=<challenge>` (or Google), then exchange the returned code
at `POST /api/v1/auth/token`. The callback is `{FRONTEND_URL}/auth/callback`. Details and examples:
[frontend guide](docs/frontend.md). A new account must call `POST /api/v1/me` to complete onboarding.

## Request logs and traces

Context-aware JSON logs on stdout include `trace_id` and `span_id` when a span is active.
Set the GitHub Actions variable `OTEL_EXPORTER_OTLP_ENDPOINT` to a trusted OTLP/HTTP base URL
and store `OTEL_EXPORTER_OTLP_HEADERS` as an Actions secret. The deploy workflow copies both
to Railway along with `OTEL_SERVICE_NAME` and `OTEL_EXPORTER_OTLP_PROTOCOL` (HTTP/protobuf).
The SDK appends `/v1/traces` for HTTP/database spans, `/v1/metrics` for HTTP/runtime metrics
and `/v1/logs` for request summaries. An empty base URL disables all three exporters.

Only request summaries go to the log collector. They carry native trace and span IDs,
the generated request ID, HTTP method, status and duration in milliseconds. Paths,
user IDs and free-form application messages are excluded.
The API sends telemetry to PostHog only through OTLP. The frontend owns all product events.

## Checks

```sh
make test          # PostgreSQL + sqlc generation + all tests
make build        # sqlc generation + static server binary
```

CI runs `go vet ./...`, PostgreSQL-backed `go test ./...`, and `CGO_ENABLED=0 go build ./cmd/web`.
A plain `go test ./...` without `TEST_DATABASE_URL` skips database tests and is not a full check.
`make generate` runs sqlc. `make migrate` applies migrations; startup also applies them automatically.

## Deploy to Railway

The existing manual deploy workflow is retained. Its default service is **kukijar-api**; the
`RAILWAY_SERVICE` repository variable can override it. Create that service in Railway and use the
existing project token, database and bucket configuration. The command remains `cmd/web`, and the
container binary remains `/web`, to preserve the deployment steps.

Set `FRONTEND_URL` directly on the Railway service. The deploy job intentionally keeps its existing
variable-copy behavior; it does not overwrite this new setting. Set repository `APP_URL` to the
API domain and configure the OAuth callbacks accordingly. Use the existing `SESSION_COOKIE_SECRET`
and existing PostgreSQL/bucket credentials when moving production data; do not seed production.
No migration or table was changed for the frontend split.

Deploys remain manual (Actions → deploy). Pushing does not deploy. The daily cron workflow still
calls `/internal/cron/daily` using `X-Cron-Secret`; it ends probation, prunes notifications, cleans
drafts and images, updates trust and opens chapters. `/healthz?db=1` and `X-App-Version` still verify
successful deployments.

## Layout

- `internal/adapter/api`: HTTP parsing, JSON responses, OAuth, CORS, RSS and media.
- `internal/feature/*`: unchanged production rules, persistence and service tests.
- `internal/adapter/cron`: scheduled jobs.
- `internal/platform/*`: auth, config, PostgreSQL, markdown, storage, logging and telemetry.
- `cmd/web`, `cmd/seed`: server and local demo seeder.
- `api/openapi.yaml`: API contract, including supporting operational endpoints.

## License

[GNU AGPL v3](LICENSE); contributions follow [CONTRIBUTING.md](CONTRIBUTING.md) and [CLA.md](CLA.md).
The kukijar name and logo are subject to [TRADEMARKS.md](TRADEMARKS.md).
