# AGENTS.md

Onboarding guide for coding agents. Full docs: `README.md`. Clean-code contract:
`CONTRIBUTING.md`.

## What this is

doorward is a single-binary Go reverse proxy and home portal. It owns one port,
serves an embedded dashboard whose tiles and proxy routes all come from
`services.json`, and forwards each proxy path to a backend that keeps its own
base path. The live deployment serves File Browser on `/filebrowser`, ASCII
Studio on `/ascii/` (bare `/ascii` redirect), Pharloom Map on `/pharloom/`
(bare `/pharloom` redirect), Hallownest Map on `/hallownest/` (bare
`/hallownest` redirect) and Photo Resizer on `/resize/` (bare `/resize`
redirect); a fresh install starts empty. Tiles are edited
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
- Validate service lists only in `services.Validate`; never duplicate its rules
  (including the `startCommand`, `stopCommand` and `workDir` rules).
- `POST /api/services/action` is the only handler that executes commands, and it
  runs only the `startCommand`/`stopCommand` stored on a service from
  `services.json`; never accept a command from the request, and never add
  another shell-executing route.
- `services.json` is live runtime data next to the executable, gitignored; never commit or delete it.
- No secrets or machine paths in code; no mutable package globals. Docs examples
  use generic paths (`C:\Apps\MyService`, `/srv/my-service`), never a real
  machine path from this workspace.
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
│   ├── runner/{runner.go, runner_windows.go, runner_unix.go, runner_test.go, runner_windows_test.go}  # OS-shell start/stop runner, hidden Windows console, 32 KiB cap
│   ├── services/{service.go, store.go, store_test.go}  # model, store
│   ├── server/{server.go, api.go, action.go, health.go, middleware.go, server_test.go}  # routing, proxies, health API, service actions
│   └── web/{assets.go, index.html, public/css/{style.css, icons.css, *.woff2}, public/js/{dashboard.js, icons.js, theme.js}}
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
- `description` is an optional wrapping tile subtitle (1-120 runes, shown with
  `white-space: normal` and `overflow-wrap: anywhere`); only
  `services.Validate` owns the 1-120 rune/no-surrounding-whitespace rule, and
  an empty value omits the field on save. Editing must preserve it. It never
  affects routing or health.
- `startCommand` and `stopCommand` are optional shell commands (each 1-500
  runes with no surrounding whitespace) and `workDir` is an optional absolute
  path with no surrounding whitespace (`filepath.IsAbs`); only
  `services.Validate` owns those rules, an invalid value rejects the list with a
  field-naming message, and empty values omit the fields on save. Editing and
  reordering must preserve all three. They never affect routing or health, and
  they keep working unchanged on entries that omit them.
- The runner executes a command through the OS shell in `workDir`: Windows runs
  `cmd.exe /C <command>`, every other OS `/bin/sh -c <command>`; an empty
  `workDir` means doorward's own working directory. On Windows the child is
  started with `SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}`
  (`CREATE_NO_WINDOW`) in build-tagged `runner_windows.go`, so no console window
  pops up; `runner_unix.go` is a no-op and other systems are unchanged.
  stdout and stderr are
  combined into one buffer capped at 32 KiB (excess is discarded without
  blocking the child). A non-zero exit is a normal `Result` with `ExitCode`;
  only an empty command, a missing/non-directory `workDir`, a shell start
  failure or an unexpected wait error is an error. A timeout returns
  `TimedOut: true` promptly with the output so far and leaves the child
  running; the wait goroutine still reaps it.
- `POST /api/services/action` runs a named service's stored start or stop
  command. Request JSON is `{"name":"...","action":"start"|"stop"}` (4 KiB
  body cap, unknown fields and trailing data rejected, `null` fails as a
  missing name); the first service with that exact name wins. The command is
  never read from the request. Success is `200` `application/json` with
  `Cache-Control: no-store` and exactly the five keys `name`, `action`,
  `output`, `exitCode`, `timedOut`; a non-zero exit is still `200` with that
  `exitCode`, and a command still running at the 10 s timeout is `200` with
  `timedOut: true` (left running). `400` (plain text) for invalid JSON, unknown
  field, trailing data, missing/blank name, bad action or no command
  configured; `404` for an unknown service; `500` `could not run command: ...`
  when the runner cannot start or wait; `405` for other methods. No auth.
- A normal proxy service registers `<prefix>` and `<prefix>/`. A
  `redirect: true` service registers `GET <prefix>` as a `301` to `<prefix>/`
  (query kept) and `<prefix>/` as the proxy.
- `GET /api/services` returns the live list; `PUT` replaces it fully (8 MiB cap, `400`/`500`, no auth).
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
  JS: `internal/web/public/js/dashboard.js` and
  `internal/web/public/js/theme.js`. Catalogue:
  `internal/web/public/js/icons.js`.
- All dashboard base rules (body, `h1`, `.grid`, `.btn`, `.icon`, `.name`) live
  in `style.css`; `index.html` has no inline `<style>` block.
- Icons are local: `internal/web/public/css/icons.css` covers the 226 catalogue
  entries and loads `fa-solid-900.woff2` / `fa-brands-400.woff2` from the same
  directory. `index.html` must never regain a CDN `<link>`; the dashboard works
  offline. Class strings stay `fa-solid fa-<name>` / `fa-brands fa-<name>`.
  License: `internal/web/public/css/FONT-AWESOME-LICENSE.txt` (CC BY 4.0 icons,
  SIL OFL 1.1 fonts, MIT code).
- Themes are token-only: `:root` holds the greyish-dark default palette and
  `:root[data-theme="light"]` the light palette, both defining the same token
  names and each with a matching `color-scheme` (`dark`/`light`). Keep the pinned
  shell values (`--shell-bg` dark `#1e2023`, light `#f2f4f6`). Every colour
  outside those two token blocks must read a custom property or a `var()` /
  `color-mix()` derivative; only `transparent` and `currentColor` literals are
  allowed. Both palettes meet WCAG 2.2 AA (normal text at least 4.5:1, large
  text at least 3:1, UI/focus/status indicators at least 3:1).
- Tile overlay cards are deliberately dark in both themes, so the art, scrim,
  glass/status, run pill, star and overlay-text tokens keep their dark values in
  `:root[data-theme="light"]` too; the light theme still keeps the light shell,
  rail, tools and dialogs. Both token blocks define the same 70 token names
  (parity 70/70). Token families in both blocks:
  `--tile-art-bg`, `--tile-art-glow`, `--tile-border`, `--tile-border-strong`,
  `--tile-shadow`, `--tile-scrim-top`/`-mid`/`-low`/`-bottom`/`-side`,
  `--tile-overlay-text`/`-muted`/`-soft`, `--tile-glass-bg`/`-border`/`-text`,
  `--tile-online-*`, `--tile-offline-*`, `--tile-unknown-*`, `--tile-star`,
  `--tile-run-bg`/`-border`/`-text`, `--tile-ink-on-art` (light `#ffffff`) and
  `--home-card-bg`/`--home-card-glow`. The former `--tile-open-*` tokens are
  removed.
  `--tile-accent-ink` mixes a tile's `--tile-accent` 62% toward `--tile-ink-on-art`
  in both themes (the old `--tile-ink-base` derivation is gone), keeping
  accent-coloured icons, pills, focus rings and run accents readable on the dark
  art in either shell.
