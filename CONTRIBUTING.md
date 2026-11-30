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
  of the contract. The proxy routes are data now: the live deployment's
  `services.json` lists the File Browser and ASCII Studio tiles with their
  `proxy` and `target`, and `redirect: true` on ASCII reproduces the bare
  `/ascii` redirect. A fresh install has no `services.json` and starts with an
  empty list; there are no built-in tiles or proxy routes in the binary.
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

- Test **behaviour, not implementation**. Go through `server.New` or a running
  server and assert the status, headers, body, and what a fake backend observed.
  Do not assert private fields or call unexported helpers just to raise coverage.
- Use `httptest` and fake backends. Unit tests must not require ports 80, 2710 or
  2711, the real FileBrowser, Vite, or the network.
- Use table-driven tests when the cases share setup and differ only in input and
  expected output. One clear test is better than a clever table that hides the
  scenario.
- Every route, redirect, fallback, proxy-header change, or service-list change
  needs a test. `GET` and `PUT /api/services` and every `<proxy>` prefix are
  routes in their own right. A `redirect: true` service needs coverage for the
  bare-prefix `301` with its query, the subtree proxy, and the flag surviving an
  edit round trip. WebSocket or streaming changes must keep the raw `101`
  upgrade test passing.
- E2E tests are for browser behaviour that `httptest` cannot see: navigation,
  rendered pages, and real WebSocket upgrades. Do not duplicate every unit test
  there.

## Package and file responsibilities

- **One concern per package.** Configuration, the service model and its store,
  service probing, proxying, embedded assets, and the HTTP transport each have
  their own package and files under `internal/`; keep routing, middleware and the
  JSON API in `server` because they are transport concerns.
- **40–80 lines is the typical size.** This is a guideline, not a lint. Split a
  file before it becomes a grab bag; test files and the e2e harness are naturally
  longer.
- **Browser assets stay in `internal/web`.** `go:embed` can only reach files
  inside the directory of the package that declares it, so `index.html` and
  `public/` live there with the embed declaration. Do not move them back to the
  repository root.
- **No mutable package-level state** except the embedded filesystem, the parsed
  template, and the file server built from them. Constants are fine. Pass
  everything else through `config.Config`, function parameters, or handler
  closures.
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
  `main` logs them and exits non-zero. An invalid service list must be rejected
  by `services.Validate` before a route is registered or a `PUT` swaps the list
  in, not turned into a `502` on every request.
- **`services.json` is the exception.** It is optional runtime data, so a
  missing, unreadable or malformed file starts with an empty list. A missing
  file is silent; the other failures log one line. The dashboard must still
  start.
- **At runtime, a dead backend is `502 bad gateway`.** Log the method, URI and
  underlying error once; do not retry in a loop and do not take down the server.
- Do not log request bodies, credentials, cookies, or tokens.

## HTTP rules

- **Preserve the path for every proxy service.** Vite is built with
  `base: "/ascii/"` and FileBrowser is configured with `baseURL: "/filebrowser"`.
  Their HTML contains absolute asset URLs with those prefixes, so `StripPrefix`
  makes Vite return `404` for every module and FileBrowser lose its assets.
  Forward the path and query unchanged. A service with `redirect: true` also
  registers the bare-prefix `301` to `prefix + "/"` alongside its subtree proxy;
  that is how `/ascii` → `/ascii/` stays working. The redirect is data-driven,
  must keep the query string when present, and must be tested.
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

## Service list and API

- **Validate in one place.** `services.Validate` in `internal/services/service.go`
  is the only gate for a tile list, including every proxy prefix, target and
  `redirect` flag. The dashboard's checks are a convenience; the server is the
  authority, so do not reimplement the rules in a handler.
- **Validate before the mux.** A newly added proxy prefix must pass validation
  before it reaches `http.ServeMux`. Only `api`, `css` and `js` are reserved
  first segments; reject a prefix that shadows one of them, a `redirect` without
  a `proxy`, or a prefix or target that breaks the validation rules, with `400`;
  never register it and hope ServeMux copes.
- **Register the prefix both ways.** A normal proxy service registers
  `<prefix>` and `<prefix>/`, both forwarding the path unchanged. A
  `redirect: true` service registers `GET <prefix>` as a `301` to `<prefix>/`
  and `<prefix>/` as the proxy, so the bare form never reaches the backend.
- **Write atomically and swap last.** `Store.Replace` in
  `internal/services/store.go` validates, writes a sibling temp file with mode
  `0644`, renames it over `services.json`, and only then swaps the in-memory
  list. A failed write must leave the previous list and the previous file
  unchanged.
- **Keep the list in the store.** The live list is request-path state behind
  `services.Store`, built by `server.New` from `config.Config`. Do not add a
  package-level slice or another mutable global for it.
- **API handlers are a request path.** Decode and validate the body before
  touching disk, return `400` for a client's malformed or invalid list and `500`
  for an I/O failure such as an unwritable directory, and never log the request
  body. A `PUT` replaces the complete list; partial updates are not part of the
  contract.

## Naming and layout

- Follow standard Go naming: `server.New`, `config.Load`,
  `server.WithLogging`; tests are `TestSubject`.
- Initialisms stay uppercase: `URL`, `HTTP`, `ID`, `ASCII`.
- Avoid stutter: `services.Service`, not `services.ServiceTile`.
- **`main.go` only wires.** It parses flags, calls `config.Load`, builds
  `server.New`, starts the `http.Server` and shuts it down; it holds no routing,
  proxying or persistence logic.
- **Each concern is a package under `internal/`.** `config`, `services`,
  `health`, `proxy`, `web` and `server` each own one area; `health` probes
  services and reports `up`, `down` or `unknown`; new behaviour goes in the
  package that owns it.
- **`internal/` is this module's code.** Go's internal rule keeps these packages
  importable only from the `doorward` module. Do not move one out, and do not
  reintroduce a root `package main` grab bag.
- Comments explain **why**, not what. Exported identifiers get doc comments.
- Keep the layout in the README accurate when packages or files move.

## Logging

Use the standard `log` package to stderr. The formats are:

```text
GET /filebrowser/ -> 200
proxy GET /ascii/: dial tcp 127.0.0.1:2710: connect: connection refused
doorward listening on http://localhost:80
```

- One request line per request, after the response so the status is real.
- One line for a proxy failure, with method, URI and error.
- One line when `services.json` loads or a broken file starts an empty list; a
  missing file is silent.
- No custom logging framework, no log levels, no request bodies, no secrets.
  The default logger flags are fine; the supervisor can add timestamps.

## Commit messages

Use `area: imperative summary`, lowercase after the colon, no trailing period:

```text
proxy: preserve the /ascii prefix
routes: keep the query on the bare /ascii redirect
services: reject unsupported proxy schemes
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
      passes 11/11 against a spare instance; no backends required.
- [ ] `pwsh -NoProfile -File .\scripts\e2e.ps1` or `bash scripts/e2e.sh` passes.
- [ ] `README.md` is updated in the same pull request when routes, environment
      variables, commands, defaults or the layout change.
- [ ] Tests are updated in the same pull request. A behaviour change without a
      test needs a reason in the description.
- [ ] No new dependency in the root module; any e2e dependency stays under
      `e2e/`.
- [ ] No secrets, personal paths or local `services.json` are included.
