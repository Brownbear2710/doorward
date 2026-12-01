package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Brownbear2710/doorward/internal/config"
	"github.com/Brownbear2710/doorward/internal/health"
	"github.com/Brownbear2710/doorward/internal/services"
)

func mustServer(t *testing.T, cfg config.Config) http.Handler {
	t.Helper()
	// Never read the repo's live services.json: an empty path means an absent
	// temp file, which is the same empty list NewStore gives a fresh install.
	if cfg.ServicesPath == "" {
		cfg.ServicesPath = tempServicesPath(t)
	}
	handler, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func serve(t *testing.T, handler http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

// serveJSON is serve with a request body, for the PUT /api/services cases.
func serveJSON(t *testing.T, handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, strings.NewReader(body)))
	return recorder
}

// tempServicesPath is an absent services.json inside a fresh temp dir, so a
// test never reads or writes the file next to the test binary.
func tempServicesPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "services.json")
}

// defaultServices mirrors the deployed list: one plain tile plus the two
// formerly hardcoded proxies. ASCII keeps its bare-prefix redirect.
func defaultServices() []services.Service {
	return []services.Service{
		{Name: "Router Admin", URL: "http://10.28.95.1", Icon: "fa-solid fa-wifi"},
		{Name: "File Browser", URL: "/filebrowser", Icon: "fa-solid fa-folder", Proxy: "/filebrowser", Target: "http://127.0.0.1:2711"},
		{Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font", Proxy: "/ascii", Target: "http://127.0.0.1:2710", Redirect: true},
	}
}

// seedServices writes list to a temp services.json and returns the config that
// points at it, so startup reads the same file a real deployment would.
func seedServices(t *testing.T, list []services.Service) config.Config {
	t.Helper()
	path := tempServicesPath(t)
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		t.Fatalf("marshal services: %v", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("seed %s: %v", path, err)
	}
	return config.Config{ServicesPath: path}
}

func mustJSON(t *testing.T, list []services.Service) string {
	t.Helper()
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatalf("marshal services: %v", err)
	}
	return string(data)
}

func decodeServiceList(t *testing.T, recorder *httptest.ResponseRecorder) []services.Service {
	t.Helper()
	var list []services.Service
	if err := json.Unmarshal(recorder.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode service list %q: %v", recorder.Body.String(), err)
	}
	return list
}