- `theme.js` is a classic script that must load in `<head>` before the
  stylesheets so `localStorage["doorward.theme"]` (`light`/`dark`, default
  `dark`) applies `<html data-theme="...">` before first paint; the header's
  `#theme-toggle` is a `.theme-toggle` button with inline sun and moon SVGs
  whose `aria-label`/`title` read `Switch to light theme` / `Switch to dark
  theme`. Storage failures fall back to the dark default for the page.
- `internal/web/assets.go` embeds `index.html` and `public/` and serves `.woff2`
  as `font/woff2`. `Index` registers `coverURL` and `routeLabel`; rebuild and
  restart after asset changes; there is no live reload.
- The dashboard is one `.app-shell` grid: `#dashboard-header`,
  `#dashboard-sidebar`, `#nav-backdrop`, `#dashboard-main` and
  `#dashboard-footer`, at 232px rail / 64px header / 40px footer (main padding
  `24px 30px 26px`). When the rail is hidden (empty list) the shell falls back
  to one column. Keep exactly one `.tile` wrapper with `class="tile"` and one
  `a.btn` per service, in `services.json` order. No `.tile-copy`, `#copy-status`,
  `.tile-host` or Copy URL exists.
- The header holds `#nav-toggle` (mobile only), the 36px accent-gradient
  `.brand-mark` house icon, `Dashboard`, the `.dashboard-subtitle` `Home lab`,
  then `.header-meta` with only `#clock` and `#theme-toggle`. The rail is static
  above 900px and an off-canvas drawer at 900px and below. It opens with
  `body.is-nav-open`, sets `aria-expanded="true"` and unhides `#nav-backdrop`;
  focus moves to the first `.nav-filter` and Tab is trapped inside. Escape, the
  backdrop, `#nav-close` and any rail selection close it and return focus to
  `#nav-toggle`; a desktop resize clears the open state. The shell locks
  document scrolling and scrolls only the main pane, so the page cannot scroll
  behind the drawer.
- The rail lists `.nav-filter` buttons for `data-filter="all"` (`fa-table-columns`)
  and `favorite` (`fa-heart`), then one `.nav-category` per unique tile category
  in first-seen order. Each carries `.nav-left` > `.nav-ico` + `.nav-label` and
  a `.nav-count` pill (`#count-all`, `#count-favorites`, category count);
  category icons reuse the first matching tile's `data-icon-class`, and
  labels/counts come from the rendered tiles, never a second list. The active
  item carries `aria-current="page"` and an accent gradient with a 3px inset
  accent bar. Below the nav, `.rail-foot` pins the `#home-card` Home lab summary
  to the bottom of the rail.
- `#home-card` (`aria-label="Home lab summary"`) is data-driven from all rendered
  tiles, never the active filter: `#home-proxied` counts tiles with a non-empty
  `data-proxy`, `#home-categories` counts distinct categories, `#home-favorites`
  counts `data-favorite="true"`. Its 66px `#home-donut` conic gradient reads
  `--home-up-pct` and `--home-down-end`. Before any successful health refresh the
  donut is neutral (`0%`/`0%`), `#home-online` shows `–`, `#home-status` reads
  `Checking services…`, `#home-detail` `Running health checks.` and the donut
  `aria-label` is `Service health pending`. A first refresh failure before any
  success keeps the neutral donut and sets `Health unavailable`,
  `Health check failed.` and `Service health unavailable` (donut aria-label).
  After a successful refresh the donut sets `--home-up-pct` = `up/total*100%` and
  `--home-down-end` = `(up+down)/total*100%`, `#home-online` = `up/total`, and
  the donut `aria-label` = `up of total services online`. Status/detail: all up
  -> `All systems nominal` and `Every proxied service answered its last health
  check.` when every tile is proxied (otherwise `Every service answered its last
  health check.`); any down -> `Some services need attention` with
  `1 service offline` or `N services offline`, plus ` · N unknown` when
  unknown > 0; none up and none down -> `Health unknown` / `No service answered
  its health check.`; some up, none down and some unknown -> `Health check
  incomplete` / `1 service unknown` or `N services unknown`. Sidebar/home counts
  are refreshed by `updateSidebarCounts()`. The Home lab card is the sole health summary readout; the toolbar carries only
  the search field and status lines.
- Tiles are added, edited, removed and reordered through `#context-menu`. Each
  card is one `a.btn` anchor covering the whole card; its always-present controls
  are the `.tile-run`/`.tile-run-button` Start/Stop pill and the
  `.tile-favorite` star button, and `.tile-handle` appears only in reorder mode.
  There is no separate Open button: the `.tile-bottom` bar holds `.tile-meta` on
  the left and the conditional `.tile-run` on the right, and clicking the meta or
  card surface follows the anchor. The run pill stays visible in every mode
  (hidden only in `.tile-ghost` and via its own `[hidden]`). The
  star lives in `.tile-top` and sets `pointer-events: auto` inside the otherwise
  click-through `.tile-top`; `body.is-reorder-mode` hides `.tile-top` (category
  pill, health pill and star) so the handles own the top corners while the
  title, description and bottom action bar stay visible. The drag ghost strips
  the tile's `data-*` attributes, hides `.tile-handle` and `.tile-run`, and
  keeps the card art, `.tile-info` title/description and the `.tile-bottom`
  action bar; `.tile-top` stays hidden because the ghost is created in reorder
  mode. Add/edit/remove saves reload the page; reordering saves in place.
- `#context-menu` (after the dialogs, `role="menu"`,
  `aria-label="Dashboard actions"`, `hidden`) holds four `.context-menu-item`
  buttons with `role="menuitem"` and `data-context-action`: `add`
  (`Add new tile`), `reorder` (`Reorder tiles` always), `edit` (`Edit tile`,
  hidden by default) and `remove` (`Remove tile`,
  `context-menu-item-danger`, hidden by default). CSS makes it
  `position: fixed; z-index: 1200; min-width: 196px` with
  `--panel`/`--line-strong`/`--shadow-strong` and token-only item styles (hover
  and focus `--surface-hover`/`--text-strong`, `2px solid var(--accent)` focus
  outline, danger item `--danger` with `--danger-bg`/`--on-danger` hover); coarse
  pointers give items `min-height: 44px`.
