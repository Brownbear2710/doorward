# doorward

doorward is a single-binary local reverse proxy and home portal written in Go
with only the standard library. It owns one port, serves a dark dashboard of
service tiles, and forwards `/filebrowser` and `/ascii/` to the apps that
already live behind those paths — so the browser sees one origin and neither
backend needs a rebuild.

- **One port, one origin** — dashboard, FileBrowser and ASCII Studio under the
  same host and port, with no CORS or cookie-scope surprises.
- **Prefix-preserving proxy** — FileBrowser keeps `/filebrowser`, Vite keeps
  `/ascii/`; their generated asset URLs keep working.
- **WebSocket passthrough** — FileBrowser uploads and Vite HMR survive the
  proxy, including the `101 Switching Protocols` upgrade.
- **Stdlib only** — no runtime dependencies; the dashboard template, CSS and
  JS are embedded in the executable.
- **Configurable** — environment variables for the port and both backends, plus
  an optional `services.json` for the tiles.
- **Small and boring** — request logging, graceful shutdown, and a `502` when a
  backend is down instead of a crash.

## Why

One port means one origin. A phone on the LAN needs one URL, the dashboard can
link to both apps with root-relative paths, and nothing has to think about CORS,
mixed content or cookies scoped to a port.

The alternative is rebuilding each backend with a different base path. Vite is
compiled with `base: "/ascii/"` and FileBrowser is configured with
`baseURL: "/filebrowser"`; stripping those prefixes at the proxy makes the first
HTML page load, then breaks every absolute asset URL the app emits. doorward
forwards both prefixes untouched and leaves the backends' own configuration
alone. It replaces the earlier Express `home-dashboard` with one Go binary and
the same routes.

## Architecture

```text
Browser ──► http://<host>:80 ──► doorward (Go net/http)
                                   │
              ┌────────────────────┼─────────────────────┐
              ▼                    ▼                     ▼
      embedded dashboard    127.0.0.1:2711        127.0.0.1:2710
      GET /                 FileBrowser            Vite / ASCII Studio
      /css/*, /js/*         baseURL /filebrowser    base /ascii/
```

doorward listens on `:PORT` (every interface). Both proxies rewrite `Host` to the
backend and leave the path and query unchanged. A dead backend produces
`502 bad gateway`; it does not stop the process. The Router Admin tile is a
plain external link in the dashboard, not a proxy route.

| Route                        | Methods | Behaviour                                                                                    |
| ---------------------------- | ------- | -------------------------------------------------------------------------------------------  |
| `/`                          | `GET`   | Dashboard HTML from the embedded template; tiles come from `services.json` or the built-ins. |
| `/filebrowser`               | any     | Reverse proxy to `FILEBROWSER_URL`; path and query forwarded unchanged.                      |
| `/filebrowser/*`             | any     | Same proxy for the subtree; the `/filebrowser` prefix is **not** stripped.                   |
| `/ascii`                     | `GET`   | `301` to `/ascii/`; the query string is preserved.                                           |
| `/ascii/*`                   | any     | Reverse proxy to `ASCII_URL`; the `/ascii/` prefix is **not** stripped.                      |
| `/css/*`, `/js/*`            | `GET`   | Embedded static assets; directory paths return `404`.                                        |
| `/electricity`               | any     | `404` — the legacy route exists in the old dashboard but is not mounted here.                |
| anything else                | any     | `404`; a registered path with the wrong method returns `405`.                                |

ServeMux also canonicalizes paths before routing: a request for `/css` redirects
to `/css/`, and repeated slashes or `..` segments are cleaned with a redirect.

## Requirements

- **Go 1.26 or newer.** `go.mod` declares `go 1.26`, and the server has no
  third-party dependencies.
- **Windows, macOS or Linux.** The binary is pure Go. The PowerShell scripts
  need PowerShell 7+ (`pwsh`), not Windows PowerShell 5.1.
- **Backends are optional.** The dashboard, `/css`, `/js` and the `/ascii`
  redirect work with nothing else running. `/filebrowser` and `/ascii/` return
  `502` until their backends listen.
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

Open <http://localhost:8080/>. Only the dashboard is guaranteed on a machine
without the backends; the two proxies need FileBrowser on 2711 and Vite on 2710.
Press `Ctrl+C` to stop it cleanly.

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

