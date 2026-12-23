# doorward

doorward is a single-binary local reverse proxy and home portal written in Go
with only the standard library. It owns one port, serves a dark dashboard of
service tiles, and forwards the proxy prefixes defined in `services.json` to
the apps behind them. In this deployment that list points `/filebrowser`,
`/ascii/`, `/pharloom/` and `/hallownest/` at FileBrowser, ASCII Studio,
Pharloom Map and Hallownest Map — so the browser sees one origin and no backend
needs a rebuild.

- **One port, one origin** — the dashboard and every proxied app share the same
  host and port, with no CORS or cookie-scope surprises.
- **Data-driven services** — every tile, prefix and target comes from
  `services.json`; no service route is hardcoded in the binary.
- **Prefix-preserving proxy** — FileBrowser keeps `/filebrowser`, Vite keeps
  `/ascii/`, Pharloom Map keeps `/pharloom/` and Hallownest Map keeps
  `/hallownest/`; their generated asset URLs keep working.
- **WebSocket passthrough** — FileBrowser uploads and Vite HMR survive the
  proxy, including the `101 Switching Protocols` upgrade.
- **Stdlib only** — no runtime dependencies; the dashboard template, CSS and
  JS are embedded in the executable.
- **Runtime-editable services** — add, edit, remove, group, favourite, recolour
  and reorder tiles from the dashboard itself, persisted to `services.json` next
  to the executable. A tile can also claim a proxy prefix that starts working
  without a restart.
- **Tile health dots** — each tile carries a server-probed dot: green when the
  backend answered, red when the probe failed, and grey until a probe can check
  it (a relative tile with no proxy stays grey). `GET /api/health` refreshes it
  on load, every 30 seconds and when the tab becomes visible.
- **Full-bleed app shell** — a header with the clock, density toggle and
  **Edit**, a vertical rail on desktop and an off-canvas drawer at 900px and
  below, plus recents, category and favourite filters and a `?` shortcuts
  dialog. The footer keeps the service count and the LAN reminder.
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
`baseURL: "/filebrowser"`, Pharloom Map with `BASE_PATH=/pharloom` and
Hallownest Map with `BASE_PATH=/hallownest`; stripping those prefixes at the
proxy makes the first HTML page load, then breaks every absolute asset URL the
app emits. doorward forwards each configured prefix untouched and leaves the
backends' own configuration alone. It replaces the earlier Express
`home-dashboard` with one Go binary; the deployment's `services.json`
reproduces the same tiles and routes and adds the Pharloom Map and Hallownest
Map tiles.

## Architecture

```text
Browser ──► http://<host>:80 ──► doorward (Go net/http)
                                   │
              ┌────────────────────┼──────────────────────┬───────────────────────┬───────────────────────┐
              ▼                    ▼                      ▼                       ▼                       ▼
      embedded dashboard    127.0.0.1:2711         127.0.0.1:2710          127.0.0.1:2715          127.0.0.1:2716
      GET /                 FileBrowser             Vite / ASCII Studio     Pharloom Map            Hallownest Map
      /css/*, /js/*         baseURL /filebrowser     base /ascii/            BASE_PATH /pharloom     BASE_PATH /hallownest
```

doorward listens on `:PORT` (every interface) by default; the optional `-host`
flag narrows that bind address. The four backend columns are
entries in the deployment's `services.json`; only the dashboard and its assets
are compiled in. Every proxy route defined by a service rewrites `Host` to its
backend and leaves the path and query unchanged. A dead backend produces `502
bad gateway`; it does not stop the process. The Router Admin tile in the
deployment's list is a plain external link, not a proxy route.

The service list is live state and the only source of tiles and proxy routes:
the dashboard's add/edit/remove/reorder controls call `/api/services`, and a
successful `PUT` writes `services.json` and swaps in a rebuilt mux, so the tiles
and routes change on the next request. Reordering changes the array order of
`services.json`, which is the tile order.