- `dashboard.js` binds `contextmenu` on `#dashboard-main` and ignores it while
  any dialog is open or a drag is active. Right-clicking inside a `.tile` calls
  `preventDefault()` and opens the tile menu (`aria-label="Tile actions"`):
  `Edit tile` and `Remove tile` visible, `Add new tile` and `Reorder tiles`
  hidden. Right-clicking empty main space calls `preventDefault()` and opens the
  dashboard menu: `Add new tile` visible, `Edit tile`/`Remove tile` hidden, and
  `Reorder tiles` visible only when the grid has at least one `.tile` and
  reorder mode is not active; while reorder mode is active the empty-space menu
  shows only `Add new tile` (with zero tiles only `Add new tile` is visible too).
  The reorder item is always labelled `Reorder tiles` (no dynamic `Done
  reordering` label). Right-clicks on interactive elements (`input,
  textarea, select, [contenteditable='true'], a, button`) keep the native menu.
  Opening the menu measures and clamps it 8px inside the viewport and focuses
  the first visible enabled item. Menu actions close the menu and call
  `openEditor("add", null, activeFilter.type === "category" ? activeFilter.value
  : "")` (category prefill), `setReorderMode(true)` (enter reorder mode),
  `beginEdit(tile)` or `openConfirmDialog(tile)`. ArrowUp/ArrowDown cycle visible enabled items,
  Home/End jump to first/last, Escape closes and restores the previously focused
  element, Tab closes; an outside `pointerdown`, main scroll, window resize or
  window blur closes the menu.
- Reorder mode is `body.is-reorder-mode`. `.tile-handle` is hidden by default
  (opacity 0/visibility hidden) and shown only by the body class;
  `body.is-reorder-mode .tile-top` hides the top overlay while the title,
  description and bottom action bar stay visible. A fixed bottom-right accent
  button
  `<button type="button" class="reorder-done" id="reorder-done"
  aria-label="Done reordering" hidden>Done</button>` follows `#context-menu` in
  the markup; `setReorderMode(on)` toggles the body class and `reorderDone.hidden
  = !on`, so it is visible only in reorder mode. Its CSS is `position: fixed;
  right: 30px; bottom: 56px; z-index: 1150; min-height: 42px; padding: 0 20px;`
  with `--accent`/`--on-accent`, `--shadow-strong`, `--accent-strong` hover and
  active, `2px solid var(--accent)` focus outline, and `:disabled` opacity 0.55
  with `not-allowed` cursor; it moves to right 18px/bottom 58px at ≤900px,
  right 16px/bottom `calc(70px + env(safe-area-inset-bottom))` at ≤640px, and
  coarse pointers give it `min-height: 44px; padding: 0 22px` with phones at
  bottom `calc(74px + env(safe-area-inset-bottom))` (plus the `hidden` rule
  `display: none`). Entering reorder mode (empty-space **Reorder tiles**) writes
  the hint `Drag a tile handle to reorder, or focus a handle and use the arrow
  keys.` to `#reorder-status` and focuses the first `.tile-handle` on the next
  frame. Non-error `.reorder-status` text is visible only under reorder mode
  (`body:not(.is-reorder-mode) .reorder-status:not([data-tone="error"]) {
  display: none; }`) while error tones stay visible. Handle pointerdown/keydown
  are gated on `state.reorderMode` and not `state.busy`: dragging follows the
  pointer with a `.tile-ghost`, clears the service filter before the move,
  appends at the grid end, rolls back on cancel and persists through the GET/PUT
  identity check on drop; keyboard arrows clear the filter, move one tile and
  persist on keyup. Saving stays in reorder mode with `Order saved.` and the
  Done button remains visible (it is disabled while `state.busy`; its click is
  guarded by `!state.busy && state.reorderMode`). Exit reorder mode by clicking
  `#reorder-done` (**Done**) or pressing Escape (when no menu, dialog,
  drawer/filter interaction, active drag or editable target applies); both clear
  `#reorder-status` and hide the button. When leaving, if focus was on the Done
  button or a tile handle, focus moves to the first tile `a.btn` (or the grid)
  with `preventScroll: true`. Hover, focus or touch never reveals the handle;
  only `body.is-reorder-mode` does. The drag ghost fills the copied tile's width
  and height (its `> .btn` gets `height: 100%`), strips the tile's `data-*`
  attributes, hides `.tile-handle` and `.tile-run`, keeps the card art,
  `.tile-info` and `.tile-bottom`, and keeps `.tile-top` hidden via reorder
  mode.
- The tools block `.dashboard-tools` renders only when the list is non-empty:
  `.topline` holds only the 390px 44px `.filter-field` (search icon,
  `#service-filter`, `kbd /`). Below sit `#filter-empty`, the visually hidden
  `#reorder-hint`, `#reorder-status` and `#run-status`. `applyFilter()` matches
  tile names, toggles tile `hidden` for the active rail filter
  (All/Favourites/category) plus text terms, and shows `#filter-empty` when a
  filtered view has no matches (no status-count chip exists). `/` focuses the
  filter, Escape clears the query or blurs the field, and starting a reorder
  clears both the query and the rail filter.
- An empty list renders `#empty-state` inside `#dashboard-main` with
  `#empty-title` `No services yet` and the copy `Right-click anywhere on the
  dashboard to add your first service.`; it hides `#dashboard-sidebar`
  (including the Home lab card) and `#nav-toggle`, omits the tools block
  (`#service-filter`, `#filter-empty`, `#reorder-hint`, `#reorder-status` and
  `#run-status`), and hides `#reorder-done`. Right-clicking the empty main space
  opens `#context-menu` with only `Add new tile` visible (no `Reorder tiles`,
  `Edit tile` or `Remove tile`), which opens the add editor with an empty
  category.
- Remove confirms in `dialog#confirm-dialog` (Cancel / Remove) with errors in
  `#confirm-status`; do not reintroduce `confirm()` or `alert()`.
- The editor body (`.editor-body`) scrolls independently while `.editor-footer`
  keeps the status and Save/Cancel visible. Mobile/touch CSS pins the open
  dialog to `--doorward-viewport-top` / `--doorward-viewport-height`, set from
  `window.visualViewport`; do not move the actions back into the scrolling body.
- The Add/Edit service dialog (`#service-editor`) uses an adaptive 1/2/3-column
  layout by viewport width, and only `#service-editor` adapts. At the base
  viewport (`< 700px`, including phones) the dialog stays `width: min(460px,
  92vw)` with `.editor-body` as a 1-column CSS grid (`display: grid;
  grid-template-columns: minmax(0, 1fr); align-content: start; gap: 14px;`).
  `@media (min-width: 700px)` widens the dialog to `min(760px, 92vw)` and sets
  `#service-editor .editor-body` and `.editor-fieldset-fields` to
  `repeat(2, minmax(0, 1fr))`. `@media (min-width: 1100px)` widens the dialog to
  `min(1080px, 92vw)` with `repeat(3, minmax(0, 1fr))` for
  `#service-editor .editor-body` and
  `#service-editor .editor-run .editor-fieldset-fields`. `.editor-title`,
  `.editor-proxy` and `.editor-run` span every editor column (`grid-column: 1 /
  -1`). Each fieldset keeps `display: flex; flex-direction: column;` and wraps
  its `.editor-field` blocks in `<div class="editor-fieldset-fields">` (the
  proxy fieldset's Prefix + Target sit side by side from 700px; the run
  fieldset's Start/Stop/Working directory are two columns with Working directory
  on the next row at 700px and all three in one row at 1100px); the legend, the
  redirect `.editor-check` and the hints stay outside that wrapper. Only
  `#service-editor` adapts: `dialog.confirm-dialog` stays `min(420px, 92vw)` and
  `dialog.shortcuts-dialog` stays `min(460px, 92vw)`, both single column. The
  mobile/touch visual-viewport pinning and independent `.editor-body` scroll
  above are unchanged.
