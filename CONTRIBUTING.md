# Contributing

doorward is deliberately small. These rules keep it auditable, keep the server
dependency-free, and make behaviour changes easy to review.

## Ground rules

- **The server uses the Go standard library only.** The root `go.mod` has no
  `require` block. Do not add a dependency to serve a request, parse JSON, or
  render the dashboard.
- **Third-party code lives under `e2e/` only.** That directory is a separate Go
  module for Playwright and must never be imported by the server.
- **Target Go 1.26+.** Do not use language features newer than the version in
  `go.mod`.
- **Keep the old Express front door's public behaviour** unless the pull request
  explicitly proposes a change. The routes, redirect and status codes are part
  of the contract.
- **No secrets and no machine-specific paths in committed code.** Local tiles
  belong in the gitignored `services.json`.

## Formatting and static checks

```bash
gofmt -w .
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

`gofmt` is mandatory, not a style preference. `go vet` must be clean. Do not add
a linter or formatter that brings its own dependencies; CI enforces these three
commands plus the build.

## Tests

- Test **behaviour, not implementation**. Go through `newMux` or a running
  server and assert the status, headers, body, and what a fake backend observed.
  Do not assert private fields or call unexported helpers just to raise coverage.
- Use `httptest` and fake backends. Unit tests must not require ports 80, 2710 or
  2711, the real FileBrowser, Vite, or the network.
- Use table-driven tests when the cases share setup and differ only in input and
  expected output. One clear test is better than a clever table that hides the
  scenario.
- Every route, redirect, fallback, or proxy-header change needs a test. WebSocket
  or streaming changes must keep the raw `101` upgrade test passing.
- E2E tests are for browser behaviour that `httptest` cannot see: navigation,
  rendered pages, and real WebSocket upgrades. Do not duplicate every unit test
  there.

## File responsibilities

- **One concern per file.** Configuration, routing, proxying, middleware,
  embedded assets, and service tiles each have their own file.
- **40–80 lines is the typical size.** This is a guideline, not a lint. Split a
  file before it becomes a grab bag; test files and the e2e harness are naturally
  longer.
- **No mutable package-level state** except the embedded filesystem, the parsed
  template, and the file server built from them. Constants are fine. Pass
  everything else through `Config`, function parameters, or handler closures.
- Keep functions short enough to read in one screen and prefer early returns over
  deep nesting.

## Error handling

- **Return errors; wrap them with `%w`.** Use
  `fmt.Errorf("load config: %w", err)` so callers can use `errors.Is` and
  `errors.As`.
- **Never panic in a request path.** A bad request, a template execution error,
  or a dead backend is an HTTP response, not a crash. `template.Must` and the
  embedded filesystem setup may panic at init because a broken build should fail
  immediately.
- **Fail fast at startup.** `run` returns configuration and setup errors, and
  `main` logs them and exits non-zero. An invalid `FILEBROWSER_URL` or
  `ASCII_URL` must be caught before the listener starts, not turned into a `502`
  on every request.
- **`services.json` is the exception.** It is cosmetic, so a missing, unreadable
  or malformed file falls back to the built-in tiles. A missing file is silent;
  the other failures log one line. The dashboard must still start.
- **At runtime, a dead backend is `502 bad gateway`.** Log the method, URI and
  underlying error once; do not retry in a loop and do not take down the server.
- Do not log request bodies, credentials, cookies, or tokens.

## HTTP rules

- **Preserve the path for both proxies.** Vite is built with `base: "/ascii/"`
  and FileBrowser is configured with `baseURL: "/filebrowser"`. Their HTML
  contains absolute asset URLs with those prefixes, so `StripPrefix` makes Vite
  return `404` for every module and FileBrowser lose its assets. Forward the path
  and query unchanged. The bare `/ascii` → `/ascii/` redirect is the only special
  case, and it must stay registered alongside the `/ascii/` proxy.
- **Rewrite `Host` to the backend.** This is the equivalent of
  `http-proxy-middleware`'s `changeOrigin` and keeps backends from generating
  URLs with the wrong authority.
- **Never wrap `http.ResponseWriter` without `Unwrap() http.ResponseWriter`.**
  If a wrapper intercepts writes, it must also preserve `Hijack` (and `Flush`)
  so WebSocket upgrades, streaming and large transfers still work. Prefer
  `http.NewResponseController` over type assertions.
- **Keep `ReadHeaderTimeout` and `IdleTimeout` on `http.Server`.** They bound
  slow or idle clients without affecting normal transfers.
- **Never add `WriteTimeout`.** FileBrowser streams large uploads and downloads
  through this server, and Vite HMR keeps WebSocket connections open
  indefinitely. A global write deadline kills both mid-transfer.
- **Let the mux return `405`** for a known path with the wrong method. Do not
  silently accept `POST` on a `GET` route.
- **Static handlers must not list directories** and must not serve outside the
  embedded tree.

## Naming and layout

- Follow standard Go naming: `newMux`, `loadConfig`, `withLogging`; tests are
  `TestSubject`.
- Initialisms stay uppercase: `URL`, `HTTP`, `ID`, `ASCII`.
- Avoid stutter: `doorward.Config`, not `doorward.DoorwardConfig`.
- Keep the package `main`. This is a single binary, not a library; extract a
  package only when tests or the e2e harness genuinely need to import it.
- Comments explain **why**, not what. Exported identifiers get doc comments.
- Keep the layout in the README accurate when files move.

## Logging

Use the standard `log` package to stderr. The formats are:

```text
GET /filebrowser/ -> 200
proxy GET /ascii/: dial tcp 127.0.0.1:2710: connect: connection refused
doorward listening on http://localhost:80
```

- One request line per request, after the response so the status is real.
- One line for a proxy failure, with method, URI and error.
- One line when `services.json` loads or a broken file falls back; a missing
  file is silent.
- No custom logging framework, no log levels, no request bodies, no secrets.
  The default logger flags are fine; the supervisor can add timestamps.

## Commit messages

Use `area: imperative summary`, lowercase after the colon, no trailing period:

```text
proxy: preserve the /ascii prefix
routes: keep the query on the bare /ascii redirect
config: reject unsupported proxy schemes at startup
docs: document the Windows firewall rule
ci: run e2e after build-test
```

Useful areas: `routes`, `proxy`, `config`, `assets`, `services`, `middleware`,
`tests`, `e2e`, `scripts`, `ci`, `docs`. Keep one logical change per commit; the
body should explain why and call out any behaviour change. Do not mix a refactor
with a behaviour change in the same commit.

## Pull request checklist

- [ ] `gofmt -l .` prints nothing.
- [ ] `go vet ./...` passes.
- [ ] `go test -count=1 ./...` passes.
- [ ] `go build -o doorward.exe .` (Windows) or `go build -o doorward .`
      (macOS/Linux) succeeds.
- [ ] `pwsh -NoProfile -File .\scripts\smoke.ps1 -Base http://127.0.0.1:8080`
      passes 11/11 against a spare instance with both backends running.
- [ ] `pwsh -NoProfile -File .\scripts\e2e.ps1` or `bash scripts/e2e.sh` passes.
- [ ] `README.md` is updated in the same pull request when routes, environment
      variables, commands, defaults or the layout change.
- [ ] Tests are updated in the same pull request. A behaviour change without a
      test needs a reason in the description.
- [ ] No new dependency in the root module; any e2e dependency stays under
      `e2e/`.
- [ ] No secrets, personal paths or local `services.json` are included.
