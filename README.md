# doorward

doorward is a single-binary local reverse proxy and home portal written in Go
with only the standard library. It owns one port, serves a dashboard of
service tiles in a greyish-dark or light theme, and forwards the proxy prefixes defined in `services.json` to
the apps behind them. In this deployment that list points `/filebrowser`,
`/ascii/`, `/pharloom/`, `/hallownest/` and `/resize/` at FileBrowser,
ASCII Studio, Pharloom Map, Hallownest Map and Photo Resizer — so the browser
sees one origin and no backend needs a rebuild.

- **One port, one origin** — the dashboard and every proxied app share the same
  host and port, with no CORS or cookie-scope surprises.
- **Data-driven services** — every tile, prefix and target comes from
  `services.json`; no service route is hardcoded in the binary.
- **Prefix-preserving proxy** — FileBrowser keeps `/filebrowser`, Vite keeps
  `/ascii/`, Pharloom Map keeps `/pharloom/`, Hallownest Map keeps
  `/hallownest/` and Photo Resizer keeps `/resize/`; their generated asset URLs
  keep working.
- **WebSocket passthrough** — FileBrowser uploads and Vite HMR survive the
  proxy, including the `101 Switching Protocols` upgrade.
- **Stdlib only** — no runtime dependencies; the dashboard template, CSS and
  JS are embedded in the executable.
- **Runtime-editable services** - add, edit, remove, group, recolour and
  reorder tiles through the dashboard context menu, persisted to `services.json`
  next to the executable. A tile can also claim a proxy prefix that starts
  working without a restart, and each tile's star button toggles its favourite
  state in place without a reload.
- **Editorial tile cards** — tiles are full-bleed cover cards at a fixed 2:1
  width:height in a top-aligned editorial grid that keeps the normal card width
  when a filter leaves only one or two cards. A cover image fills the whole card
  behind a dark scrim with the title, icon and optional description bottom-left;
  tiles without a cover generate accent-tinted `.tile-art` with an oversized
  watermark icon. Each card carries a top-left category pill, the top-right
  health pill and favourite star button, and a bottom bar with the route label
  and checked time on the left and the conditional labelled Start/Stop pill on
  the right; the whole card is the link. Fine-pointer hover gives a tile an
  accent-coloured ambient glow matching its accent and turns a Stop pill red.
- **Adaptive service editor** — the Add/Edit service dialog (`#service-editor`)
  adapts from 1 column on narrow viewports to 2 columns from 700px
  (`min(760px, 92vw)`) and 3 columns from 1100px (`min(1080px, 92vw)`), while
  the confirm and shortcuts dialogs keep their own single-column widths. The
  body scrolls independently with the Save/Cancel footer pinned.
- **Home lab summary** - the sidebar pins a Home lab card with a health donut
  (`up/total`), a status headline/detail and counts of proxied services,
  categories and favourites, all derived from the rendered tiles and refreshed
  with `/api/health`. The toolbar holds the search box and status lines; the
  Home lab card is the single health summary readout.
- **Tile health pills** - each tile carries a pill with a dot and label:
  `Online` (green) when the backend answered, `Offline` (red) when the probe
  failed, and `Unknown` (grey) until a probe can check it (a relative tile with
  no proxy stays unknown). `GET /api/health` refreshes it on load, every 30
  seconds and when the tab becomes visible, updating the tile's checked text
  and the Home lab summary too.
- **Optional tile start/stop commands** — a tile can store `startCommand`,
  `stopCommand` and `workDir` in `services.json`. A tile with a configured
  command shows one state-aware labelled Start/Stop pill in its bottom action
  bar: play **Start** while the service is not up and square **Stop** while
  `/api/health` reports it `up`, hidden when the command the current state
  needs is not configured. It runs the stored command on the doorward host
  through the OS shell (with a hidden console on Windows), and the result —
  exit code, timeout and an output snippet — appears in the toolbar status
  line (`#run-status`). The editor manages the three fields.
- **Full-bleed app shell** - a 232px rail, 64px header (brand mark, **Dashboard**
  and **Home lab** subtitle, clock and theme toggle), 40px footer and a scrolling
  main pane. The rail holds All services and Favourites with counts plus
  data-driven categories, pins the Home lab card at the bottom, and becomes an
  off-canvas drawer at 900px and below. Tiles are added, edited, removed and
  reordered from right-click context menus: empty dashboard space offers **Add
  new tile** and, outside reorder mode with at least one tile, **Reorder tiles**;
  a tile offers **Edit tile** and **Remove tile**. Reorder mode shows drag
  handles, hides top pills, supports arrow-key moves and shows a fixed
  bottom-right accent **Done** button (hidden otherwise) that exits along with
  Escape; the `?` shortcuts dialog covers `/`, `?`, `Esc` and the arrow keys.
- **Dark and light themes** — the header's theme toggle switches between a
  greyish-dark default and a light palette, persisted in
  `localStorage["doorward.theme"]` and applied before first paint; both themes
  meet WCAG 2.2 AA contrast and stay fully offline.
- **Configurable** — `PORT` in the environment controls the listener; proxy
  targets live in `services.json`.
- **Small and boring** — request logging, graceful shutdown, and a `502` when a
  backend is down instead of a crash.

## Why

One port means one origin. A phone on the LAN needs one URL, the dashboard can
link to every app with root-relative paths, and nothing has to think about CORS,
mixed content or cookies scoped to a port.

The alternative is rebuilding each backend with a different base path. Vite is
compiled with `base: "/ascii/"`, FileBrowser is configured with
`baseURL: "/filebrowser"`, Pharloom Map with `BASE_PATH=/pharloom`, Hallownest
Map with `BASE_PATH=/hallownest` and Photo Resizer with `BASE_PATH=/resize`;
stripping those prefixes at the proxy makes the first HTML page load, then
breaks every absolute asset URL the app emits. doorward forwards each
configured prefix untouched and leaves the backends' own configuration alone.
It replaces the earlier Express `home-dashboard` with one Go binary; the
deployment's `services.json` reproduces the same tiles and routes and adds the
Pharloom Map, Hallownest Map and Photo Resizer tiles.

## Architecture

```text
Browser ──► http://<host>:80 ──► doorward (Go net/http)
                                   │
              ┌────────────────────┼──────────────────────┬───────────────────────┬───────────────────────┬───────────────────────┐
              ▼                    ▼                      ▼                       ▼                       ▼                       ▼
      embedded dashboard    127.0.0.1:2711         127.0.0.1:2710          127.0.0.1:2715          127.0.0.1:2716          127.0.0.1:2717
      GET /                 FileBrowser             Vite / ASCII Studio     Pharloom Map            Hallownest Map          Photo Resizer
      /css/*, /js/*         baseURL /filebrowser     base /ascii/            BASE_PATH /pharloom     BASE_PATH /hallownest   BASE_PATH /resize
```

doorward listens on `:PORT` (every interface) by default; the optional `-host`
flag narrows that bind address. The five backend columns are
entries in the deployment's `services.json`; only the dashboard and its assets
are compiled in. Every proxy route defined by a service rewrites `Host` to its
backend and leaves the path and query unchanged. A dead backend produces `502
bad gateway`; it does not stop the process. The Router Admin tile in the
deployment's list is a plain external link, not a proxy route.

The service list is live state and the only source of tiles and proxy routes:
the dashboard's context-menu add/edit/remove actions and star/reorder saves call
`/api/services`, and a successful `PUT` writes `services.json` and swaps in a
rebuilt mux, so the tiles and routes change on the next request. Reordering
changes the array order of `services.json`, which is the tile order.

| Route                        | Methods   | Behaviour                                                                                    |
| ---------------------------- | --------- | -------------------------------------------------------------------------------------------- |
| `/`                          | `GET`     | Dashboard HTML from the embedded template; tiles come from the live service list.            |
| `/api/services`              | `GET`     | Current service list as JSON (`[]` when empty).                                              |
| `/api/services`              | `PUT`     | Replaces the whole list, writes `services.json`, hot-swaps the proxy routes; `400`/`500`.    |
| `/api/health`                | `GET`     | Probes every service and returns per-tile `up`/`down`/`unknown` as JSON.                     |
| `/api/services/action`       | `POST`    | Runs a named service's stored start or stop command; JSON result or `400`/`404`/`500`.       |
| `/css/*`, `/js/*`            | `GET`     | Embedded static assets; directory paths return `404`.                                        |
| `/electricity`               | any       | `404` — the legacy route exists in the old dashboard but is not mounted here.                |
| `<proxy>`                    | any       | Prefix from a service with `proxy`+`target` and no redirect; proxied unchanged.              |
| `<proxy>/`                   | any       | Subtree under any service prefix; proxied to the target unchanged.                           |
| `GET <proxy>`                | `GET`     | `301` to `<proxy>/`, query preserved, for a service with `redirect: true`.                   |
| anything else                | any       | `404`; a registered path with the wrong method returns `405`.                                |

A normal proxy registers `<proxy>` and `<proxy>/`, so the bare prefix reaches
the backend too. A service with `redirect: true` registers only `GET <proxy>`
as the `301` and `<proxy>/` as the proxy, because backends such as Vite serve
only the trailing-slash form. In both cases the prefix is forwarded unchanged
and `Host` is rewritten. A backend that is down returns `502`.

Only `api`, `css` and `js` are reserved first segments because the mux owns
those paths; `/filebrowser` and `/ascii` are ordinary service prefixes and are
valid. The prefix rules in `services.Validate` still apply. A fresh install
with no `services.json` renders an empty dashboard and has no proxy routes, so
`/filebrowser` and `/ascii/` return `404` until entries define them.

