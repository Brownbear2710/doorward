# doorward browser end-to-end suite

A real-browser suite for the doorward front door, written with
[Playwright for Go](https://github.com/mxschmitt/playwright-go). It
builds the root `doorward` binary, points it at two in-process stub backends,
and drives headless Chromium through the dashboard, both proxies, the bare
`/ascii` redirect, a WebSocket upgrade, the embedded static assets, and a
dashboard editor round trip that adds a service, checks that it persists across
a reload, and removes it again.

The suite lives in its own module (`github.com/Brownbear2710/doorward/e2e`) and
every test file carries `//go:build e2e`, so the root module stays
dependency-free and a plain `go test ./...` never compiles it.

## Coverage

| Test | Request | Assertion |
|---|---|---|
| `TestDashboardShowsTiles` | `GET /` | title `Dashboard :: Home`; exactly three `a.btn` tiles with `href` `http://10.28.95.1`, `/filebrowser`, `/ascii/` (and matching names) |
| `TestASCIITileNavigates` | click the `/ascii/` tile | final URL ends `/ascii/`; body contains `STUB-ASCII` |
| `TestASCIIAssetKeepsPrefix` | `GET /ascii/`, then `/ascii/assets/app.js` | the page executes the script tag (`window.__asciiLoaded`); asset is `200` and contains `__asciiLoaded`; the ASCII stub recorded exactly `/ascii/assets/app.js` |
| `TestBareASCIIRedirectPreservesQuery` | `GET /ascii?x=1` | lands on `/ascii/?x=1` (301 followed, query preserved) and renders `STUB-ASCII` |
| `TestASCIIWebSocketPassesThrough` | `new WebSocket("ws://<host>/ascii/")` | `open` within 2 s; the ASCII stub recorded an upgrade on exactly `/ascii/` |
| `TestFileBrowserTileAndHealth` | click the `/filebrowser` tile, then `/filebrowser/health` | final URL `/filebrowser/`; body contains `STUB-FILEBROWSER`; health is `200 application/json` with `{"status":"ok"}`; stub recorded `/filebrowser/health` |
| `TestElectricityRemainsUnmounted` | `GET /electricity` | `404` (parity with the Express dashboard) |
| `TestStaticCSSIsServed` | `GET /css/style.css` | `200` with a `text/css` content type |
| `TestDashboardAddsAndRemovesService` | click `#add-service`, fill `#service-name` / `#service-url` / `#service-icon`, save; later hover the new tile and click `button[data-action="remove"]`, accepting the `window.confirm` | 4 `a.btn` tiles and an `a.btn[href="/demo/"]` reading `E2E Service`; `services.json` contains `E2E Service`; a reload still shows 4 tiles; after removal 3 tiles, no `/demo/` tile, and `E2E Service` gone from `services.json` |

Every test gets a fresh browser context. No test uses a fixed port: the harness
asks the OS for a free loopback port, writes `PORT`, `FILEBROWSER_URL` and
`ASCII_URL` into the child environment, and kills the process tree on cleanup
(`taskkill /T /F` on Windows, `Kill` elsewhere). Port 80, pm2 and the live
`filebrowser-q` / `ascii-studio` processes are never touched.

## Why stub backends?

The contract under test is that doorward forwards each prefix **unchanged**:
`/filebrowser/...` must reach File Browser with `/filebrowser` intact, and
`/ascii/...` must reach Vite with `/ascii/` intact. The real services are not
needed for that, are not available on CI, and starting them locally would
interfere with the live deployment.

`stubs.go` therefore provides:

- a File Browser stub at `/filebrowser/`, `/filebrowser/public/static/app.js`
  and `/filebrowser/health` (JSON);
- an ASCII/Vite stub at `/ascii/` and `/ascii/assets/app.js`, plus a WebSocket
  endpoint on `/ascii/` that performs the RFC 6455 handshake by hand
  (`Sec-WebSocket-Accept = base64(sha1(key + GUID))`) and holds the connection
  open.

Both stubs record every request path (mutex-guarded slice), which is how the
tests prove the prefix arrived without being stripped or rewritten.

The dashboard's Font Awesome stylesheet is requested from
`cdnjs.cloudflare.com`; the harness aborts that route so the suite is hermetic
and never waits on the internet once the browser is installed.

## Commands

From the repository root:

```powershell
# Windows (PowerShell 7+): install driver + Chromium, then run the suite
pwsh -NoProfile -File .\scripts\e2e.ps1

# Re-run without touching the install (browser already present)
pwsh -NoProfile -File .\scripts\e2e.ps1 -NoInstall
```

```bash
# Linux / CI
bash scripts/e2e.sh
```

On CI (`CI` or `GITHUB_ACTIONS` set) the Linux script installs Chromium with
`--with-deps` so the shared libraries Playwright needs are present. It uses
`set -euo pipefail` and exits with the test status.

Directly, once the driver and browser exist:

```bash
cd e2e
go test -tags=e2e -count=1 -v ./...
go test -tags=e2e -count=1 -v -run TestASCII ./...
```

`-NoInstall` on Windows (or `SKIP_INSTALL=1` on Linux) skips the
driver/browser setup and runs the tests only. If the browser is missing,
`TestMain` fails immediately and prints the script to run.

## Browser installation and the pinned version

`e2e/go.mod` pins **`github.com/mxschmitt/playwright-go v0.6401.0`**
(Playwright CLI 1.64.1, Chromium build 1248 / Chrome for Testing 156.0.8078.4).
`go.sum` is committed.

That is the module path the current upstream tags declare, so it is the
supported require path; the repository is the same one behind the older module
path the project used before. Imports in the e2e module use
`github.com/mxschmitt/playwright-go`, and the runners read the version from
`e2e/go.mod` and execute the module's own CLI:

```
go run github.com/mxschmitt/playwright-go/cmd/playwright@v0.6401.0 install chromium
```

The CLI is self-contained: it fetches the driver (Node.js plus the
`playwright-core` npm package) and then downloads Chromium from
`cdn.playwright.dev`. No system Node.js or npm is required. Both runners add
`--with-deps` on CI (Linux) so the shared libraries Chromium needs are
installed too; Playwright rejects that flag on Windows, so the PowerShell
runner omits it there even under CI.

Network access is needed only for the install step; the tests themselves run
offline once the browser is cached.

## Files

- `e2e_test.go` — the nine browser tests.
- `harness_test.go` — `TestMain`, binary build, server lifecycle, Playwright
  startup, per-test contexts, cleanup and polling helpers.
- `support_test.go` — assertion polling, header lookup and the concurrency-safe
  output buffer used by the harness.
- `stubs.go` — File Browser and ASCII/Vite stubs plus the WebSocket handshake.

Each test process builds doorward with `go build .` from the repository root, so
the binary under test is always the current working tree, not the checked-in
`doorward.exe`.