- The editor's optional proxy fieldset holds `proxy`, `target` and the
  `redirect` checkbox; each tile carries the flag as `data-redirect`. Editing a
  service must preserve `redirect` (and any out-of-catalogue icon class), and a
  checked redirect without a proxy is rejected.
- The editor's **Accent colour** input is `#service-accent`; a tile carries the
  value as `data-accent` and, when set, an inline `--tile-accent` custom
  property. It tints the title icon tile, the plain tile's generated `.tile-art`
  gradient/glow/watermark, the category pill dot, the bottom accent hairline,
  the run pill's accent state and hover/focus accents. `--tile-accent-ink` mixes
  `--tile-accent` 62% toward `--tile-ink-on-art` in both themes so accent icons,
  pills and focus rings stay readable. The editor preloads white when unset,
  preserves an existing accent, and omits the default from `services.json`; the
  drag ghost and stale-check identity keep the accent.
- The editor's **Category** input is `#service-category` with
  `#category-options`; the editor exposes no favourite control. Tiles carry
  `data-category`/`data-favorite` and render `.tile-category` (top-left glass
  pill, uppercase with accent dot) and the `.tile-favorite` star button inside
  `.tile-top`, outside `a.btn` and outside `.tile-meta`. `services.Validate`
  alone owns the rules: a set category is 1-40 characters with no surrounding
  whitespace, and an empty category or false favourite is omitted on save.
  Editing preserves the stored favourite (`state.favorite`, copied from the
  tile/loaded service; add mode defaults false) through
  `readFields`/`toPayload`, so opening an edit from the tile context menu
  (`Edit tile`) and saving never drops `favorite: true`; only the star toggle
  changes it. Choosing **Add new tile** from the empty-space context
  menu while a category rail tab is active prefills `#service-category` with
  that category; All and Favourites views open empty (a text query alone adds no
  category prefill), closing or resetting the editor clears `#service-category`,
  and editing preserves the stored category.
- The editor's **Description** input is `#service-description`. A non-empty
  description (up to 120 runes) renders as a left-aligned `.tile-description`
  inside `.tile-info` under the tile title (max `52ch`, `white-space: normal`,
  `overflow-wrap: anywhere`) over the scrim instead of ellipsizing, and is
  omitted when empty. Plain cards place the title icon in a 44px accent-tinted
  dark `.tile-icon` tile (17px `.icon`) inline before the name, and the plain
  card's generated `.tile-art` watermark carries the same service icon oversized
  at low opacity.
- Cards are fixed 2:1 (width:height) and top-aligned: `.grid` is
  `repeat(auto-fill, minmax(min(100%, 430px), 1fr))` with `gap: 20px`,
  `grid-auto-rows: auto`, `align-content: start` and `flex: 0 0 auto` (the grid
  is top-aligned and not stretched to the pane). `auto-fill` keeps the normal
  two-column card width and ratio (e.g. 564×282 at 1440px) when a category,
  favourite or text filter leaves only one or two cards. `.tile` is a flex
  wrapper with `min-height: 0`; `a.btn` fills the cell with `aspect-ratio: 2 /
  1`, `min-height: 0`, radius `23px`, a 1px `--tile-border` and a dark
  `.btn::before` scrim over the art. The bottom-left `.tile-info` reserves `0
  24px 66px` for the bottom action bar. `.tile-top` sits at `top: 17px;
  left/right: 20px`; `.tile-bottom` sits at `left/right: 24px; bottom: 18px`.
  The drag ghost fills the copied tile's inline width and height (its `> .btn`
  gets `height: 100%`), keeping the source card's exact footprint while moving.
  Cards stay 2:1 at every breakpoint: at 640px and below the grid is
  single-column and cards keep `aspect-ratio: 2 / 1` with `min-height: 0`,
  tightening internals to a 36px icon, 22px name, 0.75rem description clamped
  to 2 lines (full text in its `title`), 24px pills (health pill and star
  button), `60px` bottom clearance, bottom actions at 14px sides / 12px bottom,
  and `.tile-checked`/`.tile-meta-sep` hidden with the header brand mark and
  subtitle. A final `(max-width: 640px) and (pointer: coarse)` override keeps
  44px run-pill targets while restoring the phone padding/top/bottom geometry;
  coarse pointers otherwise enlarge the controls (44px run pill, 44px handles,
  8px insets) and reserve `74px` bottom clearance. At `max-width:
  360px` tiny phones hide the description and route, right-align the bottom
  bar, cap the category pill at `84px` and use `58px` bottom clearance. Touch
  devices get no stuck hover lift.
- The editor's **Cover image** control is `#service-cover` (hidden value),
  `#service-cover-file`, `#service-cover-preview` with
  `#service-cover-preview-image`, `#service-cover-pick` and
  `#service-cover-remove`. `cover` is an optional canonical base64
  `data:image/(png|jpeg|webp|gif);base64,...` data URL capped at 300 KiB
  (307200 characters), and only `services.Validate` owns the rule. With a cover,
  `a.btn` gets `has-cover` and renders `.tile-cover img` full-bleed (absolute
  inset 0, `object-fit: cover`, `object-position: center 38%`) behind the scrim
  and overlays; tiles without one keep exact `class="btn"` and render the
  generated `.tile-art` fallback (no `.tile-cover`, no second `.icon` element).
  The picker center-crops to 2:1, draws 800×400 and encodes WebP 0.82 (JPEG
  fallback, 0.60 retry) and rejects files over the cap. Saving an empty cover
  omits the field; editing preserves an existing cover.
- `?` opens `#shortcuts-dialog` and `/` focuses `#service-filter`; Escape
  closes the dialog, drawer, filter or context menu, and exits reorder mode when
  no menu, dialog, drawer/filter interaction, active drag or editable target
  applies; the arrow keys move the focused tile while reordering. There is no
  `e` shortcut. The shortcuts dialog lists exactly `/` Focus the service filter,
  `?` Open this shortcuts dialog, `Esc` Close the dialog, drawer, filter or
  menus, and `Arrow keys` Move the focused tile while reordering. The clock is
  a local readout and the footer has no build version.
