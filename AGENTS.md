# AGENTS.md

Onboarding guide for coding agents. Full docs: `README.md`. Clean-code contract:
`CONTRIBUTING.md`.

## What this is

doorward is a single-binary Go reverse proxy and home portal. It owns one port,
serves an embedded dashboard whose tiles and proxy routes all come from
`services.json`, and forwards each proxy path to a backend that keeps its own
base path. The live deployment serves File Browser on `/filebrowser`, ASCII
Studio on `/ascii/` (bare `/ascii` redirect), Pharloom Map on `/pharloom/`
(bare `/pharloom` redirect) and Hallownest Map on `/hallownest/` (bare
`/hallownest` redirect); a fresh install starts empty. Tiles are edited
through `PUT /api/services` and persisted to `services.json` next to the
executable.

## Golden rules

- Root module is standard library only: no `require`, no new dependencies. `e2e/`
  is a separate Playwright module; never import it from the server.
- Preserve the deployment's public routes and status codes; see the route table
  in `README.md`. The `/ascii` 301 is a `redirect: true` service, not a
  hardcoded handler.
- Forward path and query unchanged and rewrite `Host`; never use `StripPrefix`.
- Never add `WriteTimeout`; keep `ReadHeaderTimeout` and `IdleTimeout` for streams.
- Wrappers must preserve `Unwrap()`, `Hijack`, and `Flush`.
- Validate service lists only in `services.Validate`; never duplicate its rules.
- `services.json` is live runtime data next to the executable, gitignored; never commit or delete it.
- No secrets or machine paths in code; no mutable package globals.
- Dashboard assets must work offline: no CDN or network fetch. Icons load from
  the embedded `/css/icons.css` and local `*.woff2` files.
- Embedded assets require a rebuild. Keep `main.go` to wiring only.

## Layout

```text
doorward/
├── main.go, go.mod, ecosystem.config.js
├── internal/
│   ├── config/config.go        # Config, Load
│   ├── health/{health.go, health_test.go}  # service probes: up/down/unknown
│   ├── proxy/proxy.go          # reverse proxy, Host rewrite, 502
│   ├── services/{service.go, store.go, store_test.go}  # model, store
│   ├── server/{server.go, api.go, health.go, middleware.go, server_test.go}  # routing, proxies, health API
│   └── web/{assets.go, index.html, public/css/{style.css, icons.css, *.woff2}, public/js/{dashboard.js, icons.js}}
├── e2e/                        # separate Go module: Playwright, stubs, harness
├── scripts/{run-spare.ps1, smoke.ps1, e2e.ps1, e2e.sh}
└── .github/workflows/ci.yml
```

## Commands

```bash
gofmt -w .
gofmt -l .        # must print nothing
go vet ./...
go test -count=1 ./...
```

```powershell
go build -o doorward.exe .
.\doorward.exe -version
$env:PORT = "8080"
.\doorward.exe
.\doorward.exe -host 127.0.0.1    # loopback only
```

```bash
go build -o doorward .    # macOS/Linux
PORT=8080 ./doorward
```

```powershell
pwsh -NoProfile -File .\scripts\run-spare.ps1 -Rebuild
pwsh -NoProfile -File .\scripts\smoke.ps1 -Base http://127.0.0.1:8080
pwsh -NoProfile -File .\scripts\e2e.ps1 -NoInstall
```

```bash
cd e2e
go test -tags=e2e -count=1 -v ./...
```

- `go test -count=1 ./...` never runs e2e: nested module plus `e2e` build tag.
- `smoke.ps1` runs 11 read-only checks against a running instance; no proxy
  backends or particular `services.json` are required.
- e2e starts each temporary binary with `-host 127.0.0.1`, so the suite is
  loopback-only and its binaries never request Windows Firewall access.
- Go 1.26+ is required; PowerShell scripts need 7+ (`pwsh`). If `go` is not on
  `PATH`, see the Windows install note in `README.md`.

## Architecture invariants

- One origin, one port; dashboard and proxies share the listener.
- Every proxy comes from a service with `proxy`+`target`; the prefix forwards
  path/query unchanged and `Host` is rewritten to the target.