All settings are read once at startup from the environment.

| Variable           | Default                  | Meaning                                                                           |
| ------------------ | ------------------------ | ------------------------------------------------------------------------------    |
| `PORT`             | `8080`                   | TCP port to listen on, all interfaces. `ecosystem.config.js` sets `80`.           |
| `FILEBROWSER_URL`  | `http://127.0.0.1:2711`  | Origin of FileBrowser. The request path and query are forwarded unchanged.        |
| `ASCII_URL`        | `http://127.0.0.1:2710`  | Origin of the Vite ASCII app. The request path and query are forwarded unchanged. |

Both URLs must include `http://` or `https://` and a host, and should be origins
only (`scheme://host:port`) — a path in the value would be prefixed onto every
forwarded request. An invalid URL stops startup with an error that names the
variable; an empty value is treated as unset and uses the default.

```powershell
$env:PORT = "8080"
$env:FILEBROWSER_URL = "http://127.0.0.1:2711"
$env:ASCII_URL = "http://127.0.0.1:2710"
.\doorward.exe
```

```bash
PORT=8080 \
FILEBROWSER_URL=http://127.0.0.1:2711 \
ASCII_URL=http://127.0.0.1:2710 \
./doorward
```

### Version

`doorward -version` (or `.\doorward.exe -version` on Windows) prints the build
version and exits. The default is `dev`; set a real value at build time with
`go build -ldflags "-X main.version=1.2.3" -o doorward.exe .`.

### `services.json`

Optional. It replaces the dashboard tiles; it is not merged with the built-ins.
Put it next to the executable (`doorward.exe` on Windows), not in the current
working directory.

```json
[
  {
    "name": "Router Admin",
    "url": "http://10.28.95.1",
    "icon": "fa-solid fa-wifi"
  },
  {
    "name": "File Browser",
    "url": "/filebrowser",
    "icon": "fa-solid fa-folder"
  },
  {
    "name": "ASCII Studio",
    "url": "/ascii/",
    "icon": "fa-solid fa-font"
  }
]
```

`name` is the tile label, `url` is absolute or root-relative, and `icon` is a
[Font Awesome](https://fontawesome.com/) class (the dashboard loads Font Awesome
from cdnjs). The example above reproduces the built-in tiles; change the entries
you need.

The file is optional. If it is missing, doorward quietly uses the built-ins. If
it is unreadable, malformed, JSON `null`, or any entry has a blank `name`,
`url` or `icon`, doorward logs the reason and uses all built-in tiles. An empty
array is valid and renders an empty grid. Changes require a restart.
`services.json` is gitignored, so local tiles do not end up in the repository.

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

The tests use `httptest`, need no backends and bind no fixed ports. They cover:

- dashboard rendering, content type, and the default tile URLs and icons;
- the bare `/ascii` redirect with the query string preserved;
- `/ascii/*` forwarding the path and rewriting `Host`;
- `/filebrowser` and `/filebrowser/*` forwarding the path;
- invalid proxy URLs making `newMux` fail with the variable name in the error;
- `/electricity` returning `404`, static directories returning `404`, and path
  traversal not leaking files;
- `services.json` parsing: valid, empty, malformed, `null`, incomplete, missing;
- a `101` WebSocket upgrade through the logging wrapper, using a raw TCP
  handshake.

### Runtime smoke test (11 checks)

The smoke test needs PowerShell 7+, a running doorward, and both backends for
the proxy checks. Start a spare instance in one terminal:

```powershell
.\scripts\run-spare.ps1 -Rebuild
```

Then run the test from a second terminal:

```powershell
pwsh -NoProfile -File .\scripts\smoke.ps1 -Base http://127.0.0.1:8080
```

`smoke.ps1` defaults to `http://localhost`, i.e. port 80. It performs 11
read-only checks:

- dashboard title and all three tile URLs;
- FileBrowser root and `/filebrowser/health` (the health probe only works when
  the `/filebrowser` prefix is preserved);
