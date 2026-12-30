# Contract Ops

Contract Ops is an integrations control plane. It stores workspace connections to business tools and AI providers, seals vendor credentials, queues sync jobs, and shows the resulting activity and cost rows in a console.

The **web app** is Next.js 15 and TypeScript (landing page and `/console`). A legacy Vite bundle remains at the repo root. The API, worker, and migrations are Go. Postgres holds the data. The HTTP contract is OpenAPI 3.1 in [`openapi.yaml`](./openapi.yaml).

## Quickstart

Node.js 18 or newer, npm, Go 1.26 or newer, and Docker.

```bash
make up
cd web && npm ci && npm run dev
```

`make up` starts Postgres 16, applies migrations, starts the API on port 8080, and starts a worker. Open `http://localhost:3000` for the marketing site and `http://localhost:3000/console` for the console.

This sequence was run against the current tree. After Compose came up, `GET /healthz` and `GET /readyz` both returned `{"status":"ok"}`. The public feed listed demo fixtures and no connection ids. The same feed with the local workspace key listed those fixtures plus the seeded connection events. `GET /v1/connections` with that key returned the two seeded `fakevendor` connections. The Next dev server served `/` and `/console` with HTTP 200.

On first boot the API seeds two verified `fakevendor` connections for workspace `ws_local` when that workspace has none. The public feed begins with four fixtures. The demo generator appends more until eight demo events are stored. Those rows stay in the Postgres volume, so the next `make up` does not grow the list again. `docker compose down -v` drops the volume.

Paste the local key from [`.env.example`](./.env.example) into **Settings** to unlock connections, costs, and that workspace's activity. The key stays in the browser.

`DEMO_GENERATOR` defaults to true. Set it to false when you want the fixtures and nothing further.

To run the API on the host, point it at a database Compose has already migrated:

```bash
cd api
DATABASE_URL=postgres://contract_ops:contract_ops@localhost:5432/contract_ops?sslmode=disable go run ./cmd/api
```

The worker is `go run ./cmd/worker`. `WORKER_CONCURRENCY` defaults to 2 and must be from 1 to 32. Both processes require `MASTER_KEY`. The value in `.env.example` is a local development key, the same kind of secret as the local database password.

## Architecture

```text
browser
  no key:  EventSource  GET /v1/events/stream     demo fixtures only
  with key: poll         GET /v1/events            fixtures + this workspace
       |
       v
api  ---- activity_events ---- LISTEN/NOTIFY
       |
       +---- connections, sealed credentials, sync_jobs, cost_rows
                |
                v
worker  claims a job, heartbeats the lease, opens the secret, Fetch, Normalize
                |
                +---- raw_batches + cost_rows + sync_cursors, or a quarantined batch
```

`api` serves HTTP. It migrates on boot, then listens. `worker` claims sync jobs. Compose starts one. On Railway the API, Next console, and a separate `worker` service share the same Postgres (`docs/deploy-railway.md`). `migrate` is the same goose binary Compose and CI call directly. The image also contains it, but the container entrypoint is `/api`, so the API and the worker apply migrations themselves before they serve.

Without a key, the console reads the public demo feed over SSE. `EventSource` cannot set `Authorization`. With a workspace key, the console polls `GET /v1/events` with that key and also calls connection, sync, and cost routes over `fetch`. Mutating console requests send an `Idempotency-Key`.

`/healthz` means the process is up. `/readyz` means Postgres answers and its goose version matches the migrations compiled into that binary.

## Known limits

- There is no inbound webhook receiver. Vendor traffic is pull-based sync, plus the local demo generator.
- `GET /v1/events` and `GET /v1/events/stream` stay reachable without a key so the demo feed can load. Unauthenticated callers see demo fixtures only. Connection and sync events stay on the workspace that owns them. A bad key on those routes returns 401.
- `/metrics` is public.
- Workspace API keys are stored as unsalted SHA-256 hashes. Credential fingerprints are SHA-256 of the plaintext secret.
- `Idempotency-Key` is optional on the API. The console sends one on `POST`, `PUT`, and `PATCH`.
- Vendor `Retry-After` waits are capped (30 seconds inside the HTTP client, 5 minutes before a job is requeued). A vendor body larger than 1 MiB is rejected.
- OpenAI and Anthropic connectors ingest organization cost payloads. They are not a full substitute for those vendors' billing exports.
- CORS allows one browser origin. The local default is `http://localhost:3000`. Opening the console at `http://127.0.0.1:3000` is a different origin, and the browser blocks those API calls.