func assertServicesEqual(t *testing.T, got, want []services.Service) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("services = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("services[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDashboard(t *testing.T) {
	recorder := serve(t, mustServer(t, seedServices(t, defaultServices())), http.MethodGet, "/")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("GET / Content-Type = %q, want text/html", got)
	}

	body := recorder.Body.String()
	for _, want := range []string{
		"Dashboard :: Home",
		"Dashboard",
		"data:image/svg+xml",
		`id="app-shell"`,
		`id="dashboard-sidebar"`,
		`id="nav-toggle"`,
		`id="dashboard-footer"`,
		`id="clock"`,
		`id="density-toggle"`,
		`id="recent-strip"`,
		`id="shortcuts-dialog"`,
		`id="shortcuts-help"`,
		`id="service-category"`,
		`id="service-favorite"`,
		`id="category-options"`,
		`class="nav-filter"`,
		`data-filter="all"`,
		`href="http://10.28.95.1"`,
		`href="/filebrowser"`,
		`href="/ascii/"`,
		"fa-solid fa-wifi",
		"fa-solid fa-folder",
		"fa-solid fa-font",
		"service-icon-choose",
		"icon-picker",
		"/js/icons.js",
		`<link rel="stylesheet" href="/css/icons.css">`,
		`id="service-filter"`,
		`id="filter-status"`,
		`id="filter-empty"`,
		`class="tile-handle"`,
		`data-action="reorder"`,
		`aria-label="Reorder Router Admin"`,
		`aria-describedby="reorder-hint"`,
		`id="reorder-hint"`,
		`id="reorder-status"`,
		`id="edit-toggle"`,
		`aria-pressed="false"`,
		`id="confirm-dialog"`,
		`id="confirm-title"`,
		`id="confirm-message"`,
		`id="confirm-status"`,
		`id="confirm-cancel"`,
		`id="confirm-remove"`,
		`class="tile-copy"`,
		`data-action="copy"`,
		`aria-label="Copy URL for Router Admin"`,
		`id="copy-status"`,
		`id="service-accent"`,
		`value="#ffffff"`,
		`class="tile-badge"`,
		`>Proxied</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	// Icons ship from the embedded /css/icons.css, so the page must not reach
	// out to a CDN, the empty state belongs only to the no-services page, and
	// the accent styles stay in style.css rather than an inline <style> block.
	for _, unwanted := range []string{"cdnjs.cloudflare.com", `id="empty-state"`, "<style>"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("dashboard body unexpectedly contains %q", unwanted)
		}
	}
	// Each service tile gets exactly one reorder handle, and the hint each
	// handle points at is rendered once by the populated toolbar.
	wantHandles := len(defaultServices())
	for _, hook := range []string{`class="tile-handle"`, `data-action="reorder"`, `aria-describedby="reorder-hint"`} {
		if got := strings.Count(body, hook); got != wantHandles {
			t.Errorf("dashboard body has %d %q hooks, want %d (one per service)", got, hook, wantHandles)
		}
	}
	// Every tile also offers Copy URL and carries its own accent slot; the
	// default list leaves accents empty, so the attribute renders as "".
	for _, hook := range []string{`class="tile-copy"`, `data-action="copy"`, `data-accent=""`} {
		if got := strings.Count(body, hook); got != wantHandles {
			t.Errorf("dashboard body has %d %q hooks, want %d (one per service)", got, hook, wantHandles)
		}
	}
	// Every tile carries exactly one health dot, starting unknown until the
	// dashboard refreshes it from /api/health, with an accessible label.
	for _, hook := range []string{`class="tile-health"`, `data-health="unknown"`} {
		if got := strings.Count(body, hook); got != wantHandles {
			t.Errorf("dashboard body has %d %q hooks, want %d (one per service)", got, hook, wantHandles)
		}
	}
	for _, want := range []string{`role="img"`, `aria-label="Health unknown"`} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	// Only the two proxy tiles get the Proxied badge.
	if got := strings.Count(body, `class="tile-badge"`); got != 2 {
		t.Errorf("dashboard body has %d Proxied badges, want 2 (File Browser + ASCII)", got)
	}
	if got := strings.Count(body, `>Proxied</span>`); got != 2 {
		t.Errorf("dashboard body has %d Proxied labels, want 2 (File Browser + ASCII)", got)
	}
}

func TestHealthAPIReportsServiceStatus(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer healthy.Close()
	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer missing.Close()
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()

	// A closed server keeps its URL but refuses connections, which stands in
	// for a backend that is down.
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	dead.Close()

	list := []services.Service{
		{Name: "Healthy", URL: healthy.URL, Icon: "fa-solid fa-wifi"},
		{Name: "Missing", URL: missing.URL, Icon: "fa-solid fa-book"},
		{Name: "Failing", URL: failing.URL, Icon: "fa-solid fa-plug"},
		{Name: "Dead", URL: dead.URL, Icon: "fa-solid fa-skull"},
		{Name: "Local", URL: "/local", Icon: "fa-solid fa-house"},
		{
			Name: "Proxied", URL: dead.URL, Icon: "fa-solid fa-folder",
			Proxy: "/proxied", Target: healthy.URL,
		},
	}
	recorder := serve(t, mustServer(t, seedServices(t, list)), http.MethodGet, "/api/health")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got, want := recorder.Header().Get("Cache-Control"), "no-store"; got != want {
		t.Errorf("Cache-Control = %q, want %q", got, want)
	}

	var got []health.Status
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode health %q: %v", recorder.Body.String(), err)
	}
	// Results must line up with the service list, and a proxied tile is probed
	// at its target rather than at the dead URL the browser would visit.
	want := []health.Status{
		{Name: "Healthy", URL: healthy.URL, Status: health.Up},
		{Name: "Missing", URL: missing.URL, Status: health.Up},
		{Name: "Failing", URL: failing.URL, Status: health.Down},
		{Name: "Dead", URL: dead.URL, Status: health.Down},
		{Name: "Local", URL: "/local", Status: health.Unknown},
		{Name: "Proxied", URL: dead.URL, Proxy: "/proxied", Status: health.Up},
	}
	if len(got) != len(want) {
		t.Fatalf("GET /api/health returned %d statuses, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("health[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestHealthAPIEmptyList(t *testing.T) {
	recorder := serve(t, mustServer(t, config.Config{ServicesPath: tempServicesPath(t)}), http.MethodGet, "/api/health")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Body.String(); got != "[]" {
		t.Errorf("body = %q, want %q", got, "[]")
	}
}

func TestHealthAPIMethodNotAllowed(t *testing.T) {
	handler := mustServer(t, config.Config{ServicesPath: tempServicesPath(t)})

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			recorder := serve(t, handler, method, "/api/health")

			if recorder.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s /api/health status = %d, want %d", method, recorder.Code, http.StatusMethodNotAllowed)
			}
			if allow := recorder.Header().Get("Allow"); !strings.Contains(allow, http.MethodGet) {
				t.Errorf("Allow = %q, want it to name GET", allow)
			}
		})
	}
}

func TestDashboardRendersAccentAndBadge(t *testing.T) {
	cfg := seedServices(t, []services.Service{
		{Name: "Accented", URL: "/accented", Icon: "fa-solid fa-wifi", Accent: "#ff8800"},
		{Name: "Proxied", URL: "/proxied/", Icon: "fa-solid fa-folder", Proxy: "/proxied", Target: "http://127.0.0.1:9", Accent: "#22cc88"},
	})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}

	body := recorder.Body.String()
	for _, want := range []string{
		`data-accent="#ff8800"`,
		`style="--tile-accent: #ff8800"`,
		`data-accent="#22cc88"`,
		`style="--tile-accent: #22cc88"`,
		`aria-label="Copy URL for Accented"`,
		`id="service-accent"`,
		`value="#ffffff"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	// Only the proxied service gets a badge. Its name is also "Proxied", so
	// count the full badge markup rather than the bare label text.
	if got := strings.Count(body, `class="tile-badge"`); got != 1 {
		t.Errorf("dashboard body has %d Proxied badges, want 1", got)
	}
	if got := strings.Count(body, `<span class="tile-badge">Proxied</span>`); got != 1 {
		t.Errorf("dashboard body has %d Proxied badge labels, want 1", got)
	}
	if got := strings.Count(body, `id="service-accent"`); got != 1 {
		t.Errorf("dashboard body has %d accent inputs, want 1", got)
	}
	// A CSS custom property is a safe style value; ZgotmplZ means html/template
	// rejected the accent and the tile would lose its tint.
	if strings.Contains(body, "ZgotmplZ") {
		t.Errorf("dashboard body contains ZgotmplZ:\n%s", body)
	}
}

func TestDashboardRendersCategoryAndFavorite(t *testing.T) {
	cfg := seedServices(t, []services.Service{{
		Name: "Shows", URL: "/shows", Icon: "fa-solid fa-tv", Category: "Media", Favorite: true,
	}})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}

	body := recorder.Body.String()
	for _, want := range []string{
		`data-category="Media"`,
		`data-favorite="true"`,
		`class="tile-category"`,
		`class="tile-favorite"`,
		`>Media</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	// The metadata belongs to the one tile; a duplicate would mean the
	// template rendered it outside the per-service range.
	for _, hook := range []string{
		`data-category="Media"`,
		`data-favorite="true"`,
		`class="tile-category"`,
		`class="tile-favorite"`,
	} {
		if got := strings.Count(body, hook); got != 1 {
			t.Errorf("dashboard body has %d %q hooks, want 1", got, hook)
		}
	}
}

func TestNewWithMissingServicesFileServesEmptyDashboard(t *testing.T) {
	handler := mustServer(t, config.Config{})

	recorder := serve(t, handler, http.MethodGet, "/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}
	body := recorder.Body.String()
	for _, want := range []string{
		`id="empty-state"`,
		`id="empty-title"`,
		"No services yet",
		`id="add-service"`,
		`id="edit-toggle"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty dashboard body is missing %q", want)
		}
	}
	// The add tile exists but starts hidden: the Edit toggle reveals it.
	if !strings.Contains(body, `id="add-service" aria-haspopup="dialog" hidden`) {
		t.Error("empty dashboard add tile did not start hidden")
	}
	// The shell chrome is always rendered, but with no services the sidebar
	// and its toggle start hidden until there is navigation to show.
	for _, want := range []string{
		`id="dashboard-footer"`,
		`id="clock"`,
		`id="density-toggle"`,
		`id="shortcuts-dialog"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty dashboard body is missing %q", want)
		}
	}
	if !strings.Contains(body, `id="dashboard-sidebar" aria-label="Service navigation" hidden`) {
		t.Error("empty dashboard sidebar did not start hidden")
	}
	if !strings.Contains(body, `id="nav-toggle" aria-label="Open navigation" aria-controls="dashboard-sidebar" aria-expanded="false" hidden`) {
		t.Error("empty dashboard navigation toggle did not start hidden")
	}
	if !strings.Contains(body, `id="recent-strip" aria-labelledby="recent-title" hidden`) {
		t.Error("empty dashboard recent strip did not start hidden")
	}
	// The filter bar is rendered only when there are services to filter.
	if strings.Contains(body, `id="service-filter"`) {
		t.Error("empty dashboard rendered the filter bar")
	}
	// Reorder controls belong to the populated grid: no handle, hint or status
	// exists when there is nothing to drag.
	for _, unwanted := range []string{"tile-handle", "reorder-hint", "reorder-status", `data-action="reorder"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("empty dashboard unexpectedly contains %q", unwanted)
		}
	}
	// The add tile is a button; every service tile is a <div class="tile">
	// wrapping an <a class="btn">. With no services.json there must be none.
	for _, unwanted := range []string{`class="btn"`, `class="tile"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("empty dashboard unexpectedly contains %q", unwanted)
		}
	}
}

func TestASCIIBarePathRedirect(t *testing.T) {
	recorder := serve(t, mustServer(t, seedServices(t, defaultServices())), http.MethodGet, "/ascii?x=1")

	if recorder.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /ascii?x=1 status = %d, want %d", recorder.Code, http.StatusMovedPermanently)
	}
	if got, want := recorder.Header().Get("Location"), "/ascii/?x=1"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

func TestASCIIProxyPreservesPathAndHost(t *testing.T) {
	var gotPath, gotHost string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHost = r.Host
		_, _ = io.WriteString(w, "ascii backend")
	}))
	defer backend.Close()

	cfg := seedServices(t, []services.Service{{
		Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font",
		Proxy: "/ascii", Target: backend.URL, Redirect: true,
	}})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/ascii/src/main.tsx")

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if want := "/ascii/src/main.tsx"; gotPath != want {
		t.Errorf("backend path = %q, want %q", gotPath, want)
	}
	if want := strings.TrimPrefix(backend.URL, "http://"); gotHost != want {
		t.Errorf("backend Host = %q, want %q", gotHost, want)
	}
	if got := recorder.Body.String(); got != "ascii backend" {
		t.Errorf("body = %q, want %q", got, "ascii backend")
	}
}

func TestFileBrowserProxyPreservesPath(t *testing.T) {
	var gotPath string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	cfg := seedServices(t, []services.Service{{
		Name: "File Browser", URL: "/filebrowser", Icon: "fa-solid fa-folder",
		Proxy: "/filebrowser", Target: backend.URL,
	}})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/filebrowser/public/x.js")

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if want := "/filebrowser/public/x.js"; gotPath != want {
		t.Errorf("backend path = %q, want %q", gotPath, want)
	}
}

func TestFileBrowserBarePathIsProxied(t *testing.T) {
	var gotPath string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	cfg := seedServices(t, []services.Service{{
		Name: "File Browser", URL: "/filebrowser", Icon: "fa-solid fa-folder",
		Proxy: "/filebrowser", Target: backend.URL,
	}})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/filebrowser")

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if want := "/filebrowser"; gotPath != want {
		t.Errorf("backend path = %q, want %q", gotPath, want)
	}
}

func TestElectricityIsNotFound(t *testing.T) {
	recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/electricity")

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("GET /electricity status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func TestStaticCSS(t *testing.T) {
	recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/css/style.css")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /css/style.css status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
		t.Errorf("Content-Type = %q, want text/css", got)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "background-color: #121212") {
		t.Errorf("style.css body does not look like the dashboard stylesheet")
	}
	// The per-tile accent, Proxied badge, Copy URL control, shell layout and
	// category/favourite metadata all read from the same stylesheet, with
	// --tile-accent falling back to the default.
	for _, want := range []string{
		"--accent: #ffffff",
		".tile-badge",
		".tile-copy",
		"var(--tile-accent)",
		".app-shell",
		".dashboard-sidebar",
		".nav-filter",
		".recent-link",
		".tile-category",
		".tile-favorite",
		".shortcuts-dialog",
		"@media (max-width: 900px)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("style.css is missing %q", want)
		}
	}
}

func TestStaticIconAssets(t *testing.T) {
	handler := mustServer(t, config.Config{})

	t.Run("icons.css", func(t *testing.T) {
		recorder := serve(t, handler, http.MethodGet, "/css/icons.css")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /css/icons.css status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
			t.Errorf("Content-Type = %q, want text/css", got)
		}
		body := recorder.Body.String()
		if got := strings.Count(body, "@font-face"); got != 2 {
			t.Errorf("@font-face blocks = %d, want 2", got)
		}
		for _, want := range []string{
			`font-family: "Font Awesome 6 Free"`,
			`font-family: "Font Awesome 6 Brands"`,
			`.fa-solid.fa-wifi::before { content: "\f1eb"; }`,
			`.fa-brands.fa-github::before { content: "\f09b"; }`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("icons.css is missing %q", want)
			}
		}
	})

	t.Run("woff2 fonts", func(t *testing.T) {
		for _, test := range []struct {
			name string
			path string
			size int
		}{
			{"solid", "/css/fa-solid-900.woff2", 156496},
			{"brands", "/css/fa-brands-400.woff2", 117372},
		} {
			t.Run(test.name, func(t *testing.T) {
				recorder := serve(t, handler, http.MethodGet, test.path)

				if recorder.Code != http.StatusOK {
					t.Fatalf("GET %s status = %d, want %d", test.path, recorder.Code, http.StatusOK)
				}
				// Builtin MIME tables differ per OS, so Static sets this itself.
				if got, want := recorder.Header().Get("Content-Type"), "font/woff2"; got != want {
					t.Errorf("%s Content-Type = %q, want %q", test.path, got, want)
				}
				body := recorder.Body.Bytes()
				if got := len(body); got != test.size {
					t.Errorf("%s body length = %d, want %d", test.path, got, test.size)
				}
				if !bytes.HasPrefix(body, []byte("wOF2")) {
					t.Errorf("%s does not start with the wOF2 magic", test.path)
				}
			})
		}
	})

	t.Run("license", func(t *testing.T) {
		recorder := serve(t, handler, http.MethodGet, "/css/FONT-AWESOME-LICENSE.txt")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /css/FONT-AWESOME-LICENSE.txt status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
			t.Errorf("Content-Type = %q, want text/plain", got)
		}
		body := recorder.Body.String()
		for _, want := range []string{"CC BY 4.0", "SIL OFL 1.1"} {
			if !strings.Contains(body, want) {
				t.Errorf("license is missing %q", want)
			}
		}
	})
}

func TestStaticDirectoryIsNotFound(t *testing.T) {
	recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/css/")

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("GET /css/ status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func TestStaticPathTraversalIsRejected(t *testing.T) {
	handler := mustServer(t, config.Config{})

	for _, target := range []string{"/css/../index.html", "/js/../../go.mod"} {
		recorder := serve(t, handler, http.MethodGet, target)
		if recorder.Code == http.StatusOK {
			t.Errorf("GET %s status = 200, want a redirect or 404", target)
		}
		body := recorder.Body.String()
		for _, leaked := range []string{"Dashboard :: Home", "module github.com"} {
			if strings.Contains(body, leaked) {
				t.Errorf("GET %s leaked %q", target, leaked)
			}
		}
	}
}

func TestWebSocketUpgradePassesThroughLogger(t *testing.T) {
	release := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("backend hijack: %v", err)
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\n" +
			"Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		<-release
	}))
	defer backend.Close()
	defer close(release)

	cfg := seedServices(t, []services.Service{{
		Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font",
		Proxy: "/ascii", Target: backend.URL, Redirect: true,
	}})
	proxyServer := httptest.NewServer(WithLogging(mustServer(t, cfg)))
	defer proxyServer.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(proxyServer.URL, "http://"))
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	_, _ = fmt.Fprintf(conn, "GET /ascii/ws HTTP/1.1\r\nHost: example.com\r\n"+
		"Connection: Upgrade\r\nUpgrade: websocket\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")

	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read upgrade response: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusSwitchingProtocols)
	}
}

func TestServicesAPIList(t *testing.T) {
	t.Run("empty when no file", func(t *testing.T) {
		recorder := serve(t, mustServer(t, config.Config{ServicesPath: tempServicesPath(t)}), http.MethodGet, "/api/services")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if got := recorder.Body.String(); got != "[]" {
			t.Errorf("body = %q, want %q", got, "[]")
		}
	})

	t.Run("seeded list", func(t *testing.T) {
		recorder := serve(t, mustServer(t, seedServices(t, defaultServices())), http.MethodGet, "/api/services")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		// The full list includes ASCII's Redirect, which must survive decoding.
		assertServicesEqual(t, decodeServiceList(t, recorder), defaultServices())
	})

	t.Run("empty list is not null", func(t *testing.T) {
		path := tempServicesPath(t)
		if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}

		recorder := serve(t, mustServer(t, config.Config{ServicesPath: path}), http.MethodGet, "/api/services")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if got := recorder.Body.String(); got != "[]" {
			t.Errorf("body = %q, want %q", got, "[]")
		}
	})
}

func TestServicesAPIPutAddsProxiedService(t *testing.T) {
	// The backend echoes what the proxy forwarded, so the assertions can read
	// the path, query and Host without sharing state across goroutines.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "path=%s query=%s host=%s", r.URL.Path, r.URL.RawQuery, r.Host)
	}))
	defer backend.Close()

	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	demo := services.Service{Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-flask", Proxy: "/demo", Target: backend.URL}
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{demo}))

	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	// Proxy and Target must survive the JSON round trip.
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{demo})

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after PUT: %v", path, err)
	}
	var onDisk []services.Service
	if err := json.Unmarshal(saved, &onDisk); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	assertServicesEqual(t, onDisk, []services.Service{demo})

	backendHost := strings.TrimPrefix(backend.URL, "http://")

	recorder = serve(t, handler, http.MethodGet, "/demo/x?q=1")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /demo/x?q=1 status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Body.String(), "path=/demo/x query=q=1 host="+backendHost; got != want {
		t.Errorf("proxied body = %q, want %q", got, want)
	}

	recorder = serve(t, handler, http.MethodGet, "/demo")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /demo status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Body.String(), "path=/demo query= host="+backendHost; got != want {
		t.Errorf("bare proxied body = %q, want %q", got, want)
	}
}

func TestServicesAPIPutAddsRedirectedService(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "path=%s query=%s host=%s", r.URL.Path, r.URL.RawQuery, r.Host)
	}))
	defer backend.Close()

	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	demo := services.Service{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-flask",
		Proxy: "/demo", Target: backend.URL, Redirect: true,
	}
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{demo}))

	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{demo})

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after PUT: %v", path, err)
	}
	if !strings.Contains(string(saved), `"redirect": true`) {
		t.Errorf("saved services.json is missing \"redirect\": true:\n%s", saved)
	}

	recorder = serve(t, handler, http.MethodGet, "/demo?x=1")
	if recorder.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /demo?x=1 status = %d, want %d", recorder.Code, http.StatusMovedPermanently)
	}
	if got, want := recorder.Header().Get("Location"), "/demo/?x=1"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}

	// The subtree still proxies unchanged with its query and rewritten Host.
	recorder = serve(t, handler, http.MethodGet, "/demo/x?q=1")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /demo/x?q=1 status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Body.String(), "path=/demo/x query=q=1 host="+strings.TrimPrefix(backend.URL, "http://"); got != want {
		t.Errorf("proxied body = %q, want %q", got, want)
	}
}

func TestServicesAPIAcceptsFormerBuiltinPrefixes(t *testing.T) {
	fileBrowser := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "filebrowser path=%s", r.URL.Path)
	}))
	defer fileBrowser.Close()
	ascii := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "ascii path=%s", r.URL.Path)
	}))
	defer ascii.Close()

	handler := mustServer(t, config.Config{ServicesPath: tempServicesPath(t)})
	list := []services.Service{
		{Name: "File Browser", URL: "/filebrowser", Icon: "fa-solid fa-folder", Proxy: "/filebrowser", Target: fileBrowser.URL},
		{Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font", Proxy: "/ascii", Target: ascii.URL, Redirect: true},
	}
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, list))
	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), list)

	recorder = serve(t, handler, http.MethodGet, "/filebrowser/x")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /filebrowser/x status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Body.String(), "filebrowser path=/filebrowser/x"; got != want {
		t.Errorf("filebrowser body = %q, want %q", got, want)
	}

	recorder = serve(t, handler, http.MethodGet, "/ascii/x")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /ascii/x status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Body.String(), "ascii path=/ascii/x"; got != want {
		t.Errorf("ascii body = %q, want %q", got, want)
	}

	recorder = serve(t, handler, http.MethodGet, "/ascii?q=1")
	if recorder.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /ascii?q=1 status = %d, want %d", recorder.Code, http.StatusMovedPermanently)
	}
	if got, want := recorder.Header().Get("Location"), "/ascii/?q=1"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

func TestServicesAPIPutHotSwapsRoutes(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "demo backend")
	}))
	defer backend.Close()

	// One server for the whole test: the PUT must change the live routes and
	// the dashboard, not only what a freshly built handler would see.
	handler := mustServer(t, config.Config{ServicesPath: tempServicesPath(t)})

	if code := serve(t, handler, http.MethodGet, "/demo/").Code; code != http.StatusNotFound {
		t.Fatalf("GET /demo/ before PUT status = %d, want %d", code, http.StatusNotFound)
	}

	withDemo := []services.Service{{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-flask", Proxy: "/demo", Target: backend.URL,
	}}
	if recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, withDemo)); recorder.Code != http.StatusOK {
		t.Fatalf("PUT with /demo status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	if code := serve(t, handler, http.MethodGet, "/demo/").Code; code != http.StatusOK {
		t.Fatalf("GET /demo/ after PUT status = %d, want %d", code, http.StatusOK)
	}
	page := serve(t, handler, http.MethodGet, "/").Body.String()
	if !strings.Contains(page, `href="/demo/"`) {
		t.Error("dashboard after PUT is missing the /demo/ tile")
	}

	if recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{})); recorder.Code != http.StatusOK {
		t.Fatalf("PUT without /demo status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	if code := serve(t, handler, http.MethodGet, "/demo/").Code; code != http.StatusNotFound {
		t.Fatalf("GET /demo/ after removal status = %d, want %d", code, http.StatusNotFound)
	}
	page = serve(t, handler, http.MethodGet, "/").Body.String()
	if strings.Contains(page, `href="/demo/"`) {
		t.Error("dashboard after removal still shows the /demo/ tile")
	}
	if strings.Contains(page, `class="btn"`) {
		t.Error("dashboard after removal still shows a service tile")
	}
}

func TestServicesAPIPersistsAcrossRestart(t *testing.T) {
	path := tempServicesPath(t)
	saved := []services.Service{{Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book"}}

	first := mustServer(t, config.Config{ServicesPath: path})
	if recorder := serveJSON(t, first, http.MethodPut, "/api/services", mustJSON(t, saved)); recorder.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	// A second server with the same path stands in for a restarted process.
	second := mustServer(t, config.Config{ServicesPath: path})

	recorder := serve(t, second, http.MethodGet, "/api/services")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/services after restart status = %d, want %d", recorder.Code, http.StatusOK)
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), saved)

	page := serve(t, second, http.MethodGet, "/").Body.String()
	if !strings.Contains(page, `href="https://example.test/docs"`) {
		t.Error("dashboard after restart is missing the persisted tile")
	}
}

func TestServicesAPIPersistsAccent(t *testing.T) {
	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	docs := services.Service{
		Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book", Accent: "#ff8800",
	}
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{docs}))

	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{docs})

	recorder = serve(t, handler, http.MethodGet, "/api/services")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{docs})

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after PUT: %v", path, err)
	}
	if !strings.Contains(string(saved), `"accent": "#ff8800"`) {
		t.Errorf("saved services.json is missing \"accent\": \"#ff8800\":\n%s", saved)
	}

	page := serve(t, handler, http.MethodGet, "/").Body.String()
	for _, want := range []string{`data-accent="#ff8800"`, `style="--tile-accent: #ff8800"`} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard after PUT is missing %q", want)
		}
	}
}

func TestServicesAPIPersistsCategoryAndFavorite(t *testing.T) {
	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	shows := services.Service{
		Name: "Shows", URL: "https://example.test/shows", Icon: "fa-solid fa-tv",
		Category: "Media", Favorite: true,
	}
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{shows}))

	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{shows})

	recorder = serve(t, handler, http.MethodGet, "/api/services")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{shows})

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after PUT: %v", path, err)
	}
	for _, want := range []string{`"category": "Media"`, `"favorite": true`} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("saved services.json is missing %s:\n%s", want, saved)
		}
	}

	page := serve(t, handler, http.MethodGet, "/").Body.String()
	for _, want := range []string{
		`data-category="Media"`,
		`data-favorite="true"`,
		`class="tile-category"`,
		`class="tile-favorite"`,
		`>Media</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard after PUT is missing %q", want)
		}
	}
}