| Route                        | Methods   | Behaviour                                                                                    |
| ---------------------------- | --------- | -------------------------------------------------------------------------------------------- |
| `/`                          | `GET`     | Dashboard HTML from the embedded template; tiles come from the live service list.            |
| `/api/services`              | `GET`     | Current service list as JSON (`[]` when empty).                                              |
| `/api/services`              | `PUT`     | Replaces the whole list, writes `services.json`, hot-swaps the proxy routes; `400`/`500`.    |
| `/api/health`                | `GET`     | Probes every service and returns per-tile `up`/`down`/`unknown` as JSON.                     |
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
  `/pharloom/` and `/hallownest/` work once those service entries exist and
  their backends listen on their targets (2711, 2710, 2715 and 2716 in the
  example).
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
**No services yet** empty state because there is no `services.json`; choose
**Edit** in the header to reveal the **Add service** tile and create the first
entry, or create the file before starting the server. The proxied entries (such
as `/filebrowser`, `/ascii/`, `/pharloom/` and `/hallownest/`) work once those
entries exist and the backends listen on their targets (2711, 2710, 2715 and
2716 in the example). Press `Ctrl+C` to stop it cleanly.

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
    "name": "Demo App",
    "url": "/demo/",
    "icon": "fa-solid fa-flask",
    "accent": "#ff8800",
    "proxy": "/demo",
    "target": "http://127.0.0.1:3000"
  }
]
```

`name` is the tile label, `url` is absolute or root-relative, and `icon` is a
[Font Awesome](https://fontawesome.com/) class such as `fa-solid fa-folder`. All
three must be non-blank. The first five entries mirror the live deployment:
Router Admin is a plain link, while File Browser, ASCII Studio, Pharloom Map
and Hallownest Map are proxied backends (Pharloom Map and Hallownest Map are
Express apps that keep their own `BASE_PATH=/pharloom` and `BASE_PATH=/hallownest`;
bare `/pharloom` and `/hallownest` redirect to their trailing-slash forms). The
sixth adds an example proxied app on `/demo`.

`accent` is optional: a `#rrggbb` colour (six hex digits, case-insensitive) that
tints that tile's icon, hover background, Proxied badge and Copy URL hover.
Leave it out for the default white `#ffffff`. The editor preserves an existing
accent and writes a custom one; saving the default omits it from the file.

`category` and `favorite` are optional metadata that do not affect routing or
health. `category` is a string of at most 40 characters with no leading or
trailing whitespace; the editor trims it, and an empty category is omitted from
the file. It renders as a small label under the tile name, adds the tile to that
category in the rail, and becomes a suggestion in the editor. `favorite` is a
boolean: `true` puts a star on the tile and lists it under **Favourites**, while
`false` or an unset value is omitted. Existing records without either field keep
working unchanged.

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
form, and for apps such as Pharloom Map and Hallownest Map that serve a base
path only with a trailing slash; ASCII Studio, Pharloom Map and Hallownest Map
above are the examples. The default, `false`, proxies both the bare prefix and
the subtree.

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

The live deployment also carries Pharloom Map and Hallownest Map as further
proxied entries next to File Browser and ASCII Studio:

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

Both were appended through `PUT /api/services` (which persists the list and
hot-swaps the route) and required no doorward rebuild: `/pharloom` and
`/hallownest` redirect to their trailing-slash forms, and each backend keeps its
own base path (`/pharloom`, `/hallownest`).

### Services API

`GET /api/services` returns the live list as `application/json`; an empty list
is `[]`, never `null`. `PUT /api/services` takes the complete list with the same
shape as `services.json`, validates it, persists it and hot-swaps the routes.
The response is the saved list as JSON. Each entry may carry the optional
`redirect` boolean; it is valid only with `proxy` and `target`, and a redirect
without a proxy is rejected with `400`. The optional `accent` string must be a
`#rrggbb` colour; any other value is also rejected with `400`. The optional
`category` string is empty or 1-40 characters with no surrounding whitespace,
and `favorite` is an optional boolean. A category that breaks those rules is
rejected with `400` naming the field; an empty category and a false favourite
are accepted and omitted from the saved list.

| Status | Meaning                                                                                       |
| ------ | --------------------------------------------------------------------------------------------- |
| `200`  | `GET`: the current list. `PUT`: the saved list; the file and routes are updated.              |
| `400`  | Malformed JSON, an unknown field, trailing data, `null`, or a list that fails validation.     |
| `500`  | `could not save services` — the file cannot be written; the old list and file stay live.      |
| `405`  | Any other method, such as `POST`; a `GET` pattern also serves `HEAD`.                         |