- Route and check meta live in `.tile-bottom` > `.tile-meta`: `.tile-route`
  shows a link icon and the template helper `routeLabel .URL .Proxy` — the tile
  URL when it starts with `/`, otherwise the `proxy` prefix when set, otherwise
  the literal `External link`. Tiles never render an absolute external host or a
  `.tile-host`/`.tile-copy` line. `.tile-checked` shows a clock icon and
  `.tile-checked-text` (`Checking…` until matched, then `Checked just now`).
  `.tile-bottom` holds only `.tile-meta` (route + checked time, `flex: 1 1 auto;
  margin-right: auto`) on the left and the conditional `.tile-run` pill on the
  right; there is no `.tile-open` or separate Open button. `.tile-top` and
  `.tile-bottom` are overlays outside `a.btn` with `pointer-events: none`, so
  clicks on the meta/overlay pass through to the full-card anchor; `.tile-run`
  (and the star in `.tile-top`) re-enable `pointer-events: auto`.
- Hover polish is fine-pointer-only (`@media (hover: hover) and (pointer:
  fine)`): a hovered tile (not `.tile-ghost`) lifts `translateY(-3px)`, its
  `> .btn` gets an accent border (`color-mix(in srgb, var(--tile-accent) 65%,
  var(--tile-border-strong))`) and an accent-coloured ambient glow `box-shadow`
  — `0 0 0 1px color-mix(... --tile-accent 60%, transparent)`, `0 0 20px
  color-mix(... 40%, transparent)`, `0 0 56px color-mix(... 26%, transparent)`,
  `inset 0 0 32px color-mix(... 14%, transparent)` and `inset 0 1px 0
  var(--highlight)` — with no `--shadow-strong`/`--shadow-color` on hover, so
  each tile's `--tile-accent` (or default `--accent`) drives a different glow.
  The base `--tile-shadow` remains when not hovered and `.tile-ghost` keeps its
  normal shadow; cover images scale 1.03 and `.tile-art i` rotates/scales on
  hover. Run pill hover: `.tile-run-button:hover` keeps the accent tint, while
  `.tile-run-button[data-action="stop"]:not(:disabled):hover` sets `color:
  var(--on-danger)`, `background-color: var(--danger-bg)` and `border-color:
  var(--danger-bg)` (Start keeps the accent hover; disabled and touch/no-hover
  devices never match). Touch media resets tile hover transforms.
- Each tile renders a `.tile-health` glass status pill followed by a
  `.tile-favorite` star button inside `.tile-top` > `.tile-status` (outside
  `a.btn`). The star is always present: `<button type="button"
  class="tile-favorite" data-action="favorite" aria-pressed="true|false"
  aria-label="Add <name> to favourites" or "Remove <name> from favourites"
  title="Add to favourites" or "Remove from favourites">` with an inline star
  SVG (outline by default, filled via `fill: currentColor` only under
  `[aria-pressed="true"]`). CSS makes it a 28px glass circle (24px on phone
  layouts) with the same glass background/border as the health pill,
  `pointer-events: auto`, unpressed `--tile-overlay-soft`, pressed
  `--tile-star` with accent border mix, a star-tinted fine-pointer hover,
  `2px solid var(--tile-accent-ink)` focus outline and dimmed `wait` disabled
  state. The star is a view-mode button: `toggleFavorite` guards
  `state.favoriteBusy`/`state.busy`, disables the button while the request is
  in flight, GETs `/api/services`, matches the tile with
  `findServiceIndex(services, serviceFromTile(tile))` (throwing the stale
  message when absent), flips `favorite`, PUTs the list, then
  `applyFavoriteState(tile, next)` updates `data-favorite`, `aria-pressed`,
  `aria-label` and `title`. Success also calls `updateSidebarCounts()` (so
  `#count-favorites` and `#home-favorites` update) and `applyFilter()` (removing
  a favourite while the **Favourites** tab is active hides the tile and shows
  `#filter-empty` when nothing matches), and writes `Added <name> to
  favourites.` / `Removed <name> from favourites.` to `#run-status`; errors use
  the error tone. The grid click delegate handles `data-action="favorite"`
  unconditionally, and clicks do not navigate because the star sits outside
  `a.btn`. In `.tile-ghost` the star stays hidden with `.tile-top` (the ghost
  strips `data-favorite`), and `body.is-reorder-mode` hides `.tile-top` while
  reordering.
- Each tile also renders a `.tile-health` glass status pill inside `.tile-top` >
  `.tile-status` (outside `a.btn`) carrying a dot and
  `.tile-health-label`. The server renders `data-health="unknown"` with
  `aria-label="Health unknown"`, `title="Health unknown"` and visible `Unknown`.
  `setTileHealth` sets `data-health`, `aria-label` `<name>: Online|Offline|
  Health unknown`, `title` `Online`/`Offline`/`Health unknown`, and the visible
  label `Online`/`Offline`/`Unknown`; CSS colours the pill by `[data-health]`
  (online/offline/unknown token pairs). `dashboard.js` refreshes `/api/health`
  on load, every 30 s and when the tab becomes visible, matching by
  `name`+`url`+`proxy`; a successful match also sets `.tile-checked-text` to
  `Checked just now` and updates the Home lab card (donut, `#home-online`,
  status and detail), while a failed refresh keeps the last pills and summary
  (or shows the first-failure neutral state above). The Home lab card's
  **Proxied services** row (`#home-proxied`) counts tiles with a non-empty
  `data-proxy`; proxy routing and probing are unchanged.
- Tiles with `startCommand`/`stopCommand` render one `.tile-run` in the bottom
  bar holding a single `.tile-run-button` pill (36px high desktop, 44px coarse)
  only when at least one command is set. The button ships both inline icons
  (`.tile-run-icon-start`, `.tile-run-icon-stop`) and a `.tile-run-label`
  (`Start`/`Stop`); the server renders `data-action="start"` with
  `aria-label="Start <name>"`/`title="Start"` and label `Start` when
  `startCommand` is set, otherwise `data-action="stop"` with
  `aria-label="Stop <name>"`/`title="Stop"` and label `Stop`. Tiles carry
  `data-start-command`, `data-stop-command` and `data-workdir`; the drag ghost
  strips all three and hides `.tile-run`. The pill is visible in every mode
  (including reorder mode); plain tiles render no pill.
- `applyRunState(tile, running)` in `dashboard.js` keeps the toggle in step
  with health: `up` calls it with `true` (Stop), `down` with `false` (Start),
  and `unknown` leaves the state alone. It sets or clears the button's `hidden`
  based on whether the command for that state is configured (`stopCommand`
  when running, `startCommand` when not), and updates `data-action`,
  `aria-label`, `title` and `.tile-run-label` (`Stop`/`Start`). CSS hides
  `.tile-run-icon-stop` and shows it only under
  `.tile-run-button[data-action="stop"]`, hiding the start icon there;
  `.tile-run-button[hidden] { display: none; }` keeps the hidden state.
- `#run-status` is the visible status readout in `.dashboard-tools` (rendered
  only when the list is non-empty), `role="status" aria-live="polite"`, styled
  by `.run-status` (`font-size: 0.78rem`, `overflow-wrap: anywhere`,
  `[data-tone="error"]` red, `:empty` hidden). It reports run-command results
  and star-toggle results (`Added <name> to favourites.` / `Removed <name> from
  favourites.`, with errors in the error tone). It stays visible in every mode
  and is not mode-gated (unlike `.reorder-status`, whose non-error text only
  shows under `body.is-reorder-mode`).
