# doorward browser end-to-end suite

A real-browser suite for the doorward front door, written with
[Playwright for Go](https://github.com/mxschmitt/playwright-go). It
builds the root `doorward` binary, writes a `services.json` with the three
deployment services whose proxy targets are two in-process stub backends, and
drives headless Chromium through the dashboard shell, both proxies, the bare
`/ascii` redirect, a WebSocket upgrade, the embedded static assets, the
self-hosted icon fonts, the per-tile health pills, the Home lab summary and the
empty intro state, the responsive shell with its phone drawer and 2:1 cards at
every breakpoint (including tiny and coarse/touch phones), All/Favourites/
category filters, keyboard shortcuts, tile filtering with the `/` shortcut, the
styled remove dialog, the view-mode favourite star toggle, the per-tile accent,
`--tile-accent-ink` (mixing toward `--tile-ink-on-art`) and the editorial card
overlays (fixed 2:1 cards that keep their normal width under a category filter,
category/health pills and star button, route label and checked meta, generated
`.tile-art` fallback and bottom meta/conditional run pill instead of an Open
control), right-click context menus for
add/edit/remove/reorder actions, reorder mode with drag handles, keyboard
moves and a fixed bottom-right **Done** button, Add new tile category prefill,
the single state-aware labelled Start/Stop pill (including Stop red hover /
Start accent hover and its editor round trip), tile hover ambient accent-glow
coverage, the dark/light theme toggle with reload persistence and a WCAG
contrast audit of both themes (54/54 pairs, including the dark overlay cards,
context-menu items, `.reorder-done` and pressed/unpressed star states in both
palettes), and three dashboard editor round trips: adding and removing a service, editing
ASCII Studio without dropping its `redirect` flag, and changing a tile's accent,
plus a phone-sized editor whose footer actions stay visible when the viewport
shrinks, and the adaptive service editor's 3/2/1 columns at 1440x1000, 800x900
and 600x900 with its dialog widths and the unchanged confirm/shortcuts dialogs.

Every tile and proxy route is data-driven, so the suite no longer sets
`FILEBROWSER_URL` or `ASCII_URL`; both variables are retired. The harness seeds
the complete service list before each start.

The suite lives in its own module (`github.com/Brownbear2710/doorward/e2e`) and
every test file carries `//go:build e2e`, so the root module stays
dependency-free and a plain `go test ./...` never compiles it.

## Coverage

| Test | Request | Assertion |
|---|---|---|
| `TestDashboardShowsTiles` | `GET /` | title `Dashboard :: Home`; header `.brand-mark` with `fa-solid fa-house brand-icon`, `h1` `Dashboard` and `.dashboard-subtitle` `Home lab`; `.header-meta` holds only `#clock` and `#theme-toggle` (no `#edit-toggle`/`#density-toggle`); rail visible with nav icon/label pairs (`fa-table-columns` All services, `fa-heart` Favourites), `#count-all` `3`, and `#home-card` (`aria-label="Home lab summary"`, `h3` `Home lab`, `.home-live` `Live`); exactly three `a.btn` tiles (`href` `http://10.28.95.1`, `/filebrowser`, `/ascii/`, names Router Admin, File Browser, ASCII Studio, all `class="btn"`), each with `.tile-art` watermark icon and no `.tile-cover`, a health pill and a `.tile-favorite` star button in `.tile-top .tile-status` (`data-action="favorite"`, `aria-pressed`, matching `aria-label`/`title`, inline SVG), zero `.tile-badge`, route label `External link`, `/filebrowser`, `/ascii/`, `.tile-checked-text` `Checking…` or `Checked just now`; `.tile-bottom` holds `.tile-meta` and conditional `.tile-run` only with zero `.tile-open`; `.tile-top`/`.tile-bottom` sit directly under `.tile` outside `a.btn`, with no category/favourite/health inside the anchor and one `.icon` in `.tile-title`; no `.tile-copy`, `#copy-status` or `.tile-host`; no `#empty-state`; `#service-filter` visible with `#filter-empty` hidden; `data-redirect` `true` on ASCII Studio and `false` on File Browser |
| `TestContextMenusAndReorderMode` | `GET /`, right-click empty main space and a tile, click menu actions, open and cancel remove, click `Reorder tiles`, inspect the reorder-mode menu and `#reorder-done`, click Done; re-enter and exit with Escape; resize to 390x600 and repeat | no `#edit-toggle`/`#density-toggle`/`#add-service`/`.tile-actions`; `#reorder-done` (`class="reorder-done"`, text `Done`, `aria-label="Done reordering"`) is hidden in normal view; right-click on empty main space prevents the native menu and opens `#context-menu` (`role="menu"`, `aria-label="Dashboard actions"`) with visible `Add new tile` and `Reorder tiles` (Edit tile/Remove tile hidden; reorder item always labelled `Reorder tiles`, never `Done reordering`), clamped inside the viewport with the first item focused; right-click on a tile opens `aria-label="Tile actions"` with `Edit tile` and danger-styled `Remove tile` (Add new tile/Reorder tiles hidden); `Edit tile` opens `#service-editor`, `Remove tile` opens `#confirm-dialog` (Cancel keeps the tile), `Add new tile` opens the editor and a category tab prefills `#service-category`; interactive inputs/links/buttons keep the native menu; Escape closes the menu and restores focus, Arrow keys/Home/End cycle items, Tab/outside pointerdown/scroll/resize/blur close it; `Reorder tiles` enters `body.is-reorder-mode` (handles visible, `.tile-top` hidden, status hint), shows the fixed bottom-right `#reorder-done` button above the footer, and while in reorder mode the empty-space menu shows only `Add new tile` (Reorder/Edit/Remove hidden); clicking Done is guarded while busy, exits reorder mode, hides the button and handles, clears the reorder status, restores `.tile-top` and moves focus to the first tile anchor; Escape also exits and hides Done; at 390x600 cards keep `aspect-ratio: 2 / 1` with zero min-height and phone internals (36px icon, 22px name, 2-line clamped 0.75rem description, 24px pills, 60px bottom clearance, 14px/12px bottom bar), and a coarse/touch phone context keeps a visible 44px-high Done button inside the viewport bottom-right and 44px run-pill targets with the phone geometry |
| `TestIconsAreSelfHosted` | `GET /`; wait for `document.fonts.ready`, read the Router Admin `fa-wifi` glyph, load both families | `::before` content is a glyph; family contains `Font Awesome 6 Free`; both `document.fonts.load` calls return a face; loaded resources include `/css/icons.css`, `/css/fa-solid-900.woff2` and `/css/fa-brands-400.woff2`; no request leaves the doorward origin |
| `TestEmptyDashboardIntro` | start with `services.json` = `[]`, `GET /`, right-click empty main space, choose `Add new tile`, then cancel | `#empty-state` visible with `#empty-title` `No services yet` and copy `Right-click anywhere on the dashboard to add your first service.`; zero `a.btn`; `#dashboard-sidebar` (including `#home-card`) and `#nav-toggle` hidden while `#dashboard-footer` is visible, with no `#service-filter` or `#filter-empty` and `#reorder-done` hidden; `#context-menu` opens with only `Add new tile` visible (Reorder/Edit/Remove hidden); clicking it opens `#service-editor`, Cancel closes it, and Escape/outside pointerdown closes the menu |
| `TestResponsiveShellNavigation` | `GET /`, resize to 390x600, click `#nav-toggle`, press Escape, reopen and click `#nav-close`, reopen and click `#nav-backdrop` near the right edge | Desktop: `#dashboard-sidebar` and `#dashboard-footer` visible, `#nav-toggle` hidden, `#clock` non-empty. Phone: `#nav-toggle` visible and the sidebar hidden; opening sets `body.is-nav-open`, `aria-expanded="true"`, shows the sidebar, focuses the first `.nav-filter`, and keeps `document.documentElement.scrollWidth <= window.innerWidth + 1`. Escape clears the class, hides the rail and returns focus to the hamburger; `#nav-close` and the backdrop clear the open state and set `aria-expanded="false"` |
| `TestCategoryFavoriteStars` | custom seed of Router Admin, Media Server (`category: "Media"`) and File Browser (`favorite: true`, proxied); open Add new tile from the empty-space context menu in All, Favourites and a text-filtered All view, then from the Media category tab; click the Media category and Favourites; toggle stars in view mode; right-click Media Server and choose Edit tile | every tile has a `.tile-favorite` star button in `.tile-top .tile-status` outside `a.btn` with `data-action="favorite"`, matching `aria-pressed` and `aria-label`/`title`; the Media category leaves one visible Media Server tile (normal unfiltered two-column card width, 2:1 width:height ratio) with `aria-current="page"`; choosing `Add new tile` from Media prefills `#service-category` with `Media`, while All, Favourites and a text-filtered All view start empty; Cancel/reset clears `#service-category`, and editing preserves the stored category and favourite; toggling a non-favourite star in view mode PUTs `"favorite": true`, flips `aria-pressed`/labels, updates `#count-favorites` and `#home-favorites`, and keeps the tile visible in All/category; toggling a favourite off while the Favourites tab is active hides the tile and updates the counts; Favourites shows only starred tiles and All restores three; the editor exposes no favourite checkbox and `services.json` reflects the saved category/favourite; no `#edit-toggle`, `#add-service` or `.tile-actions` exists |
| `TestShortcutsDialog` | `GET /`, press `?`, click `#shortcuts-close`, press `e`, press `Escape`; inspect the header | no `#density-toggle` or `#edit-toggle`; `body` never gets `is-compact` or `is-editing`; `?` opens `#shortcuts-dialog` and Close hides it; the dialog has exactly four shortcut rows: `/` Focus the service filter, `?` Open this shortcuts dialog, `Esc` Close the dialog, drawer, filter or menus, and `Arrow keys` Move the focused tile while reordering; no `e` row exists and pressing `e` changes nothing; Escape closes the dialog |
| `TestFilterTilesAndSlashShortcut` | press `/`, type `ascii`, fill `zzz`, press Escape; right-click empty main space, choose `Add new tile`, then press `/` inside `#service-name` | `/` focuses `#service-filter`; `ascii` leaves one visible `.tile` (ASCII Studio); `zzz` leaves none and shows `#filter-empty`; Escape clears and restores three tiles; `/` in the editor stays literal and keeps focus |
| `TestReorderingTilesPersists` | `GET /`, right-click empty main space and choose `Reorder tiles`, drag the ASCII Studio handle before the Router Admin tile, wait for `Order saved.`, then drag the File Browser handle before Router Admin again in the same reorder session, then click Done | `.tile-handle` and `#reorder-done` are hidden before entering reorder mode; `Reorder tiles` enters `body.is-reorder-mode` (handles visible, `.tile-top` hidden, hint shown, `#reorder-done` visible with text `Done` fixed bottom-right above the footer); `.tile-ghost` is present while dragging and gone after release, matches the source tile's width and height (within 2px) and keeps `.tile-art`, `.tile-info` and `.tile-bottom` while hiding `.tile-top` (including the star), handle and run pill; first order ASCII Studio, Router Admin, File Browser; reorder mode and the Done button remain after `Order saved.` with three visible handles; second order ASCII Studio, File Browser, Router Admin; `services.json` matches both orders; no reload; clicking Done exits reorder mode, hides the handle and Done button, restores `.tile-top` and the reorder status clears |
| `TestKeyboardReorderingPersists` | `GET /`, right-click empty main space, choose `Reorder tiles`, focus the ASCII Studio handle, press `ArrowUp`, wait for `Order saved.` | three `#service-grid .tile` tiles ordered Router Admin, ASCII Studio, File Browser; `services.json` matches; reorder mode remains with visible handles, Done button and `Order saved.`; Escape exits reorder mode and hides the handles and Done button |
| `TestReorderingTileLaterPersists` | `GET /`, right-click empty main space, choose `Reorder tiles`, drag the Router Admin handle onto the right half of the File Browser tile, wait for `Order saved.`, then exit with Done | three `#service-grid .tile` tiles ordered File Browser, Router Admin, ASCII Studio; `services.json` matches; reorder mode remains with visible handles and Done button; clicking Done exits and hides the handles and button |
| `TestASCIITileNavigates` | click the `/ascii/` tile | final URL ends `/ascii/`; body contains `STUB-ASCII` |
| `TestASCIIAssetKeepsPrefix` | `GET /ascii/`, then `/ascii/assets/app.js` | the page executes the script tag (`window.__asciiLoaded`); asset is `200` and contains `__asciiLoaded`; the ASCII stub recorded exactly `/ascii/assets/app.js` |
| `TestBareASCIIRedirectPreservesQuery` | `GET /ascii?x=1` | lands on `/ascii/?x=1` (301 followed, query preserved) and renders `STUB-ASCII` |
| `TestASCIIWebSocketPassesThrough` | `new WebSocket("ws://<host>/ascii/")` | `open` within 2 s; the ASCII stub recorded an upgrade on exactly `/ascii/` |
| `TestFileBrowserTileAndHealth` | click the `/filebrowser` tile, then `/filebrowser/health` | final URL `/filebrowser/`; body contains `STUB-FILEBROWSER`; health is `200 application/json` with `{"status":"ok"}`; stub recorded `/filebrowser/health` |
| `TestElectricityRemainsUnmounted` | `GET /electricity` | `404` (parity with the Express dashboard) |
| `TestStaticCSSIsServed` | `GET /css/style.css` | `200` with a `text/css` content type |
| `TestDashboardAddsAndRemovesService` | right-click empty main space, choose `Add new tile`, fill name/URL, open `#service-icon-choose`, search `flask`, pick `.icon-option[data-icon="fa-solid fa-flask"]`, save; after the reload right-click the tile and choose `Remove tile` in the context menu, then use `#confirm-dialog` | `#service-icon` = `fa-solid fa-flask`; 4 `a.btn` tiles and an `a.btn[href="/demo/"]` reading `E2E Service`; `services.json` contains `E2E Service` and `"icon": "fa-solid fa-flask"`; a reload still shows 4 tiles; Cancel in `#confirm-dialog` keeps all 4; `#confirm-remove` yields 3 tiles, no `/demo/` tile, and `E2E Service` gone from `services.json` |
| `TestEditingASCIIKeepsRedirect` | right-click the ASCII Studio tile, choose `Edit tile` from the context menu, wait for `#service-save`, verify `#service-redirect`, save; then `GET /ascii?x=1` without following redirects | `#service-redirect` is checked; 3 `a.btn` tiles after the reload; `services.json` still has `"redirect": true`, `"proxy": "/ascii"` and the ASCII stub target; `GET /ascii?x=1` is `301` with `Location: /ascii/?x=1` |
| `TestTileAccentAndFavoriteStars` | `GET /`, read the tile overlay, accent attribute, icon colour and star buttons; hover the File Browser and Pharloom Map tiles, then move the mouse away | zero `.tile-badge` elements (no Proxied card tag); plain tiles render `.tile-art` (no `.tile-cover`), zero `.tile-copy` elements and no `#copy-status`; every tile has a `.tile-favorite` star button inside `.tile-top .tile-status` outside `a.btn` with `data-action="favorite"`, `aria-pressed`, matching `aria-label`/`title` and an inline SVG, with the unpressed outline and pressed filled star (`--tile-star`); ASCII Studio has `data-accent="#ff8800"`, `--tile-accent` `#ff8800`, and the icon colour equals the resolved `--tile-accent-ink` (mixing toward `--tile-ink-on-art`, not the raw `rgb(255, 136, 0)`) with at least 3:1 contrast on the card art; hovering File Browser and Pharloom Map produces different accent-coloured ambient `box-shadow` values driven by each tile's `--tile-accent` (no dark `rgba(0, 0, 0, ...)` shadow in the hover glow), and moving the pointer away restores the base `--tile-shadow` |
| `TestTileHealthDots` | seed one reachable stub, one closed stub and a relative tile, then a plural seed of two closed stubs and one relative tile, then `GET /` | the three pills in `.tile-top .tile-status` become `data-health="up"`, `"down"` and `"unknown"` with visible `.tile-health-label` `Online`, `Offline` and `Unknown`, matching `aria-label` `<name>: Online|Offline|Health unknown`, `title` `Online`/`Offline`/`Health unknown` and `role="img"`, outside `a.btn`, and every `.tile-checked-text` reads `Checked just now`; the mixed seed shows `#home-online` `1/3`, `Some services need attention`, detail `1 service offline · 1 unknown`, donut `aria-label` `1 of 3 services online` and donut percentages 1/3 and 2/3; the plural seed shows `0/3`, `Some services need attention`, `2 services offline · 1 unknown`, donut `0 of 3 services online` and 0% / 2/3 |
| `TestHomeLabSummaryAndEditorialCards` | `GET /` with an all-up seed (proxied plain File Browser tile with description, category `Tools`, favourite and start/stop commands, plus proxied cover ASCII Studio tile with description, category `Creative` and `redirect`), then an incomplete seed (one reachable absolute tile plus one relative tile) and an all-unknown seed (two relative tiles) | all-up: `#home-online` `2/2`, `#home-status` `All systems nominal`, detail `Every proxied service answered its last health check.`, `#home-proxied` `2`, `#home-categories` `2`, `#home-favorites` `1`, donut `aria-label` `2 of 2 services online` at 100%/100%, sidebar `#count-all` `2`, `#count-favorites` `1` and category nav rows (`Tools`/`Creative`) with first-tile icons, labels and count `1`; plain tile has exact `class="btn"`, `.tile-art` watermark `fa-folder` and no `.tile-cover`, one `.icon` inside `.tile-icon`, description, route `/filebrowser`, `Checked just now`, no category/favourite in `.tile-meta`, `.tile-top` holding category `Tools`, health pill and a `.tile-favorite` star button (`aria-pressed="true"`, `aria-label="Remove File Browser from favourites"`), zero `.tile-badge`, overlays outside `a.btn` (`pointer-events: none` on `.tile-top`/`.tile-bottom`, `auto` on `.tile-run`; clicking `.tile-meta`/the overlay hits the anchor; zero `.tile-open` and `.tile-bottom` holds only `.tile-meta` plus conditional `.tile-run`); its single visible labelled run pill is `data-action="stop"` / `aria-label="Stop File Browser"` / label `Stop`, and clicking it stops the command (`stopped.txt`) and stays `Stop` after refresh; cover tile has `class="btn has-cover"`, full-bleed `.tile-cover img` inline PNG, no `.tile-art`, category `Creative`, an unpressed `.tile-favorite` star (`aria-pressed="false"`), route `/ascii/` with no host or `http`, `Checked just now`, no run pill and zero `.tile-open`; no `#edit-toggle`, `#add-service` or `.tile-actions`; incomplete: `1/2`, `Health check incomplete`, `1 service unknown`, donut `1 of 2 services online` at 50%/50%; all-unknown: `0/2`, `Health unknown`, `No service answered its health check.`, donut `0 of 2 services online` at 0%/0% |
| `TestEditingTileAccent` | `GET /`, right-click the ASCII Studio tile, choose `Edit tile`, read `#service-accent`, set `#22cc88`, save | the editor shows the default `#ffffff`; after reload the tile has `data-accent="#22cc88"`, `--tile-accent` `#22cc88`, and the icon colour equals the resolved `--tile-accent-ink` (mixing toward `--tile-ink-on-art`, not raw `rgb(34, 204, 136)`) with at least 3:1 contrast on the card art; `services.json` contains `"accent": "#22cc88"` and `"redirect": true` |
| `TestTileStartStopCommands` | custom seed of one `Commanded` tile with `echo started>started.txt`, `echo stopped>stopped.txt` and a temp `workDir`; click its single labelled Start/Stop pill twice, right-click the tile and choose `Edit tile`, change `#service-start-command`, `#service-stop-command` and `#service-workdir`, save, click the pill again; then start a second seed whose proxied target is the reachable File Browser stub | shows one `.tile-run` in `.tile-bottom` with exactly one visible `.tile-run-button` pill and `.tile-run-label`, initially `data-action="start"` / `aria-label="Start Commanded"` (health unknown), zero `.tile-copy`; the first click reports `Started Commanded.`, writes `started.txt`, and flips the same pill to `data-action="stop"` / `aria-label="Stop Commanded"` / label `Stop` (optimistic state survives unknown health); the second reports `Stopped Commanded.`, writes `stopped.txt`, and flips back to Start; the editor preloads the stored commands and directory, and after the reload the single pill has `data-action="start"`, label `Start` and the new `data-start-command`, `data-stop-command` and `data-workdir`; `services.json` contains the new `startCommand`, `stopCommand` and `workDir` (`>` JSON-escaped as `\u003e`); clicking the reloaded pill writes `edited.txt` in the new directory; the live seed's `/api/health` reports `up`, so its pill loads as `data-action="stop"` / `aria-label="Stop Live Commanded"`; hovering an enabled Stop pill gives danger styling (white `--on-danger` text on `--danger-bg` background/border) while hovering a Start pill keeps the accent hover and moving the mouse away restores the base pill styling |
| `TestThemeToggleAndPersistence` | `GET /`, click `#theme-toggle`, reload, click again, reload; inspect the document head | `<script src="/js/theme.js">` appears once in `<head>` before both stylesheets; default load is `dataset.theme="dark"`, `#theme-toggle` visible with `aria-label`/`title` `Switch to light theme`, sun icon visible and moon hidden, `localStorage["doorward.theme"]` unset or `dark`; after click the theme is `light`, storage `light`, labels `Switch to dark theme`, moon visible and sun hidden, body background `rgb(242, 244, 246)` and computed `color-scheme: light`; reload keeps light; the next click returns to dark with labels/icons/body background `rgb(30, 32, 35)`/`color-scheme: dark`, storage `dark`, and a reload keeps dark |
| `TestThemeContrastWCAG` | `GET /` with a representative seed (accent `#feba6c` tile with description/category/favourite, proxied `#409fa5` tile with commands and reachable target, default-accent plain tile, cover tile); audit in dark then light themes across the page, open empty-space and tile context menus (including the danger Remove tile item), editor, confirm and shortcuts dialogs | audits 54/54 contrast pairs: walks ancestors with alpha compositing and applies WCAG 2.x relative luminance with the overlay cards modelled as dark in both themes: normal text ≥4.5:1, large text (≥24px, or ≥18.66px bold) ≥3:1, non-text UI/status ≥3:1 across body, header brand/subtitle/title/clock, sidebar title/nav filters (All/Favourites), Home lab card and donut, tile name/description/category/health pill/star button in both pressed and unpressed states/icon tile, route/checked meta, labelled run pill, art watermark, filter input, run status, footer, context-menu items (including danger), the `.reorder-done` button, editor title/label/input/hint/primary/ghost buttons, confirm title/message/ghost/danger buttons and shortcuts dialog text; no `.tile-open`/Open-control spec; fails with every pair below threshold and writes the full matrix to `.project-manager/verification/doorward-theme-contrast.json` |
| `TestEditorActionsStayVisibleOnMobile` | `page.SetViewportSize(390, 600)` before `GET /`, right-click empty main space, choose `Add new tile`, read `.editor-body`; shrink 390x600 → 390x400 → 390x220 (simulated keyboard), then click `#service-cancel` | At all three sizes `#service-save` and `#service-cancel` have a positive bounding box fully inside the viewport, and `document.elementFromPoint` at each centre returns the button; `.editor-body` computes `overflow-y: auto` with `scrollHeight > clientHeight`, so only the fields scroll; the 400px and 220px panes report `visualViewport.height` within their size and keep the footer hit-testable; Cancel closes the editor |
| `TestEditorAdaptiveColumns` | `page.SetViewportSize(1440, 1000)`, open the add editor from the empty-space context menu, read `.editor-body` grid tracks, field positions and dialog width; resize with the editor open to 800x900 and 600x900, re-reading the same; close the editor and open `#shortcuts-dialog` via `#shortcuts-help` | At 1440x1000 `#service-editor .editor-body` has 3 grid tracks, Name/URL/Description share a top row with increasing x, the dialog is ~1080px wide (≥1040, ≤1090 and ≤92vw), `.editor-proxy` and `.editor-run` span the body content width, proxy Prefix/Target sit side by side, run Start/Stop/Working directory share one row, there is no horizontal overflow and Save/Cancel are visible and hit-testable; at 800x900 there are 2 tracks, Name and URL share a row with Description below, the dialog is ≤760px and ≤92vw, Prefix/Target and Start/Stop stay side by side with Working directory below, no overflow; at 600x900 there is 1 track, all main fields stack at one left edge with increasing top, the dialog is ≤460px, no overflow; the shortcuts dialog width stays ≤460px (≥400); zero console/page errors or failed requests |

Every test gets a fresh browser context. No test uses a fixed port: the harness
asks the OS for a free loopback port and writes `PORT` into the child
environment. Before each start it also writes `services.json` next to the test
binary with the three deployment services (Router Admin, File Browser, ASCII
Studio), using the stub origins as proxy targets; the empty-state test instead
writes `[]` through `startDoorwardWithSeed`, so the server renders its intro.
`seedService` mirrors that stored shape, including the optional `description`,
`cover`, `accent`, `category`, `favorite`, `startCommand`, `stopCommand` and
`workDir` fields; the health, contrast and editorial-card tests additionally
seed reachable/closed/relative/external and plain/cover tiles as needed.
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

- `e2e_test.go` — the twenty-nine browser tests.
- `harness_test.go` — `TestMain`, binary build, server lifecycle, Playwright
  startup, per-test contexts, cleanup and polling helpers.
- `support_test.go` — assertion polling, header lookup and the concurrency-safe
  output buffer used by the harness.
- `stubs.go` — File Browser and ASCII/Vite stubs plus the WebSocket handshake.

Each test process builds doorward with `go build .` from the repository root, so
the binary under test is always the current working tree, not the checked-in
`doorward.exe`.
