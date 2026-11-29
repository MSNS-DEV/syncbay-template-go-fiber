# Go Fiber URL Shortener

A link shortener with click analytics and QR codes in a 26 MB image that idles at about 4 MB of RAM. Built with Go, Fiber and PostgreSQL.

[![CI](https://github.com/MSNS-DEV/syncbay-template-go-fiber/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/MSNS-DEV/syncbay-template-go-fiber/actions/workflows/ci.yml)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/MSNS-DEV/syncbay-template-go-fiber)](https://github.com/MSNS-DEV/syncbay-template-go-fiber/releases)
[![GitHub stars](https://img.shields.io/github/stars/MSNS-DEV/syncbay-template-go-fiber?style=flat)](https://github.com/MSNS-DEV/syncbay-template-go-fiber/stargazers)
[![Discussions](https://img.shields.io/github/discussions/MSNS-DEV/syncbay-template-go-fiber)](https://github.com/MSNS-DEV/syncbay-template-go-fiber/discussions)

![Home page in light mode](docs/screenshots/home-light.png)

[![Deploy to Syncbay](https://syncbay.app/button.svg)](https://syncbay.app/new?template=MSNS-DEV/syncbay-template-go-fiber)

## Features

- **Short links** from any `http`/`https` URL. Use a custom alias (`/launch`) or get a random 7-character code. The shortener refuses links that point at itself, so a link can't redirect in a loop.
- **Fast 302 redirects.** A click is queued in memory and returned at once. A single background writer batches clicks into Postgres and drains the queue on shutdown.
- **Click analytics:** total clicks, a server-rendered 14-day SVG bar chart, top referrers, browsers and countries (from `cf-ipcountry`). IP addresses are never stored.
- **No accounts.** Creating a link returns a one-time **edit token**. Use it to disable, re-enable or delete the link. Only its SHA-256 hash is stored.
- **QR code** PNG for every link.
- **JSON API**: `POST /api/links`, `GET/PATCH/DELETE /api/links/:code`.
- **Production basics:** `/health`, JSON request logs, graceful shutdown, startup migrations, per-IP rate limits, CSP and security headers, non-root scratch image.
- **Accessible UI** that works without JavaScript. It is responsive from 360 px, has a dark mode with a toggle, and takes your brand name, logo and colour from env vars.

| Click analytics | Created link | Dark mode |
| --- | --- | --- |
| ![Click analytics](docs/screenshots/stats.png) | ![Short link with QR code and edit token](docs/screenshots/created.png) | ![Home page in dark mode](docs/screenshots/home-dark.png) |

## Quick start

```bash
docker compose up
```

Open <http://localhost:8080>. Set `APP_PORT=9000` to use another host port. Migrations run on start. With `SEED_DEMO_DATA=true` (the compose default), a demo link with 14 days of clicks is created at `/links/syncbay`.

## Local development without Docker

You need Go 1.27+ and a PostgreSQL 16 database.

```bash
cp .env.example .env            # then point DATABASE_URL at your database
export $(grep -v '^#' .env | xargs)
go run ./cmd/server
```

## Environment variables

| Variable | Default | Description |
| --- | --- | --- |
| `DATABASE_URL` | required | PostgreSQL connection string |
| `PORT` | `8080` | Listen port |
| `BASE_URL` | derived from the request | Public origin for short links and QR codes, for example `https://sho.rt` |
| `SEED_DEMO_DATA` | `false` | Seed demo links into an empty database (`true` in `.env.example` and compose) |
| `RATE_LIMIT_PER_MINUTE` | `20` | Link-creation and management requests per client IP per minute |
| `PROXY_HEADER` | empty (`CF-Connecting-IP` on Syncbay) | Header that carries the client IP behind a trusted proxy, for example `CF-Connecting-IP`. Without it every visitor behind the proxy shares one rate-limit bucket; `X-Forwarded-For` uses the right-most hop |
| `DB_MAX_CONNS` | `5` | Size of the PostgreSQL pool |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `BRAND_NAME` | `Syncbay` | Name in the header |
| `BRAND_LOGO_URL` | empty | Optional logo URL |
| `BRAND_PRIMARY` | `#06b6d4` | Accent colour (hex). Text on it switches between dark and white for contrast. |

An invalid or missing value stops the server at startup, and the error lists every problem.

## Architecture

```mermaid
flowchart LR
  B[Browser / API client] -->|GET /:code| F[Fiber app]
  F -->|302 Location| B
  F -->|enqueue click, non-blocking| Q[(bounded channel 1024)]
  Q --> W[single writer goroutine]
  W -->|batched INSERT| P[(PostgreSQL)]
  F -->|links, stats, health| P
```

- `cmd/server`: entrypoint (config, migrations, seed, HTTP server, graceful shutdown, and the `-healthcheck` probe used by the scratch image's `HEALTHCHECK`)
- `internal/shortener`: pure rules for URL and alias validation, code and token generation, user-agent, referrer and country classification, and the chart layout
- `internal/store`: pgx v5 pool, embedded SQL migrations under an advisory lock, queries and demo seed
- `internal/clicks`: asynchronous click recorder
- `internal/web`: routes, middleware (JSON logs, recover, CSP with a nonce, rate limit), `html/template` pages and embedded static files

On SIGTERM the server stops accepting connections, finishes in-flight requests (10 s at most), drains the click queue, closes the pool and exits 0.

## Tests

```bash
gofmt -l . && go vet ./... && staticcheck ./...
go test -race ./...                                    # unit tests
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/test \
  go test -race -tags integration ./...                 # + integration tests against real Postgres
docker compose up -d --wait
cd e2e && npm ci && npx playwright install chromium && E2E_BASE_URL=http://localhost:8080 npm test
```

The integration tests create their own schemas (`it_*`) in the database you point them at. The e2e tests run the main flow in a real browser: create a link, follow the redirect, see one click on the stats page, load the QR code, delete the link with its edit token and get a 404. They also check validation errors, dark mode and the 360 px layout, and save the screenshots in `docs/screenshots/`.

## Measured footprint

Measured on 2026-11-26 with Docker 29 on Linux; the raw numbers are in [`docs/metrics.json`](docs/metrics.json). Your hardware will give different numbers.

| Metric | Value |
| --- | --- |
| Image size (`docker image inspect`) | 25.7 MB |
| Idle memory, app container | 3.7 MB |
| Cold start until `/health` answers 200 | 837 ms (0.8 s) |
| Base images | `golang:1.27-alpine`, `scratch`, `postgres:16-alpine` |

Image size is `docker image inspect --format '{{.Size}}'` divided by 10⁶. Idle memory is `docker stats --no-stream` for the app container after the stack is healthy, five requests and 60 s of idle time. Cold start is the time from `docker compose up -d app`, with the database services already healthy, until `/health` answers 200.

## Deploy on Syncbay

Click **Deploy to Syncbay** above. `syncbay.json` asks the platform for a PostgreSQL database (`DATABASE_URL`), port 8080 and the `/health` check. Set `BASE_URL` to the public URL once your domain is attached, so short links and QR codes use it.

## Community

- **Questions and ideas:** [Discussions](https://github.com/MSNS-DEV/syncbay-template-go-fiber/discussions). Ask in Q&A, and share what you built in Show and tell.
- **Bugs and feature requests:** [open an issue](https://github.com/MSNS-DEV/syncbay-template-go-fiber/issues/new/choose). New here? Try a [good first issue](https://github.com/MSNS-DEV/syncbay-template-go-fiber/labels/good%20first%20issue).
- **Contributing:** read [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md).
- **Security:** report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)

---

Built by [MSNS-DEV](https://github.com/MSNS-DEV) · Deploy on [Syncbay](https://syncbay.app)