- Clicking the run button POSTs `{"name": tile.dataset.name, "action": action}`
  to `/api/services/action` with the button's current `data-action`, disables
  the tile's `.tile-run-button` while the request is in flight, and writes
  `Starting <name>…` / `Stopping <name>…`, then `Started <name>.` /
  `Stopped <name>.`, `Started <name> (command still running).` /
  `Stopped <name> (command still running).` when `timedOut`, `Start failed (exit
  N): snippet` / `Stop failed (exit N): snippet` (`.` when output is empty; the
  snippet collapses whitespace and is cut at 160 characters with `…`) on a
  non-zero `exitCode`, or the API's plain-text error on a failed request. After
  a successful start or stop it flips the button optimistically with
  `applyRunState` (a timed-out start counts as running), and it always
  refreshes `/api/health` in `finally`, so the health pills, summary and toggle
  update even after a failure.
- The editor's `.editor-run` fieldset (same layout rules as `.editor-proxy`)
  holds `#service-start-command`, `#service-stop-command` and
  `#service-workdir` (`name` attributes `startCommand`, `stopCommand`,
  `workDir`). The editor trims all three, enforces the 500-character limit and
  an absolute-looking `workDir` before saving, and omits empty fields from the
  payload. `serviceFromTile`/`sameService` carry all three so editing and
  reordering preserve them, `openEditor`/`beginEdit` preload them and the add
  flow resets them. The legend is `Optional start/stop commands`.
- `icons.js` is a classic global script (`window.DOORWARD_ICON_GROUPS`) loaded
  before `dashboard.js`; it derives `fa-solid fa-<name>` or `fa-brands fa-<name>`
  into the hidden `#service-icon`.
- Preserve out-of-catalogue icon classes when editing; the embedded CSS only
  guarantees the catalogue's 226 glyphs. No modules, bundler, or new dependency.

## Deployment

- PM2 app `doorward` in `ecosystem.config.js` runs `./doorward.exe` in the repo
  root with `PORT=80`.
- `services.json` must contain the File Browser, ASCII Studio, Pharloom Map,
  Hallownest Map and Photo Resizer entries with `proxy`, `target`, and
  `redirect: true` on ASCII Studio, Pharloom Map, Hallownest Map and Photo
  Resizer:
  - File Browser: `proxy: "/filebrowser"`, `target: "http://127.0.0.1:2711"`.
  - ASCII Studio: `proxy: "/ascii"`, `target: "http://127.0.0.1:2710"`,
    `redirect: true`.
  - Pharloom Map: `proxy: "/pharloom"`, `target: "http://127.0.0.1:2715"`,
    `redirect: true`.
  - Hallownest Map: `proxy: "/hallownest"`, `target: "http://127.0.0.1:2716"`,
    `redirect: true`.
  - Photo Resizer: `proxy: "/resize"`, `target: "http://127.0.0.1:2717"`,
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
  `/filebrowser/`, `/ascii/`, `/pharloom/`, `/hallownest/` and `/resize/`, plus
  the bare `/ascii`, `/pharloom`, `/hallownest` and `/resize` 301s, after the
  restart.
- Never overwrite or delete live `services.json`. LAN-only: no auth, no TLS.

## Tests

- Test via `server.New`/`httptest` and fake backends; no fixed ports or real backends.
- Every route, API, fallback, proxy-header, or service-list change needs a test.
  `GET`/`PUT /api/services` and every `<proxy>` prefix are routes.
- A `redirect: true` service needs the bare-prefix `301` (query kept), the
  subtree proxy, and a redirect round trip through the API.
- Dashboard markup or behaviour changes need a test: the app-shell IDs, header
  brand mark + `Home lab` subtitle + `.header-meta` with only `#clock` and
  `#theme-toggle`, the rail nav shape/icons/counts (All services and Favourites
  only) and pinned `#home-card` Home lab summary, one `.tile`/`a.btn` per
  service, the tools block with only `#service-filter`, `#filter-empty`,
  `#reorder-hint`, `#reorder-status` and `#run-status`, the
  `.tile-top`/`.tile-bottom` overlays (`.tile-bottom` holds `.tile-meta` and the
  conditional `.tile-run` only), the `.tile-art` fallback, the single labelled
  run pill, the always-rendered `.tile-favorite` star button (`data-action="favorite"`, `aria-pressed`, labels/title, inline SVG)
  and its view-mode toggle, `#context-menu` (`role="menu"`, four
  `.context-menu-item` items with `data-context-action` add/reorder/edit/remove,
  danger class on remove; reorder item always labelled `Reorder tiles`, no
  dynamic `Done reordering` label), `#reorder-done` immediately after the menu
  (`class="reorder-done"`, `aria-label="Done reordering"`, text `Done`, hidden),
  the empty-state copy and hidden rail/hamburger/nav toggle with no tools, the
  populated rail/filter and confirmation-dialog hooks, the local
  `/css/icons.css` link with no CDN reference, and the absence of
  `.tile-badge`/`Proxied` card tags, `#service-favorite`/"Show in Favourites",
  `#recent-strip`/`.recent-link`/Recent nav, edit/density controls, add-tile and
  tile-action hooks, and top toolbar chips. Cover `routeLabel` too: a
  root-relative URL as-is, the proxy prefix fallback for non-relative URLs, and
  `External link` otherwise; no absolute host is rendered.
- `accent` needs a round trip and invalid-value coverage in `services.Validate`
  and `LoadFile`, plus a `PUT /api/services` save that persists the colour and
  rejects a bad one with `400`. Dashboard tests cover `#service-accent`,
  `data-accent`, `--tile-accent` and `--tile-accent-ink` mixing toward
  `--tile-ink-on-art` in both themes, the `.tile-art` watermark, the `.tile-icon`
  tile and the always-present `.tile-favorite` star button in `.tile-top`.
- `category` and `favorite` need `LoadFile`/`Validate` coverage (40-rune
  boundary, surrounding whitespace, empty category) and a `PUT /api/services`
  round trip that persists both and rejects an invalid category with `400`; the
  dashboard renders `.tile-category` and the `.tile-favorite` star button in
  `.tile-top` outside `a.btn`, while `.tile-meta` holds only the route and
  checked lines. The editor exposes no favourite checkbox; editing
  preserves a stored favourite (`favorite: true` stays in the PUT payload, add
  mode defaults false), and the star's view-mode toggle GETs `/api/services`,
  PUTs the flipped list, updates `data-favorite`/labels/counts, hides the tile
  under the Favourites filter when unstarred, and reports
  `Added <name> to favourites.` / `Removed <name> from favourites.` to
  `#run-status`. e2e `TestCategoryFavoriteStars` opens the editor via the tile
  context menu (`Edit tile`) and checks the star toggle/counts/removal/edit
  preservation, the context-menu `Add new tile` category prefill (a category
  tab prefills `#service-category`; All/Favourites/text-only views open empty;
  close/reset clears it; editing preserves the stored category) and a
  category-filtered tile keeping its normal width and 2:1 ratio.