func TestServicesAPIRejectsInvalidLists(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"malformed json", `[{"name":`, "invalid JSON"},
		{"unknown field", `[{"name":"A","url":"/a","icon":"i","port":1}]`, "unknown field"},
		{"trailing data", `[] []`, "exactly one JSON array"},
		{"null body", `null`, "body is not a service list"},
		{"blank name", `[{"name":"  ","url":"/a","icon":"i"}]`, "missing name"},
		{"missing icon", `[{"name":"A","url":"/a"}]`, "missing name"},
		{"accent not hex", `[{"name":"A","url":"/a","icon":"i","accent":"teal"}]`, "accent"},
		{"accent too short", `[{"name":"A","url":"/a","icon":"i","accent":"#12345"}]`, "accent"},
		{
			"category with surrounding whitespace",
			`[{"name":"A","url":"/a","icon":"i","category":" Media "}]`,
			"category must be 1-40 characters",
		},
		{
			"category too long",
			`[{"name":"A","url":"/a","icon":"i","category":"` + strings.Repeat("x", 41) + `"}]`,
			"category must be 1-40 characters",
		},
		{"proxy without target", `[{"name":"A","url":"/a","icon":"i","proxy":"/demo"}]`, "proxy requires target"},
		{"target without proxy", `[{"name":"A","url":"/a","icon":"i","target":"http://127.0.0.1:3000"}]`, "target requires proxy"},
		{"redirect without proxy", `[{"name":"A","url":"/a","icon":"i","redirect":true}]`, "redirect requires proxy"},
		{
			"prefix without leading slash",
			`[{"name":"A","url":"/a","icon":"i","proxy":"demo","target":"http://127.0.0.1:3000"}]`,
			"must start with /",
		},
		{
			"prefix with trailing slash",
			`[{"name":"A","url":"/a","icon":"i","proxy":"/demo/","target":"http://127.0.0.1:3000"}]`,
			"must not end with /",
		},
		{
			"reserved prefix",
			`[{"name":"A","url":"/a","icon":"i","proxy":"/api","target":"http://127.0.0.1:3000"}]`,
			"reserved",
		},
		{
			"duplicate prefix",
			`[` +
				`{"name":"A","url":"/a","icon":"i","proxy":"/demo","target":"http://127.0.0.1:3000"},` +
				`{"name":"B","url":"/b","icon":"i","proxy":"/demo","target":"http://127.0.0.1:3000"}]`,
			"duplicate proxy",
		},
		{
			"unsupported target scheme",
			`[{"name":"A","url":"/a","icon":"i","proxy":"/demo","target":"ftp://example.test"}]`,
			"unsupported scheme",
		},
		{
			"target with path",
			`[{"name":"A","url":"/a","icon":"i","proxy":"/demo","target":"http://example.test/base"}]`,
			"unexpected path",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := tempServicesPath(t)
			handler := mustServer(t, config.Config{ServicesPath: path})

			recorder := serveJSON(t, handler, http.MethodPut, "/api/services", test.body)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusBadRequest, recorder.Body.String())
			}
			if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
				t.Errorf("Content-Type = %q, want text/plain", got)
			}
			if body := recorder.Body.String(); !strings.Contains(body, test.want) {
				t.Errorf("body = %q, want it to contain %q", body, test.want)
			}
			if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("services.json exists after a rejected PUT (stat err = %v)", err)
			}
			// The store started from an absent file, so a rejected PUT must leave
			// it empty rather than falling back to any built-in list.
			assertServicesEqual(t, decodeServiceList(t, serve(t, handler, http.MethodGet, "/api/services")), []services.Service{})
		})
	}

	t.Run("seeded file is untouched", func(t *testing.T) {
		path := tempServicesPath(t)
		seeded := []byte("[\n  {\"name\": \"Docs\", \"url\": \"https://example.test/docs\", \"icon\": \"fa-solid fa-book\"}\n]\n")
		if err := os.WriteFile(path, seeded, 0o600); err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}
		handler := mustServer(t, config.Config{ServicesPath: path})

		recorder := serveJSON(t, handler, http.MethodPut, "/api/services", `[{"name":"","url":"/a","icon":"i"}]`)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusBadRequest, recorder.Body.String())
		}

		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s after rejected PUT: %v", path, err)
		}
		if !bytes.Equal(after, seeded) {
			t.Errorf("services.json changed after a rejected PUT:\n got %q\nwant %q", after, seeded)
		}
		assertServicesEqual(t, decodeServiceList(t, serve(t, handler, http.MethodGet, "/api/services")), []services.Service{
			{Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book"},
		})
	})
}