- `accent` is an optional `#rrggbb` tile tint; empty means the default white
  `#ffffff`. Only `services.Validate` owns that rule, and an invalid value
  rejects the list.
- A normal proxy service registers `<prefix>` and `<prefix>/`. A
  `redirect: true` service registers `GET <prefix>` as a `301` to `<prefix>/`
  (query kept) and `<prefix>/` as the proxy.
- `GET /api/services` returns the live list; `PUT` replaces it fully (1 MiB cap, `400`/`500`, no auth).
- `GET /api/health` is read-only and advisory: one entry per live service in
  list order with `name`, `url`, optional `proxy`, and `status`
  `up`/`down`/`unknown`; `[]` when empty, `application/json` plus
  `Cache-Control: no-store`, `405` for other methods.
- A `proxy`+`target` service is probed at its `target`; any other tile is probed
  only when its URL is absolute `http`/`https`, otherwise the status is
  `unknown`. Each probe is a `GET` with a 2 s timeout, no redirect following and
  no environment HTTP proxy; below `500` is `up`, while `5xx`, dial/TLS/timeout
  or a bad probe URL is `down`. Results never gate routing.
- Reserved first segments: `api`, `css`, `js`.
- `/electricity` → `404`; wrong method → `405`.
- Missing, malformed, `null` or invalid `services.json` starts with an empty
  list; `[]` is valid. There is no built-in fallback.
- Config is only `PORT` (environment) plus the exe-relative `services.json` path;
  the optional `-host` flag (CLI only) narrows the bind address. Proxy targets
  live in the service list.
- Save order: validate, write a temp file, rename over `services.json`, then swap
  the mux and list. Manual edits load only at startup.

## Editing the dashboard

- Template: `internal/web/index.html`. CSS: `internal/web/public/css/style.css`.
  JS: `internal/web/public/js/dashboard.js`. Catalogue:
  `internal/web/public/js/icons.js`.
- All dashboard base rules (body, `h1`, `.grid`, `.btn`, `.icon`, `.name`) live
  in `style.css`; `index.html` has no inline `<style>` block.
- Icons are local: `internal/web/public/css/icons.css` covers the 226 catalogue
  entries and loads `fa-solid-900.woff2` / `fa-brands-400.woff2` from the same
  directory. `index.html` must never regain a CDN `<link>`; the dashboard works
  offline. Class strings stay `fa-solid fa-<name>` / `fa-brands fa-<name>`.
  License: `internal/web/public/css/FONT-AWESOME-LICENSE.txt` (CC BY 4.0 icons,
  SIL OFL 1.1 fonts, MIT code).
- `internal/web/assets.go` embeds `index.html` and `public/` and serves `.woff2`
  as `font/woff2`. Rebuild and restart after asset changes; there is no live
  reload.
- The dashboard is one `.app-shell` grid: `#dashboard-header`,
  `#dashboard-sidebar`, `#nav-backdrop`, `#dashboard-main` and
  `#dashboard-footer`. Keep exactly one `.tile` and one `a.btn` per service, in
  `services.json` order; recent chips are `a.recent-link`, never a `.tile` or
  `.btn`.
- The header holds `#nav-toggle` (mobile only), `#clock`, `#density-toggle` and
  `#edit-toggle`. The rail is static above 900px and an off-canvas drawer at
  900px and below. It opens with `body.is-nav-open`, sets `aria-expanded="true"`
  and unhides `#nav-backdrop`; focus moves to the first `.nav-filter` and Tab is
  trapped inside. Escape, the backdrop, `#nav-close` and any rail selection
  close it and return focus to `#nav-toggle`; a desktop resize clears the open
  state. The shell locks document scrolling and scrolls only the main pane, so
  the page cannot scroll behind the drawer.
- The rail lists `data-filter="all"`, `recent` and `favorite`, then one
  `.nav-category` per unique tile category in first-seen order. The active item
  carries `aria-current="page"`; categories come from the rendered tiles, never
  from a second list.