- `description` needs `services.Validate`/`LoadFile` coverage (empty accepted,
  120-rune boundary, surrounding whitespace and 121 runes rejected with a
  field-naming error), a `PUT /api/services` round trip that persists it, and
  dashboard coverage for `#service-description`, the left-aligned
  `.tile-description` inside `.tile-info` (`white-space: normal`,
  `overflow-wrap: anywhere`, max `52ch`, no `.tile-host`), and the editorial card
  CSS (`aspect-ratio: 2 / 1`, `min-height: 0`, `0 24px 66px` info padding, phone
  still 2:1 with `0 18px 60px` info padding and a 2-line clamped 0.75rem
  description, tiny-phone 360px rules, no old 52px cover footer).
- `cover` needs `services.Validate`/`LoadFile` acceptance and rejection coverage
  (types, canonical base64, 300 KiB cap), a `PUT /api/services` save that
  persists a cover and rejects a bad one with `400`, and dashboard coverage for
  `a.btn.has-cover`, the full-bleed `.tile-cover img` (`inset: 0`,
  `object-fit: cover`), `.tile-info`, the editor hooks and their CSS rules, plus
  the plain-tile `.tile-art` fallback with exact `class="btn"` and no second
  `.icon` element.
- The adaptive service editor needs static CSS and markup coverage: `.editor-body`
  is a grid with `minmax(0, 1fr)` columns, `align-content: start`, `gap: 14px`
  and `overflow-y: auto`; `.editor-fieldset-fields` is a grid with
  `minmax(0, 1fr)` columns and `gap: 12px`; the
  `#service-editor .editor-title, .editor-proxy, .editor-run` rule carries
  `grid-column: 1 / -1`; the `@media (min-width: 700px)` block sets
  `#service-editor` to `min(760px, 92vw)` and `repeat(2, minmax(0, 1fr))` for
  `.editor-body` and `.editor-fieldset-fields`; the
  `@media (min-width: 1100px)` block sets `min(1080px, 92vw)` and
  `repeat(3, minmax(0, 1fr))` for `.editor-body` and
  `.editor-run .editor-fieldset-fields`; the adaptive blocks contain no bare
  `.editor {` rule; `.confirm-dialog` stays `min(420px, 92vw)` and
  `.shortcuts-dialog` stays `min(460px, 92vw)`; `.editor-run` stays
  `display: flex; flex-direction: column;`; the `#service-editor` markup has
  exactly two `class="editor-fieldset-fields"` wrappers with 2 `.editor-field`
  blocks in the proxy wrapper and 3 in the run wrapper, and `#service-redirect`
  plus the proxy hints appear after the proxy wrapper (not inside it). e2e
  `TestEditorAdaptiveColumns` covers 3 columns at 1440x1000 (dialog width
  ~1080px, Name/URL/Description on one row, fieldsets spanning the body width,
  proxy Prefix/Target side by side, run Start/Stop/Working directory on one
  row), 2 columns at 800x900 (dialog width ≤760px, Description on the next row,
  run Start/Stop side by side with Working directory below), 1 column at
  600x900 (dialog width ≤460px, all main fields stacked), no horizontal
  overflow, Save/Cancel visible and hit-testable, and the shortcuts dialog
  width unchanged.