Errors are `text/plain` and name the offending field where possible. The request
body is capped at 1 MiB; a larger `PUT` fails with `400`. The API has no
authentication, so anyone who can reach the port can rewrite the list (see
[Security](#security)).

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

The dashboard uses this endpoint for each tile's health dot: it refreshes on
load, every 30 seconds and when the tab becomes visible, and keeps the last
known dots if a request fails. The dot is a readout only and never gates the
link or the proxy route.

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
- the app-shell markup: header clock and density toggle, rail, drawer toggle and
  backdrop, main grid, and footer shortcuts;
- the filter bar, rail filters and category hooks, filter status and no-match
  hooks, the remove confirmation dialog, and the reorder handles, hint and
  status hooks on a non-empty dashboard;
- dashboard markup for the per-tile accent hooks (`#service-accent`,
  `data-accent`, `--tile-accent`), the Proxied badge and Copy URL, plus the
  accent rules living in `style.css` rather than an inline `<style>` block;
- `accent` parsing and validation: a `#rrggbb` round trip, uppercase values
  preserved, invalid values rejected with a field-naming message, and a
  `PUT /api/services` save that persists the colour and rejects a bad one with
  `400`;
- `category` and `favorite` parsing and validation: the category/favourite tile
  hooks, a `PUT /api/services` round trip that persists both fields, a
  40-character category accepted, and surrounding whitespace or a longer value
  rejected with a field-naming message and `400`;
- a `redirect: true` service: the bare prefix returning `301` with the query
  preserved, while its subtree forwards the path and rewrites `Host`;
- a normal service prefix forwarding the path unchanged, including
  `/filebrowser` and its bare form;
- `redirect` without `proxy` rejected, and the former reserved prefixes
  `/filebrowser` and `/ascii` accepted as ordinary service prefixes;
- missing `services.json` rendering the `No services yet` empty state, with the
  rail and hamburger hidden, no filter bar and no service tiles;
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
  encoded as `[]`;
- a `101` WebSocket upgrade through the logging wrapper, using a raw TCP
  handshake;
- browser tests (in `e2e/`) for view-mode Copy URL, the Proxied badge and the
  up/down/unknown health dots, editing a tile's accent while keeping its
  `redirect`, the desktop rail and mobile drawer (open, focus, Escape, close
  button and backdrop), category/favourite/recents, density persistence and the
  `?` shortcuts dialog.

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
│   ├── web/
│   │   ├── assets.go       # go:embed, template, and static file server
│   │   ├── index.html      # dashboard shell, tile grid and dialogs
│   │   └── public/
│   │       ├── css/        # style.css, icons.css, webfonts, Font Awesome license
│   │       └── js/         # dashboard editor, icon catalogue and tile controls
│   └── server/
│       ├── server.go       # Server, mux build, dashboard, hot swap
│       ├── api.go          # GET/PUT /api/services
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

The dashboard is a full-bleed, full-height app shell: a header with the title, a
local clock, a density toggle and **Edit**; a vertical rail on desktop; the
scrolling tile grid; and a footer with the service count, the **LAN only** note
and a **Shortcuts** button. Above 900px the rail is static. At 900px and below
it becomes an off-canvas drawer opened by the hamburger button.

The drawer closes on Escape, a backdrop click, its close button or any rail
selection. Opening it moves focus to the first rail item and traps Tab inside;
closing returns focus to the hamburger. The shell locks document scrolling and
scrolls only the main pane, so the page never scrolls behind the drawer.

The rail lists **All services** with a count, **Recent**, **Favourites**, and one
entry per category found in the tile list, in first-seen order. Selecting a rail
item filters the grid, and the text filter keeps refining that view by tile
name. While either is active, the status reads `X of N services`; no matches
show an inline message. Press `/` outside a form field or open dialog to focus
the filter, and Escape to clear the query or leave the field when it is already
empty. Reordering clears both filters first so every tile is a valid drop
target.

**Recent** is local convenience, not part of `services.json`: opening a tile
records `{name, url}` under `localStorage["doorward.recent.v1"]`, newest first
and capped at six, and a Recent strip above the grid links to those entries.
The density toggle writes `compact` or `comfortable` to
`localStorage["doorward.density"]` and toggles `body.is-compact`, which tightens
the grid and tiles. The clock is a local `Intl.DateTimeFormat` readout and is
hidden on narrow screens. The footer's **Shortcuts** button, or the `?` key,
opens the shortcut dialog: `/` focuses the filter, `?` opens the dialog, `e`
toggles edit mode, Escape closes the dialog or drawer and clears or leaves the
filter, and the arrow keys reorder tiles while editing.

The service editor adds **Category** and **Show in Favourites**. A category is
trimmed on save, must be no longer than 40 characters, and is left out of
`services.json` when empty; a favourite is stored only when true. A tile with a
category shows a small label under its name, and a favourite shows a star.
Neither field changes routing or health.

## Adding a service

Every service is data, including File Browser and ASCII Studio. The dashboard
opens view-only: choose **Edit** in the header to reveal the **Add service**
tile and the edit/remove controls on every tile, and **Done** to hide them
again. The toggle is an accident guard, not authentication; the
`PUT /api/services` API stays open to anyone who can reach the port. On a fresh
install the **No services yet** panel explains the same, so the first entry
needs no hand-written JSON. With edit mode on, choose **Add service**, type the
name and URL, and pick an icon from the searchable Font Awesome picker; the full
class is stored automatically. The **Accent colour** field preloads the tile's
accent or the default white `#ffffff`; choose another colour to tint that tile,
and leaving the default keeps `accent` out of the saved file. Use **Category**
to group the tile in the rail, up to 40 characters, and tick **Show in
Favourites** to star it. To proxy a prefix, fill in **Prefix** and **Target
origin** as well. Tick the **Redirect** box when
the backend only serves the trailing-slash form, as ASCII Studio does: the bare
prefix then `301`s to `<prefix>/` with the query preserved, while `<prefix>/`
proxies. Leave it clear, as File Browser does, to proxy the bare prefix too. The
tile and the route work as soon as the dialog closes, because the save goes
through `PUT /api/services` and lands in `services.json`; the reload returns to
view-only mode.

Every tile keeps a **Copy URL** control in view-only mode: it copies the tile's
absolute address, using the async clipboard where available and a hidden
textarea plus `document.execCommand("copy")` on plain-HTTP LAN origins. A tile
whose service has `proxy` and `target` also carries a **Proxied** badge, marking
the entries doorward itself serves.

Each tile also carries a small health dot in its bottom-left corner, outside the
tile link. It starts grey, and on load, every 30 seconds and when the tab becomes
visible, `dashboard.js` reads `GET /api/health` and colours it green for `up`,
red for `down`, or grey for `unknown`; the accessible label ends with `Online`,
`Offline` or `Health unknown`. The dot is a readout only: it never gates the
link or the proxy route, and if the API is unreachable the dots keep their last
state.

Once at least one service exists, the filter box and the rail's filters are
available; see [Dashboard](#dashboard) for how they combine. While edit mode is
on, use the edit and remove buttons on a tile to change it, then choose **Done**
to return to view-only. Remove asks for confirmation in a dialog (Cancel /
Remove) and only deletes the entry, not the backend; save and remove errors
appear inline in the dialogs instead of a native `alert()`.

Each tile also has a drag handle in edit mode. Drag a handle to move its tile,
or focus the handle and press the arrow keys; an active filter is cleared before
the move. The dragged tile follows the pointer, and a successful save stays in
Edit mode with an `Order saved.` status, so several tiles can be reordered in one
session. Reordering saves the whole list through the same `PUT`, so the order is
the `services.json` array order; a failed save restores the previous order and
shows an inline status above the grid instead of a native `alert()`.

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
another backend or removing a tile. That makes the LAN-only guidance below more
important, not less. Do not forward port 80 on your router, do not put it on a
public IP, and do not treat the proxy as protection for FileBrowser. If you need
remote access, use a VPN or an SSH tunnel and keep doorward on the LAN. The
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

### A tile health dot is red or grey

The dot is advisory, not a liveness guarantee. Red means the last probe got a
`5xx` or failed to connect, hit a TLS error, or exceeded the 2 second timeout; a
slow backend can be red even when a browser eventually loads it. Grey means no
probe has produced a result yet, or the tile is a relative URL with no `proxy`,
so there is no independent backend to check. A service with `proxy` and `target`
is probed at its target, not at its tile URL. Ask the API directly:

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
