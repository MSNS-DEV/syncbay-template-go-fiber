# Go Fiber URL Shortener — architect spec

## Purpose

A small, production-shaped link shortener written in Go with Fiber v2 and PostgreSQL. It shows how a
Go service deploys on Syncbay: a single static binary in a distroless image, startup migrations,
a `/health` probe, JSON logs and a graceful shutdown that drains background work.

## Features

- **Create a short link** from an `http`/`https` URL, with an optional custom alias.
  - URLs: absolute, `http` or `https`, a host, at most 2048 characters, no embedded credentials
    (`user:pass@`), and never pointing at the shortener itself (the `BASE_URL` host and the request
    host are blocked to prevent redirect loops).
  - Aliases: 3–32 characters from `A-Z a-z 0-9 _ -`, starting with a letter or digit, not a reserved
    word (`api`, `health`, `links`, `static`, …). Unique case-insensitively, so `Promo` and `promo`
    cannot both exist.
  - Generated codes: 7 characters of base62 from `crypto/rand` (rejection sampling, no modulo bias),
    retried on collision.
- **Redirect** `GET /:code` → `302 Found` to the target. Disabled links answer `410 Gone`, unknown
  codes `404`.
- **Click analytics**, recorded asynchronously: the redirect handler pushes an event into a bounded
  channel (1024) that a single writer goroutine batches into `clicks`. When the channel is full the
  event is dropped (and counted) rather than slowing the redirect. On shutdown the channel is closed
  and drained before the pool closes. Each click stores the time, the referrer host (`direct` when
  there is none), a user-agent family (Chrome, Firefox, Safari, Edge, Opera, Bot, Other) and the
  country from `cf-ipcountry` when present. No IP address is stored.
- **Stats page** `/links/:code`: total clicks, clicks per day for the last 14 days (UTC) as a
  server-rendered inline SVG bar chart, top referrers, browsers and countries.
- **Management without accounts:** creation returns a random 256-bit **edit token**, shown once.
  Only its SHA-256 hash is stored. With it the owner can disable, re-enable or delete the link
  (form on the stats page, or the JSON API with `X-Edit-Token`).
- **QR code** PNG per link: `/links/:code/qr.png` (pure-Go `skip2/go-qrcode`).
- **Rate limiting** of every write endpoint per client IP (Fiber `limiter`, in-memory,
  `RATE_LIMIT_PER_MINUTE`, default 20).
- **UI:** server-rendered `html/template` pages with embedded static assets (`go:embed`), works
  without JavaScript; a small script adds copy-to-clipboard and the dark-mode toggle. Dark mode follows
  `prefers-color-scheme`, the toggle overrides it. Branding via `BRAND_NAME`, `BRAND_LOGO_URL`,
  `BRAND_PRIMARY` (CSS variables `--brand-primary`, `--brand-name`).
- **Demo data:** with `SEED_DEMO_DATA=true` and an empty database, two demo links with 14 days of
  clicks are created so the stats page has something to show.

## Data model (PostgreSQL 16)

```sql
links (
  id              BIGSERIAL PRIMARY KEY,
  code            TEXT NOT NULL,              -- unique on lower(code)
  target_url      TEXT NOT NULL,
  edit_token_hash BYTEA NOT NULL,             -- sha256(edit token)
  disabled        BOOLEAN NOT NULL DEFAULT false,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
)
clicks (
  id            BIGSERIAL PRIMARY KEY,
  link_id       BIGINT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  clicked_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  referrer_host TEXT NOT NULL,               -- 'direct' when no Referer
  ua_family     TEXT NOT NULL,
  country       TEXT                         -- ISO 3166-1 alpha-2 or NULL
)                                             -- index (link_id, clicked_at)
schema_migrations (version INT PRIMARY KEY, applied_at TIMESTAMPTZ)
```

Migrations are plain SQL files embedded in the binary and applied in order at startup, each in its
own transaction, under a Postgres advisory lock (safe with several replicas).

## Routes

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/` | Home: create form, totals, demo link |
| POST | `/links` | Form create (rate limited) → result page with short URL, QR and edit token |
| GET | `/links/:code` | Stats page + manage form |
| POST | `/links/:code/manage` | Form `action=disable\|enable\|delete` + `token` (rate limited) |
| GET | `/links/:code/qr.png` | QR code PNG of the short URL |
| GET | `/:code` | 302 redirect + async click record |
| GET | `/health` | `{"status":"ok","checks":{"db":"ok"}}` or 503 |
| POST | `/api/links` | JSON `{url, alias?}` → 201 `{code, shortUrl, targetUrl, editToken, statsUrl, qrUrl, createdAt}` |
| GET | `/api/links/:code` | JSON stats |
| PATCH | `/api/links/:code` | `{disabled: bool}` + `X-Edit-Token` |
| DELETE | `/api/links/:code` | `X-Edit-Token` → 204 |
| GET | `/static/*` | Embedded CSS/JS/icons (immutable cache) |

JSON errors: `{"error": "<message>", "field": "<field>"}` with 400/401/404/409/422/429.

## Environment variables

| Key | Default | Meaning |
| --- | --- | --- |
| `DATABASE_URL` | required | PostgreSQL connection string |
| `PORT` | `8080` | Listen port |
| `BASE_URL` | derived from request | Public origin used in short links (e.g. `https://sho.rt`) |
| `SEED_DEMO_DATA` | `false` (`true` in `.env.example`) | Seed demo links into an empty database |
| `RATE_LIMIT_PER_MINUTE` | `20` | Write requests per IP per minute |
| `PROXY_HEADER` | empty | Header holding the client IP behind a trusted proxy (e.g. `CF-Connecting-IP`) |
| `DB_MAX_CONNS` | `5` | pgx pool size |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `BRAND_NAME` | `Syncbay` | Header text |
| `BRAND_LOGO_URL` | empty | Optional logo image URL (https) |
| `BRAND_PRIMARY` | `#06b6d4` | Accent colour (hex) |

## Services

- PostgreSQL 16 (`DATABASE_URL`).

## Security

Parameterised queries only; strict input validation; edit tokens compared in constant time against
their hash; per-IP rate limits on writes; CSP with a per-request nonce (`default-src 'self'`,
`frame-ancestors 'none'`), `X-Content-Type-Options`, `Referrer-Policy`; body limit 16 KiB; runs as
the distroless `nonroot` user. There are no cookies or sessions, so there is no CSRF surface: every
mutation requires the edit token in the request body or header.

## Non-goals

User accounts, link expiry schedules, custom domains per link, bulk import, IP storage or
fingerprinting, Redis (in-memory rate limiting is enough for a single instance).
