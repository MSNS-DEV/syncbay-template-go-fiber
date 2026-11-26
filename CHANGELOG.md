# Changelog

All notable changes to this project are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-11-26

### Added

- Built with Go 1.27 (`golang:1.27-alpine` builder), pgx v5.13 and fasthttp v1.80; govulncheck reports no
  known vulnerabilities.
- Short links from http/https URLs with optional custom aliases (case-insensitively unique,
  reserved words blocked) or 7-character random base62 codes.
- 302 redirects with asynchronous click recording (bounded channel, single batching writer,
  drained on shutdown): time, referrer host, browser family and `cf-ipcountry` country.
- Server-rendered stats page: total clicks, 14-day inline SVG bar chart, top referrers, browsers
  and countries.
- One-time edit token (stored as SHA-256) to disable, re-enable or delete a link.
- QR code PNG for every link.
- JSON API (`/api/links`), per-IP rate limiting of writes, CSP and security headers.
- Embedded SQL migrations with an advisory lock, optional demo data, `/health`, JSON request logs,
  graceful shutdown.
- Scratch-based Docker image with a built-in `-healthcheck` probe, compose stack, Playwright e2e
  tests and CI.