## What is running

### Live

| Service | URL |
|---------|-----|
| API | https://api-production-4b82.up.railway.app |
| Console | https://web-production-a614a.up.railway.app |

Railway service roots and worker setup: [`docs/deploy-railway.md`](docs/deploy-railway.md).

### Console (at a glance)

![Landing page](docs/screenshots/01-landing.png)

- **Activity** — live feed, search, status and connection filters, shareable URLs, load older pages via cursor.
- **Connections** — list, create (`fakevendor` demo), verify, queue a 24-hour backfill (requires API key).
- **Costs** — workspace billing rows from `GET /v1/costs` (requires API key; needs worker + backfill for data).
- **Settings** — API base URL and bearer key (stored in the browser only).

Screenshots (activity, connections, costs, settings, empty state): [`docs/screenshots/`](docs/screenshots/). Regenerate with `make up`, `cd web && npm run dev`, run a connection backfill so **Costs** has rows, then `npm run screenshots` from the repo root.

## Read next

- [Architecture](docs/architecture.md) — how a request, a credential, and a sync job move.
- [Codebase](docs/codebase.md) — what each file is doing.
- [Demo script](docs/demo-script.md) — the console walkthrough.
- [Product improvements](docs/product-improvements.md) — roadmap and research notes.

## Verify

```bash
make test
make lint
```

`make test` runs `go test ./...`, then the Next lint, typecheck, and production build, then the legacy `npm run check`. Integration tests skip unless `TEST_DATABASE_URL` is set. They create and drop their own databases. They do not truncate the Compose demo database. CI sets that URL.

Playwright E2E (`npm run test:e2e`) needs Postgres on localhost; see [`docs/e2e.md`](docs/e2e.md). CI runs the same suite in the `e2e` job.

`make new-connector NAME=acme` copies `api/internal/connectors/scaffold` into a new package. The name has to be a lowercase identifier, and the directory must not already exist.

## API, short version

These routes are public. The browser's `EventSource` cannot set `Authorization`, so the demo feed stays open. A bearer key on the feed is optional. When it is present, the response also includes that workspace's connection and sync events.

| Method and path | What it returns |
|---|---|
| `GET /healthz` | `{"status":"ok"}` |
| `GET /readyz` | the same, or a problem response when the schema does not match |
| `GET /metrics` | Prometheus text |
| `GET /v1/events` | one activity page |
| `GET /v1/events/stream` | the same page, pushed as SSE when the table changes |

`q` is a case-insensitive match on id, source, type, or correlation id. `status` is `processed`, `pending`, `failed`, or `all`. `limit` defaults to 50 and stops at 100. `cursor` is the opaque keyset from the previous page. `total` counts the whole filtered set, not the page. `q` longer than 200 characters, `connection_id` longer than 128, or `cursor` longer than 512 returns 400.

Every other route expects `Authorization: Bearer`. On boot, `BOOTSTRAP_API_KEY` is hashed and stored for workspace `ws_local`. The secret is not stored. The local key is in `.env.example`.

`POST`, `PUT`, and `PATCH` accept an optional `Idempotency-Key` once a workspace is on the request. The same key and the same body replay the stored response. A different body, or a request still in progress, returns 409.

Connections: create, list, get, patch name or pause, verify, and rotate. Kinds are `fakevendor`, `openai`, and `anthropic`. A new connection starts at `needs_auth`. Verify moves a good secret to `healthy`. Rotate checks the new secret before it replaces the stored one. Responses carry a fingerprint, never the secret. `fakevendor` accepts any non-empty secret, or a JSON fault document. OpenAI and Anthropic verify API keys against the vendor and ingest organization cost payloads on sync.

`GET /v1/costs` lists normalized billing rows for the workspace (optional `connection_id`, `start`, `end`, cursor pagination). An invalid cursor returns 400. Rows are written when a sync job commits a page.

`POST /v1/connections/{id}/backfill` takes `start` and `end` and returns 202 with one job per UTC day, from 1 to 366 days. `POST /v1/sync/jobs/{id}/cancel` cancels a queued or running job in that workspace.

Sync engine walkthrough for interviews: [`docs/rehearse-sync-engine.md`](docs/rehearse-sync-engine.md).

Failures use `application/problem+json`. The code list is [`api/openapi/errors.yaml`](./api/openapi/errors.yaml).

## Licence

MIT. See [`LICENSE`](./LICENSE).
