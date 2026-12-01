# doorward browser end-to-end suite

A real-browser suite for the doorward front door, written with
[Playwright for Go](https://github.com/mxschmitt/playwright-go). It
builds the root `doorward` binary, writes a `services.json` with the three
deployment services whose proxy targets are two in-process stub backends, and
drives headless Chromium through the dashboard and its view-only Edit gate, both
proxies, the bare `/ascii` redirect, a WebSocket upgrade, the embedded static
assets, the self-hosted icon fonts, the per-tile health dots, the empty intro
state, the responsive shell with its phone drawer, category/favourite/recent
filters, density and keyboard shortcuts, tile filtering with the `/` shortcut,
the styled remove dialog, view-mode Copy URL with the per-tile accent and
Proxied badge, edit-mode drag before and after a target plus keyboard reordering,
and three dashboard editor round trips: adding and removing a service, editing
ASCII Studio without dropping its `redirect` flag, and changing a tile's accent,
plus a phone-sized editor whose footer actions stay visible when the viewport
shrinks.

Every tile and proxy route is data-driven, so the suite no longer sets
`FILEBROWSER_URL` or `ASCII_URL`; both variables are retired. The harness seeds
the complete service list before each start.

The suite lives in its own module (`github.com/Brownbear2710/doorward/e2e`) and
every test file carries `//go:build e2e`, so the root module stays
dependency-free and a plain `go test ./...` never compiles it.

## Coverage

| Test | Request | Assertion |
|---|---|---|
| `TestDashboardShowsTiles` | `GET /` | title `Dashboard :: Home`; exactly three `a.btn` tiles with `href` `http://10.28.95.1`, `/filebrowser`, `/ascii/` (and matching names); `.tile[data-name="ASCII Studio"]` has `data-redirect="true"` and `.tile[data-name="File Browser"]` has `data-redirect="false"`; no `#empty-state`; `#service-filter` is visible; `#edit-toggle` is visible with text `Edit`; `#add-service` is hidden; zero `.tile-actions` are visible; `#dashboard-sidebar` and `#dashboard-footer` are visible and `#nav-toggle` is hidden |
| `TestEditModeGatesEditing` | `GET /`, hover a tile, click `#edit-toggle`, open and cancel remove, click Done, resize to 390x600 and repeat | View mode: toggle `Edit` with `aria-pressed="false"`, `#add-service` hidden, zero visible `.tile-actions`, and hover leaves them `visibility: hidden`. Edit mode: toggle `Done` with `aria-pressed="true"`, add visible, three visible `.tile-actions`; `#confirm-dialog` opens for remove and Cancel keeps edit mode active. Done hides Add and all actions. At 390x600 view mode stays at zero actions and Edit/Done still reveal and hide them |
| `TestIconsAreSelfHosted` | `GET /`; wait for `document.fonts.ready`, read the Router Admin `fa-wifi` glyph, load both families | `::before` content is a glyph; family contains `Font Awesome 6 Free`; both `document.fonts.load` calls return a face; loaded resources include `/css/icons.css`, `/css/fa-solid-900.woff2` and `/css/fa-brands-400.woff2`; no request leaves the doorward origin |
| `TestEmptyDashboardIntro` | start with `services.json` = `[]`, `GET /`, click `#edit-toggle`, click `#add-service`, cancel, click Done | `#empty-state` visible with `#empty-title` `No services yet` and copy mentioning **Edit**; zero `a.btn`; `#dashboard-sidebar`, `#nav-toggle` and `#recent-strip` hidden while `#dashboard-footer` is visible; no `#service-filter`; `#add-service` starts hidden, Edit reveals it, it opens `#service-editor`, Cancel closes it, and Done hides Add again |
| `TestResponsiveShellNavigation` | `GET /`, resize to 390x600, click `#nav-toggle`, press Escape, reopen and click `#nav-close`, reopen and click `#nav-backdrop` near the right edge | Desktop: `#dashboard-sidebar` and `#dashboard-footer` visible, `#nav-toggle` hidden, `#clock` non-empty. Phone: `#nav-toggle` visible and the sidebar hidden; opening sets `body.is-nav-open`, `aria-expanded="true"`, shows the sidebar, focuses the first `.nav-filter`, and keeps `document.documentElement.scrollWidth <= window.innerWidth + 1`. Escape clears the class, hides the rail and returns focus to the hamburger; `#nav-close` and the backdrop clear the open state and set `aria-expanded="false"` |
| `TestCategoryFavoriteRecents` | custom seed of Router Admin, Media Server (`category: "Media"`) and File Browser (`favorite: true`, proxied); click the Media category, Favourites, All services; edit Media Server to category `Work` + favourite; click File Browser, go back, click Recent, then the recent chip | the Media category leaves one visible tile and carries `aria-current="page"`; Favourites leaves only File Browser; All restores three; after the save the tile has `data-category="Work"`, `data-favorite="true"`, `.tile-category` `Work` and one `.tile-favorite`, and `services.json` contains `"category": "Work"` and `"favorite": true`; `#recent-strip` shows at least one `a.recent-link`, Recent leaves one tile, and the chip reaches `/filebrowser/` |
| `TestDensityAndShortcuts` | click `#density-toggle`, reload; press `?`, click `#shortcuts-close`, press `e` twice | compact mode sets `body.is-compact`, `aria-pressed="true"` and the label `Comfortable`, and survives a reload; `?` opens `#shortcuts-dialog` and Close hides it; `e` toggles `#edit-toggle` between `Done` and `Edit` |
| `TestFilterTilesAndSlashShortcut` | press `/`, type `ascii`, fill `zzz`, press Escape; click `#edit-toggle`, open Add service, then press `/` inside `#service-name` | `/` focuses `#service-filter`; `ascii` leaves one visible `.tile` (ASCII Studio) and status `1 of 3 services`; `zzz` leaves none and shows `#filter-empty`; Escape clears and restores three tiles; `/` in the editor stays literal and keeps focus |
| `TestReorderingTilesPersists` | `GET /`, click `#edit-toggle`, drag the ASCII Studio handle before the Router Admin tile, wait for `Order saved.`, then drag the File Browser handle before Router Admin again in the same Edit session | view mode starts with zero visible `.tile-handle`; Edit reveals three; `.tile-ghost` is present while dragging and gone after release; first order ASCII Studio, Router Admin, File Browser; Edit mode remains (Done plus three visible handles); second order ASCII Studio, File Browser, Router Admin; `services.json` matches both orders; no reload |
| `TestKeyboardReorderingPersists` | `GET /`, click `#edit-toggle`, focus the ASCII Studio handle, press `ArrowUp`, wait for `Order saved.` | three `#service-grid .tile` tiles ordered Router Admin, ASCII Studio, File Browser; `services.json` matches; Edit mode remains with Done and three visible handles |
| `TestReorderingTileLaterPersists` | `GET /`, click `#edit-toggle`, drag the Router Admin handle onto the right half of the File Browser tile, wait for `Order saved.` | three `#service-grid .tile` tiles ordered File Browser, Router Admin, ASCII Studio; `services.json` matches; Edit mode remains with Done and three visible handles |
| `TestASCIITileNavigates` | click the `/ascii/` tile | final URL ends `/ascii/`; body contains `STUB-ASCII` |
| `TestASCIIAssetKeepsPrefix` | `GET /ascii/`, then `/ascii/assets/app.js` | the page executes the script tag (`window.__asciiLoaded`); asset is `200` and contains `__asciiLoaded`; the ASCII stub recorded exactly `/ascii/assets/app.js` |
| `TestBareASCIIRedirectPreservesQuery` | `GET /ascii?x=1` | lands on `/ascii/?x=1` (301 followed, query preserved) and renders `STUB-ASCII` |
| `TestASCIIWebSocketPassesThrough` | `new WebSocket("ws://<host>/ascii/")` | `open` within 2 s; the ASCII stub recorded an upgrade on exactly `/ascii/` |
| `TestFileBrowserTileAndHealth` | click the `/filebrowser` tile, then `/filebrowser/health` | final URL `/filebrowser/`; body contains `STUB-FILEBROWSER`; health is `200 application/json` with `{"status":"ok"}`; stub recorded `/filebrowser/health` |
| `TestElectricityRemainsUnmounted` | `GET /electricity` | `404` (parity with the Express dashboard) |
| `TestStaticCSSIsServed` | `GET /css/style.css` | `200` with a `text/css` content type |
| `TestDashboardAddsAndRemovesService` | click `#edit-toggle`, click `#add-service`, fill name/URL, open `#service-icon-choose`, search `flask`, pick `.icon-option[data-icon="fa-solid fa-flask"]`, save; after the reload click `#edit-toggle` again, then remove via the tile action and `#confirm-dialog` | `#service-icon` = `fa-solid fa-flask`; 4 `a.btn` tiles and an `a.btn[href="/demo/"]` reading `E2E Service`; `services.json` contains `E2E Service` and `"icon": "fa-solid fa-flask"`; a reload still shows 4 tiles in view-only mode; Cancel in `#confirm-dialog` keeps all 4; `#confirm-remove` yields 3 tiles, no `/demo/` tile, and `E2E Service` gone from `services.json` |
| `TestEditingASCIIKeepsRedirect` | click `#edit-toggle`, hover `.tile[data-name="ASCII Studio"]`, click `button[data-action="edit"]`, wait for `#service-save`, verify `#service-redirect`, save; then `GET /ascii?x=1` without following redirects | `#service-redirect` is checked; 3 `a.btn` tiles after the reload; `services.json` still has `"redirect": true`, `"proxy": "/ascii"` and the ASCII stub target; `GET /ascii?x=1` is `301` with `Location: /ascii/?x=1` |
| `TestTileCopyAndProxiedBadge` | `GET /`, read the tile badges and Copy buttons, click ASCII Studio's Copy with a stubbed clipboard | two visible `.tile-badge` reading `Proxied` (File Browser and ASCII Studio) and none on Router Admin; three visible `.tile-copy` in view-only mode; the copied value is `base + /ascii/` and `#copy-status` reads `URL copied.`; ASCII Studio has `data-accent="#ff8800"`, `--tile-accent` `#ff8800` and icon colour `rgb(255, 136, 0)` |
| `TestTileHealthDots` | seed one reachable stub, one closed stub and a relative tile, then `GET /` | the three tiles' `.tile-health` elements become `data-health="up"`, `"down"` and `"unknown"`; the up and down dots' `aria-label` or `title` mentions **Online** and **Offline** |
| `TestEditingTileAccent` | `GET /`, click `#edit-toggle`, edit ASCII Studio, read `#service-accent`, set `#22cc88`, save | the editor shows the default `#ffffff`; after reload the tile has `data-accent="#22cc88"` and icon colour `rgb(34, 204, 136)`; `services.json` contains `"accent": "#22cc88"` and `"redirect": true` |
| `TestEditorActionsStayVisibleOnMobile` | `page.SetViewportSize(390, 600)` before `GET /`, click `#edit-toggle`, click `#add-service`, read `.editor-body`; shrink 390x600 → 390x400 → 390x220 (simulated keyboard), then click `#service-cancel` | At all three sizes `#service-save` and `#service-cancel` have a positive bounding box fully inside the viewport, and `document.elementFromPoint` at each centre returns the button; `.editor-body` computes `overflow-y: auto` with `scrollHeight > clientHeight`, so only the fields scroll; the 400px and 220px panes report `visualViewport.height` within their size and keep the footer hit-testable; Cancel closes the editor |

Every test gets a fresh browser context. No test uses a fixed port: the harness
asks the OS for a free loopback port and writes `PORT` into the child
environment. Before each start it also writes `services.json` next to the test
binary with the three deployment services (Router Admin, File Browser, ASCII
Studio), using the stub origins as proxy targets; the empty-state test instead
writes `[]` through `startDoorwardWithSeed`, so the server renders its intro.
`seedService` mirrors that stored shape, including the optional `accent`,
`category` and `favorite` fields.
The retired `FILEBROWSER_URL` and `ASCII_URL` variables are not used. Cleanup
kills the process tree (`taskkill /T /F` on Windows, `Kill` elsewhere). Port 80,
pm2 and the live `filebrowser-q` / `ascii-studio` processes are never touched.

## Why stub backends?

The contract under test is that doorward forwards each prefix **unchanged**:
`/filebrowser/...` must reach File Browser with `/filebrowser` intact, and
`/ascii/...` must reach Vite with `/ascii/` intact. The real services are not
needed for that, are not available on CI, and starting them locally would
interfere with the live deployment. The seeded `services.json` points each
proxy at the matching stub, so routing is exercised through the same data path
as a real install.

`stubs.go` therefore provides:

- a File Browser stub at `/filebrowser/`, `/filebrowser/public/static/app.js`
  and `/filebrowser/health` (JSON);
- an ASCII/Vite stub at `/ascii/` and `/ascii/assets/app.js`, plus a WebSocket
  endpoint on `/ascii/` that performs the RFC 6455 handshake by hand
  (`Sec-WebSocket-Accept = base64(sha1(key + GUID))`) and holds the connection
  open.

Both stubs record every request path (mutex-guarded slice), which is how the
tests prove the prefix arrived without being stripped or rewritten.

The dashboard is self-contained: `/css/icons.css` and the two local woff2 fonts
are served from doorward itself, and the page makes no third-party request. The
harness installs a same-origin route guard on every page, continuing only
`base`, `base/...` and `data:` URLs and aborting the rest, so the suite stays
hermetic and never waits on the internet once the browser is installed.
`TestIconsAreSelfHosted` fails if any request leaves the origin.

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

- `e2e_test.go` — the twenty-four browser tests.
- `harness_test.go` — `TestMain`, binary build, server lifecycle, Playwright
  startup, per-test contexts, cleanup and polling helpers.
- `support_test.go` — assertion polling, header lookup and the concurrency-safe
  output buffer used by the harness.
- `stubs.go` — File Browser and ASCII/Vite stubs plus the WebSocket handshake.

Each test process builds doorward with `go build .` from the repository root, so
the binary under test is always the current working tree, not the checked-in
`doorward.exe`.
