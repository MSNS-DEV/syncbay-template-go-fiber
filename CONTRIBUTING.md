# Contributing to Go Fiber URL Shortener

Thanks for helping improve `syncbay-template-go-fiber`. This guide covers the local setup, the test
suites, the commit style and what a pull request needs.

- **Questions:** ask in [Discussions Q&A](https://github.com/MSNS-DEV/syncbay-template-go-fiber/discussions/categories/q-a).
- **Bugs and ideas:** [open an issue](https://github.com/MSNS-DEV/syncbay-template-go-fiber/issues/new/choose). Issues labelled
  [good first issue](https://github.com/MSNS-DEV/syncbay-template-go-fiber/labels/good%20first%20issue) are small and well described.
- **Security problems:** never in public. See [SECURITY.md](SECURITY.md).
- Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

Before you start on a larger change, open an issue or a discussion first, so that we can agree on the
approach. Templates stay small on purpose.

## Development setup

### With Docker

```bash
docker compose up
```

Open <http://localhost:8080>. Migrations run when the app starts. The README's
[Quick start](README.md#quick-start) lists the demo data, logins and host ports.

### Without Docker

You need Go 1.27+ and a PostgreSQL 16 database.

```bash
cp .env.example .env            # then point DATABASE_URL at your database
export $(grep -v '^#' .env | xargs)
go run ./cmd/server
```

## Running the tests

```bash
gofmt -l . && go vet ./... && staticcheck ./...
go test -race ./...                                    # unit tests
TEST_DATABASE_URL=postgres://user:pass@localhost:5432/test \
  go test -race -tags integration ./...                 # + integration tests against real Postgres
docker compose up -d --wait
cd e2e && npm ci && npx playwright install chromium && E2E_BASE_URL=http://localhost:8080 npm test
```

The integration tests create their own schemas (`it_*`) in the database you point them at. The e2e tests run the main flow in a real browser: create a link, follow the redirect, see one click on the stats page, load the QR code, delete the link with its edit token and get a 404. They also check validation errors, dark mode and the 360 px layout, and save the screenshots in `docs/screenshots/`.

CI (`.github/workflows/ci.yml`, job `ci`) runs these suites on every push and pull request, and `main`
only accepts changes that pass it.

## Conventions

- **Configuration comes only from environment variables.** Add every new variable to `.env.example`
  (with a comment), to the README's variable table and, if people set it when deploying, to
  `syncbay.json`. A missing required variable must stop the app at start-up with a clear message.
- **Migrations** run at start-up and must be idempotent.
- **Security:** validate every input, use parameterised queries, never log secrets, tokens or
  personal data, and keep the container non-root.
- **Footprint:** keep dependencies few, pinned to exact versions, with the lockfile committed. If you
  change the `Dockerfile` or dependencies, measure again as described in the README's "Measured
  footprint" section and update `docs/metrics.json`.
- **UI:** semantic HTML with labels and visible focus, AA contrast, usable from 360 px wide, and dark
  mode. The end-to-end suite refreshes `docs/screenshots/`; commit them when the UI changes.
- **Docs:** `docs/spec.md` describes the behaviour; update it together with the code. Add user-visible
  changes to `CHANGELOG.md` under `## [Unreleased]`.

## Commit style

Commits follow [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/):
`type(optional scope): summary`, in the imperative mood and at most 72 characters, for example

```text
fix(security): rate-limit key from the right client IP; Go 1.27.4
```

Types used in this repository: `feat`, `fix`, `docs`, `test`, `build`, `ci`, `chore`, `refactor` and
`perf`. Security fixes use `fix(security):`. Explain the reason for the change in the body. Mark a
breaking change with `!` after the type and a `BREAKING CHANGE:` footer.

## Pull request checklist

- [ ] `gofmt -l .` prints nothing; `go vet ./...` and `staticcheck ./...` pass.
- [ ] `go test -race ./...` passes (and `-tags integration` with `TEST_DATABASE_URL` for store or web changes).
- [ ] New or changed env vars are in `.env.example`, the README table and `syncbay.json` (if people set them).
- [ ] `docs/spec.md`, the README and `CHANGELOG.md` (`## [Unreleased]`) are up to date.
- [ ] No secrets, tokens or personal data in code, logs, fixtures or screenshots.
- [ ] One topic per pull request, with commits in the style above.

Draft pull requests are welcome if you want early feedback.

## Licence

By contributing, you agree that your contributions are licensed under the [MIT licence](LICENSE)
of this repository.