`POST /api/services/action` is the only route that runs a command. It executes
the `startCommand` or `stopCommand` stored on a service from `services.json`
on the doorward host; it is not a proxy route and never forwards a request to a
backend. See [Service actions](#service-actions).

ServeMux also canonicalizes paths before routing: a request for `/css` redirects
to `/css/`, and repeated slashes or `..` segments are cleaned with a redirect.

## Requirements

- **Go 1.26 or newer.** `go.mod` declares `go 1.26`, and the server has no
  third-party dependencies.
- **Windows, macOS or Linux.** The binary is pure Go. The PowerShell scripts
  need PowerShell 7+ (`pwsh`), not Windows PowerShell 5.1.
- **Backends are optional.** The dashboard, `/css` and `/js` work with no
  backends and with no `services.json`; the dashboard then shows its empty state
  and every service prefix returns `404`. `/filebrowser`, `/ascii/`,
  `/pharloom/`, `/hallownest/` and `/resize/` work once those service entries
  exist and their backends listen on their targets (2711, 2710, 2715, 2716 and
  2717 in the example).
- **No Node.js for the server.** doorward itself needs none; PM2 is an optional
  Node tool, and Playwright/Chromium are only for the e2e suite (its scripts
  install them).

> **Windows install note:** on the machine this project was developed on, Go is
> at `D:\2_Software\Ins\Go\bin`. If `go` is not on `PATH`, add that directory or
> call `go.exe` with its full path.

## Quick start

Clone or download the repository, then build from its root:

```powershell
go build -o doorward.exe .
```

On macOS or Linux the output name has no suffix:

```bash
go build -o doorward .
```

Run it on a spare port first. The default is already `8080`; setting `PORT`
makes the intent explicit.

```powershell
$env:PORT = "8080"
.\doorward.exe
```

```bash
PORT=8080 ./doorward
```

Open <http://localhost:8080/>. On a fresh install the dashboard shows the
**No services yet** empty state because there is no `services.json`;
right-click anywhere on the dashboard and choose **Add new tile** to open the
editor and create the first entry, or create the file before starting the
server. The proxied entries (such
as `/filebrowser`, `/ascii/`, `/pharloom/`, `/hallownest/` and `/resize/`) work
once those entries exist and the backends listen on their targets (2711, 2710,
2715, 2716 and 2717 in the example). Press `Ctrl+C` to stop it cleanly.

On Windows, `scripts/run-spare.ps1` wraps the build and the port check. It
refuses to start if 8080 is already listening and never touches PM2 or port 80:

```powershell
pwsh -NoProfile -File .\scripts\run-spare.ps1
```

Once the spare instance looks right, stop it and whatever currently owns port
80 (for example the old Express `home-dashboard`), then start doorward there.

```powershell
$env:PORT = "80"
.\doorward.exe
```

```bash
sudo PORT=80 ./doorward
```

On Linux you can avoid `sudo` by granting the bind capability once. The
capability is lost when the binary is rebuilt, so re-apply it after each build:

```bash
sudo setcap 'cap_net_bind_service=+ep' ./doorward
PORT=80 ./doorward
```

Open <http://localhost/> (or `http://<lan-ip>/` from another device). For LAN
access, see [Security](#security).

## Configuration

`PORT` is the only environment setting; it is read once at startup. The tiles,
proxy prefixes and targets live in `services.json` and can be replaced without a
restart.

| Variable | Default | Meaning                                                                                       |
| -------- | ------- | --------------------------------------------------------------------------------------------- |
| `PORT`   | `8080`  | TCP port to listen on, all interfaces unless `-host` is set. `ecosystem.config.js` sets `80`. |

The optional `-host` flag restricts the listener to one address; omitting it
keeps the all-interfaces default. For example, `./doorward -host 127.0.0.1`
(`.\doorward.exe -host 127.0.0.1` on Windows) binds loopback only. The e2e
suite starts its temporary binaries that way, so they never request Windows
Firewall access.

Proxy targets are not environment variables. Each service that proxies carries
its own `proxy` and `target` pair, validated at startup and on every save; see
the `services.json` section below. An invalid target in that file is logged once
and the process starts with an empty list, exactly like any other broken file.

### Version

`doorward -version` (or `.\doorward.exe -version` on Windows) prints the build
version and exits. The default is `dev`; set a real value at build time with
`go build -ldflags "-X main.version=1.2.3" -o doorward.exe .`.

### `services.json`

The only source of dashboard tiles and proxy routes. Put it next to the
executable (`doorward.exe` on Windows), not in the current working directory.
The dashboard writes this file for you; creating it by hand before the first
start works too. Without the file, doorward starts with an empty dashboard and
no proxy routes.

```json
[
  {
    "name": "Router Admin",
    "url": "http://10.28.95.1",
    "icon": "fa-solid fa-wifi",
    "description": "Home network router",
    "category": "Network",
    "favorite": true
  },
  {
    "name": "File Browser",
    "url": "/filebrowser",
    "icon": "fa-solid fa-folder",
    "proxy": "/filebrowser",
    "target": "http://127.0.0.1:2711"
  },
  {
    "name": "ASCII Studio",
    "url": "/ascii/",
    "icon": "fa-solid fa-font",
    "proxy": "/ascii",
    "target": "http://127.0.0.1:2710",
    "redirect": true
  },
  {
    "name": "Pharloom Map",
    "url": "/pharloom/",
    "icon": "fa-solid fa-map",
    "accent": "#adc7e0",
    "proxy": "/pharloom",
    "target": "http://127.0.0.1:2715",
    "redirect": true
  },
  {
    "name": "Hallownest Map",
    "url": "/hallownest/",
    "icon": "fa-solid fa-location-dot",
    "accent": "#adc7e0",
    "proxy": "/hallownest",
    "target": "http://127.0.0.1:2716",
    "redirect": true
  },
  {
    "name": "Photo Resizer",
    "url": "/resize/",
    "icon": "fa-solid fa-image",
    "description": "Resize photos right in your browser",
    "accent": "#7dd3fc",
    "category": "Creative",
    "proxy": "/resize",
    "target": "http://127.0.0.1:2717",
    "redirect": true
  },
  {
    "name": "Demo App",
    "url": "/demo/",
    "icon": "fa-solid fa-flask",
    "accent": "#ff8800",
    "proxy": "/demo",
    "target": "http://127.0.0.1:3000"
  },
  {
    "name": "Demo Worker",
    "url": "http://127.0.0.1:3001",
    "icon": "fa-solid fa-play",
    "description": "Example app with a start/stop pill",
    "startCommand": "npm start",
    "stopCommand": "npm stop",
    "workDir": "/srv/my-service"
  }
]
```

`name` is the tile label, `url` is absolute or root-relative, and `icon` is a
[Font Awesome](https://fontawesome.com/) class such as `fa-solid fa-folder`. All
three must be non-blank. The first six entries mirror the live deployment:
Router Admin is a plain link, while File Browser, ASCII Studio, Pharloom Map,
Hallownest Map and Photo Resizer are proxied backends (Pharloom Map and
Hallownest Map are Express apps that keep their own `BASE_PATH=/pharloom` and
`BASE_PATH=/hallownest`; Photo Resizer is a zero-dependency Node.js static app
that keeps `BASE_PATH=/resize`; bare `/pharloom`, `/hallownest` and `/resize`
redirect to their trailing-slash forms). The seventh adds an example proxied
app on `/demo`, and the eighth shows a plain tile with optional start/stop
commands and a working directory (`/srv/my-service`; on Windows use an absolute
path such as `C:\Apps\MyService`).

`accent` is optional: a `#rrggbb` colour (six hex digits, case-insensitive) used
for that tile's generated art gradient/glow/watermark, title icon tile,
category-pill dot, bottom accent hairline, run pill's accent state,
hover/focus accents and the tile's hover ambient glow. Leave it out for the
default white `#ffffff`. The editor
preserves an existing accent and writes a custom one; saving the default omits
it from the file.

`description`, `category` and `favorite` are optional metadata that do not
affect routing or health. `description` is a trimmed subtitle of 1-120
characters with no surrounding whitespace that wraps across lines instead of
truncating (`white-space: normal`, `overflow-wrap: anywhere`, capped at 52ch);
an empty description is omitted from the file. It renders bottom-left under the
tile title over the card scrim. `category` is a string of at most 40 characters
with no leading or trailing whitespace; the editor trims it, and an empty
category is omitted from the file. It renders as a glass pill at the top-left
of the tile, adds the tile to that category in the rail (with a count and the
first matching tile's icon), and becomes a suggestion in the editor.
`favorite` is a boolean: `true` marks the tile's top-right star button pressed
(`aria-pressed="true"`), lists it under **Favourites**, and is preserved when
editing; `false` or an unset value is omitted. The star button is always shown
and toggles favourite in view mode through the services API; the editor has no
favourite checkbox. Existing records without these fields keep working
unchanged.

`cover` is an optional base64 image data URL shown full-bleed across the whole
card behind the dark scrim and overlays, with the title, icon, description,
status pills and bottom action bar on top. Tiles without a cover generate their
own accent-tinted `.tile-art` background with an oversized watermark icon. Only
`data:image/png;base64,...`, `data:image/jpeg;base64,...`,
`data:image/webp;base64,...` and `data:image/gif;base64,...` are accepted, with
non-empty canonical base64 and no whitespace, and the stored string may be at
most 300 KiB (307200 characters). An invalid value rejects the list. The
editor's **Cover image** picker center-crops the chosen file to 2:1 at 800×400
and encodes WebP at quality 0.82, falling back to JPEG and retrying at 0.60 when
needed; files that still exceed the cap are rejected. Saving with no cover
omits `cover` from the file, and editing a tile preserves its existing cover.
Existing entries without the field keep working unchanged.

`startCommand`, `stopCommand` and `workDir` are optional settings for the tile's
labelled Start/Stop pill; they never affect routing or health. `startCommand` and
`stopCommand` are shell commands run through the OS shell on the doorward host
(see [Service actions](#service-actions) and [Security](#security)). Each is 1-500
characters with no surrounding whitespace. `workDir` is an absolute path with no
surrounding whitespace that sets the directory the commands run in; leave it
empty to use doorward's own working directory. The editor trims all three on save
and omits any field left empty from `services.json`, so an empty command hides
that action on the toggle and existing records without these fields keep working unchanged. The
dashboard validates each command's length, and a working directory must be
absolute, before saving; `services.Validate` enforces the same rules on every
load and `PUT` and rejects the list with a field-naming message when a command
has surrounding whitespace or is over 500 characters, or `workDir` is relative or
padded.

Icons are served by doorward, not a CDN: `/css/icons.css` and the
`fa-solid-900.woff2` / `fa-brands-400.woff2` webfonts are embedded in the binary
from `internal/web/public/css/`, and the static handler serves the fonts as
`font/woff2`, so tiles render offline. The stylesheet covers the 226 icons in
the picker catalogue and keeps the usual class strings: `fa-solid fa-<name>` for
solid icons and `fa-brands fa-<name>` for brands.

The dashboard's icon picker writes that class for you, so adding a tile never
requires typing one. An existing class outside the picker's catalogue is shown
and preserved when editing, but the embedded CSS only guarantees the
catalogue's 226 glyphs; an out-of-catalogue class has no glyph rule unless one
is added to the stylesheet. The bundled Font Awesome Free 6.5.1 files keep their
license in `internal/web/public/css/FONT-AWESOME-LICENSE.txt` (icons CC BY 4.0,
fonts SIL OFL 1.1, code MIT).

`proxy` and `target` are optional and must be present together:

- `proxy` is a root-relative prefix such as `/demo`. It must start with `/`,
  have no trailing slash, and contain no empty, `.` or `..` segment, no `//`,
  and no whitespace, `?` or `#`. Each segment may only use letters, digits,
  `.`, `_`, `~` and `-`.
- The first segment cannot be `api`, `css` or `js`, because the mux already
  owns those paths. `/filebrowser` and `/ascii` are valid service prefixes.
  Each prefix may appear only once.
- `target` is an `http` or `https` origin only, for example
  `http://127.0.0.1:3000`. A path (other than a lone `/`), query, fragment or
  userinfo is rejected.
- A valid pair registers both `/demo` and `/demo/`; the path and query are
  forwarded unchanged and `Host` is rewritten. Saving a list without the pair
  removes those routes with the same save.

`redirect` is an optional boolean, valid only when `proxy` and `target` are
also set. With `redirect: true`, the bare prefix answers `GET` with a `301` to
the same path plus `/` (query preserved), while `<prefix>/` proxies to the
target. Use it for frontends such as Vite that are built for the trailing-slash
form, and for apps such as Pharloom Map, Hallownest Map and Photo Resizer that
serve a base path only with a trailing slash; ASCII Studio, Pharloom Map,
Hallownest Map and Photo Resizer above are the examples. The default, `false`,
proxies both the bare prefix and the subtree.

The dashboard checks these rules before saving. A successful save rewrites
`services.json` atomically — a sibling temp file renamed over the old one, mode
`0644`, two-space indent and a trailing newline — then swaps the routes in
memory, so a dashboard edit applies immediately. The file is still loaded only
at startup, so restart the process after a manual change.

The file is optional. If it is missing, doorward starts silently with an empty
list. If it is unreadable, malformed, JSON `null`, or any entry fails the rules
above, doorward logs the reason once and starts empty as well; there is no
built-in fallback. An empty array is valid and renders an empty grid.
`services.json` is gitignored, so local tiles do not end up in the repository.

### Migrating from the old environment variables

Earlier releases read `FILEBROWSER_URL` and `ASCII_URL`; those variables are
ignored now. An existing deployment must move their values into `services.json`:
add `proxy` and `target` to the File Browser and ASCII Studio tiles, point the
targets at the origins previously passed to those variables (or the old
defaults, 2711 and 2710), and set `"redirect": true` on ASCII Studio. Leave
each tile's existing `url` alone and set only the proxy prefix: `/filebrowser`
for File Browser and `/ascii` for ASCII Studio. Without the pairs the tiles
still render, but `/filebrowser` and `/ascii/` return `404`.

```json
[
  {
    "name": "File Browser",
    "url": "/filebrowser",
    "icon": "fa-solid fa-folder",
    "proxy": "/filebrowser",
    "target": "http://127.0.0.1:2711"
  },
  {
    "name": "ASCII Studio",
    "url": "/ascii/",
    "icon": "fa-solid fa-font",
    "proxy": "/ascii",
    "target": "http://127.0.0.1:2710",
    "redirect": true
  }
]
```

The live deployment also carries Pharloom Map, Hallownest Map and Photo Resizer
as further proxied entries next to File Browser and ASCII Studio:

```json
{
  "name": "Pharloom Map",
  "url": "/pharloom/",
  "icon": "fa-solid fa-map",
  "accent": "#adc7e0",
  "proxy": "/pharloom",
  "target": "http://127.0.0.1:2715",
  "redirect": true
}
```

```json
{
  "name": "Hallownest Map",
  "url": "/hallownest/",
  "icon": "fa-solid fa-location-dot",
  "accent": "#adc7e0",
  "proxy": "/hallownest",
  "target": "http://127.0.0.1:2716",
  "redirect": true
}
```

```json
{
  "name": "Photo Resizer",
  "url": "/resize/",
  "icon": "fa-solid fa-image",
  "description": "Resize photos right in your browser",
  "accent": "#7dd3fc",
  "category": "Creative",
  "proxy": "/resize",
  "target": "http://127.0.0.1:2717",
  "redirect": true
}
```

All three were appended through `PUT /api/services` (which persists the list
and hot-swaps the route) and required no doorward rebuild: `/pharloom`,
`/hallownest` and `/resize` redirect to their trailing-slash forms, and each
backend keeps its own base path (`/pharloom`, `/hallownest`, `/resize`).

### Services API

`GET /api/services` returns the live list as `application/json`; an empty list
is `[]`, never `null`. `PUT /api/services` takes the complete list with the same
shape as `services.json`, validates it, persists it and hot-swaps the routes.
The response is the saved list as JSON. Each entry may carry the optional
`redirect` boolean; it is valid only with `proxy` and `target`, and a redirect
without a proxy is rejected with `400`. The optional `accent` string must be a
`#rrggbb` colour; any other value is also rejected with `400`. The optional
`category` string is empty or 1-40 characters with no surrounding whitespace,
and `favorite` is an optional boolean. The optional `description` string is
empty or 1-120 characters with no surrounding whitespace. A description or
category that breaks those rules is rejected with `400` naming the field; an
empty description, category and false favourite are accepted and omitted from
the saved list. The optional `cover` string must
be a canonical base64 PNG, JPEG, WebP or GIF data URL under the 300 KiB cap; an
invalid value is rejected with `400`, and an empty cover is omitted from the
saved list. The optional `startCommand` and `stopCommand` strings are empty or
1-500 characters with no surrounding whitespace, and `workDir` is empty or an
absolute path with no surrounding whitespace; a bad value is rejected with
`400` naming the field, and empty values are omitted from the saved list.

| Status | Meaning                                                                                       |
| ------ | --------------------------------------------------------------------------------------------- |
| `200`  | `GET`: the current list. `PUT`: the saved list; the file and routes are updated.              |
| `400`  | Malformed JSON, an unknown field, trailing data, `null`, or a list that fails validation.     |
| `500`  | `could not save services` — the file cannot be written; the old list and file stay live.      |
| `405`  | Any other method, such as `POST`; a `GET` pattern also serves `HEAD`.                         |

Errors are `text/plain` and name the offending field where possible. The request
body is capped at 8 MiB to fit embedded cover images; a larger `PUT` fails with
`400`. The API has no authentication, so anyone who can reach the port can
rewrite the list (see [Security](#security)).

```powershell
# Read the current list.
curl.exe http://127.0.0.1:8080/api/services

# Replace it with a local file (note the backtick line continuation).
curl.exe -X PUT http://127.0.0.1:8080/api/services `
    -H "Content-Type: application/json" `
    --data-binary "@services.json"
```

The same request in a POSIX shell uses `\` for line continuation:

```bash
curl -X PUT http://127.0.0.1:8080/api/services \
    -H "Content-Type: application/json" \
    --data-binary @services.json
```

### Service actions

`POST /api/services/action` runs the start or stop command stored on one
service. The request carries only a service name and an action:

```json
{
  "name": "Demo Worker",
  "action": "start"
}
```

`name` must be non-blank and is matched against the first service with that
exact name in `services.json` order (duplicate names are allowed, and the first
one wins). `action` must be exactly `start` or `stop`, selecting `startCommand`
or `stopCommand` from that service. The command itself is never read from the
request — only from the stored service list — and unknown body fields are
rejected.

The command runs through the OS shell on the doorward host:
`cmd.exe /C <command>` on Windows, or `/bin/sh -c <command>` elsewhere. On
Windows the child is started with `SysProcAttr{HideWindow: true,
CreationFlags: 0x08000000}` (`CREATE_NO_WINDOW`), so no console window pops up;
other systems are unchanged. It runs in the service's `workDir` when set, or
in doorward's own working directory when `workDir` is empty, with doorward's OS privileges. Combined stdout and
stderr are captured up to 32 KiB; output past that cap is discarded so a chatty
command cannot block.

The handler waits up to 10 seconds for the command:

- If the command finishes within the limit, the response has its `output` and
  `exitCode`. A non-zero exit is still a `200` response with that `exitCode`,
  not an error.
- If the command is still running after 10 seconds, the response has
  `timedOut: true` and the output captured so far. The handler returns without
  killing the process, so the command keeps running.
- If the command could not be started or waited on (for example a missing or
  non-directory `workDir`, or the shell failed to start), the response is `500`
  with a plain-text `could not run command: ...` message.

A successful response is `application/json` with `Cache-Control: no-store` and
always carries the same five keys:

```json
{
  "name": "Demo Worker",
  "action": "start",
  "output": "started-ok\n",
  "exitCode": 0,
  "timedOut": false
}
```

| Status | Meaning                                                                                       |
| ------ | --------------------------------------------------------------------------------------------- |
| `200`  | The command finished or was still running; the JSON result carries `output`, `exitCode` and `timedOut`. |
| `400`  | Invalid JSON, an unknown field, trailing data, a body over 4 KiB, a missing or blank `name`, an `action` other than `start`/`stop`, or no command configured for that action. |
| `404`  | No service has that exact `name`: `service "X" not found`.                                     |
| `500`  | `could not run command: ...` — the command could not be started or waited on (missing or non-directory `workDir`, shell start failure). |
| `405`  | Any other method; the response allows `POST`.                                                 |

Errors are `text/plain` and name the problem, such as `service name is
required`, `action must be start or stop` or `service "Demo" has no start
command`. A JSON `null` body decodes to an empty request and fails as a missing
name. The request body is capped at 4 KiB, so a larger body fails with `400`.
There is no authentication or authorization, and the 10-second timeout does not
stop a command that outlives it; see [Security](#security).

```powershell
curl.exe -X POST http://127.0.0.1:8080/api/services/action `
    -H "Content-Type: application/json" `
    --data-binary '{"name":"Demo Worker","action":"start"}'
```

```bash
curl -X POST http://127.0.0.1:8080/api/services/action \
    -H "Content-Type: application/json" \
    --data-binary '{"name":"Demo Worker","action":"start"}'
```

### Health API

`GET /api/health` probes the live service list and returns one entry per tile in
`services.json` order. It is read-only and advisory: a result never changes a
service, a proxy route or a tile link.

```json
[
  {
    "name": "File Browser",
    "url": "/filebrowser",
    "proxy": "/filebrowser",
    "status": "up"
  },
  {
    "name": "Media",
    "url": "/media/",
    "status": "unknown"
  }
]
```

Each entry carries the tile's `name` and `url`, its `proxy` when set, and a
`status` of `up`, `down` or `unknown`; `proxy` is omitted when empty. An empty
list returns `[]`, never `null`. The response is `application/json` with
`Cache-Control: no-store`, so every request probes again instead of replaying a
cached result. Any other method returns `405`; a `GET` pattern also serves
`HEAD`.

The target of a probe depends on the service:

- A service with `proxy` and `target` is probed at its `target`, the origin the
  reverse proxy actually talks to; the tile URL is only the browser-facing path.
- Any other service is probed at its tile URL when that URL is an absolute
  `http` or `https` address.
- A relative tile URL without a proxy is `unknown`: it points back into the
  portal, so there is no independent backend to check.

One probe is a `GET` with a 2 second timeout. It does not follow redirects and
ignores the environment's HTTP proxy settings. Any response below `500`,
including a `404` or a redirect, is `up`; a `5xx`, a dial/TLS/timeout error or a
bad probe URL is `down`. Probes run concurrently, so a long list does not wait
for each backend in turn.

The dashboard uses this endpoint for each tile's health pill and checked time
and for the Home lab card: it refreshes on load, every 30
seconds and when the tab becomes visible, and keeps the last known pills and
summary if a request fails (showing `Health unavailable` only when no refresh
has ever succeeded). The pill is a readout only and never gates the link or the
proxy route.

```powershell
curl.exe http://127.0.0.1:8080/api/health
```

## Running permanently

PM2 is optional. doorward is a normal foreground process and works under any
supervisor.

### PM2 (Windows-first)

`ecosystem.config.js` starts `./doorward.exe` with `PORT=80`, no watch, and a
64 MB memory restart:

```powershell
npm install -g pm2
pm2 start ecosystem.config.js
pm2 save
```

Useful commands: `pm2 status`, `pm2 logs doorward`, `pm2 restart doorward`,
`pm2 stop doorward`. Port 80 must be free before starting. `pm2 save` persists
the process list; after a reboot run `pm2 resurrect` unless you configured
`pm2 startup` for your platform.

On Linux, change `script` to `./doorward` in `ecosystem.config.js` (the shipped
config targets Windows), or use the systemd unit below.

### systemd (Linux)

Save this as `/etc/systemd/system/doorward.service`, with the binary and optional
`services.json` in `/opt/doorward`:

```ini
[Unit]
Description=doorward home portal
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=doorward
WorkingDirectory=/opt/doorward
Environment=PORT=80
ExecStart=/opt/doorward/doorward
Restart=on-failure
RestartSec=3
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now doorward
```

`User=doorward` must exist and be able to read and execute `/opt/doorward`;
change it if you run as another user. `AmbientCapabilities` lets an unprivileged process bind
port 80, so no `setcap` is needed.

## Testing

### Unit and integration tests

```bash
go test ./...
go vet ./...
```

The tests live beside the packages under `internal/`, so `go test ./...` runs
them without building the binary. They use `httptest`, need no backends and bind
no fixed ports. They cover:

- dashboard rendering, content type, tile URLs and icons from a seeded
  `services.json`, the embedded `/css/icons.css` link, and the absence of a CDN
  reference;
- the app-shell markup: header brand mark + `Home lab` subtitle + clock and
  theme toggle only, rail nav icons/counts and the pinned Home lab card, drawer
  toggle and backdrop, main grid, search-only tools with `#filter-empty`/
  `#reorder-hint`/`#reorder-status`/`#run-status`, footer shortcuts, and
  `#context-menu` (`role="menu"`, four `.context-menu-item` items with
  `data-context-action` add/reorder/edit/remove and the danger class on remove);
- the filter bar, rail filters (All/Favourites/category) and category hooks,
  no-match `#filter-empty`, the remove confirmation dialog, and the reorder
  handles, hint and status hooks on a non-empty dashboard;
- dashboard markup for the per-tile accent hooks (`#service-accent`,
  `data-accent`, `--tile-accent`, `--tile-accent-ink` mixing toward
  `--tile-ink-on-art`), the `.tile-art` fallback, `.tile-icon`, the `.tile-top`
  category/health pills and the always-present `.tile-favorite` star button
  (`data-action="favorite"`, `aria-pressed`, labels/title, inline SVG),
  `.tile-bottom` holding `.tile-meta` (route label + checked time) and the
  conditional `.tile-run` pill only (no separate Open control; clicks on the
  meta/overlay follow the whole-card anchor), the Home lab summary states (`#home-card`, `#home-donut`,
  `#home-status`, `#home-detail`, `#home-online`, `#home-proxied`,
  `#home-categories`, `#home-favorites`), `routeLabel` (root-relative URL, proxy
  fallback, `External link`), the empty-state copy, and the absence of
  `#edit-toggle`/`#density-toggle`/`#add-service`/`.add-tile`/`.tile-actions`/
  `.tile-action`, `#online-summary`/`#online-count`/`#filter-status`,
  `.tile-badge`/Proxied card tags, `#service-favorite`/"Show in Favourites",
  `#recent-strip`/`.recent-link`/Recent nav, `.tile-copy`, `#copy-status`,
  `.tile-host`, `.tile-open` and `--tile-open-*`; plus the CSS rules living in
  `style.css` rather than an inline `<style>` block;
- `accent` parsing and validation: a `#rrggbb` round trip, uppercase values
  preserved, invalid values rejected with a field-naming message, and a
  `PUT /api/services` save that persists the colour and rejects a bad one with
  `400`;
- `category` and `favorite` parsing and validation: the category pill and star
  button in `.tile-top`, a `PUT /api/services` round trip that persists both
  fields, a 40-character category accepted, and surrounding whitespace or a
  longer value rejected with a field-naming message and `400`; the editor has no
  favourite checkbox and preserves a stored `favorite`, while the star's
  view-mode toggle GETs `/api/services`, PUTs the flipped list, updates
  `data-favorite`/`aria-pressed`/labels/counts, hides the tile under Favourites
  when unstarred and writes `Added/Removed <name> ... favourites.` to
  `#run-status`; `TestCategoryFavoriteStars` covers the star toggle/counts/
  removal/edit preservation, the context-menu `Add new tile` category prefill
  (a category tab prefills `#service-category`, All/Favourites/text-only views
  start empty, close/reset clears it and editing preserves the stored category)
  and a category-filtered card keeping the normal width and 2:1 ratio;
- `description` parsing and validation: empty and 120-rune values accepted, 121
  runes or surrounding whitespace rejected with a field-naming message and
  `400`, a `PUT /api/services` round trip that persists it, and dashboard
  markup for `#service-description` and the left-aligned `.tile-description`
  inside `.tile-info` (max `52ch`, `white-space: normal`,
  `overflow-wrap: anywhere`, no `.tile-host`), plus editorial card CSS
  (`aspect-ratio: 2 / 1`, `min-height: 0`, `0 24px 66px` info padding, phone
  still 2:1 with `0 18px 60px` info padding and a 2-line clamped 0.75rem
  description, tiny-phone 360px rules, no old 52px cover footer);
- `cover` parsing and validation: accepted PNG/JPEG/WebP/GIF data URLs and the
  empty value round-trip through `services.Validate` and `LoadFile`, invalid
  types, non-canonical base64 and oversized covers rejected, the editor hook
  markup and CSS rules for `a.btn.has-cover`, the full-bleed `.tile-cover img`
  (`inset: 0`, `object-fit: cover`), `.tile-info` and the plain-tile `.tile-art`
  fallback with exact `class="btn"`, and a `PUT /api/services` save that
  persists a cover and rejects a bad one with `400`;
- adaptive service-editor coverage: `.editor-body` is a 1-column grid
  (`display: grid; grid-template-columns: minmax(0, 1fr); align-content: start;
  gap: 14px; overflow-y: auto`), `.editor-fieldset-fields` is a grid
  (`minmax(0, 1fr)` columns, `gap: 12px`), the
  `#service-editor .editor-title, .editor-proxy, .editor-run` rule carries
  `grid-column: 1 / -1`, the `@media (min-width: 700px)` block sets
  `#service-editor` to `min(760px, 92vw)` and `repeat(2, minmax(0, 1fr))` for
  `.editor-body` and `.editor-fieldset-fields`, the `@media (min-width: 1100px)`
  block sets `min(1080px, 92vw)` and `repeat(3, minmax(0, 1fr))` for
  `.editor-body` and `.editor-run .editor-fieldset-fields`, neither block uses
  a bare `.editor` selector, `.editor-run` stays a flex column, and
  `.confirm-dialog` (`min(420px, 92vw)`) and `.shortcuts-dialog`
  (`min(460px, 92vw)`) keep their widths; the `#service-editor` markup has two
  `class="editor-fieldset-fields"` wrappers (2 proxy fields, 3 run fields) with
  `#service-redirect` and the proxy hints outside the proxy wrapper;
- static CSS coverage for the editorial grid
  (`repeat(auto-fill, minmax(min(100%, 430px), 1fr))`, `grid-auto-rows: auto`,
  20px gap, `align-content: start`, `flex: 0 0 auto`), 2:1 cards
  (`aspect-ratio: 2 / 1`, `min-height: 0`), 23px radius, the health pill and
  `.tile-favorite` star button rules (28px desktop, 24px phone,
  `pointer-events: auto`, pressed `--tile-star` fill/border, hover,
  `focus-visible` outline, disabled state), `.tile-bottom` layout (meta
  `flex: 1 1 auto; margin-right: auto`, run pill right-aligned, no `.tile-open`),
  Stop hover red rule inside the fine-pointer hover media (`[data-action="stop"]:
  not(:disabled):hover` with `--on-danger`/`--danger-bg`, Start accent hover
  unchanged), ambient tile hover glow using `var(--tile-accent)` rings/glow/inset
  glow with no `--shadow-strong`/`--shadow-color` (base `--tile-shadow` intact),
  390px search field,
  Home lab card/donut, `.tile-handle` hidden by default and revealed only under
  `body.is-reorder-mode .tile-handle`, `body.is-reorder-mode .tile-top` hidden,
  non-error `.reorder-status` hidden outside reorder mode, context-menu rules
  (`position: fixed`, `min-width: 196px`, item hover/focus/danger and coarse
  44px items), `.reorder-done` rules (`position: fixed; right: 30px; bottom:
  56px; z-index: 1150`, accent/`--on-accent`, min-height 42px, padding 0 20px,
  `--accent-strong` hover/active, focus-visible outline, disabled opacity 0.55,
  `[hidden] { display: none; }`, ≤900 right 18px/bottom 58px, ≤640 right
  16px/bottom `calc(70px + env(safe-area-inset-bottom))`, coarse min-height
  44px/padding 0 22px and phone+coarse bottom
  `calc(74px + env(safe-area-inset-bottom))`), no `Done reordering` menu text in
  the HTML/CSS (only the button's `aria-label`), ≤640px single-column still
  `aspect-ratio: 2 / 1`/`min-height: 0`
  with phone internals (36px icon, 22px name, 2-line clamped 0.75rem
  description, 24px pills, 60px bottom clearance, bottom actions at 14px/12px),
  `(max-width: 640px) and (pointer: coarse)` keeping 44px run-pill targets with
  the phone geometry, `max-width: 360px` tiny-phone rules (description/route
  hidden, right-aligned bottom bar, 84px category cap, 58px clearance),
  coarse-pointer 44px controls, token parity (70/70 matching names in both
  palettes), and the absence of `.tile-badge`/`.recent-*`/`.tile-open`/
  `--tile-open-*`/
  edit/density/add-tile/tile-action/top-chip/compact selectors plus the old
  270×220/190×190/52px/medallion/bottom-left rules;
- `startCommand`, `stopCommand` and `workDir` parsing and validation: a
  `LoadFile` round trip that persists all three and omits empty fields when
  marshalled, 500-rune commands accepted at the boundary, padded or 501-rune
  commands and relative or padded `workDir` rejected with a field-naming
  message, and empty values accepted and kept empty;
- the `internal/runner` package: shell output capture, a non-zero exit returned
  as a result, running in the given working directory, errors for a missing or
  non-directory working directory and an empty command, a timeout returning
  promptly while keeping partial output, and the capped output buffer keeping
  its limit, discarding excess without error and tolerating concurrent writes
  and reads; the Windows build-tagged tests verify that the hidden-console
  attributes (`HideWindow`, `CREATE_NO_WINDOW`) are set and that output is
  still captured;
- `POST /api/services/action` through `server.New`: runs a stored start and
  stop command in `workDir` (marker files prove the directory), returns the
  exact five-key JSON with `application/json` and `Cache-Control: no-store`,
  picks the first service when names repeat, and reports a non-zero exit as
  `200` with `exitCode`. It covers `400` for missing and blank names, a `null`
  body, a bad or missing action, an unknown field, malformed JSON, trailing
  data, no configured command and an oversized body; `404` for an unknown
  service; `500` when the runner cannot start (missing `workDir`); and `405`
  with `Allow: POST` for other methods. A `PUT /api/services` round trip
  persists the three fields on disk and rejects a relative `workDir` with `400`
  while the previous list stays live;
- the run-control dashboard hooks: one `.tile-run` per tile with commands and a
  single `.tile-run-button` pill inside `.tile-bottom` carrying
  `data-action="start"` or `"stop"`, both inline icons
  (`.tile-run-icon-start`/`.tile-run-icon-stop`), a `.tile-run-label`
  (`Start`/`Stop`), `aria-label`/`title` for Start/Stop, a start-only tile
  rendering start and a stop-only tile rendering stop, none for a plain tile,
  the `data-start-command`/`data-stop-command`/`data-workdir` tile attributes,
  `#run-status`, and the `#service-start-command`/`#service-stop-command`/
  `#service-workdir` editor inputs, plus CSS keeping `.tile-run` visible in
  every mode (hidden only in `.tile-ghost` and via `.tile-run-button[hidden]`,
  right-aligned beside `.tile-meta` in `.tile-bottom`, no `.tile-open`), swapping
  icon and label when `data-action="stop"`, hiding `.tile-top` under
  `body.is-reorder-mode`, Stop hover red (`--on-danger`/`--danger-bg` on
  enabled fine-pointer hover, Start keeps accent hover), and a `.run-status` line
  visible in every mode (never mode-gated);
- the theme assets: `#theme-toggle` rendered once with `aria-label`/`title`
  `Switch to light theme` and the sun/moon inline SVGs, `theme.js` loaded in
  `<head>` before both stylesheets and served as JavaScript with
  `doorward.theme`/`localStorage`/`DOMContentLoaded` hooks, and CSS
  `:root`/`:root[data-theme="light"]` token blocks with
  `color-scheme: dark`/`light`, `.theme-toggle`, the new art/scrim/glass/
  online/offline/unknown/star/run/home tokens (70 token names in both palettes,
  parity 70/70) with dark overlay values in both palettes, no `--tile-open-*`
  tokens, and `--tile-accent-ink` mixing toward `--tile-ink-on-art`
  (`TestDashboardThemeAssets`);
- a `redirect: true` service: the bare prefix returning `301` with the query
  preserved, while its subtree forwards the path and rewrites `Host`;
- a normal service prefix forwarding the path unchanged, including
  `/filebrowser` and its bare form;
- `redirect` without `proxy` rejected, and the former reserved prefixes
  `/filebrowser` and `/ascii` accepted as ordinary service prefixes;
- missing `services.json` rendering the `No services yet` empty state with the
  `Right-click anywhere on the dashboard to add your first service.` copy, the
  rail (including the Home lab card) and hamburger hidden, no filter tools and
  no service tiles;
- static assets: `style.css` served as CSS, directories returning `404`, and
  path traversal not leaking files;
- `/electricity` returning `404`;
- `services.json` parsing: valid, empty, malformed, `null`, incomplete, missing,
  and a broken file starting with an empty list;
- the services API through `server.New`: adding and removing a service,
  validation failures, persistence across a restart, a hot-swapped proxy
  prefix, and a redirect round-trip;
- `GET /api/health`: probing a proxy service at its `target`, an absolute tile
  URL as-is and a relative tile as `unknown`, any status below `500` as `up`,
  `5xx` and connection failures as `down`, the 2 s timeout, and an empty list
  encoded as `[]`; the `.tile-health` pill markup in `.tile-top` with
  `.tile-health-label`, `data-health` and long aria/title labels,
  `.tile-checked-text` updating to `Checked just now`, and the Home lab summary
  states including failed-refresh retention;
- a `101` WebSocket upgrade through the logging wrapper, using a raw TCP
  handshake;
- browser tests (in `e2e/`) for `TestContextMenusAndReorderMode` (right-click
  tile vs empty-space context menus, item sets and actions, native menus on
  interactive targets, Add/Edit/Remove/Reorder flows, reorder-mode handles/top
  hiding/focus, `#reorder-done` hidden normally and visible in mode with text
  `Done`/`aria-label="Done reordering"` fixed bottom-right above the footer,
  empty-space menu in mode showing only `Add new tile`, Done and Esc exit hiding
  the button/handles and moving focus to the first tile link, Done
  disabled/guarded while busy, save staying in mode with Done visible, phone 2:1
  and coarse/touch targets including a 44px phone Done button inside the
  viewport),
  `TestShortcutsDialog` (no density/edit controls, `e` does nothing, rows `/`,
  `?`, `Esc`, `Arrow keys`), the single labelled state-aware Start/Stop pill in
  view mode and the status line, Stop-button red hover (`--danger-bg`/
  `--on-danger`) versus Start accent hover (reset on mouse-away), the `.tile-top`
  health pill and favourite star button states (pressed/unpressed, labels,
  counts, removal under Favourites) and the up/down/unknown health labels, the
  Home lab card, route labels, fallback art, top pills and checked text
  (`TestHomeLabSummaryAndEditorialCards`, part of the 29 browser tests), the
  accent, star and ambient hover-glow coverage in `TestTileAccentAndFavoriteStars`
  (including zero `.tile-badge`, two different accent colours producing
  different hover glows with no dark shadow, and reset on mouse-away), the theme
  toggle with persistence and a contrast audit of both themes (54/54 contrast
  pairs, including the dark overlay cards, Home lab, context menu,
  pressed/unpressed star and `.reorder-done` contrast), editing a tile's accent while keeping its
  `redirect`, the desktop rail and mobile drawer (open, focus, Escape, close
  button and backdrop), `TestCategoryFavoriteStars` (star toggle, counts,
  removal, edit preservation, category-filtered 2:1 card, context-menu category
  prefill and reset), the reorder tests entering mode via the context menu, the
  editor flows opened via the context menu, the `?` shortcuts dialog, the drag
  ghost filling its copied width/height, phone 2:1 cards and coarse/touch/tiny
  phone rules, the editor round trip that persists start/stop commands and
  a working directory, and `TestEditorAdaptiveColumns` (3 columns at
  1440x1000 with a ~1080px dialog, Name/URL/Description on one row, proxy
  Prefix/Target and run Start/Stop/Working directory side by side and fieldsets
  spanning the body; 2 columns at 800x900 with a ≤760px dialog, Description on
  the next row and run Working directory below; 1 column at 600x900 with a
  ≤460px dialog and stacked fields; no horizontal overflow, Save/Cancel visible
  and hit-testable, and an unchanged shortcuts-dialog width).

### Runtime smoke test (11 checks)

The smoke test needs PowerShell 7+ and a running doorward; no proxy backend is
required. It works with an empty or populated service list, so it does not need
a `services.json` matching the deployment. Start a spare instance in one
terminal:

```powershell
.\scripts\run-spare.ps1 -Rebuild
```

Then run the test from a second terminal:

```powershell
pwsh -NoProfile -File .\scripts\smoke.ps1 -Base http://127.0.0.1:8080
```

`smoke.ps1` defaults to `http://localhost`, i.e. port 80. It performs 11
read-only checks:

- `GET /` serves the dashboard shell: title, service grid, local CSS/JS links,
  and no CDN reference;
- `GET /api/services` returns a JSON array;
- `GET /` renders one tile per service with the matching state: the empty state
  for an empty list, the filter bar for a populated one;
- the embedded assets: `/css/style.css`, `/css/icons.css` (with `@font-face` and
  Font Awesome 6 Free), `/css/fa-solid-900.woff2` served as `font/woff2`, and
  `/js/icons.js` plus `/js/dashboard.js` served as JavaScript;
- `/css/` returns `404`, so asset directories are never listed;
- `/electricity` returns `404`;
- `POST /api/services` returns `405` before any handler can change state.

It prints `PASS`/`FAIL` per check and exits non-zero if any check fails.

### Browser end-to-end tests

Playwright drives a real Chromium against doorward and stub backends on spare
ports. Nothing touches port 80 or PM2.

```powershell
pwsh -NoProfile -File .\scripts\e2e.ps1
```

```bash
bash scripts/e2e.sh
```

The Go test harness builds the server once, starts the stub backends and a
doorward instance per test on spare ports, runs the browser suite, and tears
everything down. The e2e code is a separate Go module under `e2e/` behind the
`e2e` build tag, so `go test ./...` in the root never downloads Playwright.

The per-test coverage table lives in [`e2e/README.md`](e2e/README.md).

Chromium is installed by the e2e script on first run; there is no separate
browser step. The script runs the pinned Playwright module's `install chromium`
for the version in `e2e/go.mod` (with OS dependencies on CI) and needs neither
a system Node.js nor npm. Playwright caches browsers under
`%LOCALAPPDATA%\ms-playwright` on Windows and `~/.cache/ms-playwright` on
Linux. On Windows, pass `-NoInstall` to skip the idempotent install when the
browser is already cached (set `SKIP_INSTALL=1` on Linux). A minimal local
Linux image may need the same system packages that `scripts/e2e.sh` installs on
CI. The same `bash scripts/e2e.sh` runs in GitHub Actions.

## Project layout

```text
doorward/
├── go.mod                  # module path and Go 1.26
├── main.go                 # entry point: flags, config, http.Server, shutdown
├── internal/
│   ├── config/
│   │   └── config.go       # Config, Load
│   ├── health/
│   │   ├── health.go       # probe client, probe selection, up/down/unknown
│   │   └── health_test.go  # probe semantics and empty-list encoding
│   ├── services/
│   │   ├── service.go      # Service type and validation
│   │   ├── store.go        # live service list: load, atomic save, swap
│   │   └── store_test.go   # services.json parsing and store behaviour
│   ├── proxy/
│   │   └── proxy.go        # reverse proxy, Host rewrite, 502 handling
│   ├── runner/
│   │   ├── runner.go       # OS-shell start/stop runner, timeout, 32 KiB cap
│   │   ├── runner_windows.go # hide the console window (CREATE_NO_WINDOW)
│   │   ├── runner_unix.go  # no console handling on non-Windows
│   │   ├── runner_windows_test.go # hidden-window attributes and output capture
│   │   └── runner_test.go  # runner semantics, timeout and capped buffer
│   ├── web/
│   │   ├── assets.go       # go:embed, template, and static file server
│   │   ├── index.html      # dashboard shell, tile grid and dialogs
│   │   └── public/
│   │       ├── css/        # style.css (theme tokens), icons.css, webfonts, license
│   │       └── js/         # dashboard.js, icons.js, theme.js, tile controls
│   └── server/
│       ├── server.go       # Server, mux build, dashboard, hot swap
│       ├── api.go          # GET/PUT /api/services
│       ├── action.go       # POST /api/services/action
│       ├── health.go       # GET /api/health
│       ├── middleware.go   # request logging and the ResponseWriter wrapper
│       └── server_test.go  # unit and httptest integration tests
├── e2e/                    # separate Go module: Playwright tests and stub backends
├── scripts/
│   ├── smoke.ps1           # 11 read-only checks against a running instance
│   ├── run-spare.ps1       # build and run on 8080 without touching PM2/port 80
│   ├── e2e.ps1             # Playwright runner for Windows
│   └── e2e.sh              # Playwright runner for Linux/macOS and CI
├── .github/
│   └── workflows/
│       └── ci.yml          # gofmt, vet, test, build, e2e
├── .editorconfig           # whitespace and encoding rules
├── .gitattributes          # line endings and binary handling
├── .gitignore
├── README.md
├── CONTRIBUTING.md         # clean-code contract and PR checklist
└── ecosystem.config.js     # optional PM2 app (PORT=80)
```

## Dashboard

The dashboard is a full-bleed, full-height app shell: a 232px rail on desktop,
a 64px header, a scrolling main pane with 30px side padding and a 40px footer.
The header carries the mobile hamburger, a 36px accent-gradient house brand
mark, **Dashboard**, the muted **Home lab** subtitle, and the clock and theme
toggle only. The footer shows the service count, the **LAN only** note and a
**Shortcuts** button. Above 900px the rail is static. At 900px and below it
becomes an off-canvas drawer opened by the hamburger button.

The rail lists **All services** with a count, **Favourites** with a count, and
one entry per category found in the tile list, in first-seen order, each with a
small icon box (categories reuse the first matching tile's icon) and a count
pill. Below the nav, a pinned **Home lab** summary card shows a health donut
(`up/total` with `online` below), a status headline and detail line, and rows
for **Proxied services**, **Categories** and **Favourites**, all counted from
the rendered tiles rather than the active filter. Before the first successful
health refresh it reads `Checking services…` / `Running health checks.` with
`–` online; the first refresh failure shows `Health unavailable` /
`Health check failed.`; after a successful refresh the donut splits up/down/
unknown, the card reads e.g. `All systems nominal` / `Some services need
attention` / `Health check incomplete` / `Health unknown` with a matching
detail. A failed refresh keeps the last known pills and summary.

Selecting a rail item filters the grid, and the text filter keeps refining that
view by tile name. The toolbar holds a single 390px search field (with a `/` key
hint); no matches show `#filter-empty`. Press `/` outside a form field or open
dialog to focus the filter, and Escape to clear the query or leave the field
when it is already empty. Reordering clears both filters first so every tile is
a valid drop target.

Cards form a top-aligned, fixed 2:1 editorial grid:
`repeat(auto-fill, minmax(min(100%, 430px), 1fr))` with 20px gaps,
`grid-auto-rows: auto`, `align-content: start` and `flex: 0 0 auto`. At 1440px
two columns work out to 564×282 cards. Because the grid uses `auto-fill`,
column tracks persist, so a category, favourite or text filter that leaves only
one or two cards keeps the normal column width and 2:1 ratio instead of
stretching a lone card across the pane. Each card has `aspect-ratio: 2 / 1`
with `min-height: 0` and a 23px radius. A cover image fills the whole card
full-bleed behind a dark scrim. Tiles without a
cover generate an accent-tinted `.tile-art` background with an oversized,
rotated watermark of the service icon. The bottom-left title block holds a 44px
accent-tinted `.tile-icon` tile, the 30px tile name and the wrapping
description (max `52ch`). The top overlay holds the uppercase category glass
pill at the left and, at the right, the health pill (`Online`/`Offline`/
`Unknown` with its dot) followed by the favourite star button. The bottom
action bar holds `.tile-meta` (route label and checked time) on the left and the
conditional labelled Start/Stop pill on the right; there is no separate Open
button because the whole card is the anchor link and the meta/overlay passes
clicks through. The route label is the tile URL when it starts with `/`, otherwise
the proxy prefix when set, otherwise the literal `External link`; an absolute
external host is never rendered. After a health refresh matches the tile, the
checked text changes from `Checking…` to `Checked just now`.

On fine-pointer hover a tile lifts 3px, takes an accent border and emits an
accent-coloured ambient glow (outer ring/glow plus inset glow) built from the
tile's `--tile-accent` (falling back to the default accent), so different
accents light differently; cover images zoom slightly and plain art watermarks
rotate/scale. The base `--tile-shadow` remains when not hovered, drag ghosts
keep their normal shadow, and touch devices get no hover transform. Hovering a
Stop run pill turns it red (`--on-danger` text on `--danger-bg` background and
border); Start keeps its accent hover, disabled buttons do not react, and the
effect is limited to `(hover: hover) and (pointer: fine)` devices.

The favourite star is always present in `.tile-status` after the health pill,
outside the tile link: a 28px glass circle button (24px on phone layouts) with
`data-action="favorite"`, `aria-pressed="true"` or `"false"`, `aria-label` `Add
<name> to favourites` / `Remove <name> from favourites` and a matching `title`.
Its inline star SVG is an outline when unpressed and fills in `--tile-star` when
pressed. It is a view-mode button: clicking it disables the button while in
flight, GETs `/api/services`, checks the tile identity, flips `favorite` in that
list, PUTs the list and updates the tile without reloading — `data-favorite`,
`aria-pressed`, labels and title, `#count-favorites` and `#home-favorites`.
Removing a favourite while the **Favourites** tab is active hides the tile
(showing `#filter-empty` if nothing else matches). The toolbar status line
reports `Added <name> to favourites.` or `Removed <name> from favourites.`, with
the error tone on failure. The star is hidden with the rest of `.tile-top`
while reordering (`body.is-reorder-mode`) and in the drag ghost. There is no
Proxied card tag; the Home lab **Proxied services** row still counts proxied
tiles, and proxy routing and health matching are unchanged.

The drawer closes on Escape, a backdrop click, its close button or any rail
selection. Opening it moves focus to the first rail item and traps Tab inside;
closing returns focus to the hamburger. The shell locks document scrolling and
scrolls only the main pane, so the page never scrolls behind the drawer.

Cards stay 2:1 at every breakpoint. At 640px and below the grid is
single-column and cards keep `aspect-ratio: 2 / 1` with `min-height: 0` while
the internals tighten: a 36px icon, 22px name, 0.75rem description clamped to 2
lines with the full text in its `title`, 24px health pill and star button, 60px
bottom clearance and bottom actions at 14px sides / 12px bottom, with the
checked meta, header brand mark and subtitle hidden. A final `(max-width:
640px) and (pointer: coarse)` override keeps 44px run-pill targets while
restoring the phone padding/top/bottom geometry. At `max-width: 360px` tiny
phones hide the description and route, right-align the bottom action bar, cap
the category pill at 84px and use 58px bottom clearance. Coarse pointers get
44px controls and extra bottom-bar clearance.

Right-click management uses `#context-menu` (`role="menu"`, hidden). On empty
dashboard space the menu opens with `aria-label="Dashboard actions"` and shows
**Add new tile**, plus **Reorder tiles** only when the grid has at least one
tile and reorder mode is not active (the reorder item is always labelled
**Reorder tiles**). While reorder mode is active the empty-space menu shows only
**Add new tile**. Right-clicking a tile opens the tile menu with
`aria-label="Tile actions"` showing **Edit tile** and **Remove tile** (danger
styling). Right-clicks inside inputs, textareas, selects, editable content,
links and buttons keep the browser's native menu, as do open dialogs or an
active drag. The menu is `position: fixed`, clamped 8px inside the viewport,
focuses its first visible enabled item, cycles with ArrowUp/ArrowDown and
Home/End, closes with Tab or an outside pointerdown, main scroll, window
resize/blur, and Escape closes it and restores focus. **Add new tile** opens the
editor (prefilling Category when a category tab is active); **Edit tile** loads
the tile's stored values; **Remove tile** opens the confirmation dialog.

**Reorder tiles** enters `body.is-reorder-mode`: the drag handles appear in
each tile's top-left corner, the top overlay (category pill, health pill and
star) hides, `#reorder-status` shows the drag/arrow-key hint, and a fixed
bottom-right accent button `#reorder-done` appears (text **Done**,
`aria-label="Done reordering"`; hidden outside reorder mode). Focus moves to the
first handle; dragging a handle shows a ghost sized to the source card and
reorders live (appending at the grid end), and the keyboard arrows move the
focused tile. An active filter is cleared before a move. Saving persists the
whole list through `PUT /api/services`, stays in reorder mode with `Order
saved.` (the Done button stays visible and is disabled while the save is in
flight), and rolls back with an error status on failure. Clicking **Done** or
pressing Escape (when no menu, dialog, drawer, filter interaction, drag or
editable field applies) exits, hides the Done button and handles, clears the
reorder status, and moves focus to the first tile link when focus was on Done or
a handle. The Done button is fixed at `right: 30px; bottom: 56px` with accent
styling (min-height 42px, padding 0 20px, accent/on-accent, focus outline,
hover/active accent-strong, disabled dimmed); it moves to right 18px/bottom 58px
at ≤900px, right 16px/bottom 70px plus safe-area at ≤640px, and is 44px high
with padding 0 22px on coarse pointers (bottom 74px plus safe-area on coarse
phones). Hover, focus and touch never reveal handles; the drag ghost keeps the
card art, title/description and bottom action bar while hiding the handle and
run pill, with the top overlay still hidden by reorder mode.

An empty list renders `#empty-state` with **No services yet** and the copy
`Right-click anywhere on the dashboard to add your first service.`; the rail
(including the Home lab card), hamburger, search tools and status lines are
absent, and right-clicking the empty dashboard opens `#context-menu` with only
**Add new tile** (no **Reorder tiles**).

The clock is a local `Intl.DateTimeFormat` readout and is hidden on narrow
screens. The footer's **Shortcuts** button, or the `?` key, opens
`#shortcuts-dialog`; its rows are `/` Focus the service filter, `?` Open this
shortcuts dialog, `Esc` Close the dialog, drawer, filter or menus, and `Arrow
keys` Move the focused tile while reordering. Escape also exits reorder mode
when no menu, dialog, drawer/filter interaction, active drag or editable field
applies. Pressing `e` does nothing.

The service editor adds **Description** and **Category**; it has no favourite
checkbox. A description is trimmed on save, must be no longer than 120
characters, and is left out of `services.json` when empty; it wraps across
lines in the bottom-left title block under the tile name (max `52ch`). A
category is trimmed on save, must be no longer than 40 characters, and is left
out of `services.json` when empty; it renders as the top-left category pill.
Favourites are toggled with the tile's star button in view mode; editing
preserves the stored `favorite` value (new tiles start unfavourited), so opening
and saving an edit never clears a starred tile. None of these fields changes
routing or health. Plain cards place the service icon in the accent-tinted
`.tile-icon` tile beside the name; the generated `.tile-art` behind it carries
the oversized watermark.

Tiles whose service has a `startCommand` or `stopCommand` carry one
state-aware labelled Start/Stop pill in the bottom action bar, outside the tile
link. It is visible in every mode and is hidden only from the drag ghost and
when the command the current state needs is not configured; a tile with no
commands renders no pill at all. The button
shows a play icon and `Start` while the service is not up and a square icon and
`Stop` while `GET /api/health` reports it `up` (an `unknown` status leaves the
state alone), swapping both through `data-action="stop"`; its `aria-label`
and `title` read `Start <name>`/`Start` or `Stop <name>`/`Stop`. Clicking it disables that
tile's run button while the request is in flight and POSTs
`/api/services/action` with the button's current action, writing progress and
results to the toolbar's `#run-status` line: `Starting X…` or `Stopping X…`
while waiting, then `Started X.` or `Stopped X.` on a zero exit, or
`Started X (command still running).` / `Stopped X (command still running).`
when the 10-second wait expires, or `Start failed (exit N): snippet` /
`Stop failed (exit N): snippet` on a non-zero exit (with a trailing `.` when the
command printed nothing; the snippet collapses whitespace and is cut at 160
characters with `…`). HTTP or network failures show the API's plain-text
message in red.
The status line stays visible in every mode and collapses when empty. After a
successful start or stop the button flips optimistically, and
after every request — success or failure — the tile health pills, Home lab
summary and toggle refresh from `GET /api/health`, which brings the pill back in
line with the service state.

The editor's **Optional start/stop commands** fieldset holds **Start command**
(`#service-start-command`), **Stop command** (`#service-stop-command`) and
**Working directory** (`#service-workdir`). Both commands are trimmed on save,
must be no longer than 500 characters, and are left out of `services.json` when
empty; the working directory is trimmed too, must be an absolute path for the
OS doorward runs on (for example `C:\Apps\MyService` on Windows or
`/srv/my-service` elsewhere), and is left out when empty. Leaving a command
empty hides the pill whenever the current state needs that command; leaving
the working directory empty runs
commands in doorward's own working directory. Editing a tile and reordering the
list preserve all three fields. Anyone who can open the dashboard can run the
configured commands; see [Security](#security).

The editor also has a **Cover image** picker with a preview and a **Remove
cover** action. Choosing an image center-crops it to 2:1, draws it at 800×400
and encodes it as WebP (JPEG fallback) within the 300 KiB cap. A tile with a
cover shows the image full-bleed across the whole card behind the dark scrim,
with the title/description block, top status pills and bottom action bar on top;
tiles without a cover get the generated accent `.tile-art` fallback instead.

The Add/Edit service dialog (`#service-editor`) adapts to the viewport in 1, 2
or 3 columns. Below 700px (including phones) it stays `min(460px, 92vw)` wide
with `.editor-body` as a 1-column CSS grid; from 700px it widens to
`min(760px, 92vw)` and uses 2 columns; from 1100px it widens to
`min(1080px, 92vw)` and uses 3. The title and both fieldsets span every column
(`grid-column: 1 / -1`). Each fieldset keeps its legend/hints outside a
`.editor-fieldset-fields` wrapper that follows the same column count: the proxy
fieldset's Prefix and Target sit side by side from 700px, and the run fieldset's
Start/Stop/Working directory are 2 columns with Working directory on the next
row at 700px and all three in one row at 1100px. Only `#service-editor`
adapts, so `#confirm-dialog` (`min(420px, 92vw)`) and `#shortcuts-dialog`
(`min(460px, 92vw)`) keep their widths and stay single column. The editor body
still scrolls independently under the pinned Save/Cancel footer, and mobile/touch
visual-viewport pinning is unchanged.

### Theme

A theme toggle sits in the header's top-right `.header-meta` row, next to the
clock: `#theme-toggle` renders inline sun and moon SVGs (no icon font or network
request) and switches between the default greyish-dark
palette and a light one. The choice persists in
`localStorage["doorward.theme"]` as `light` or `dark` and applies to
`<html data-theme="...">`; the toggle's `aria-label` and `title` name the
action it will take (`Switch to light theme` in dark mode, `Switch to dark
theme` in light mode). `theme.js` is a classic script loaded in `<head>` before
the stylesheets, so the saved theme applies before first paint; if storage is
unavailable the current page still toggles and falls back to dark.

Both palettes are CSS custom-property token blocks — `:root` for the greyish
dark default and `:root[data-theme="light"]` for light — defining the same token
names, each with a matching `color-scheme`, and the rest of `style.css` reads
only those tokens or `var()`/`color-mix()` values derived from them; there are
no hardcoded colours outside the token blocks. Both palettes define the same 70
token names (parity 70/70). The tile overlay cards are deliberately dark in both
themes: the art, scrim, glass, health pill, star and run-pill tokens keep the
same dark values under `:root[data-theme="light"]`, while the shell, rail, Home
lab card and tools use the light palette. Tokens cover the card art and scrim
(`--tile-art-bg`, `--tile-art-glow`, `--tile-border`, `--tile-border-strong`,
`--tile-shadow`, `--tile-scrim-*`), overlay and glass surfaces
(`--tile-overlay-*`, `--tile-glass-*`), status pills
(`--tile-online-*`, `--tile-offline-*`, `--tile-unknown-*`), the star and run
pill (`--tile-star`, `--tile-run-*`), the light art ink
(`--tile-ink-on-art`, `#ffffff`) and the Home lab card (`--home-card-bg`,
`--home-card-glow`). The former `--tile-open-*` tokens are removed. Hover
glows reuse `--tile-accent` (and the default accent) with no new tokens. Contrast meets WCAG 2.2 AA in both themes: normal text at
least 4.5:1, large text at least 3:1, and UI, focus and status indicators at
least 3:1. A tile's `--tile-accent-ink` mixes the per-tile accent 62% toward
`--tile-ink-on-art` in both themes, so accent-coloured icons, focus rings, run
accents and pills stay readable on the dark card art in either shell. The
theme assets are embedded and local, so the dashboard still renders offline.

## Adding a service

Every service is data, including File Browser and ASCII Studio. The dashboard
has no toolbar add/edit/remove controls: right-click empty dashboard space and
choose **Add new tile** to open the editor, right-click a tile and choose
**Edit tile** or **Remove tile**, and use **Reorder tiles** to enter reorder
mode. The `PUT /api/services` API stays open to anyone who can reach the port;
the context menu is a convenience, not authentication. On a fresh install the
**No services yet** panel says `Right-click anywhere on the dashboard to add
your first service.`, so the first entry needs no hand-written JSON. Choose
**Add new tile**, type the name and URL, and pick an icon from the searchable
Font Awesome picker; the full class is stored automatically. When **Add new
tile** is opened from a category tab, **Category** is prefilled with that
category; opening it from **All services** or **Favourites** (including a
text-only filter) starts with an empty category, editing a tile preserves its
stored category, and closing or resetting the editor clears the field. The
**Accent colour** field preloads the tile's accent or the default white
`#ffffff`; choose another colour to tint that tile, and leaving the default
keeps `accent` out of the saved file. Use **Description** for an optional
wrapping subtitle (up to 120 characters) shown under the tile name and
**Category** to group the tile in the rail and show its top-left pill (up to 40
characters). Favourites are toggled with the tile's star button in view mode;
the editor has no favourite checkbox and preserves the stored favourite when
editing, with new tiles starting unfavourited. Choose a **Cover image** to
centre-crop it to 2:1 at 800×400 and attach its preview; **Choose image**
replaces it and **Remove cover** clears it, leaving `cover` out of the saved
file. In the **Optional start/stop commands** fieldset, fill **Start command**
and/or **Stop command** (up to 500 characters each) to enable the tile's
labelled Start/Stop pill, and set **Working directory** to the absolute
directory the commands should run in
(for example `C:\Apps\MyService` on Windows or `/srv/my-service` elsewhere;
leave it empty for doorward's own working directory). The editor trims all
three fields and omits any left empty from `services.json`, so an empty command
hides that action on the pill. To proxy a prefix,
fill in **Prefix** and **Target origin** as well. Tick the **Redirect** box
when the backend only serves the trailing-slash form, as ASCII Studio does: the
bare prefix then `301`s to `<prefix>/` with the query preserved, while
`<prefix>/` proxies. Leave it clear, as File Browser does, to proxy the bare
prefix too. The tile and the route work as soon as the dialog closes, because
the save goes through `PUT /api/services` and lands in `services.json`; the
page reloads after the save.

Every tile whose service has a start or stop command shows its single
state-aware labelled Start/Stop pill in the bottom action bar in every mode: a
play icon and `Start` while the service is not up, a square icon and `Stop`
while health reports it `up`, hidden when the command the current state needs
is not configured. Every tile also carries the top-right favourite star button
beside the health pill, outside the tile link; no Proxied card tag is rendered,
though the Home lab **Proxied services** row still counts proxied tiles. The
star and pill are described under [Dashboard](#dashboard).

Each tile also carries a health pill in that top-right status group, outside
the tile link. It starts as `Unknown` (grey) and, on load, every 30 seconds and
when the tab becomes visible, `dashboard.js` reads `GET /api/health` and shows
`Online` (green), `Offline` (red) or `Unknown` (grey) with a dot, update the
tile's checked text (`Checking…` → `Checked just now`) and refresh the Home lab
card. Its accessible label ends with `Online`, `Offline` or `Health unknown`. The pill is a readout only: it never gates the link or the
proxy route, and if the API is unreachable the pills keep their last state.

Once at least one service exists, the filter box and the rail's filters are
available; see [Dashboard](#dashboard) for how they combine. Right-click a tile
and choose **Edit tile** to change it or **Remove tile** to delete it after
confirmation; right-click empty space for **Add new tile** or **Reorder tiles**.
Remove only deletes the entry, not the backend; save and remove errors appear
inline in the dialogs instead of a native `alert()`.

Right-click empty dashboard space and choose **Reorder tiles** to enter reorder
mode. Drag a handle to move its tile, or focus the handle and press the arrow
keys; an active filter is cleared before the move. The dragged tile follows the
pointer, and a successful save stays in reorder mode with an `Order saved.`
status, so several tiles can be reordered in one session. Reordering saves the
whole list through the same `PUT`, so the order is the `services.json` array
order; a failed save restores the previous order and shows an inline status
above the grid instead of a native `alert()`. Click **Done** (`#reorder-done`,
fixed bottom-right) or press Escape to exit reorder mode; the empty-space menu
shows only **Add new tile** while reorder mode is active.

A code change is only needed for a route the dashboard cannot express: an
embedded asset or custom handler that is not a per-service reverse proxy, a
route that must exist before any tile does, or a change to the dashboard itself.

1. **Route it.** Add the handler in `internal/server/server.go` and register its
   pattern there. A per-service backend needs none of this: `proxy` and `target`
   in `services.json` build the proxy. Forward any path you do handle unchanged
   — do not `StripPrefix` unless the app's own base path says otherwise.
2. **Give it a tile.** Nothing else is needed for a proxied service: its
   `services.json` entry is both the tile and the route. The tile list is
   entirely data, with no compiled-in defaults.
3. **Add an e2e check.** Extend the Playwright suite under `e2e/` so a real
   browser exercises the tile and the destination, using the stub backends.
4. **Keep the smoke test self-contained.** `scripts/smoke.ps1` covers only
   built-in routes; a new built-in route can gain a GET there, but per-service
   proxy coverage belongs in e2e, where stub backends provide deterministic
   targets.

Proxy targets never need an environment variable: they live in `services.json`
and are validated by `services.Validate` before they can be registered. `PORT`
is the only environment setting.

## Security

doorward is a local-network convenience, not an internet service. It has no
authentication, no authorization, no TLS and no rate limiting, and by default it
listens on every interface (`:PORT`). Anyone who can reach the port can reach the dashboard
and every configured proxy, and can also change the service list and its proxy
routes through the dashboard or `PUT /api/services`, pointing a prefix at
another backend or removing a tile.

The dashboard can also execute the start/stop commands stored in
`services.json` through the OS shell, with no authentication or authorization.
Anyone who can reach the port can trigger a configured command from a tile or
through `POST /api/services/action`, and can edit the commands and working
directory through the dashboard editor or `PUT /api/services` — which amounts
to arbitrary shell execution with doorward's own OS privileges. Commands always
come from the stored service list, never from the action request, and the
10-second timeout returns while leaving a long-running command alive rather
than killing it. Only configure commands and working directories you trust.
That makes the LAN-only guidance below more important, not less: do not forward
port 80 on your router, do not put it on a public IP, and do not treat the
proxy as protection for FileBrowser. If you need remote access, use a VPN or an
SSH tunnel and keep doorward on the LAN. The
read-only `GET /api/health` probes the configured proxy targets and absolute
tile URLs, so those hosts receive a `GET` from doorward; it adds no
authentication or request input and never changes a route. Each backend keeps
whatever protection it already has; doorward adds none.

### Windows Firewall

Local requests to `http://localhost` work without a firewall rule. Other devices
on the LAN need an inbound rule for TCP 80. Run PowerShell **as Administrator**:

```powershell
# Remove block rules Windows created when the firewall prompt was dismissed.
Get-NetFirewallRule -DisplayName 'doorward.exe' -ErrorAction SilentlyContinue |
    Remove-NetFirewallRule

# Allow inbound TCP 80 for the executable on the active network profile.
$exe = 'C:\doorward\doorward.exe'   # use the real path
$netProfile = (Get-NetConnectionProfile | Select-Object -First 1).NetworkCategory
if ($netProfile -eq 'DomainAuthenticated') { $netProfile = 'Domain' }
New-NetFirewallRule -DisplayName 'doorward.exe' -Direction Inbound -Program $exe `
    -Protocol TCP -LocalPort 80 -Action Allow -Profile $netProfile
```

The first command is safe to re-run: it removes both stale block rules and an
older allow rule with the same display name. If the machine has several active
networks (VPN, Hyper-V), run `Get-NetConnectionProfile`, then pass the LAN
adapter's profile explicitly, for example `-Profile Private` or
`-Profile Public`.

Windows may create block rules when you dismiss the firewall prompt. Localhost
still works, so the dashboard looks fine while every other device times out.
Rules are also keyed to the program **path**: a binary rebuilt into a different
directory, a `go run` temporary binary, or a copy on another drive needs its own
allow rule. Rebuilding in place at the same path reuses the existing rule.

The same change in the GUI:

1. Press `Win+R`, type `wf.msc`, and open **Windows Defender Firewall with
   Advanced Security**.
2. Open **Inbound Rules** and find every `doorward.exe` entry with a red block
   icon.
3. Delete those entries.
4. Click **New Rule…** → **Program** → browse to `doorward.exe` →
   **Allow the connection** → tick the active profile (usually **Public** on a
   home network) → name it `doorward.exe` → **Finish**.

## Troubleshooting

### `/ascii/` returns `502`

doorward could not connect to the `target` of the ASCII Studio entry in
`services.json` (2710 in the example). Check that the Vite dev server is running
there. Vite defaults to 5173 when started without the project's port setting;
either start ASCII Studio on the target port or change the entry's `target` to
its real origin and restart doorward. The backend must still serve base
`/ascii/`, otherwise you get `404`s rather than `502`s. The doorward log shows
the failing dial, for example
`proxy GET /ascii/: dial tcp 127.0.0.1:2710: connect: connection refused` (the
wording varies by OS).

### `/filebrowser/` returns `502`

FileBrowser is not listening on the `target` of the File Browser entry in
`services.json` (2711 in the example), or that target points somewhere else.
Check `pm2 list`, start `filebrowser-q`, and confirm the backend directly:

```powershell
curl.exe http://127.0.0.1:2711/filebrowser/health
```

A healthy backend returns JSON containing `"ok"`. A FileBrowser `baseURL` other
than `/filebrowser` produces `404`s for pages and assets, not a `502`.

### `/pharloom/` returns `502`

Pharloom Map is not listening on the `target` of the Pharloom Map entry in
`services.json` (2715 in the example). Check `pm2 list`, start or restart
`pharloom-map`, and confirm the backend directly:

```powershell
curl.exe http://127.0.0.1:2715/pharloom/api/health
```

A healthy backend returns `{"ok":true}`. A backend started without
`BASE_PATH=/pharloom` serves the root instead and produces `404`s through the
proxy rather than a `502`.

### `/hallownest/` returns `502`

Hallownest Map is not listening on the `target` of the Hallownest Map entry in
`services.json` (2716 in the example). Check `pm2 list`, start or restart
`hallownest-map`, and confirm the backend directly:

```powershell
curl.exe http://127.0.0.1:2716/hallownest/api/health
```

A healthy backend returns `{"ok":true}`. A backend started without
`BASE_PATH=/hallownest` serves the root instead and produces `404`s through the
proxy rather than a `502`.

### A service prefix returns `404`

A tile alone is only a link. The route exists only when its entry also has both
`proxy` and `target`, so check `GET /api/services` (or the file) and add the
pair. After a manual edit of `services.json`, restart doorward; only saves made
through the dashboard hot-swap the routes.

### A tile health pill reads Offline or Unknown

The pill is advisory, not a liveness guarantee. `Offline` (red) means the last probe got a
`5xx` or failed to connect, hit a TLS error, or exceeded the 2 second timeout; a
slow backend can be offline even when a browser eventually loads it. `Unknown`
(grey) means no probe has produced a result yet, or the tile is a relative URL
with no `proxy`, so there is no independent backend to check. A service with
`proxy` and `target` is probed at its target, not at its tile URL. Ask the API
directly:

```powershell
curl.exe http://127.0.0.1:8080/api/health
```

### `EADDRINUSE` on port 80

Another process owns port 80 — often the old `home-dashboard`. Find it:

```powershell
Get-NetTCPConnection -LocalPort 80 -State Listen |
    Select-Object LocalAddress, OwningProcess,
        @{ n = 'Process'; e = { (Get-Process -Id $_.OwningProcess).ProcessName } }
```

Then stop that process (`pm2 stop home-dashboard`, or
`Stop-Process -Id <pid>`). On Linux, `sudo ss -ltnp 'sport = :80'` shows the
owner. doorward logs the bind error and exits non-zero; it does not retry.

### LAN access is blocked

If `http://<lan-ip>/` works on the host but another device times out, the cause
is usually the firewall rule above, or Wi-Fi client/AP isolation. Guest
networks and some mesh access points block client-to-client traffic. Confirm the
host's LAN address with `ipconfig` (`ip addr` on Linux), and test the same URL
from the host to separate a bind problem from a firewall problem. A rule for
**Public** does not apply when the network is classified **Private**, so match
the active profile.

### WebSocket failures behind another proxy

doorward forwards `Upgrade` and `Connection`; if nginx, Apache, Caddy or a
tunnel sits in front, that proxy must forward the upgrade headers and must not
buffer the response. Bypass the outer proxy with a direct WebSocket client or
the e2e raw-handshake test: if the handshake passes there, the outer proxy is
the cause. Vite HMR also needs its `vite-hmr` subprotocol offered by the client.

## License

License: not chosen yet — the repository owner must add one before publishing.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the clean-code contract, commit
style, and pull-request checklist.