func TestServicesAPIWriteFailureKeepsList(t *testing.T) {
	// A directory at the target path makes the final rename fail on every OS.
	path := filepath.Join(t.TempDir(), "services.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}

	handler := mustServer(t, config.Config{ServicesPath: path})
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services",
		`[{"name":"Demo","url":"/demo/","icon":"fa-solid fa-flask"}]`)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
	}
	if body := recorder.Body.String(); !strings.Contains(body, "could not save services") {
		t.Errorf("body = %q, want it to contain %q", body, "could not save services")
	}
	// Startup could not read the directory either, so the live list stays empty.
	assertServicesEqual(t, decodeServiceList(t, serve(t, handler, http.MethodGet, "/api/services")), []services.Service{})
}

func TestServicesAPIMethodNotAllowed(t *testing.T) {
	handler := mustServer(t, config.Config{ServicesPath: tempServicesPath(t)})

	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodPatch} {
		t.Run(method, func(t *testing.T) {
			recorder := serveJSON(t, handler, method, "/api/services", "[]")

			if recorder.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s /api/services status = %d, want %d", method, recorder.Code, http.StatusMethodNotAllowed)
			}
			if allow := recorder.Header().Get("Allow"); !strings.Contains(allow, http.MethodGet) {
				t.Errorf("Allow = %q, want it to name GET", allow)
			}
		})
	}
}

func TestServicesAPIPutRejectsOversizedBody(t *testing.T) {
	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	// Valid JSON that is just over the 1 MiB cap, so the decoder has to hit
	// the body limit rather than fail on a syntax error.
	body := `[{"name":"` + strings.Repeat("A", 2<<20) + `","url":"/a","icon":"i"}]`
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", body)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("services.json exists after an oversized PUT (stat err = %v)", err)
	}
}