- Mutation controls are gated by `#edit-toggle` and `body.is-editing`: the
  dashboard opens view-only, `#add-service` starts with `hidden`, and
  `.tile-actions` plus `.tile-handle` appear only in edit mode. `.tile-copy` is
  the deliberate view-mode exception and stays visible. Do not reveal the edit
  controls via hover, focus or touch CSS; add/edit/remove saves reload into
  view-only.
- An empty list renders `#empty-state` inside `#dashboard-main`, hides
  `#dashboard-sidebar` and `#nav-toggle`, and omits `#service-filter`,
  `#filter-status` and `#filter-empty`; the recent strip stays hidden and the
  add tile stays hidden until **Edit**.
- The text filter combines with the active rail filter and matches tile names.
  The status reads `X of N services`, no matches show `#filter-empty`, `/`
  focuses the filter, Escape clears it or blurs it, and starting a reorder
  clears the query and the rail filter.
- Remove confirms in `dialog#confirm-dialog` (Cancel / Remove) with errors in
  `#confirm-status`; do not reintroduce `confirm()` or `alert()`.
- The editor body (`.editor-body`) scrolls independently while `.editor-footer`
  keeps the status and Save/Cancel visible. Mobile/touch CSS pins the open
  dialog to `--doorward-viewport-top` / `--doorward-viewport-height`, set from
  `window.visualViewport`; do not move the actions back into the scrolling body.
- The editor's optional proxy fieldset holds `proxy`, `target` and the
  `redirect` checkbox; each tile carries the flag as `data-redirect`. Editing a
  service must preserve `redirect` (and any out-of-catalogue icon class), and a
  checked redirect without a proxy is rejected.
- The editor's **Accent colour** input is `#service-accent`; a tile carries the
  value as `data-accent` and, when set, an inline `--tile-accent` custom
  property, which tints the icon, hover background, Proxied badge and Copy URL
  hover. The editor preloads white when unset, preserves an existing accent, and
  omits the default from `services.json`; the drag ghost and stale-check
  identity keep the accent.
- The editor's **Category** input is `#service-category` with
  `#category-options`; its **Show in Favourites** checkbox is
  `#service-favorite`. Tiles carry `data-category`/`data-favorite` and render
  `.tile-category`/`.tile-favorite` inside `a.btn`. `services.Validate` alone
  owns the rules: a set category is 1-40 characters with no surrounding
  whitespace, and an empty category or false favourite is omitted on save.
  Editing must preserve both fields.
- Recents use `localStorage["doorward.recent.v1"]` (newest first, max 6,
  `{name,url}`), density uses `localStorage["doorward.density"]`
  (`compact`/`comfortable`) and `body.is-compact`. `?` opens
  `#shortcuts-dialog` and `e` toggles edit mode; both stay out of text fields
  and open dialogs. The clock is a local readout and the footer has no build
  version.
- Services with `proxy` and `target` render
  `<span class="tile-badge">Proxied</span>` inside the tile link; plain tiles do
  not.
- Each tile renders `<span class="tile-health" data-health="unknown" role="img"
  aria-label="Health unknown" title="Health unknown"></span>` outside `a.btn`.
  CSS puts the dot bottom-left: green `up`, red `down`, grey `unknown`.
  `dashboard.js` refreshes `/api/health` on load, every 30 s and when the tab
  becomes visible, matching by `name`+`url`+`proxy`; labels end with `Online`,
  `Offline` and `Health unknown`, and a failed refresh keeps the last dots.
- `icons.js` is a classic global script (`window.DOORWARD_ICON_GROUPS`) loaded
  before `dashboard.js`; it derives `fa-solid fa-<name>` or `fa-brands fa-<name>`
  into the hidden `#service-icon`.
- Preserve out-of-catalogue icon classes when editing; the embedded CSS only
  guarantees the catalogue's 226 glyphs. No modules, bundler, or new dependency.

## Deployment

- PM2 app `doorward` in `ecosystem.config.js` runs `./doorward.exe` in the repo
  root with `PORT=80`.