- Static CSS tests cover the editorial layout: grid
  `repeat(auto-fill, minmax(min(100%, 430px), 1fr))`, `grid-auto-rows: auto`,
  20px gap, `align-content: start`, `flex: 0 0 auto`, 2:1 cards
  (`aspect-ratio: 2 / 1`, `min-height: 0`), 23px radius, the full-bleed
  art/cover and scrim, `.tile-icon`, `.tile-top`/`.tile-bottom` overlays, the
  health pill and `.tile-favorite` star button rules (28px desktop, 24px phone,
  `pointer-events: auto`, pressed `--tile-star` fill/border, hover,
  `focus-visible` outline and disabled state), `.tile-run-label`,
  `.tile-bottom` layout (`.tile-meta` `flex: 1 1 auto; margin-right: auto`, run
  pill right-aligned, no `.tile-open`/`--tile-open-*` rules or tokens), Stop
  hover rule inside the fine-pointer hover media (`[data-action="stop"]:not(
  :disabled):hover` color `--on-danger`, background/border `--danger-bg`; Start
  keeps the accent hover), ambient tile hover glow (accent border and
  `box-shadow` using `var(--tile-accent)` rings/glow/inset glow with no
  `--shadow-strong`/`--shadow-color`; base `--tile-shadow` intact), `.tile-handle` hidden by default and revealed only by
  `body.is-reorder-mode .tile-handle`, `body.is-reorder-mode .tile-top` hidden,
  `body:not(.is-reorder-mode) .reorder-status:not([data-tone="error"])` hidden,
  context-menu rules (`position: fixed`, `min-width: 196px`,
  `.context-menu-item` hover/focus/outline and danger accents, coarse 44px
  items), `.reorder-done` rules (`position: fixed; right: 30px; bottom: 56px;
  z-index: 1150`, accent/`--on-accent`, min-height 42px, padding 0 20px,
  `--accent-strong` hover/active, focus-visible outline, disabled opacity 0.55,
  `[hidden] { display: none; }`, ≤900 right 18px/bottom 58px, ≤640 right
  16px/bottom `calc(70px + env(safe-area-inset-bottom))`, coarse min-height
  44px/padding 0 22px, phone+coarse bottom `calc(74px + env(safe-area-inset-bottom))`),
  no `Done reordering` text in the HTML/CSS (only the button's `aria-label`),
  ≤640px single-column still `aspect-ratio: 2 / 1`/`min-height: 0` with
  phone internals (36px icon, 22px name, 2-line clamped 0.75rem description, 24px
  pills, 60px bottom clearance, bottom actions at 14px/12px),
  `(max-width: 640px) and (pointer: coarse)` keeping 44px run-pill targets with
  the phone geometry, `max-width: 360px` tiny-phone rules (description/route
  hidden, right-aligned bottom bar, 84px category cap, 58px clearance),
  coarse-pointer 44px controls, the Home lab card/donut/grid dimensions, token
  parity (70/70 matching names in both palettes), and the
  absence of `.tile-badge`/`.recent-*`/`.tile-open`/`--tile-open-*`/edit/density/add-tile/tile-action/top-chip
  selectors plus the old 270×220/190×190, 52px, medallion and bottom-left rules.
- `startCommand`, `stopCommand` and `workDir` need `services.Validate`/`LoadFile`
  coverage (round trip and empty-field omission, 500-rune boundary, surrounding
  whitespace, 501 runes, relative and padded `workDir`) and a `PUT /api/services`
  round trip that persists all three and rejects a relative `workDir` with
  `400`.
- `internal/runner` needs coverage for output capture, non-zero exit as a
  result, `workDir` use, missing/non-directory `workDir` and empty-command
  errors, a prompt timeout that keeps partial output (leaving the child
  running), and the 32 KiB capped buffer (limit, discard without error,
  concurrent read/write). The Windows build-tagged `runner_windows_test.go`
  verifies `HideWindow` and `CREATE_NO_WINDOW` are set and that a hidden-window
  run still captures output.
- `POST /api/services/action` needs status coverage: `200` JSON with exactly
  `name`, `action`, `output`, `exitCode`, `timedOut`, `application/json` and
  `Cache-Control: no-store`; first exact-name match when names repeat; start
  and stop both run in `workDir`; non-zero exit in `200`; `400` for malformed
  JSON, unknown field, trailing data, oversized body, missing/blank name,
  missing/bad action and no configured command; `404` for an unknown service;
  `500` for a runner error; `405` (with `Allow: POST`) for other methods.
- Run controls need dashboard markup/CSS tests: one `.tile-run` per tile with
  commands and a single `.tile-run-button` pill inside `.tile-bottom` carrying
  `data-action="start"` or `"stop"`, both inline icons, a `.tile-run-label`
  (`Start`/`Stop`), `aria-label`/`title` for Start/Stop, a start-only tile
  rendering start and a stop-only tile rendering stop, plain tiles none,
  `data-start-command`/`data-stop-command`/`data-workdir`, `#run-status`, the
  three editor input IDs, and CSS keeping `.tile-run` visible in every mode
  (hidden only in `.tile-ghost` and via `.tile-run-button[hidden]`, right-aligned
  in `.tile-bottom` beside `.tile-meta`, no `.tile-open`), swapping the icon and
  label under `data-action="stop"`, hiding `.tile-top` under
  `body.is-reorder-mode`, Stop hover red via `--danger-bg`/`--on-danger` for
  enabled fine-pointer buttons only (Start keeps accent hover), with `.run-status`
  never mode-gated (unlike non-error `.reorder-status`). e2e must cover the
  state-aware view-mode labelled toggle, the Stop/Start hover colors and status
  line plus the editor round trip for the three fields, and tile hover glow
  differences between two accents resetting on mouse-away.
- Dashboard/theme tests must cover the brand mark and subtitle, rail nav
  icons/counts, Home lab card states and pins
  (`#home-status`/`#home-detail`/`#home-online`/`#home-proxied`/
  `#home-categories`/`#home-favorites`), `.tile-top`/`.tile-bottom`,
  `.tile-art`, `.tile-run-label`, `.tile-health-label`,
  `.tile-checked-text` and the `.tile-favorite` star button contract (always
  rendered in `.tile-status` after the health pill, view-mode toggle,
  pressed/unpressed styles), context-menu markup and lifecycle (right-click tile
  vs empty space, item sets and labels, danger Remove tile styling, viewport
  clamping, focus first/restore, arrow/Home/End/Tab/Escape/outside pointerdown/
  scroll/resize/blur close, native menu on interactive elements, dialog/drag
  suppression), reorder mode (`body.is-reorder-mode`, handle visibility/focus,
  top overlay hidden, `#reorder-done` hidden outside reorder mode and visible
  with text `Done` in mode, reorder menu hidden while active so the empty-space
  menu shows only `Add new tile`, Done click and Esc exit hide the button and
  move focus to the first tile `a.btn` when focus was on Done/a handle, Done
  disabled while busy, save staying in mode with Done still visible), the
  shortcuts dialog rows (`/`, `?`, `Esc`, `Arrow keys`, no `e` row), and the
  absence of removed hooks;
  the `#theme-toggle` markup (one toggle, `aria-label`/`title` `Switch to light
  theme`, sun and moon SVGs), `theme.js` loaded in `<head>` before both
  stylesheets and served as JavaScript with the
  `doorward.theme`/`localStorage`/`DOMContentLoaded` hooks, the `:root` and
  `:root[data-theme="light"]` token blocks with `color-scheme: dark`/`light`,
  the new art/scrim/glass/online/offline/unknown/star/run/home tokens (70 token
  names in both palettes, parity 70/70), dark overlay values in both palettes,
  `.theme-toggle`, `--tile-accent-ink`/`--tile-ink-on-art`, reorder-mode
  `.tile-top` hiding, `.reorder-done` and the single run pill CSS
  (`TestDashboardThemeAssets` and `TestStaticCSSRunControls`). e2e must cover
  the theme toggle with persistence and a contrast audit of both themes (54/54
  contrast pairs, including overlay cards, Home lab, pressed/unpressed star,
  context-menu item and `.reorder-done` button states),
  `TestContextMenusAndReorderMode` (context-menu item sets/actions for tile vs
  empty space, native menu on interactive targets, Edit/Remove/Add/Reorder
  flows, reorder mode handles/top hiding/focus, `#reorder-done` hidden normally
  and visible in mode with text `Done`/`aria-label="Done reordering"` fixed
  bottom-right above the footer, empty-space menu in mode showing only `Add new
  tile`, Done and Esc exit hiding the button/handles and restoring top pills and
  focus, Done disabled/guarded while busy, save staying in mode with Done
  visible, phone 2:1 and coarse/touch targets including a visible 44px phone
  Done button inside the viewport),
  `TestShortcutsDialog` (no density/edit controls, `e` does nothing, rows `/`,
  `?`, `Esc`, `Arrow keys`), the single state-aware labelled Start/Stop pill,
  `TestTileAccentAndFavoriteStars` (accent, art, icon ink, zero `.tile-badge`,
  star states and ambient hover glow differing between two accent colours and
  resetting on mouse-away), an accent edit that keeps `redirect`, the desktop rail and
  mobile drawer, `TestCategoryFavoriteStars` (star toggle/counts/removal, edit
  preservation, context-menu category prefill, filtered 2:1, no Recent hooks),
  the reorder tests entering mode via the context menu, editor flows opened via
  the context menu, the empty state/context menu, filters without a status chip,
  the drag ghost keeping its copied width/height (and hiding the star with
  `.tile-top`), phone 2:1 cards and tiny/coarse phone rules, and
  `TestEditorAdaptiveColumns`, and `TestHomeLabSummaryAndEditorialCards`
  (29 browser tests total).
- Health needs probe coverage: target instead of tile URL, absolute URLs as-is,
  relative tiles `unknown`, `<500` as `up`, `5xx`/dial/timeout as `down`, the
  2 s client, and `[]` for an empty list; `GET /api/health` (including `405`)
  and the `.tile-health` markup need tests: the pill in `.tile-top` with
  `.tile-health-label` and `data-health` up/down/unknown, long
  `aria-label`/`title` labels, `.tile-checked-text` becoming `Checked just now`,
  the Home lab summary states and failed-refresh retention. e2e
  `TestTileHealthDots` covers up/down/unknown and the Online/Offline labels;
  `TestHomeLabSummaryAndEditorialCards` covers the summary, route label,
  fallback art, top pills and checked text across all-up and
  mixed/offline/unknown states.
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