- ASCII root, `/ascii/src/main.tsx`, and `/ascii/@vite/client`;
- the bare `/ascii` redirect, with and without a query string;
- `/electricity` returning `404`;
- `style.css` served as `text/css`;
- a real WebSocket handshake using the `vite-hmr` subprotocol.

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
├── go.mod              # module path and Go 1.26
├── main.go             # entry point: flags, listener, timeouts, shutdown
├── config.go           # environment loading and proxy URL validation
├── routes.go           # ServeMux: dashboard, redirect, proxies, static
├── proxy.go            # reverse proxy, Host rewrite, 502 handling
├── middleware.go       # request logging and the ResponseWriter wrapper
├── assets.go           # go:embed of web/, template, and static file server
├── services.go         # Service type, built-in tiles, services.json fallback
├── main_test.go        # unit and httptest integration tests
├── web/
│   ├── index.html      # dashboard template (tile grid)
│   └── public/
│       ├── css/        # dashboard stylesheet
│       └── js/         # dashboard helper scripts
├── e2e/                # separate Go module: Playwright tests and stub backends
├── scripts/
│   ├── smoke.ps1       # 11 read-only checks against a running instance
│   ├── run-spare.ps1   # build and run on 8080 without touching PM2/port 80
│   ├── e2e.ps1         # Playwright runner for Windows
│   └── e2e.sh          # Playwright runner for Linux/macOS and CI
├── .github/
│   └── workflows/
│       └── ci.yml      # gofmt, vet, test, build, e2e
├── .editorconfig       # whitespace and encoding rules
├── .gitattributes      # line endings and binary handling
├── .gitignore
├── README.md
├── CONTRIBUTING.md     # clean-code contract and PR checklist
└── ecosystem.config.js # optional PM2 app (PORT=80)
```

## Adding a service

1. **Route it.** Add the handler in `routes.go`; if it is another backend, add a
   proxy through `proxy.go` and a field in `Config`. Register the prefix the app
   expects and forward it unchanged — do not `StripPrefix` unless the app's own
   base path says otherwise.
2. **Give it a tile.** Add `{"name", "url", "icon"}` to `services.json` next to
   the executable. If it should ship with doorward, add it to
   `defaultServices()` in `services.go` and update the defaults in this file.
3. **Add a smoke check.** Extend `scripts/smoke.ps1` with a GET and, where
   possible, a probe that only succeeds when the prefix survives (like
   `/filebrowser/health`).
4. **Add an e2e check.** Extend the Playwright suite under `e2e/` so a real
   browser exercises the tile and the destination, using the stub backends.

If the service needs a new origin, add an environment variable in `config.go`
and document it in the table above in the same pull request.

## Security

doorward is a local-network convenience, not an internet service. It has no
authentication, no authorization, no TLS and no rate limiting, and it listens on
every interface (`:PORT`). Anyone who can reach the port can reach the dashboard
and both proxies. Do not forward port 80 on your router, do not put it on a public
IP, and do not treat the proxy as protection for FileBrowser. If you need remote
access, use a VPN or an SSH tunnel and keep doorward on the LAN. Each backend
keeps whatever protection it already has; doorward adds none.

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

doorward could not connect to `ASCII_URL`. Check that the Vite dev server is
running on 2710. Vite defaults to 5173 when started without the project's port
setting; either start ASCII Studio on 2710 or point `ASCII_URL` at its real
origin. The backend must still serve base `/ascii/`, otherwise you get `404`s
rather than `502`s. The doorward log shows the failing dial, for example
`proxy GET /ascii/: dial tcp 127.0.0.1:2710: connect: connection refused` (the
wording varies by OS).

### `/filebrowser/` returns `502`

FileBrowser is not listening on 2711, or `FILEBROWSER_URL` points somewhere
else. Check `pm2 list`, start `filebrowser-q`, and confirm the backend directly:

```powershell
curl.exe http://127.0.0.1:2711/filebrowser/health
```

A healthy backend returns JSON containing `"ok"`. A FileBrowser `baseURL` other
than `/filebrowser` produces `404`s for pages and assets, not a `502`.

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
buffer the response. Test `scripts/smoke.ps1` directly against doorward first:
if the handshake passes there, the outer proxy is the cause. Vite HMR also needs
its `vite-hmr` subprotocol, which the smoke test offers.

## License

License: not chosen yet — the repository owner must add one before publishing.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the clean-code contract, commit
style, and pull-request checklist.