- `services.json` must contain the File Browser, ASCII Studio, Pharloom Map and
  Hallownest Map entries with `proxy`, `target`, and `redirect: true` on ASCII
  Studio, Pharloom Map and Hallownest Map:
  - File Browser: `proxy: "/filebrowser"`, `target: "http://127.0.0.1:2711"`.
  - ASCII Studio: `proxy: "/ascii"`, `target: "http://127.0.0.1:2710"`,
    `redirect: true`.
  - Pharloom Map: `proxy: "/pharloom"`, `target: "http://127.0.0.1:2715"`,
    `redirect: true`.
  - Hallownest Map: `proxy: "/hallownest"`, `target: "http://127.0.0.1:2716"`,
    `redirect: true`.
  Earlier releases read `FILEBROWSER_URL`/`ASCII_URL`; those variables are
  retired, and the same origins now live in each service's `target`.
- After rebuilding, restart so the process loads the new embedded image:

```powershell
go build -o doorward.exe .
pm2 restart doorward --update-env
pm2 save
```

- A running process keeps the old image in memory until restarted.
- Verify `/`, `/css/icons.css`, `/js/icons.js`, `/api/services`, `/api/health`,
  `/filebrowser/`, `/ascii/`, `/pharloom/` and `/hallownest/`, plus the bare
  `/ascii`, `/pharloom` and `/hallownest` 301s, after the restart.
- Never overwrite or delete live `services.json`. LAN-only: no auth, no TLS.

## Tests

- Test via `server.New`/`httptest` and fake backends; no fixed ports or real backends.
- Every route, API, fallback, proxy-header, or service-list change needs a test.
  `GET`/`PUT /api/services` and every `<proxy>` prefix are routes.
- A `redirect: true` service needs the bare-prefix `301` (query kept), the
  subtree proxy, and a redirect round trip through the API.
- Dashboard markup or behaviour changes need a test: the app-shell IDs and one
  `.tile`/`a.btn` per service, the empty state (hidden rail and hamburger, no
  filter bar), the populated rail/filter and confirmation-dialog hooks, and the
  local `/css/icons.css` link with no CDN reference.
- `accent` needs a round trip and invalid-value coverage in `services.Validate`
  and `LoadFile`, plus a `PUT /api/services` save that persists the colour and
  rejects a bad one with `400`.
- `category` and `favorite` need `LoadFile`/`Validate` coverage (40-rune
  boundary, surrounding whitespace, empty category) and a `PUT /api/services`
  round trip that persists both and rejects an invalid category with `400`.
- Dashboard tests must cover `#service-accent`, `data-accent`/
  `--tile-accent`, the category/favourite hooks, the Proxied badge and
  `.tile-copy`; e2e must cover view-mode Copy URL, an accent edit that keeps
  `redirect`, the desktop rail and mobile drawer, category/favourite/recents,
  density and the `?` shortcuts dialog.
- Health needs probe coverage: target instead of tile URL, absolute URLs as-is,
  relative tiles `unknown`, `<500` as `up`, `5xx`/dial/timeout as `down`, the
  2 s client, and `[]` for an empty list; `GET /api/health` (including `405`)
  and the `.tile-health` markup need tests. e2e `TestTileHealthDots` covers
  up/down/unknown and the Online/Offline labels.
- Keep the raw `101` WebSocket upgrade test passing. Browser-only behaviour
  belongs in `e2e/`; do not duplicate every unit test.

## PR checklist

- [ ] `gofmt -l .` prints nothing.
- [ ] `go vet ./...` passes.
- [ ] `go test -count=1 ./...` passes.
- [ ] `go build -o doorward.exe .` (or `-o doorward`) succeeds.
- [ ] `smoke.ps1` passes 11/11 against a spare instance; no backends required.
- [ ] `e2e.ps1 -NoInstall` (or the tagged e2e command) passes.
- [ ] `README.md` updated when routes, config, commands, defaults, or layout change.

## Commit style

Use `area: imperative summary`, lowercase after the colon, no trailing period.

```text
proxy: preserve the /ascii prefix
routes: keep the query on the bare /ascii redirect
```

Useful areas: `routes`, `proxy`, `config`, `assets`, `services`, `middleware`,
`tests`, `e2e`, `scripts`, `ci`, `docs`.
