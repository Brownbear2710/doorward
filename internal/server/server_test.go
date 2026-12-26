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
	"regexp"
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

// cssRuleBody returns the declaration body of the first rule whose selector
// text contains marker. The marker must uniquely identify the rule so a test
// never accidentally inspects a neighbouring rule.
func cssRuleBody(t *testing.T, css, marker string) string {
	t.Helper()
	return cssRuleBodyNth(t, css, marker, 0)
}

func cssRuleBodyNth(t *testing.T, css, marker string, occurrence int) string {
	t.Helper()
	start := -1
	offset := 0
	for i := 0; i <= occurrence; i++ {
		found := strings.Index(css[offset:], marker)
		if found < 0 {
			t.Fatalf("style.css is missing rule %q (occurrence %d)", marker, occurrence+1)
		}
		start = offset + found
		offset = start + len(marker)
	}
	open := strings.Index(css[start:], "{")
	if open < 0 {
		t.Fatalf("style.css rule %q has no opening brace", marker)
	}
	open += start
	depth := 1
	for i := open + 1; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return css[open+1 : i]
			}
		}
	}
	t.Fatalf("style.css rule %q is unterminated", marker)
	return ""
}

func assertCSSRule(t *testing.T, css, marker string, wants ...string) {
	t.Helper()
	assertCSSRuleNth(t, css, marker, 0, wants...)
}

func assertCSSRuleNth(t *testing.T, css, marker string, occurrence int, wants ...string) {
	t.Helper()
	body := cssRuleBodyNth(t, css, marker, occurrence)
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("style.css rule %q (occurrence %d) is missing %q", marker, occurrence+1, want)
		}
	}
}

// cssRules returns selector/declaration pairs for plain declaration rules;
// at-rule wrappers are skipped because their bodies contain nested rules.
func cssRules(css string) [][2]string {
	withoutComments := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
	matches := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(withoutComments, -1)
	rules := make([][2]string, 0, len(matches))
	for _, match := range matches {
		rules = append(rules, [2]string{strings.TrimSpace(match[1]), match[2]})
	}
	return rules
}

// tokenNames extracts the custom property names defined in a token block.
func tokenNames(block string) map[string]bool {
	names := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)(--[a-z0-9-]+)\s*:`).FindAllStringSubmatch(block, -1) {
		names[match[1]] = true
	}
	return names
}

// tileRouteLabels extracts the rendered text of every .tile-route span.
func tileRouteLabels(t *testing.T, body string) []string {
	t.Helper()
	const open = `<span class="tile-route">`
	const labelOpen = `</i><span>`
	const labelClose = `</span></span>`
	labels := []string{}
	for rest := body; ; {
		start := strings.Index(rest, open)
		if start < 0 {
			return labels
		}
		rest = rest[start+len(open):]
		glyphEnd := strings.Index(rest, labelOpen)
		if glyphEnd < 0 {
			t.Fatalf("dashboard body has an incomplete .tile-route: %q", rest)
		}
		rest = rest[glyphEnd+len(labelOpen):]
		end := strings.Index(rest, labelClose)
		if end < 0 {
			t.Fatalf("dashboard body has an unterminated .tile-route: %q", rest)
		}
		labels = append(labels, rest[:end])
		rest = rest[end+len(labelClose):]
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
		`class="brand-mark" aria-hidden="true"`,
		`class="fa-solid fa-house brand-icon"`,
		`<span class="dashboard-subtitle">Home lab</span>`,
		`id="app-shell"`,
		`id="dashboard-header"`,
		`id="dashboard-sidebar"`,
		`id="nav-toggle"`,
		`id="dashboard-footer"`,
		`id="clock"`,
		`id="shortcuts-dialog"`,
		`id="shortcuts-help"`,
		`id="service-url"`,
		`id="service-description"`,
		`id="service-category"`,
		`id="category-options"`,
		`class="sidebar-nav" id="sidebar-nav"`,
		`class="sidebar-head"`,
		`id="nav-close"`,
		`id="category-heading"`,
		`id="category-list"`,
		`class="nav-filter"`,
		`data-filter="all"`,
		`aria-current="page"`,
		`data-filter="favorite"`,
		`class="nav-left"`,
		`class="nav-ico"`,
		`class="nav-label">All services</span>`,
		`class="nav-label">Favourites</span>`,
		`fa-solid fa-table-columns`,
		`fa-solid fa-clock-rotate-left tile-meta-icon`,
		`fa-solid fa-heart`,
		`id="count-all">3</span>`,
		`id="count-favorites">0</span>`,
		`class="rail-foot"`,
		`class="home-card" id="home-card" aria-label="Home lab summary"`,
		`<h3>Home lab</h3>`,
		`class="home-live"`,
		`<span class="dot" aria-hidden="true"></span> Live</span>`,
		`id="home-donut" role="img" aria-label="Service health pending"`,
		`id="home-online">–</strong><span>online</span>`,
		`id="home-status">Checking services…</strong>`,
		`id="home-detail">Running health checks.</span>`,
		`id="home-proxied">0</b>`,
		`id="home-categories">0</b>`,
		`id="home-favorites">0</b>`,
		`<span>Proxied services</span>`,
		`<span>Categories</span>`,
		`<span>Favourites</span>`,
		`href="http://10.28.95.1"`,
		`href="/filebrowser"`,
		`href="/ascii/"`,
		"fa-solid fa-wifi",
		"fa-solid fa-folder",
		"fa-solid fa-font",
		`id="service-icon-choose"`,
		`id="icon-picker"`,
		"/js/icons.js",
		`<link rel="stylesheet" href="/css/icons.css">`,
		`class="dashboard-tools"`,
		`class="topline"`,
		`class="filter-field"`,
		`class="fa-solid fa-magnifying-glass filter-icon" aria-hidden="true"`,
		`id="service-filter"`,
		`class="filter-kbd" aria-hidden="true">/</kbd>`,
		`id="filter-empty"`,
		`id="reorder-hint"`,
		`id="reorder-status"`,
		`class="run-status" id="run-status" role="status" aria-live="polite"`,
		`class="tile-handle"`,
		`data-action="reorder"`,
		`aria-label="Reorder Router Admin"`,
		`aria-describedby="reorder-hint"`,
		`id="theme-toggle"`,
		`aria-label="Switch to light theme"`,
		`title="Switch to light theme"`,
		`class="theme-icon theme-icon-sun"`,
		`class="theme-icon theme-icon-moon"`,
		`<script src="/js/theme.js"></script>`,
		`id="confirm-dialog"`,
		`id="confirm-title"`,
		`id="confirm-message"`,
		`id="confirm-status"`,
		`id="confirm-cancel"`,
		`id="confirm-remove"`,
		`id="service-accent"`,
		`value="#ffffff"`,
		`id="service-cover"`,
		`id="service-cover-file"`,
		`id="service-cover-preview"`,
		`id="service-cover-preview-image"`,
		`id="service-cover-pick"`,
		`id="service-cover-remove"`,
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="false" aria-label="Add Router Admin to favourites" title="Add to favourites">`,
		`aria-label="Add File Browser to favourites" title="Add to favourites"`,
		`aria-label="Add ASCII Studio to favourites" title="Add to favourites"`,
		`d="M12 2.8l2.85 5.78 6.38.93-4.62 4.5 1.09 6.35L12 17.36 6.3 20.36l1.09-6.35-4.62-4.5 6.38-.93z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	// Icons ship from the embedded /css/icons.css, so the page must not reach
	// out to a CDN, the empty state belongs only to the no-services page, and
	// the accent styles stay in style.css rather than an inline <style> block.
	// The default list has no accents, covers or commands, so no inline style,
	// .tile-cover, .tile-run or copy hooks may appear. Removed hooks (Proxied
	// pill, editor favourite checkbox, Recent nav/strip/storage links and the
	// old text star) must stay gone while "Proxied services" remains in the
	// Home lab card and no service is named Proxied in this default list.
	for _, unwanted := range []string{
		"cdnjs.cloudflare.com", `id="empty-state"`, "<style>", "has-cover", "tile-cover",
		"tile-copy", "tile-host", "copy-status", `data-action="copy"`, "Copy URL",
		`style="`, "Cover wall", "tile-badge", ">Proxied</span>",
		"service-favorite", "Show in Favourites",
		`data-filter="recent"`, "recent-strip", "recent-link", "recent-title", "recent-links",
		"★", `id="edit-toggle"`, `id="density-toggle"`, "density-label",
		`id="online-summary"`, `id="online-count"`, `id="filter-status"`, `class="topline-meta"`,
		`id="add-service"`, "add-tile", "tile-actions", "tile-action",
		`data-action="edit"`, `data-action="remove"`, ">Done reordering<",
		"tile-open", ">Open <svg",
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("dashboard body unexpectedly contains %q", unwanted)
		}
	}
	// The populated dashboard includes the static context menu with its four
	// actions and the hidden edit/remove entries, followed by the hidden
	// bottom-right reorder Done button.
	for _, want := range []string{
		`<div class="context-menu" id="context-menu" role="menu" aria-label="Dashboard actions" hidden>`,
		`<button type="button" class="context-menu-item" role="menuitem" data-context-action="add">Add new tile</button>`,
		`<button type="button" class="context-menu-item" role="menuitem" data-context-action="reorder">Reorder tiles</button>`,
		`<button type="button" class="context-menu-item" role="menuitem" data-context-action="edit" hidden>Edit tile</button>`,
		`<button type="button" class="context-menu-item context-menu-item-danger" role="menuitem" data-context-action="remove" hidden>Remove tile</button>`,
		`<button type="button" class="reorder-done" id="reorder-done" aria-label="Done reordering" hidden>Done</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing context menu/reorder markup %q", want)
		}
	}
	// The saved theme applies before the stylesheets load, so the script must
	// appear before every stylesheet link.
	themeScript := strings.Index(body, `<script src="/js/theme.js"></script>`)
	styleLink := strings.Index(body, `<link rel="stylesheet" href="/css/style.css">`)
	iconsLink := strings.Index(body, `<link rel="stylesheet" href="/css/icons.css">`)
	if themeScript < 0 || styleLink < 0 || iconsLink < 0 {
		t.Errorf("dashboard body is missing theme script (%d) or stylesheet links (%d, %d)", themeScript, styleLink, iconsLink)
	} else if themeScript > styleLink || themeScript > iconsLink {
		t.Errorf("theme script index %d must precede stylesheet links (%d, %d)", themeScript, styleLink, iconsLink)
	}
	if got := strings.Count(body, `id="theme-toggle"`); got != 1 {
		t.Errorf("dashboard body has %d theme toggles, want 1", got)
	}
	// Header order keeps the brand mark, title and subtitle ahead of the
	// slimmed control cluster: clock then theme toggle only.
	headerOrder := []string{
		`class="brand-mark"`,
		`<h1>Dashboard</h1>`,
		`class="dashboard-subtitle"`,
		`class="header-meta"`,
		`id="clock"`,
		`id="theme-toggle"`,
	}
	last := -1
	for _, hook := range headerOrder {
		idx := strings.Index(body, hook)
		if idx < 0 {
			t.Fatalf("dashboard body is missing header hook %q", hook)
		}
		if idx <= last {
			t.Errorf("header hook %q index %d must follow previous header hook index %d", hook, idx, last)
		}
		last = idx
	}
	headerMetaStart := strings.Index(body, `<div class="header-meta">`)
	if headerMetaStart < 0 {
		t.Fatal("dashboard body is missing header-meta")
	}
	headerMetaEnd := strings.Index(body[headerMetaStart:], "</div>")
	if headerMetaEnd < 0 {
		t.Fatal("dashboard body is missing header-meta close")
	}
	headerMeta := body[headerMetaStart : headerMetaStart+headerMetaEnd]
	for _, want := range []string{`id="clock"`, `id="theme-toggle"`} {
		if !strings.Contains(headerMeta, want) {
			t.Errorf("header-meta is missing %q", want)
		}
	}
	if got := strings.Count(headerMeta, "<button"); got != 1 {
		t.Errorf("header-meta has %d buttons, want 1 (theme toggle only)", got)
	}
	for _, unwanted := range []string{"edit-toggle", "density-toggle", "density-label"} {
		if strings.Contains(headerMeta, unwanted) {
			t.Errorf("header-meta unexpectedly contains %q", unwanted)
		}
	}
	// The Home lab card is pinned after the nav inside the sidebar aside.
	navEnd := strings.Index(body, "</nav>")
	railFoot := strings.Index(body, `class="rail-foot"`)
	homeCard := strings.Index(body, `id="home-card"`)
	asideEnd := strings.Index(body, "</aside>")
	if navEnd < 0 || railFoot < 0 || homeCard < 0 || asideEnd < 0 ||
		!(navEnd < railFoot && railFoot < homeCard && homeCard < asideEnd) {
		t.Errorf("Home lab card placement is wrong: </nav>=%d rail-foot=%d home-card=%d </aside>=%d", navEnd, railFoot, homeCard, asideEnd)
	}
	// The topline renders only the search field; the old right-hand chips and
	// their wrapper are gone, while the status lines below stay.
	topline := strings.Index(body, `class="topline"`)
	filterField := strings.Index(body, `class="filter-field"`)
	filterKbd := strings.Index(body, `class="filter-kbd" aria-hidden="true">/`)
	filterEmpty := strings.Index(body, `class="filter-empty" id="filter-empty"`)
	if topline < 0 || filterField < 0 || filterKbd < 0 || filterEmpty < 0 ||
		!(topline < filterField && filterField < filterKbd && filterKbd < filterEmpty) {
		t.Errorf("topline ordering is wrong: topline=%d filter-field=%d kbd=%d filter-empty=%d",
			topline, filterField, filterKbd, filterEmpty)
	}
	for _, unwanted := range []string{`class="topline-meta"`, `id="online-summary"`, `id="online-count"`, `id="filter-status"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("dashboard body unexpectedly contains removed top-line chip %q", unwanted)
		}
	}
	// Each service tile gets exactly one reorder handle, and the hint each
	// handle points at is rendered once by the populated toolbar.
	wantHandles := len(defaultServices())
	for _, hook := range []string{`class="tile-handle"`, `data-action="reorder"`, `aria-describedby="reorder-hint"`, `title="Drag to reorder, or use the arrow keys"`} {
		if got := strings.Count(body, hook); got != wantHandles {
			t.Errorf("dashboard body has %d %q hooks, want %d (one per service)", got, hook, wantHandles)
		}
	}
	// Every tile carries the new editorial structure: a plain art fallback,
	// top/bottom overlays, route and checked meta and one state pill. Every
	// tile also carries its own (empty) accent slot and command attributes;
	// the default list has no accents, categories, favourites, descriptions,
	// covers or commands.
	for _, hook := range []string{
		`data-accent=""`,
		`class="tile"`,
		`class="btn"`,
		`class="tile-art"`,
		`class="tile-info"`,
		`class="tile-title"`,
		`class="tile-icon"`,
		`class="tile-top"`,
		`class="tile-status"`,
		`class="tile-health"`,
		`class="tile-health-label"`,
		`class="tile-favorite"`,
		`data-action="favorite"`,
		`title="Add to favourites"`,
		`class="tile-favorite" data-action="favorite" aria-pressed="false"`,
		`class="tile-bottom"`,
		`class="tile-meta"`,
		`class="tile-route"`,
		`class="tile-checked"`,
		`data-health="unknown"`,
		`class="tile-health" data-health="unknown" role="img" aria-label="Health unknown" title="Health unknown"`,
		`aria-label="Health unknown"`,
		`title="Health unknown"`,
		`class="tile-checked-text">Checking…</span>`,
	} {
		if got := strings.Count(body, hook); got != wantHandles {
			t.Errorf("dashboard body has %d %q hooks, want %d (one per service)", got, hook, wantHandles)
		}
	}
	if got := strings.Count(body, `aria-pressed="true"`); got != 0 {
		t.Errorf("dashboard body has %d pressed stars, want 0 for the default non-favourite list", got)
	}
	for _, hook := range []string{`data-start-command="`, `data-stop-command="`, `data-workdir="`} {
		if got := strings.Count(body, hook); got != wantHandles {
			t.Errorf("dashboard body has %d %q hooks, want %d (one per service wrapper)", got, hook, wantHandles)
		}
	}
	// Tile data attributes stay on the wrapper: empty category/accent/commands,
	// favourite false, two proxies with targets and ASCII's redirect flag.
	for _, hook := range []struct {
		text string
		want int
	}{
		{`data-category=""`, 3},
		{`data-favorite="false"`, 3},
		{`data-proxy=""`, 1},
		{`data-proxy="/filebrowser"`, 1},
		{`data-proxy="/ascii"`, 1},
		{`data-target=""`, 1},
		{`data-redirect="false"`, 2},
		{`data-redirect="true"`, 1},
	} {
		if got := strings.Count(body, hook.text); got != hook.want {
			t.Errorf("dashboard body has %d %q hooks, want %d", got, hook.text, hook.want)
		}
	}
	for _, hook := range []string{
		`class="btn has-cover"`, `class="tile-cover"`,
		`class="tile-category"`, `class="tile-description"`,
		`class="tile-run"`, `class="tile-run-button"`, `class="tile-run-label"`,
		`data-action="start"`, `data-action="stop"`,
	} {
		if got := strings.Count(body, hook); got != 0 {
			t.Errorf("dashboard body has %d %q hooks, want 0", got, hook)
		}
	}
	// Route labels prefer the relative URL, then the proxy prefix, otherwise
	// the literal External link; the absolute host is never rendered as text.
	gotRoutes := tileRouteLabels(t, body)
	wantRoutes := []string{"External link", "/filebrowser", "/ascii/"}
	if len(gotRoutes) != len(wantRoutes) {
		t.Fatalf("dashboard route labels = %q, want %q", gotRoutes, wantRoutes)
	}
	for i := range wantRoutes {
		if gotRoutes[i] != wantRoutes[i] {
			t.Errorf("route label[%d] = %q, want %q", i, gotRoutes[i], wantRoutes[i])
		}
	}
	if strings.Contains(body, ">10.28.95.1<") || strings.Contains(body, ">http://10.28.95.1<") {
		t.Error("dashboard body rendered the absolute external host as tile text")
	}
}

func TestDashboardRendersCover(t *testing.T) {
	cfg := seedServices(t, []services.Service{
		{Name: "With Cover", URL: "https://example.test/covered", Icon: "fa-solid fa-image", Description: "Covered thing", Category: "Art", Favorite: true, Cover: "data:image/png;base64,iVBORw0KGgo="},
		{Name: "Plain", URL: "/plain", Icon: "fa-solid fa-wifi"},
	})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}

	body := recorder.Body.String()
	for _, want := range []string{
		`class="btn has-cover"`,
		`class="tile-cover"`,
		`src="data:image/png;base64,iVBORw0KGgo="`,
		`class="tile-art" aria-hidden="true"`,
		`class="tile-info"`,
		`class="tile-title"`,
		`class="tile-description"`,
		`>Covered thing</span>`,
		`class="tile-meta"`,
		`class="tile-route"`,
		`class="tile-checked"`,
		`class="tile-category"`,
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="true" aria-label="Remove With Cover from favourites" title="Remove from favourites">`,
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="false" aria-label="Add Plain to favourites" title="Add to favourites">`,
		`class="tile-top"`,
		`class="tile-bottom"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	for _, hook := range []struct {
		text string
		want int
	}{
		{`class="tile"`, 2},
		{`class="btn has-cover"`, 1},
		{`class="btn"`, 1},
		{`class="tile-cover"`, 1},
		{`class="tile-art"`, 1},
		{`class="tile-info"`, 2},
		{`class="tile-title"`, 2},
		{`class="tile-description"`, 1},
		{`class="tile-top"`, 2},
		{`class="tile-status"`, 2},
		{`class="tile-bottom"`, 2},
		{`class="tile-meta"`, 2},
		{`class="tile-route"`, 2},
		{`class="tile-checked"`, 2},
		{`class="tile-open"`, 0},
		{`tile-open`, 0},
		{`class="tile-health"`, 2},
		{`class="tile-health-label"`, 2},
		{`class="tile-category"`, 1},
		{`class="tile-favorite"`, 2},
		{`data-action="favorite"`, 2},
		{`aria-pressed="true"`, 1},
		{`class="tile-favorite" data-action="favorite" aria-pressed="false"`, 1},
		{`title="Remove from favourites"`, 1},
		{`title="Add to favourites"`, 1},
		{`class="tile-badge"`, 0},
		{`class="tile-run"`, 0},
	} {
		if got := strings.Count(body, hook.text); got != hook.want {
			t.Errorf("dashboard body has %d %q hooks, want %d", got, hook.text, hook.want)
		}
	}
	if strings.Contains(body, "★") {
		t.Error("dashboard body unexpectedly contains the removed visible ★ text")
	}
	// The covered tile uses its uploaded art and the plain tile falls back to
	// generated art; the absolute covered URL renders External link while the
	// relative /plain route stays literal.
	gotRoutes := tileRouteLabels(t, body)
	wantRoutes := []string{"External link", "/plain"}
	if len(gotRoutes) != len(wantRoutes) {
		t.Fatalf("dashboard route labels = %q, want %q", gotRoutes, wantRoutes)
	}
	for i := range wantRoutes {
		if gotRoutes[i] != wantRoutes[i] {
			t.Errorf("route label[%d] = %q, want %q", i, gotRoutes[i], wantRoutes[i])
		}
	}
	if strings.Contains(body, ">example.test") {
		t.Errorf("dashboard body rendered an absolute host as tile text")
	}
	if strings.Contains(body, "ZgotmplZ") {
		t.Errorf("dashboard body contains ZgotmplZ:\n%s", body)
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

func TestDashboardRendersAccentAndFavoriteStar(t *testing.T) {
	cfg := seedServices(t, []services.Service{
		{Name: "Accented", URL: "/accented", Icon: "fa-solid fa-wifi", Accent: "#ff8800"},
		{
			Name: "Proxied", URL: "/proxied/", Icon: "fa-solid fa-folder",
			Proxy: "/proxied", Target: "http://127.0.0.1:9", Accent: "#22cc88", Favorite: true,
		},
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
		`id="service-accent"`,
		`value="#ffffff"`,
		`class="tile-art" aria-hidden="true"`,
		`class="tile-icon"`,
		`class="tile-status"`,
		`data-favorite="true"`,
		`data-favorite="false"`,
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="true" aria-label="Remove Proxied from favourites" title="Remove from favourites">`,
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="false" aria-label="Add Accented to favourites" title="Add to favourites">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
	// The Proxied service name still renders as a tile title, but the old
	// Proxied card pill/badge is gone.
	if got := strings.Count(body, `<span class="name">Proxied</span>`); got != 1 {
		t.Errorf("dashboard body has %d Proxied service name spans, want 1", got)
	}
	if got := strings.Count(body, `>Proxied</span>`); got != 1 {
		t.Errorf("dashboard body has %d Proxied labels, want 1 (service name only)", got)
	}
	for _, unwanted := range []string{"tile-badge", `id="service-favorite"`, "Show in Favourites"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("dashboard body unexpectedly contains %q", unwanted)
		}
	}
	if got := strings.Count(body, `class="tile-favorite"`); got != 2 {
		t.Errorf("dashboard body has %d favourite star buttons, want 2", got)
	}
	if got := strings.Count(body, `data-action="favorite"`); got != 2 {
		t.Errorf("dashboard body has %d favourite actions, want 2", got)
	}
	if got := strings.Count(body, `aria-pressed="true"`); got != 1 {
		t.Errorf("dashboard body has %d pressed stars, want 1", got)
	}
	if got := strings.Count(body, `aria-pressed="false"`); got != 1 {
		t.Errorf("dashboard body has %d unpressed controls, want 1 (the unpressed star)", got)
	}
	if got := strings.Count(body, `title="Remove from favourites"`); got != 1 {
		t.Errorf("dashboard body has %d Remove from favourites titles, want 1", got)
	}
	if got := strings.Count(body, `title="Add to favourites"`); got != 1 {
		t.Errorf("dashboard body has %d Add to favourites titles, want 1", got)
	}
	if strings.Contains(body, "★") {
		t.Error("dashboard body unexpectedly contains the removed visible ★ text")
	}
	if got := strings.Count(body, `id="service-accent"`); got != 1 {
		t.Errorf("dashboard body has %d accent inputs, want 1", got)
	}
	if got := strings.Count(body, `class="tile-art"`); got != 2 {
		t.Errorf("dashboard body has %d tile-art fallbacks, want 2", got)
	}
	if got := strings.Count(body, `class="tile-meta"`); got != 2 {
		t.Errorf("dashboard body has %d tile-meta wrappers, want 2", got)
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
		`class="tile-category">Media</span>`,
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="true" aria-label="Remove Shows from favourites" title="Remove from favourites">`,
		`d="M12 2.8l2.85 5.78 6.38.93-4.62 4.5 1.09 6.35L12 17.36 6.3 20.36l1.09-6.35-4.62-4.5 6.38-.93z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"`,
		`class="tile-top"`,
		`class="tile-status"`,
		`class="tile-meta"`,
		`class="tile-route"`,
		`class="tile-checked"`,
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
		`data-action="favorite"`,
	} {
		if got := strings.Count(body, hook); got != 1 {
			t.Errorf("dashboard body has %d %q hooks, want 1", got, hook)
		}
	}
	// Category and the star button live in .tile-top outside the anchor and the
	// .tile-meta row; .tile-meta always carries only route + checked meta.
	// Category stays left; the health pill comes first in .tile-status with the
	// star button after it and no Proxied badge between them.
	anchorEnd := strings.Index(body, "</a>")
	tileTop := strings.Index(body, `class="tile-top"`)
	category := strings.Index(body, `class="tile-category"`)
	status := strings.Index(body, `class="tile-status"`)
	health := strings.Index(body, `class="tile-health"`)
	favorite := strings.Index(body, `class="tile-favorite"`)
	tileBottom := strings.Index(body, `class="tile-bottom"`)
	meta := strings.Index(body, `class="tile-meta"`)
	if anchorEnd < 0 || tileTop < 0 || category < 0 || status < 0 || health < 0 || favorite < 0 || tileBottom < 0 || meta < 0 ||
		!(anchorEnd < tileTop && tileTop < category && category < status && status < health && health < favorite && favorite < tileBottom && tileBottom < meta) {
		t.Errorf("tile overlay order is wrong: </a>=%d top=%d category=%d status=%d health=%d favorite=%d bottom=%d meta=%d",
			anchorEnd, tileTop, category, status, health, favorite, tileBottom, meta)
	}
	for _, unwanted := range []string{"tile-badge", `<span class="tile-badge">Proxied</span>`, ">Proxied</span>", "★"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("dashboard body unexpectedly contains %q", unwanted)
		}
	}
	if got := strings.Count(body, `aria-pressed="true"`); got != 1 {
		t.Errorf("dashboard body has %d pressed stars, want 1", got)
	}
	if got := strings.Count(body, `title="Remove from favourites"`); got != 1 {
		t.Errorf("dashboard body has %d Remove from favourites titles, want 1", got)
	}
	if strings.Contains(body, `title="Add to favourites"`) {
		t.Error("dashboard body unexpectedly renders an unpressed favourite title for the favourite tile")
	}
	// .tile-meta now gets the relative route label and no category/favourite.
	gotRoutes := tileRouteLabels(t, body)
	if len(gotRoutes) != 1 || gotRoutes[0] != "/shows" {
		t.Errorf("route labels = %q, want [/shows]", gotRoutes)
	}
	if strings.Count(body, `class="tile-meta"`) != 1 {
		t.Errorf("dashboard body has %d tile-meta wrappers, want 1", strings.Count(body, `class="tile-meta"`))
	}
}

func TestDashboardRendersDescription(t *testing.T) {
	cfg := seedServices(t, []services.Service{
		{Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book", Description: "Project documentation"},
		{Name: "Map", URL: "/hallownest/", Icon: "fa-solid fa-location-dot"},
	})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}

	body := recorder.Body.String()
	want := `class="tile-description" title="Project documentation">Project documentation</span>`
	if !strings.Contains(body, want) {
		t.Errorf("dashboard body is missing %q", want)
	}
	if got := strings.Count(body, `class="tile-description"`); got != 1 {
		t.Errorf("dashboard body has %d description hooks, want 1", got)
	}
	// Tiles no longer render a URL/host line under the description; the route
	// label prefers the relative path and falls back to External link.
	if strings.Contains(body, `class="tile-host"`) || strings.Contains(body, `class="tile-copy"`) {
		t.Errorf("dashboard body unexpectedly contains a host/copy line")
	}
	if strings.Contains(body, ">example.test") || strings.Contains(body, ">https://example.test/docs<") {
		t.Errorf("dashboard body rendered an absolute host as tile text")
	}
	gotRoutes := tileRouteLabels(t, body)
	wantRoutes := []string{"External link", "/hallownest/"}
	if len(gotRoutes) != len(wantRoutes) {
		t.Fatalf("route labels = %q, want %q", gotRoutes, wantRoutes)
	}
	for i := range wantRoutes {
		if gotRoutes[i] != wantRoutes[i] {
			t.Errorf("route label[%d] = %q, want %q", i, gotRoutes[i], wantRoutes[i])
		}
	}
	if got := strings.Count(body, `class="tile-meta"`); got != 2 {
		t.Errorf("dashboard body has %d tile-meta wrappers, want 2", got)
	}
	for _, hook := range []struct {
		text string
		want int
	}{
		{`class="tile-favorite"`, 2},
		{`data-action="favorite"`, 2},
		{`title="Add to favourites"`, 2},
		{`class="tile-badge"`, 0},
		{`aria-pressed="true"`, 0},
	} {
		if got := strings.Count(body, hook.text); got != hook.want {
			t.Errorf("dashboard body has %d %q hooks, want %d", got, hook.text, hook.want)
		}
	}
}

func TestDashboardRouteLabel(t *testing.T) {
	target := "http://127.0.0.1:9"
	cfg := seedServices(t, []services.Service{
		{
			Name: "Relative Wins", URL: "/custom/path", Icon: "fa-solid fa-link",
			Proxy: "/proxy", Target: target,
		},
		{
			Name: "Proxy Fallback", URL: "https://hidden.example.test/app", Icon: "fa-solid fa-folder",
			Proxy: "/demo", Target: target,
		},
		{Name: "Absolute Only", URL: "https://plain.example.test/page", Icon: "fa-solid fa-globe"},
	})
	recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}

	body := recorder.Body.String()
	got := tileRouteLabels(t, body)
	want := []string{"/custom/path", "/demo", "External link"}
	if len(got) != len(want) {
		t.Fatalf("route labels = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("route label[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	// A relative URL wins even when a proxy is configured, a non-relative URL
	// falls back to the proxy prefix, and only an absolute non-proxied tile
	// shows the literal External link. The absolute URLs stay in href only.
	if strings.Contains(body, ">hidden.example.test") ||
		strings.Contains(body, ">plain.example.test") ||
		strings.Contains(body, ">https://hidden.example.test/app<") ||
		strings.Contains(body, ">https://plain.example.test/page<") {
		t.Error("dashboard body rendered an absolute host as tile text")
	}
	for _, href := range []string{
		`href="/custom/path"`,
		`href="https://hidden.example.test/app"`,
		`href="https://plain.example.test/page"`,
	} {
		if !strings.Contains(body, href) {
			t.Errorf("dashboard body is missing tile link %q", href)
		}
	}
	if got := strings.Count(body, `External link`); got != 1 {
		t.Errorf("dashboard body renders %d External link labels, want 1", got)
	}
	if got := strings.Count(body, `class="tile-meta"`); got != 3 {
		t.Errorf("dashboard body has %d tile-meta wrappers, want 3", got)
	}
}

func TestDashboardHomeLabAndTopline(t *testing.T) {
	recorder := serve(t, mustServer(t, seedServices(t, defaultServices())), http.MethodGet, "/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}
	body := recorder.Body.String()

	// The Home lab card is pinned after the nav and before the aside ends.
	navEnd := strings.Index(body, "</nav>")
	railFoot := strings.Index(body, `<div class="rail-foot">`)
	cardStart := strings.Index(body, `<section class="home-card" id="home-card" aria-label="Home lab summary">`)
	asideEnd := strings.Index(body, "</aside>")
	if navEnd < 0 || railFoot < 0 || cardStart < 0 || asideEnd < 0 ||
		!(navEnd < railFoot && railFoot < cardStart && cardStart < asideEnd) {
		t.Fatalf("Home lab card placement is wrong: nav-end=%d rail-foot=%d card=%d aside-end=%d",
			navEnd, railFoot, cardStart, asideEnd)
	}
	cardEnd := strings.Index(body[cardStart:], "</section>")
	if cardEnd < 0 {
		t.Fatal("Home lab card is missing its closing </section>")
	}
	card := body[cardStart : cardStart+cardEnd]
	for _, want := range []string{
		`class="home-head"`,
		`<h3>Home lab</h3>`,
		`class="home-live"`,
		`<span class="dot" aria-hidden="true"></span> Live</span>`,
		`class="home-main"`,
		`class="home-donut" id="home-donut" role="img" aria-label="Service health pending"`,
		`<strong id="home-online">–</strong><span>online</span>`,
		`class="home-copy"`,
		`<strong id="home-status">Checking services…</strong>`,
		`<span id="home-detail">Running health checks.</span>`,
		`class="home-rows"`,
		`class="home-row"`,
		`<span>Proxied services</span><b id="home-proxied">0</b>`,
		`<span>Categories</span><b id="home-categories">0</b>`,
		`<span>Favourites</span><b id="home-favorites">0</b>`,
	} {
		if !strings.Contains(card, want) {
			t.Errorf("Home lab card is missing %q", want)
		}
	}
	if got := strings.Count(card, `class="home-row"`); got != 3 {
		t.Errorf("Home lab card has %d rows, want 3", got)
	}

	// The top line now holds only the search field with icon + / kbd; the old
	// right-hand chips/wrapper are gone.
	toplineStart := strings.Index(body, `<div class="topline">`)
	filterEmpty := strings.Index(body, `<p class="filter-empty" id="filter-empty" hidden></p>`)
	if toplineStart < 0 || filterEmpty < 0 || toplineStart >= filterEmpty {
		t.Fatalf("topline bounds are wrong: start=%d filter-empty=%d", toplineStart, filterEmpty)
	}
	topline := body[toplineStart:filterEmpty]
	for _, want := range []string{
		`class="filter-field"`,
		`class="fa-solid fa-magnifying-glass filter-icon" aria-hidden="true"`,
		`<input type="search" id="service-filter" aria-label="Filter services" aria-keyshortcuts="/" placeholder="Filter services"`,
		`<kbd class="filter-kbd" aria-hidden="true">/</kbd>`,
	} {
		if !strings.Contains(topline, want) {
			t.Errorf("top line is missing %q", want)
		}
	}
	for _, unwanted := range []string{
		`class="topline-meta"`, `id="online-summary"`, `id="online-count"`, `id="filter-status"`,
	} {
		if strings.Contains(topline, unwanted) {
			t.Errorf("top line unexpectedly contains removed %q", unwanted)
		}
	}
	if strings.Contains(body, "Cover wall") {
		t.Error("dashboard body unexpectedly contains the removed Cover wall label")
	}

	// The same elements are absent from the empty dashboard, while the card
	// stays in the DOM inside the hidden sidebar.
	empty := serve(t, mustServer(t, config.Config{ServicesPath: tempServicesPath(t)}), http.MethodGet, "/").Body.String()
	for _, want := range []string{`id="dashboard-sidebar" aria-label="Service navigation" hidden`, `id="home-card"`} {
		if !strings.Contains(empty, want) {
			t.Errorf("empty dashboard is missing %q", want)
		}
	}
	for _, unwanted := range []string{
		`class="topline"`, `class="topline-meta"`, `id="online-summary"`, `id="online-count"`,
		`id="filter-status"`, `id="run-status"`,
	} {
		if strings.Contains(empty, unwanted) {
			t.Errorf("empty dashboard unexpectedly contains %q", unwanted)
		}
	}
}

func TestDashboardContextMenuAndShortcuts(t *testing.T) {
	body := serve(t, mustServer(t, seedServices(t, defaultServices())), http.MethodGet, "/").Body.String()

	menuOpen := `<div class="context-menu" id="context-menu" role="menu" aria-label="Dashboard actions" hidden>`
	menuStart := strings.Index(body, menuOpen)
	lastDialogEnd := strings.LastIndex(body, "</dialog>")
	doneOpen := `<button type="button" class="reorder-done" id="reorder-done" aria-label="Done reordering" hidden>Done</button>`
	doneStart := strings.Index(body, doneOpen)
	iconsScript := strings.Index(body, `<script src="/js/icons.js"`)
	if menuStart < 0 || lastDialogEnd < 0 || iconsScript < 0 || !(lastDialogEnd < menuStart && menuStart < iconsScript) {
		t.Fatalf("context menu placement is wrong: last-dialog=%d menu=%d icons-script=%d", lastDialogEnd, menuStart, iconsScript)
	}
	menuEnd := strings.Index(body[menuStart:], "</div>")
	if menuEnd < 0 {
		t.Fatal("context menu is missing its closing </div>")
	}
	menuClose := menuStart + menuEnd + len("</div>")
	menu := body[menuStart : menuStart+menuEnd]
	if doneStart < 0 || !(menuClose < doneStart && doneStart < iconsScript) {
		t.Fatalf("reorder Done button placement is wrong: menu-close=%d done=%d icons-script=%d", menuClose, doneStart, iconsScript)
	}
	if strings.Contains(menu, "Done reordering") || strings.Contains(menu, ">Done<") {
		t.Error("context menu unexpectedly contains a dynamic Done reordering item")
	}
	if got := strings.Count(body, `id="reorder-done"`); got != 1 {
		t.Errorf("dashboard body has %d reorder-done hooks, want 1", got)
	}
	if got := strings.Count(body, `>Done</button>`); got != 1 {
		t.Errorf("dashboard body has %d visible Done labels, want 1", got)
	}
	if strings.Contains(body, ">Done reordering<") {
		t.Error("dashboard body unexpectedly renders visible >Done reordering< text")
	}
	for _, want := range []string{
		menuOpen,
		`<button type="button" class="context-menu-item" role="menuitem" data-context-action="add">Add new tile</button>`,
		`<button type="button" class="context-menu-item" role="menuitem" data-context-action="reorder">Reorder tiles</button>`,
		`<button type="button" class="context-menu-item" role="menuitem" data-context-action="edit" hidden>Edit tile</button>`,
		`<button type="button" class="context-menu-item context-menu-item-danger" role="menuitem" data-context-action="remove" hidden>Remove tile</button>`,
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("context menu is missing %q", want)
		}
	}
	if got := strings.Count(menu, `<button`); got != 4 {
		t.Errorf("context menu has %d buttons, want 4", got)
	}
	if got := strings.Count(menu, `role="menuitem"`); got != 4 {
		t.Errorf("context menu has %d menuitem roles, want 4", got)
	}
	if got := strings.Count(menu, `data-context-action=`); got != 4 {
		t.Errorf("context menu has %d data-context-action hooks, want 4", got)
	}
	for _, action := range []string{"add", "reorder", "edit", "remove"} {
		if got := strings.Count(menu, `data-context-action="`+action+`"`); got != 1 {
			t.Errorf("context menu has %d %q actions, want 1", got, action)
		}
	}
	if got := strings.Count(menu, `context-menu-item-danger`); got != 1 {
		t.Errorf("context menu has %d danger items, want 1", got)
	}
	for _, want := range []string{"Add new tile", "Reorder tiles", "Edit tile", "Remove tile"} {
		if !strings.Contains(menu, ">"+want+"</button>") {
			t.Errorf("context menu is missing label %q", want)
		}
	}

	listOpen := `<ul class="shortcuts-list">`
	listStart := strings.Index(body, listOpen)
	if listStart < 0 {
		t.Fatal("shortcuts dialog is missing its shortcuts-list")
	}
	listEnd := strings.Index(body[listStart:], "</ul>")
	if listEnd < 0 {
		t.Fatal("shortcuts-list is missing its closing </ul>")
	}
	list := body[listStart : listStart+listEnd]
	for _, want := range []string{
		`<li><kbd>/</kbd><span>Focus the service filter</span></li>`,
		`<li><kbd>?</kbd><span>Open this shortcuts dialog</span></li>`,
		`<li><kbd>Esc</kbd><span>Close the dialog, drawer, filter or menus</span></li>`,
		`<li><kbd>Arrow keys</kbd><span>Move the focused tile while reordering</span></li>`,
	} {
		if !strings.Contains(list, want) {
			t.Errorf("shortcuts-list is missing row %q", want)
		}
	}
	if got := strings.Count(list, "<li>"); got != 4 {
		t.Errorf("shortcuts-list has %d rows, want 4", got)
	}
	for _, unwanted := range []string{`<kbd>e</kbd>`, "Toggle edit mode"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("shortcuts dialog unexpectedly contains removed row/text %q", unwanted)
		}
	}

	// Empty dashboards still render the static context menu, Done button and
	// shortcuts dialog, but no edit controls, add tile or toolbar chips.
	empty := serve(t, mustServer(t, config.Config{ServicesPath: tempServicesPath(t)}), http.MethodGet, "/").Body.String()
	for _, want := range []string{
		menuOpen,
		doneOpen,
		`<li><kbd>Esc</kbd><span>Close the dialog, drawer, filter or menus</span></li>`,
		`<li><kbd>Arrow keys</kbd><span>Move the focused tile while reordering</span></li>`,
	} {
		if !strings.Contains(empty, want) {
			t.Errorf("empty dashboard is missing %q", want)
		}
	}
	for _, unwanted := range []string{`<kbd>e</kbd>`, "Toggle edit mode", `id="edit-toggle"`, `id="density-toggle"`, `id="add-service"`, "tile-actions", ">Done reordering<"} {
		if strings.Contains(empty, unwanted) {
			t.Errorf("empty dashboard unexpectedly contains %q", unwanted)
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
		`<p class="empty-state-text">Right-click anywhere on the dashboard to add your first service.</p>`,
		`class="rail-foot"`,
		`id="home-card"`,
		`id="home-donut"`,
		`id="home-online"`,
		`id="home-status"`,
		`id="home-detail"`,
		`id="home-proxied"`,
		`id="home-categories"`,
		`id="home-favorites"`,
		`<div class="context-menu" id="context-menu" role="menu" aria-label="Dashboard actions" hidden>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty dashboard body is missing %q", want)
		}
	}
	// The shell chrome is always rendered, but with no services the sidebar
	// (including its pinned Home lab card) and its toggle start hidden until
	// there is navigation to show.
	for _, want := range []string{
		`id="dashboard-footer"`,
		`id="clock"`,
		`id="theme-toggle"`,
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
	// Removed edit/density/add/chips/Recent/badge/editor-favourite hooks are
	// gone completely from the empty dashboard too.
	for _, unwanted := range []string{
		`id="service-filter"`, `id="filter-status"`, `id="filter-empty"`,
		`id="online-summary"`, `id="online-count"`, `class="topline"`, `class="topline-meta"`,
		`class="dashboard-tools"`, `id="run-status"`, "Cover wall",
		`id="edit-toggle"`, `id="density-toggle"`, "density-label",
		`id="add-service"`, "add-tile", "tile-actions", "tile-action",
		`data-action="edit"`, `data-action="remove"`,
		"tile-badge", "service-favorite", "Show in Favourites",
		`data-filter="recent"`, "recent-strip", "recent-link", "recent-title", "recent-links",
		`class="tile-favorite"`, `data-action="favorite"`, ">Proxied</span>", "★",
		"tile-open", ">Open <svg",
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("empty dashboard unexpectedly contains %q", unwanted)
		}
	}
	// Reorder controls belong to the populated grid: no handle, hint or status
	// exists when there is nothing to drag, and no editorial tile chrome leaks
	// into the empty grid.
	for _, unwanted := range []string{
		"tile-handle", "reorder-hint", "reorder-status", `data-action="reorder"`,
		`class="tile-art"`, `class="tile-cover"`, `class="tile-top"`,
		`class="tile-bottom"`, `class="tile-run"`,
		`class="tile-health"`,
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("empty dashboard unexpectedly contains %q", unwanted)
		}
	}
	// Every service tile is a <div class="tile"> wrapping an <a class="btn">.
	// With no services.json there must be none.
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
	if !strings.Contains(body, "background-color: var(--shell-bg)") {
		t.Errorf("style.css body does not look like the dashboard stylesheet")
	}

	// Themes set color-scheme and keep the pinned shell/accent values. Both
	// token blocks must define exactly the same custom property names, with the
	// new editorial overlay token families present in each.
	darkBlock := cssRuleBody(t, body, ":root {")
	lightBlock := cssRuleBody(t, body, `:root[data-theme="light"] {`)
	assertCSSRule(t, body, ":root {",
		"color-scheme: dark;",
		"--accent: #8ab4f8;",
		"--shell-bg: #1e2023;",
		"--tile-ink-base: #ffffff;",
		"--tile-ink-on-art: #ffffff;",
	)
	assertCSSRule(t, body, `:root[data-theme="light"] {`,
		"color-scheme: light;",
		"--accent: #1d5fbf;",
		"--shell-bg: #f2f4f6;",
		"--tile-ink-base: #000000;",
		"--tile-ink-on-art: #ffffff;",
	)
	darkNames := tokenNames(darkBlock)
	lightNames := tokenNames(lightBlock)
	if len(darkNames) == 0 || len(lightNames) == 0 {
		t.Fatalf("token blocks are empty: dark=%d light=%d", len(darkNames), len(lightNames))
	}
	if len(darkNames) != 70 || len(lightNames) != 70 {
		t.Errorf("token counts = %d/%d, want 70/70 with the four --tile-open-* tokens removed", len(darkNames), len(lightNames))
	}
	for name := range darkNames {
		if !lightNames[name] {
			t.Errorf(":root token %q is missing from :root[data-theme=\"light\"]", name)
		}
	}
	for name := range lightNames {
		if !darkNames[name] {
			t.Errorf("light token %q is missing from :root", name)
		}
	}
	newTokens := []string{
		"--tile-art-bg", "--tile-art-glow", "--tile-border", "--tile-border-strong",
		"--tile-shadow", "--tile-scrim-top", "--tile-scrim-mid", "--tile-scrim-low",
		"--tile-scrim-bottom", "--tile-scrim-side", "--tile-overlay-text",
		"--tile-overlay-muted", "--tile-overlay-soft", "--tile-glass-bg",
		"--tile-glass-border", "--tile-glass-text", "--tile-online-text",
		"--tile-online-bg", "--tile-online-border", "--tile-offline-text",
		"--tile-offline-bg", "--tile-offline-border", "--tile-unknown-text",
		"--tile-unknown-bg", "--tile-unknown-border", "--tile-star",
		"--tile-run-bg", "--tile-run-border",
		"--tile-run-text", "--tile-ink-on-art", "--home-card-bg",
		"--home-card-glow",
	}
	for _, token := range newTokens {
		if !darkNames[token] {
			t.Errorf(":root is missing new token %q", token)
		}
		if !lightNames[token] {
			t.Errorf(":root[data-theme=\"light\"] is missing new token %q", token)
		}
	}
	for name, block := range map[string]string{"dark": darkBlock, "light": lightBlock} {
		for _, want := range []string{
			"--tile-art-bg: #121519;",
			"--tile-overlay-text: #ffffff;",
			"--tile-star: #ffe4a3;",
		} {
			if !strings.Contains(block, want) {
				t.Errorf("%s token block is missing dark overlay value %q", name, want)
			}
		}
	}
	// Every colour outside the two token blocks must read a custom property
	// or a var()/color-mix() derivative; only transparent/currentColor literals
	// are allowed, so raw hex/rgb/hsl literals must not appear.
	withoutTokens := regexp.MustCompile(`(?s):root \{.*?\}`).ReplaceAllString(body, "")
	withoutTokens = regexp.MustCompile(`(?s):root\[data-theme="light"\] \{.*?\}`).ReplaceAllString(withoutTokens, "")
	withoutTokens = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(withoutTokens, "")
	if loc := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`).FindStringIndex(withoutTokens); loc != nil {
		t.Errorf("style.css uses raw colour literal %q outside the token blocks", withoutTokens[loc[0]:loc[1]])
	}
	if loc := regexp.MustCompile(`\b(?:rgba?|hsla?)\s*\(`).FindStringIndex(withoutTokens); loc != nil {
		t.Errorf("style.css uses raw colour function %q outside the token blocks", withoutTokens[loc[0]:loc[1]])
	}

	// Per-tile derived accent ink mixes toward the light art ink in both
	// themes; the old --tile-ink-base derivation is gone.
	tileRule := cssRuleBody(t, body, "\n.tile {")
	for _, want := range []string{
		"--tile-accent: var(--accent);",
		"--tile-accent-ink: color-mix(in srgb, var(--tile-accent) 62%, var(--tile-ink-on-art));",
	} {
		if !strings.Contains(tileRule, want) {
			t.Errorf("style.css .tile rule is missing %q", want)
		}
	}
	if strings.Contains(tileRule, "--tile-ink-base") {
		t.Error("style.css .tile still derives accent ink from --tile-ink-base")
	}
	assertCSSRule(t, body, `:root[data-theme="light"] .tile {`,
		"--tile-accent-ink: color-mix(in srgb, var(--tile-accent) 62%, var(--tile-ink-on-art));",
	)

	// Shell dimensions: 232px rail, 64px header, 40px footer and 30px main
	// side padding.
	assertCSSRule(t, body, "\n.app-shell {",
		"display: grid;",
		"grid-template-columns: 232px minmax(0, 1fr);",
		"grid-template-rows: 64px minmax(0, 1fr) 40px;",
		"background-color: var(--shell-bg);",
	)
	assertCSSRule(t, body, "\n.app-shell:has(> .dashboard-sidebar[hidden]) {",
		"grid-template-columns: minmax(0, 1fr);",
	)
	assertCSSRule(t, body, "\n.dashboard-header {",
		"display: flex;",
		"align-items: center;",
		"padding: 0 30px;",
		"background-color: var(--shell-bar);",
	)
	assertCSSRule(t, body, "\n.brand-mark {",
		"width: 36px;",
		"height: 36px;",
		"background: linear-gradient(145deg, var(--accent-strong), var(--accent));",
		"border-radius: 11px;",
	)
	assertCSSRule(t, body, "\n.dashboard-subtitle {",
		"color: var(--shell-muted);",
		"border-left: 1px solid var(--shell-line);",
	)
	assertCSSRule(t, body, "\n.dashboard-sidebar {",
		"display: flex;",
		"flex-direction: column;",
		"min-height: 0;",
		"overflow-y: auto;",
		"background-color: var(--shell-panel);",
	)
	assertCSSRule(t, body, "\n.rail-foot {", "margin-top: auto;")
	assertCSSRule(t, body, "\n.dashboard-main {",
		"display: flex;",
		"flex-direction: column;",
		"min-height: 0;",
		"padding: 24px 30px 26px;",
		"overflow-y: auto;",
	)
	assertCSSRule(t, body, "\n.dashboard-footer {",
		"display: flex;",
		"min-height: 40px;",
		"padding: 0 30px;",
		"background-color: var(--shell-bar);",
	)

	// Sidebar nav: 42px items, 26px icon boxes, active accent gradient with a
	// 3px inset bar, and count pills.
	assertCSSRule(t, body, "\n.nav-filter {",
		"height: 42px;",
		"min-height: 42px;",
		"border-radius: 11px;",
	)
	assertCSSRule(t, body, "\n.nav-left {", "display: inline-flex;", "gap: 10px;")
	assertCSSRule(t, body, "\n.nav-ico {", "width: 26px;", "height: 26px;")
	assertCSSRule(t, body, "\n.nav-count {", "border-radius: 999px;")
	assertCSSRule(t, body, `.nav-filter[aria-current="page"] {`,
		"background: linear-gradient(90deg,",
		"inset 3px 0 0 var(--accent)",
	)

	// Home lab card: full-width rail card, Live pill, 66px conic donut driven
	// by the two percentage custom properties, copy and count rows.
	assertCSSRule(t, body, "\n.home-card {",
		"position: relative;",
		"overflow: hidden;",
		"background: var(--home-card-bg);",
		"border-radius: 16px;",
	)
	assertCSSRule(t, body, "\n.home-live {",
		"border-radius: 999px;",
		"text-transform: uppercase;",
	)
	assertCSSRule(t, body, "\n.home-main {", "display: flex;", "align-items: center;")
	assertCSSRule(t, body, "\n.home-donut {",
		"width: 66px;",
		"height: 66px;",
		"background: conic-gradient(",
		"var(--dot-up) 0 var(--home-up-pct, 0%)",
		"var(--dot-down) var(--home-up-pct, 0%) var(--home-down-end, 0%)",
		"var(--dot-unknown) var(--home-down-end, 0%) 100%",
		"border-radius: 50%;",
	)
	assertCSSRuleNth(t, body, "\n.home-rows {", 1, "display: flex;", "flex-direction: column;")
	assertCSSRule(t, body, "\n.home-row {", "display: flex;", "justify-content: space-between;")

	// Tools: 390px/44px search field with leading icon and trailing / kbd,
	// wrapping top line, and the two 32px pills.
	assertCSSRule(t, body, "\n.topline {",
		"display: flex;",
		"flex-wrap: wrap;",
		"align-items: center;",
		"gap: 12px;",
	)
	assertCSSRule(t, body, "\n.filter-field {",
		"position: relative;",
		"display: flex;",
		"width: 390px;",
		"height: 44px;",
	)
	assertCSSRule(t, body, "\n.filter-icon {", "position: absolute;", "left: 14px;")
	assertCSSRule(t, body, "\n.filter-kbd {", "position: absolute;", "right: 10px;")
	assertCSSRule(t, body, "\n.filter-empty {", "margin: 12px 0 0;")

	// Reorder mode: handles hidden by default and revealed only under
	// body.is-reorder-mode; the same class hides the top pills while leaving
	// the run pill visible.
	assertCSSRule(t, body, "\n.tile-handle {",
		"position: absolute;",
		"top: 12px;",
		"left: 12px;",
		"opacity: 0;",
		"visibility: hidden;",
	)
	assertCSSRule(t, body, "body.is-reorder-mode .tile-handle {",
		"opacity: 1;",
		"visibility: visible;",
	)
	assertCSSRule(t, body, "body.is-reorder-mode .tile-top {",
		"opacity: 0;",
		"visibility: hidden;",
	)
	assertCSSRule(t, body, `body:not(.is-reorder-mode) .reorder-status:not([data-tone="error"]) {`, "display: none;")
	assertCSSRule(t, body, "\n.reorder-status {",
		"min-height: 1.2em;",
		"overflow-wrap: anywhere;",
	)
	assertCSSRule(t, body, "\n.reorder-status:empty {", "display: none;")
	assertCSSRule(t, body, `.reorder-status[data-tone="error"] {`, "color: var(--danger);")

	// Context menu: fixed glass panel with four full-width items, danger item
	// and hidden-state rules, all token-driven.
	assertCSSRule(t, body, "\n.context-menu {",
		"position: fixed;",
		"z-index: 1200;",
		"min-width: 196px;",
		"padding: 6px;",
		"box-sizing: border-box;",
		"background-color: var(--panel);",
		"color: var(--text);",
		"border: 1px solid var(--line-strong);",
		"border-radius: 12px;",
		"box-shadow: 0 18px 40px var(--shadow-strong);",
	)
	assertCSSRule(t, body, ".context-menu[hidden] {", "display: none;")
	assertCSSRule(t, body, "\n.context-menu-item {",
		"display: flex;",
		"align-items: center;",
		"width: 100%;",
		"min-height: 40px;",
		"padding: 8px 12px;",
		"background-color: transparent;",
		"color: var(--text);",
		"font: inherit;",
		"font-size: 0.86rem;",
		"font-weight: 550;",
		"text-align: left;",
		"border: 0;",
		"border-radius: 8px;",
		"cursor: pointer;",
	)
	assertCSSRule(t, body, ".context-menu-item:hover,\n.context-menu-item:focus-visible {",
		"background-color: var(--surface-hover);",
		"color: var(--text-strong);",
	)
	assertCSSRuleNth(t, body, ".context-menu-item:focus-visible {", 1,
		"outline: 2px solid var(--accent);",
		"outline-offset: -2px;",
	)
	assertCSSRule(t, body, ".context-menu-item[hidden] {", "display: none;")
	assertCSSRule(t, body, ".context-menu-item-danger {", "color: var(--danger);")
	assertCSSRule(t, body, ".context-menu-item-danger:hover,\n.context-menu-item-danger:focus-visible {",
		"background-color: var(--danger-bg);",
		"color: var(--on-danger);",
	)

	// Reorder-mode Done button: fixed bottom-right accent CTA, hidden outside
	// reorder mode, with hover/focus/active/disabled states.
	assertCSSRule(t, body, "\n.reorder-done {",
		"position: fixed;",
		"right: 30px;",
		"bottom: 56px;",
		"z-index: 1150;",
		"min-height: 42px;",
		"padding: 0 20px;",
		"box-sizing: border-box;",
		"color: var(--on-accent);",
		"background-color: var(--accent);",
		"font: inherit;",
		"font-size: 0.88rem;",
		"font-weight: 700;",
		"border: 1px solid var(--accent);",
		"border-radius: 11px;",
		"cursor: pointer;",
		"box-shadow: 0 12px 28px var(--shadow-strong);",
		"transition: background-color 0.15s ease, border-color 0.15s ease, transform 0.15s ease;",
	)
	assertCSSRule(t, body, ".reorder-done[hidden] {", "display: none;")
	assertCSSRule(t, body, ".reorder-done:focus-visible {",
		"outline: 2px solid var(--accent);",
		"outline-offset: 3px;",
	)
	assertCSSRule(t, body, ".reorder-done:active {",
		"background-color: var(--accent-strong);",
		"border-color: var(--accent-strong);",
		"transform: translateY(1px);",
	)
	assertCSSRule(t, body, ".reorder-done:disabled {",
		"opacity: 0.55;",
		"cursor: not-allowed;",
		"transform: none;",
	)
	assertCSSRule(t, body, ".reorder-done:hover {",
		"background-color: var(--accent-strong);",
		"border-color: var(--accent-strong);",
	)
	if strings.Contains(body, "Done reordering") {
		t.Error("style.css must not contain a dynamic Done reordering label")
	}

	// Editorial grid and full-bleed 2:1 cards: auto-fill tracks keep empty
	// columns in filtered views, rows stay content-height and top-aligned, and
	// cards keep the 2/1 ratio with a 23px radius.
	assertCSSRule(t, body, "\n.grid {",
		"display: grid;",
		"flex: 0 0 auto;",
		"grid-template-columns: repeat(auto-fill, minmax(min(100%, 430px), 1fr));",
		"grid-auto-rows: auto;",
		"gap: 20px;",
		"min-height: 0;",
		"align-items: stretch;",
		"align-content: start;",
	)
	assertCSSRule(t, body, "\n.btn {",
		"height: auto;",
		"min-height: 0;",
		"aspect-ratio: 2 / 1;",
		"overflow: hidden;",
		"background-color: var(--tile-art-bg);",
		"border: 1px solid var(--tile-border);",
		"border-radius: 23px;",
		"box-shadow: var(--tile-shadow);",
		"color: var(--tile-overlay-text);",
	)
	assertCSSRule(t, body, "\n.tile > .btn {",
		"flex: 1 1 auto;",
		"width: 100%;",
		"height: auto;",
		"min-height: 0;",
		"aspect-ratio: 2 / 1;",
	)
	assertCSSRule(t, body, "\n.tile-ghost > .btn {", "height: 100%;")
	for _, selector := range []string{"\n.btn {", "\n.tile > .btn {"} {
		if strings.Contains(cssRuleBody(t, body, selector), "aspect-ratio: auto;") {
			t.Errorf("style.css rule %q must keep the 2/1 ratio, not aspect-ratio: auto", strings.TrimSpace(selector))
		}
	}
	assertCSSRule(t, body, "\n.tile-cover {",
		"position: absolute;",
		"inset: 0;",
		"z-index: 0;",
	)
	assertCSSRule(t, body, "\n.tile-cover img {",
		"object-fit: cover;",
		"object-position: center 38%;",
		"transform: scale(1.015);",
	)
	assertCSSRule(t, body, ".btn:not(.has-cover) .tile-art {",
		"position: absolute;",
		"inset: 0;",
		"z-index: 0;",
		"pointer-events: none;",
	)
	assertCSSRule(t, body, ".btn:not(.has-cover) .tile-art i {",
		"color: var(--tile-accent);",
		"font-size: clamp(220px, 26vw, 330px);",
		"opacity: 0.34;",
		"transform: rotate(-14deg);",
	)
	assertCSSRule(t, body, ".btn::before {",
		"position: absolute;",
		"inset: 0;",
		"z-index: 1;",
		"pointer-events: none;",
		"var(--tile-scrim-top)",
		"var(--tile-scrim-bottom)",
		"var(--tile-scrim-side)",
	)

	// Bottom-left title block over the scrim.
	assertCSSRule(t, body, "\n.tile-info {",
		"position: relative;",
		"z-index: 2;",
		"align-items: flex-start;",
		"width: 100%;",
		"padding: 0 24px 66px;",
		"text-align: left;",
	)
	assertCSSRule(t, body, "\n.tile-title {",
		"display: flex;",
		"align-items: center;",
		"gap: 12px;",
	)
	assertCSSRule(t, body, "\n.tile-icon {",
		"width: 44px;",
		"height: 44px;",
		"border-radius: 14px;",
	)
	assertCSSRule(t, body, "\n.tile-icon .icon {",
		"color: var(--tile-accent-ink);",
		"font-size: 17px;",
	)
	assertCSSRule(t, body, "\n.name {",
		"color: var(--tile-overlay-text);",
		"font-size: 30px;",
		"font-weight: 700;",
		"text-align: left;",
	)
	assertCSSRule(t, body, "\n.tile-description {",
		"max-width: 52ch;",
		"margin-top: 8px;",
		"color: var(--tile-overlay-muted);",
		"overflow-wrap: anywhere;",
		"text-align: left;",
		"white-space: normal;",
	)

	// Top and bottom overlays stay outside the anchor and pass pointer events
	// through, with the status/favourite glass pills and meta.
	assertCSSRule(t, body, "\n.tile-top {",
		"position: absolute;",
		"top: 17px;",
		"left: 20px;",
		"right: 20px;",
		"z-index: 3;",
		"display: flex;",
		"align-items: center;",
		"justify-content: space-between;",
		"pointer-events: none;",
	)
	assertCSSRule(t, body, "\n.tile-category {",
		"text-transform: uppercase;",
		"background-color: var(--tile-glass-bg);",
		"border: 1px solid var(--tile-glass-border);",
		"border-radius: 999px;",
	)
	assertCSSRule(t, body, "\n.tile-status {",
		"display: flex;",
		"align-items: center;",
		"gap: 6px;",
	)
	assertCSSRule(t, body, "\n.tile-health {",
		"padding: 0 10px;",
		"color: var(--tile-unknown-text);",
		"background-color: var(--tile-unknown-bg);",
		"border: 1px solid var(--tile-unknown-border);",
	)
	assertCSSRule(t, body, ".tile-health::before {",
		"width: 6px;",
		"height: 6px;",
		"background-color: var(--dot-unknown);",
	)
	assertCSSRule(t, body, `.tile-health[data-health="up"] {`,
		"color: var(--tile-online-text);",
		"background-color: var(--tile-online-bg);",
		"border-color: var(--tile-online-border);",
	)
	assertCSSRule(t, body, `.tile-health[data-health="down"] {`,
		"color: var(--tile-offline-text);",
		"background-color: var(--tile-offline-bg);",
		"border-color: var(--tile-offline-border);",
	)
	assertCSSRule(t, body, "\n.tile-health-label {", "display: inline;")
	// The star is a real view-mode button: 28px glass circle, pointer events
	// re-enabled inside the click-through top overlay, soft outline by default
	// and filled/star-coloured under aria-pressed="true".
	assertCSSRule(t, body, "\n.tile-favorite {",
		"display: inline-flex;",
		"width: 28px;",
		"height: 28px;",
		"margin: 0;",
		"padding: 0;",
		"color: var(--tile-overlay-soft);",
		"font: inherit;",
		"background-color: var(--tile-glass-bg);",
		"border: 1px solid var(--tile-glass-border);",
		"border-radius: 50%;",
		"pointer-events: auto;",
		"cursor: pointer;",
	)
	assertCSSRule(t, body, ".tile-favorite svg {",
		"display: block;",
		"width: 14px;",
		"height: 14px;",
	)
	assertCSSRule(t, body, ".tile-favorite svg path {", "fill: none;")
	assertCSSRule(t, body, `.tile-favorite[aria-pressed="true"] {`,
		"color: var(--tile-star);",
		"border-color: color-mix(in srgb, var(--tile-star) 55%, var(--tile-accent));",
	)
	assertCSSRule(t, body, `.tile-favorite[aria-pressed="true"] svg path {`, "fill: currentColor;")
	assertCSSRule(t, body, ".tile-favorite:focus-visible {",
		"outline: 2px solid var(--tile-accent-ink);",
		"outline-offset: 2px;",
	)
	assertCSSRule(t, body, ".tile-favorite:disabled {",
		"opacity: 0.45;",
		"cursor: wait;",
	)
	assertCSSRule(t, body, ".tile-favorite:hover {",
		"color: var(--tile-star);",
		"background-color: color-mix(in srgb, var(--tile-star) 16%, var(--tile-glass-bg));",
		"border-color: color-mix(in srgb, var(--tile-star) 55%, var(--tile-glass-border));",
	)
	assertCSSRule(t, body, `.tile-favorite[aria-pressed="true"]:hover {`,
		"color: var(--tile-star);",
		"background-color: color-mix(in srgb, var(--tile-star) 24%, var(--tile-glass-bg));",
		"border-color: color-mix(in srgb, var(--tile-star) 65%, var(--tile-accent));",
	)
	assertCSSRule(t, body, "\n.tile-bottom {",
		"position: absolute;",
		"left: 24px;",
		"right: 24px;",
		"bottom: 18px;",
		"z-index: 3;",
		"display: flex;",
		"align-items: center;",
		"gap: 8px;",
		"pointer-events: none;",
	)
	assertCSSRule(t, body, "\n.tile-meta {",
		"display: flex;",
		"flex: 1 1 auto;",
		"min-width: 0;",
		"margin-right: auto;",
		"color: var(--tile-overlay-soft);",
	)
	assertCSSRule(t, body, "\n.tile-route {",
		"overflow: hidden;",
		"text-overflow: ellipsis;",
	)
	assertCSSRuleNth(t, body, "\n.tile-checked {", 1, "flex: 0 0 auto;")
	assertCSSRule(t, body, "\n.tile-meta-sep {",
		"width: 3px;",
		"height: 3px;",
		"background-color: var(--tile-overlay-soft);",
		"border-radius: 50%;",
	)

	// Reorder mode: handles stay hidden until body.is-reorder-mode reveals
	// them, the same class hides .tile-top while leaving the run pill visible,
	// and the ghost hides the handle and run pill.
	assertCSSRule(t, body, "\n.tile-handle {",
		"position: absolute;",
		"top: 12px;",
		"left: 12px;",
		"opacity: 0;",
		"visibility: hidden;",
	)
	assertCSSRule(t, body, "body.is-reorder-mode .tile-handle {",
		"opacity: 1;",
		"visibility: visible;",
	)
	assertCSSRule(t, body, "body.is-reorder-mode .tile-top {",
		"opacity: 0;",
		"visibility: hidden;",
	)
	assertCSSRule(t, body, `.tile-ghost .tile-handle`, "display: none;")
	assertCSSRule(t, body, ".tile-ghost .tile-run", "display: none;")
	for _, want := range []string{".tile-ghost .tile-handle", ".tile-ghost .tile-run"} {
		if !strings.Contains(body, want) {
			t.Errorf("style.css is missing ghost hiding selector %q", want)
		}
	}
	for _, rule := range cssRules(body) {
		selector, decls := rule[0], rule[1]
		if strings.Contains(selector, ".tile-handle") &&
			!strings.Contains(selector, "body.is-reorder-mode") &&
			(strings.Contains(decls, "opacity: 1") || strings.Contains(decls, "visibility: visible")) {
			t.Errorf("style.css reveals the reorder handle outside reorder mode with selector %q", selector)
		}
		if strings.Contains(selector, ".run-status") && strings.Contains(selector, "body:not(") {
			t.Errorf("style.css hides .run-status outside reorder mode with selector %q", selector)
		}
		if regexp.MustCompile(`(?:^|[ ,])\.tile-run(?:[ ,]|$)`).MatchString(selector) &&
			!strings.Contains(selector, ".tile-ghost") &&
			(strings.Contains(decls, "display: none") || strings.Contains(decls, "visibility: hidden") || strings.Contains(decls, "opacity: 0")) {
			t.Errorf("style.css hides .tile-run outside .tile-ghost with selector %q", selector)
		}
		if strings.Contains(selector, "body.is-reorder-mode") &&
			regexp.MustCompile(`\.tile-run\b`).MatchString(selector) &&
			(strings.Contains(decls, "display: none") || strings.Contains(decls, "visibility: hidden") || strings.Contains(decls, "opacity: 0")) {
			t.Errorf("style.css hides .tile-run in reorder mode with selector %q", selector)
		}
	}

	// Responsive: <=900 drawer + single-column shell, <=640 phone tuning, and
	// coarse-pointer 44px controls with 74px bottom clearance.
	narrow := cssRuleBody(t, body, "@media (max-width: 900px) {")
	for _, want := range []string{
		".dashboard-header {",
		".dashboard-clock {",
		"display: none;",
		".theme-toggle {",
		"position: fixed;",
		"transform: translateX(-100%);",
		"visibility: hidden;",
		"body.is-nav-open .dashboard-sidebar {",
		"transform: translateX(0);",
		"visibility: visible;",
		".dashboard-main {",
	} {
		if !strings.Contains(narrow, want) {
			t.Errorf("@media (max-width: 900px) is missing %q", want)
		}
	}
	assertCSSRule(t, narrow, ".reorder-done {",
		"right: 18px;",
		"bottom: 58px;",
	)
	phoneStart := strings.Index(body, "@media (max-width: 640px) {")
	phone := cssRuleBody(t, body, "@media (max-width: 640px) {")
	for _, want := range []string{
		".brand-mark,",
		".dashboard-subtitle {",
		"display: none;",
		".grid {",
		"grid-template-columns: minmax(0, 1fr);",
		"grid-auto-rows: auto;",
		".tile > .btn {",
		".tile-top {",
		".tile-bottom {",
		".tile-checked,",
		".tile-meta-sep {",
	} {
		if !strings.Contains(phone, want) {
			t.Errorf("@media (max-width: 640px) is missing %q", want)
		}
	}
	// Phones keep the fixed 2:1 card ratio and compact the internals: 24px
	// pills, 36px icon, 22px name, a 2-line clamped 0.75rem description and
	// 0 18px 60px info padding.
	assertCSSRule(t, phone, ".grid {",
		"grid-template-columns: minmax(0, 1fr);",
		"grid-auto-rows: auto;",
		"gap: 14px;",
	)
	assertCSSRule(t, phone, ".tile > .btn {",
		"aspect-ratio: 2 / 1;",
		"min-height: 0;",
		"height: auto;",
	)
	assertCSSRule(t, phone, ".tile-top {",
		"top: 12px;",
		"left: 14px;",
		"right: 14px;",
		"gap: 6px;",
	)
	assertCSSRule(t, phone, ".tile-health {",
		"height: 24px;",
		"padding: 0 8px;",
		"font-size: 0.56rem;",
	)
	if !strings.Contains(phone, ".tile-category,") || !strings.Contains(phone, ".tile-health {") {
		t.Error("@media (max-width: 640px) is missing the grouped 24px category/health rule")
	}
	assertCSSRule(t, phone, ".tile-favorite {",
		"width: 24px;",
		"height: 24px;",
	)
	assertCSSRule(t, phone, ".tile-bottom {",
		"left: 14px;",
		"right: 14px;",
		"bottom: 12px;",
	)
	assertCSSRule(t, phone, ".tile-info {", "padding: 0 18px 60px;")
	assertCSSRule(t, phone, ".tile-title {", "gap: 9px;")
	assertCSSRule(t, phone, ".tile-icon {",
		"width: 36px;",
		"height: 36px;",
		"border-radius: 12px;",
	)
	assertCSSRule(t, phone, ".tile-icon .icon {", "font-size: 14px;")
	assertCSSRule(t, phone, ".name {", "font-size: 22px;")
	assertCSSRule(t, phone, ".tile-description {",
		"display: -webkit-box;",
		"margin-top: 3px;",
		"overflow: hidden;",
		"font-size: 0.75rem;",
		"line-height: 1.25;",
		"-webkit-box-orient: vertical;",
		"-webkit-line-clamp: 2;",
	)
	assertCSSRule(t, phone, ".reorder-done {",
		"right: 16px;",
		"bottom: calc(70px + env(safe-area-inset-bottom));",
	)
	coarse := cssRuleBody(t, body, "@media (pointer: coarse) {")
	for _, want := range []string{
		".tile-handle {",
		".tile-run-button {",
		"padding-bottom: 74px;",
	} {
		if !strings.Contains(coarse, want) {
			t.Errorf("@media (pointer: coarse) is missing %q", want)
		}
	}
	assertCSSRule(t, coarse, ".tile-handle {",
		"width: 44px;",
		"height: 44px;",
		"min-width: 44px;",
		"min-height: 44px;",
	)
	assertCSSRule(t, coarse, ".tile-run-button {",
		"height: 44px;",
		"min-height: 44px;",
		"border-radius: 12px;",
	)
	assertCSSRule(t, coarse, ".tile-info {", "padding-bottom: 74px;")
	assertCSSRule(t, coarse, ".context-menu-item {", "min-height: 44px;")
	assertCSSRule(t, coarse, ".reorder-done {",
		"min-height: 44px;",
		"padding: 0 22px;",
	)
	// The phone+coarse override comes after the general coarse block and
	// restores phone geometry while keeping the 44px controls.
	phoneCoarse := cssRuleBody(t, body, "@media (max-width: 640px) and (pointer: coarse) {")
	coarseStart := strings.Index(body, "@media (pointer: coarse) {")
	phoneCoarseStart := strings.Index(body, "@media (max-width: 640px) and (pointer: coarse) {")
	if coarseStart < 0 || phoneCoarseStart < 0 || coarseStart >= phoneCoarseStart {
		t.Errorf("phone+coarse override must follow the general coarse block: coarse=%d combined=%d", coarseStart, phoneCoarseStart)
	}
	assertCSSRule(t, phoneCoarse, ".tile-info {",
		"padding-bottom: 60px;",
	)
	assertCSSRule(t, phoneCoarse, ".tile-top {",
		"top: 12px;",
		"left: 14px;",
		"right: 14px;",
	)
	assertCSSRule(t, phoneCoarse, ".tile-bottom {",
		"left: 14px;",
		"right: 14px;",
		"bottom: 12px;",
	)
	assertCSSRule(t, phoneCoarse, ".reorder-done {",
		"bottom: calc(74px + env(safe-area-inset-bottom));",
	)
	// Tiny phones hide secondary lines, right-align the bottom bar, cap the
	// category pill and tighten the info clearance.
	tiny := cssRuleBody(t, body, "@media (max-width: 360px) {")
	tinyStart := strings.Index(body, "@media (max-width: 360px) {")
	if tinyStart < 0 || tinyStart <= phoneCoarseStart {
		t.Errorf("tiny-phone block must follow phone+coarse block: combined=%d tiny=%d", phoneCoarseStart, tinyStart)
	}
	assertCSSRule(t, tiny, ".tile-description,", "display: none;")
	if !strings.Contains(tiny, ".tile-route {") {
		t.Error("@media (max-width: 360px) does not hide .tile-route with .tile-description")
	}
	assertCSSRule(t, tiny, ".tile-bottom {", "justify-content: flex-end;")
	assertCSSRule(t, tiny, ".tile-category {",
		"max-width: 84px;",
		"overflow: hidden;",
		"text-overflow: ellipsis;",
		"white-space: nowrap;",
	)
	assertCSSRule(t, tiny, ".tile-info {", "padding-bottom: 58px;")
	if phoneStart < 0 {
		t.Error("style.css is missing the phone media block")
	}
	assertCSSRule(t, body, ".tile:not(.tile-ghost):hover {", "transform: translateY(-3px);")
	hoverTile := cssRuleBody(t, body, ".tile:not(.tile-ghost):hover > .btn {")
	for _, want := range []string{
		"border-color: color-mix(in srgb, var(--tile-accent) 65%, var(--tile-border-strong));",
		"box-shadow:",
		"0 0 0 1px color-mix(in srgb, var(--tile-accent) 60%, transparent),",
		"0 0 20px color-mix(in srgb, var(--tile-accent) 40%, transparent),",
		"0 0 56px color-mix(in srgb, var(--tile-accent) 26%, transparent),",
		"inset 0 0 32px color-mix(in srgb, var(--tile-accent) 14%, transparent),",
		"inset 0 1px 0 var(--highlight);",
	} {
		if !strings.Contains(hoverTile, want) {
			t.Errorf("style.css tile hover rule is missing accent ambient glow %q", want)
		}
	}
	for _, unwanted := range []string{"--shadow-strong", "--shadow-color"} {
		if strings.Contains(hoverTile, unwanted) {
			t.Errorf("style.css tile hover rule still contains dark shadow token %q", unwanted)
		}
	}
	assertCSSRule(t, body, "@media (hover: none) {", ".tile-favorite:hover {", "transform: none;")

	// Existing editor/dialog/context-menu/star styles stay intact; removed
	// edit/density/compact/add-tile/chip/badge/Recent selectors are gone.
	for _, want := range []string{
		".theme-toggle {",
		".tile-run",
		".tile-run-button",
		".tile-category",
		".tile-favorite",
		".tile-favorite[aria-pressed=\"true\"]",
		".tile-cover",
		".tile-info",
		".tile-title",
		".tile-meta",
		".tile-description",
		".context-menu",
		".context-menu-item",
		".context-menu-item-danger",
		".reorder-done",
		".editor-check",
		".editor-cover-preview",
		".editor-cover-pick",
		".editor-cover-remove",
		".editor-proxy",
		".editor-run",
		".editor-fieldset-fields",
		".shortcuts-dialog",
		".icon-picker",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("style.css is missing %q", want)
		}
	}
	for _, removed := range []string{
		".edit-toggle",
		".density-toggle",
		".density-label",
		"body.is-compact",
		"is-compact",
		"body.is-editing",
		"is-editing",
		".add-tile",
		".add-tile-plus",
		".add-tile-label",
		".tile-actions",
		".tile-action",
		".filter-status",
		".online-summary",
		".topline-meta",
		".tile-badge",
		".recent-strip",
		".recent-link",
		".recent-title",
		".recent-links",
		".tile-open",
		"--tile-open-",
	} {
		if strings.Contains(body, removed) {
			t.Errorf("style.css still contains removed selector/token %q", removed)
		}
	}
	for _, rule := range cssRules(body) {
		selector := rule[0]
		for _, removed := range []string{
			".tile-badge", ".recent-", ".tile-open", ".edit-toggle", ".density", ".is-compact", ".is-editing",
			".add-tile", ".tile-action", ".filter-status", ".online-summary", ".topline-meta",
		} {
			if strings.Contains(selector, removed) {
				t.Errorf("style.css still contains removed selector %q (matched %q)", selector, removed)
			}
		}
	}
	// Old fixed-ratio card rules, 270x220/190x190 grids, row-fill minimums,
	// 52px cover footer clearance, plain medallions and bottom-left badge/dot
	// placement are gone. The new intentional 2/1 card ratio remains allowed.
	for _, removed := range []string{
		".tile-host", ".tile-copy", "copy-status",
		"aspect-ratio: 27 / 22",
		"aspect-ratio: 1 / 1",
		"aspect-ratio: auto",
		"minmax(250px, 270px)",
		"minmax(180px, 190px)",
		"repeat(auto-fit",
		"flex: 1 0 auto",
		"minmax(260px, 1fr)",
		"grid-auto-rows: minmax(330px, 1fr)",
		"grid-auto-rows: minmax(230px, 1fr)",
		"min-height: 330px",
		"min-height: 230px",
		"min-height: 240px",
		"min-height: 200px",
		"min-height: 270px",
		"min-height: 190px",
		":has(.tile-description)",
		".tile > .btn:has(",
		".btn.has-cover",
		"padding: 11px 12px 52px",
		"padding: 10px 10px 52px",
		".btn:not(.has-cover) .icon",
		"left: 32px",
	} {
		if strings.Contains(body, removed) {
			t.Errorf("style.css still contains removed rule/marker %q", removed)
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
		`<button type="button" class="tile-favorite" data-action="favorite" aria-pressed="true" aria-label="Remove Shows from favourites" title="Remove from favourites">`,
		`>Media</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard after PUT is missing %q", want)
		}
	}
	for _, unwanted := range []string{"tile-badge", `id="service-favorite"`, "Show in Favourites", "★"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("dashboard after PUT unexpectedly contains %q", unwanted)
		}
	}
}

func TestServicesAPIPersistsDescription(t *testing.T) {
	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	docs := services.Service{
		Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book",
		Description: "Project documentation",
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
	if !strings.Contains(string(saved), `"description": "Project documentation"`) {
		t.Errorf("saved services.json is missing the description:\n%s", saved)
	}

	page := serve(t, handler, http.MethodGet, "/").Body.String()
	for _, want := range []string{
		`class="tile-description" title="Project documentation">Project documentation</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard after PUT is missing %q", want)
		}
	}
	// The removed host line must not come back through the saved description.
	if strings.Contains(page, `class="tile-host"`) || strings.Contains(page, `>example.test/docs</span>`) {
		t.Error("dashboard after PUT unexpectedly renders a host line")
	}
}

func TestServicesAPIPersistsCover(t *testing.T) {
	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})

	cover := "data:image/png;base64,iVBORw0KGgo="
	covered := services.Service{
		Name: "Covered", URL: "https://example.test/covered", Icon: "fa-solid fa-image", Cover: cover,
	}
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{covered}))

	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{covered})

	recorder = serve(t, handler, http.MethodGet, "/api/services")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{covered})

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after PUT: %v", path, err)
	}
	if !strings.Contains(string(saved), `"cover": "data:image/png;base64,iVBORw0KGgo="`) {
		t.Errorf("saved services.json is missing the cover data URL:\n%s", saved)
	}

	page := serve(t, handler, http.MethodGet, "/").Body.String()
	for _, want := range []string{
		`class="btn has-cover"`,
		`class="tile-cover"`,
		`src="data:image/png;base64,iVBORw0KGgo="`,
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
			"cover not a data URL",
			`[{"name":"A","url":"/a","icon":"i","cover":"https://example.test/cover.png"}]`,
			"cover",
		},
		{
			"cover unsupported MIME",
			`[{"name":"A","url":"/a","icon":"i","cover":"data:image/svg+xml;base64,PHN2Zz4="}]`,
			"cover",
		},
		{
			"cover malformed base64",
			`[{"name":"A","url":"/a","icon":"i","cover":"data:image/png;base64,@@@"}]`,
			"cover",
		},
		{
			"cover over 300 KiB",
			`[{"name":"A","url":"/a","icon":"i","cover":"data:image/png;base64,` + strings.Repeat("AAAA", 80000) + `"}]`,
			"cover",
		},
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
		{
			"description with surrounding whitespace",
			`[{"name":"A","url":"/a","icon":"i","description":" Docs "}]`,
			"description must be 1-120 characters",
		},
		{
			"description too long",
			`[{"name":"A","url":"/a","icon":"i","description":"` + strings.Repeat("x", 121) + `"}]`,
			"description must be 1-120 characters",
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

	// Valid JSON that is just over the 8 MiB cap, so the decoder has to hit
	// the body limit rather than fail on a syntax error.
	body := `[{"name":"` + strings.Repeat("A", 9<<20) + `","url":"/a","icon":"i"}]`
	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", body)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("services.json exists after an oversized PUT (stat err = %v)", err)
	}
}

// postAction sends one POST /api/services/action request.
func postAction(t *testing.T, handler http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	return serveJSON(t, handler, http.MethodPost, "/api/services/action", body)
}

// decodeActionResponse checks the exact JSON key set and returns the decoded body.
func decodeActionResponse(t *testing.T, recorder *httptest.ResponseRecorder) actionResponse {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode action response %q: %v", recorder.Body.String(), err)
	}
	for _, key := range []string{"name", "action", "output", "exitCode", "timedOut"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("action response is missing key %q: %s", key, recorder.Body.String())
		}
	}
	if len(raw) != 5 {
		t.Errorf("action response has %d keys, want 5: %s", len(raw), recorder.Body.String())
	}
	var got actionResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode action response %q: %v", recorder.Body.String(), err)
	}
	return got
}

func TestServiceActionRunsStoredStartAndStop(t *testing.T) {
	workDir := t.TempDir()
	handler := mustServer(t, seedServices(t, []services.Service{{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
		StartCommand: "echo started>started.txt && echo started-ok",
		StopCommand:  "echo stopped>stopped.txt && echo stopped-ok",
		WorkDir:      workDir,
	}}))

	recorder := postAction(t, handler, `{"name":"Demo","action":"start"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("start status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("start Content-Type = %q, want application/json", got)
	}
	if got, want := recorder.Header().Get("Cache-Control"), "no-store"; got != want {
		t.Errorf("start Cache-Control = %q, want %q", got, want)
	}
	started := decodeActionResponse(t, recorder)
	if started.Name != "Demo" || started.Action != "start" {
		t.Errorf("start name/action = %q/%q, want Demo/start", started.Name, started.Action)
	}
	if started.ExitCode != 0 || started.TimedOut {
		t.Errorf("start exitCode/timedOut = %d/%t, want 0/false", started.ExitCode, started.TimedOut)
	}
	if !strings.Contains(started.Output, "started-ok") {
		t.Errorf("start output = %q, want it to contain %q", started.Output, "started-ok")
	}
	// The marker file lands in the stored workDir, proving the command ran there.
	marker, err := os.ReadFile(filepath.Join(workDir, "started.txt"))
	if err != nil {
		t.Fatalf("read started marker: %v", err)
	}
	if !strings.Contains(string(marker), "started") {
		t.Errorf("started.txt = %q, want it to contain %q", marker, "started")
	}

	recorder = postAction(t, handler, `{"name":"Demo","action":"stop"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("stop status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("stop Content-Type = %q, want application/json", got)
	}
	if got, want := recorder.Header().Get("Cache-Control"), "no-store"; got != want {
		t.Errorf("stop Cache-Control = %q, want %q", got, want)
	}
	stopped := decodeActionResponse(t, recorder)
	if stopped.Name != "Demo" || stopped.Action != "stop" {
		t.Errorf("stop name/action = %q/%q, want Demo/stop", stopped.Name, stopped.Action)
	}
	if stopped.ExitCode != 0 || stopped.TimedOut {
		t.Errorf("stop exitCode/timedOut = %d/%t, want 0/false", stopped.ExitCode, stopped.TimedOut)
	}
	if !strings.Contains(stopped.Output, "stopped-ok") {
		t.Errorf("stop output = %q, want it to contain %q", stopped.Output, "stopped-ok")
	}
	marker, err = os.ReadFile(filepath.Join(workDir, "stopped.txt"))
	if err != nil {
		t.Fatalf("read stopped marker: %v", err)
	}
	if !strings.Contains(string(marker), "stopped") {
		t.Errorf("stopped.txt = %q, want it to contain %q", marker, "stopped")
	}
}

func TestServiceActionUsesFirstMatchingService(t *testing.T) {
	firstDir, secondDir := t.TempDir(), t.TempDir()
	handler := mustServer(t, seedServices(t, []services.Service{
		{Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play", StartCommand: "echo first", WorkDir: firstDir},
		{Name: "Demo", URL: "/demo2/", Icon: "fa-solid fa-play", StartCommand: "echo second", WorkDir: secondDir},
	}))

	recorder := postAction(t, handler, `{"name":"Demo","action":"start"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := decodeActionResponse(t, recorder); !strings.Contains(got.Output, "first") || strings.Contains(got.Output, "second") {
		t.Errorf("output = %q, want the first matching service's command", got.Output)
	}
}

func TestServiceActionReturnsNonZeroExitCode(t *testing.T) {
	handler := mustServer(t, seedServices(t, []services.Service{{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
		StartCommand: "exit 3", WorkDir: t.TempDir(),
	}}))

	recorder := postAction(t, handler, `{"name":"Demo","action":"start"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	got := decodeActionResponse(t, recorder)
	if got.ExitCode != 3 || got.TimedOut {
		t.Errorf("exitCode/timedOut = %d/%t, want 3/false", got.ExitCode, got.TimedOut)
	}
}

func TestServiceActionErrors(t *testing.T) {
	handler := mustServer(t, seedServices(t, []services.Service{
		{
			Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
			StartCommand: "echo ok", StopCommand: "echo ok", WorkDir: t.TempDir(),
		},
		{Name: "Incomplete", URL: "/incomplete/", Icon: "fa-solid fa-play", WorkDir: t.TempDir()},
	}))

	tests := []struct {
		name string
		body string
		code int
		want string
	}{
		{"unknown service", `{"name":"Missing","action":"start"}`, http.StatusNotFound, `service "Missing" not found`},
		{"missing name", `{"action":"start"}`, http.StatusBadRequest, "service name is required"},
		{"blank name", `{"name":"  ","action":"start"}`, http.StatusBadRequest, "service name is required"},
		{"null body", `null`, http.StatusBadRequest, "service name is required"},
		{"bad action", `{"name":"Demo","action":"restart"}`, http.StatusBadRequest, "action must be start or stop"},
		{"missing action", `{"name":"Demo"}`, http.StatusBadRequest, "action must be start or stop"},
		{"unknown field", `{"name":"Demo","action":"start","command":"echo injected"}`, http.StatusBadRequest, "invalid JSON"},
		{"malformed json", `{"name":`, http.StatusBadRequest, "invalid JSON"},
		{
			"trailing data",
			`{"name":"Demo","action":"start"} {"name":"Demo","action":"stop"}`,
			http.StatusBadRequest,
			"body must contain exactly one JSON object",
		},
		{"no start command", `{"name":"Incomplete","action":"start"}`, http.StatusBadRequest, `service "Incomplete" has no start command`},
		{"no stop command", `{"name":"Incomplete","action":"stop"}`, http.StatusBadRequest, `service "Incomplete" has no stop command`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := postAction(t, handler, test.body)

			if recorder.Code != test.code {
				t.Fatalf("status = %d, want %d; body %q", recorder.Code, test.code, recorder.Body.String())
			}
			if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
				t.Errorf("Content-Type = %q, want text/plain", got)
			}
			if body := recorder.Body.String(); !strings.Contains(body, test.want) {
				t.Errorf("body = %q, want it to contain %q", body, test.want)
			}
		})
	}
}

func TestServiceActionRunnerErrorIsInternalServerError(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "missing")
	handler := mustServer(t, seedServices(t, []services.Service{{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
		StartCommand: "echo should-not-run", WorkDir: missingDir,
	}}))

	recorder := postAction(t, handler, `{"name":"Demo","action":"start"}`)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
	}
	if body := recorder.Body.String(); !strings.Contains(body, "could not run command:") {
		t.Errorf("body = %q, want it to contain %q", body, "could not run command:")
	}
}

func TestServiceActionRejectsOversizedBody(t *testing.T) {
	handler := mustServer(t, seedServices(t, []services.Service{{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
		StartCommand: "echo ok", WorkDir: t.TempDir(),
	}}))

	// Valid JSON over the 4 KiB cap, so the decoder hits the body limit rather
	// than a syntax error.
	body := `{"name":"` + strings.Repeat("A", 5<<10) + `","action":"start"}`
	recorder := postAction(t, handler, body)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body %q", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if got := recorder.Body.String(); !strings.Contains(got, "invalid JSON") {
		t.Errorf("body = %q, want it to contain %q", got, "invalid JSON")
	}
}

func TestServiceActionMethodNotAllowed(t *testing.T) {
	handler := mustServer(t, seedServices(t, []services.Service{{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
		StartCommand: "echo ok", WorkDir: t.TempDir(),
	}}))

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			recorder := serveJSON(t, handler, method, "/api/services/action", `{"name":"Demo","action":"start"}`)

			if recorder.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s /api/services/action status = %d, want %d", method, recorder.Code, http.StatusMethodNotAllowed)
			}
			if allow := recorder.Header().Get("Allow"); !strings.Contains(allow, http.MethodPost) {
				t.Errorf("Allow = %q, want it to name POST", allow)
			}
		})
	}

	t.Run("PUT /api/services still works", func(t *testing.T) {
		handler := mustServer(t, config.Config{ServicesPath: tempServicesPath(t)})
		list := []services.Service{{Name: "Docs", URL: "https://example.test/docs", Icon: "fa-solid fa-book"}}
		recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, list))

		if recorder.Code != http.StatusOK {
			t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
		}
		assertServicesEqual(t, decodeServiceList(t, recorder), list)
	})
}

func TestServicesAPIPersistsActionCommands(t *testing.T) {
	path := tempServicesPath(t)
	handler := mustServer(t, config.Config{ServicesPath: path})
	demo := services.Service{
		Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
		StartCommand: "echo started>started.txt",
		StopCommand:  "echo stopped>stopped.txt",
		WorkDir:      t.TempDir(),
	}

	recorder := serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{demo}))
	if recorder.Code != http.StatusOK {
		t.Fatalf("PUT /api/services status = %d, want %d; body %q", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	assertServicesEqual(t, decodeServiceList(t, recorder), []services.Service{demo})

	recorder = serve(t, handler, http.MethodGet, "/api/services")
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/services status = %d, want %d", recorder.Code, http.StatusOK)
	}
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
	for _, key := range []string{`"startCommand"`, `"stopCommand"`, `"workDir"`} {
		if !strings.Contains(string(saved), key) {
			t.Errorf("saved services.json is missing %s:\n%s", key, saved)
		}
	}

	relative := services.Service{Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play", WorkDir: "relative/dir"}
	recorder = serveJSON(t, handler, http.MethodPut, "/api/services", mustJSON(t, []services.Service{relative}))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("relative workDir status = %d, want %d; body %q", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if body := recorder.Body.String(); !strings.Contains(body, "workDir") {
		t.Errorf("relative workDir body = %q, want it to name workDir", body)
	}
	// The rejected PUT leaves the previously saved list live.
	assertServicesEqual(t, decodeServiceList(t, serve(t, handler, http.MethodGet, "/api/services")), []services.Service{demo})
}

func TestDashboardRendersRunControls(t *testing.T) {
	workDir := t.TempDir()
	plain := services.Service{Name: "Plain", URL: "/plain", Icon: "fa-solid fa-wifi"}

	t.Run("start and stop", func(t *testing.T) {
		cfg := seedServices(t, []services.Service{
			{
				Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
				StartCommand: "npm start", StopCommand: "npm stop", WorkDir: workDir,
			},
			plain,
		})
		recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
		}

		body := recorder.Body.String()
		for _, want := range []string{
			`class="tile-run"`,
			`class="tile-run-button"`,
			`class="tile-run-label">Start</span>`,
			`data-action="start"`,
			`aria-label="Start Demo"`,
			`title="Start"`,
			`class="tile-run-icon tile-run-icon-start"`,
			`class="tile-run-icon tile-run-icon-stop"`,
			`data-start-command="npm start"`,
			`data-stop-command="npm stop"`,
			`data-workdir="` + workDir + `"`,
			`id="run-status"`,
			`id="service-start-command"`,
			`id="service-stop-command"`,
			`id="service-workdir"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("dashboard body is missing %q", want)
			}
		}
		// One tile carries the single labelled toggle inside .tile-bottom: when
		// both commands exist the default action is start, both icons ship, and
		// the extra copy of the command attributes comes from the tile wrapper
		// plus the button. The plain tile renders no toggle at all.
		for _, hook := range []struct {
			text string
			want int
		}{
			{`class="tile-top"`, 2},
			{`class="tile-bottom"`, 2},
			{`class="tile-favorite"`, 2},
			{`data-action="favorite"`, 2},
			{`title="Add to favourites"`, 2},
			{`class="tile-run"`, 1},
			{`class="tile-run-button"`, 1},
			{`class="tile-run-label"`, 1},
			{`class="tile-run-label">Start</span>`, 1},
			{`class="tile-run-label">Stop</span>`, 0},
			{`data-action="start"`, 1},
			{`data-action="stop"`, 0},
			{`aria-label="Start Demo"`, 1},
			{`aria-label="Stop Demo"`, 0},
			{`title="Start"`, 1},
			{`title="Stop"`, 0},
			{`class="tile-run-icon tile-run-icon-start"`, 1},
			{`class="tile-run-icon tile-run-icon-stop"`, 1},
			{`data-start-command="npm start"`, 2},
			{`data-stop-command="npm stop"`, 2},
			{`data-workdir="` + workDir + `"`, 1},
			{`id="run-status"`, 1},
		} {
			if got := strings.Count(body, hook.text); got != hook.want {
				t.Errorf("dashboard body has %d %q hooks, want %d", got, hook.text, hook.want)
			}
		}
		if strings.Contains(body, "tile-open") {
			t.Error("dashboard body unexpectedly renders the removed Open CTA")
		}
		bottomIdx := strings.Index(body, `class="tile-bottom"`)
		metaIdx := strings.Index(body, `class="tile-meta"`)
		runIdx := strings.Index(body, `class="tile-run"`)
		if bottomIdx < 0 || metaIdx < 0 || runIdx < 0 || !(bottomIdx < metaIdx && metaIdx < runIdx) {
			t.Errorf("bottom bar ordering is wrong: tile-bottom=%d tile-meta=%d tile-run=%d", bottomIdx, metaIdx, runIdx)
		}
		for _, unwanted := range []string{`aria-label="Start Plain"`, `aria-label="Stop Plain"`} {
			if strings.Contains(body, unwanted) {
				t.Errorf("dashboard body unexpectedly contains %q for the plain tile", unwanted)
			}
		}
	})

	t.Run("start only", func(t *testing.T) {
		cfg := seedServices(t, []services.Service{
			{
				Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
				StartCommand: "npm start", WorkDir: workDir,
			},
			plain,
		})
		recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
		}

		body := recorder.Body.String()
		for _, want := range []string{
			`class="tile-run"`,
			`class="tile-run-button"`,
			`class="tile-run-label">Start</span>`,
			`data-action="start"`,
			`aria-label="Start Demo"`,
			`title="Start"`,
			`class="tile-run-icon tile-run-icon-start"`,
			`class="tile-run-icon tile-run-icon-stop"`,
			`data-start-command="npm start"`,
			`data-workdir="` + workDir + `"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("dashboard body is missing %q", want)
			}
		}
		for _, hook := range []struct {
			text string
			want int
		}{
			{`class="tile-favorite"`, 2},
			{`data-action="favorite"`, 2},
			{`class="tile-run"`, 1},
			{`class="tile-run-button"`, 1},
			{`class="tile-run-label"`, 1},
			{`class="tile-run-label">Start</span>`, 1},
			{`class="tile-run-label">Stop</span>`, 0},
			{`data-action="start"`, 1},
			{`data-action="stop"`, 0},
			{`aria-label="Start Demo"`, 1},
			{`aria-label="Stop Demo"`, 0},
			{`title="Start"`, 1},
			{`title="Stop"`, 0},
			{`class="tile-run-icon tile-run-icon-start"`, 1},
			{`class="tile-run-icon tile-run-icon-stop"`, 1},
			{`data-start-command="npm start"`, 2},
			{`data-workdir="` + workDir + `"`, 1},
		} {
			if got := strings.Count(body, hook.text); got != hook.want {
				t.Errorf("dashboard body has %d %q hooks, want %d", got, hook.text, hook.want)
			}
		}
		if strings.Contains(body, `data-stop-command="npm stop"`) {
			t.Errorf("dashboard body unexpectedly renders an unconfigured stop command")
		}
	})

	t.Run("stop only", func(t *testing.T) {
		cfg := seedServices(t, []services.Service{
			{
				Name: "Demo", URL: "/demo/", Icon: "fa-solid fa-play",
				StopCommand: "npm stop", WorkDir: workDir,
			},
			plain,
		})
		recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
		}

		body := recorder.Body.String()
		for _, want := range []string{
			`class="tile-run"`,
			`class="tile-run-button"`,
			`class="tile-run-label">Stop</span>`,
			`data-action="stop"`,
			`aria-label="Stop Demo"`,
			`title="Stop"`,
			`class="tile-run-icon tile-run-icon-start"`,
			`class="tile-run-icon tile-run-icon-stop"`,
			`data-stop-command="npm stop"`,
			`data-workdir="` + workDir + `"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("dashboard body is missing %q", want)
			}
		}
		for _, hook := range []struct {
			text string
			want int
		}{
			{`class="tile-favorite"`, 2},
			{`data-action="favorite"`, 2},
			{`class="tile-run"`, 1},
			{`class="tile-run-button"`, 1},
			{`class="tile-run-label"`, 1},
			{`class="tile-run-label">Stop</span>`, 1},
			{`class="tile-run-label">Start</span>`, 0},
			{`data-action="stop"`, 1},
			{`data-action="start"`, 0},
			{`aria-label="Stop Demo"`, 1},
			{`aria-label="Start Demo"`, 0},
			{`title="Stop"`, 1},
			{`title="Start"`, 0},
			{`class="tile-run-icon tile-run-icon-start"`, 1},
			{`class="tile-run-icon tile-run-icon-stop"`, 1},
			{`data-stop-command="npm stop"`, 2},
			{`data-workdir="` + workDir + `"`, 1},
		} {
			if got := strings.Count(body, hook.text); got != hook.want {
				t.Errorf("dashboard body has %d %q hooks, want %d", got, hook.text, hook.want)
			}
		}
		if strings.Contains(body, `data-start-command="npm start"`) {
			t.Errorf("dashboard body unexpectedly renders an unconfigured start command")
		}
	})

	t.Run("no commands", func(t *testing.T) {
		cfg := seedServices(t, []services.Service{plain})
		recorder := serve(t, mustServer(t, cfg), http.MethodGet, "/")

		if recorder.Code != http.StatusOK {
			t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
		}

		body := recorder.Body.String()
		for _, unwanted := range []string{
			`class="tile-run"`,
			`class="tile-run-button"`,
			`class="tile-run-label"`,
			`aria-label="Start Plain"`,
			`aria-label="Stop Plain"`,
			`title="Start"`,
			`title="Stop"`,
			`data-action="start"`,
			`data-action="stop"`,
		} {
			if strings.Contains(body, unwanted) {
				t.Errorf("dashboard body unexpectedly contains %q for a tile without commands", unwanted)
			}
		}
		// The tile wrapper still carries the (empty) command attributes, and
		// the plain tile still renders its status/meta overlays without an Open
		// CTA.
		if strings.Contains(body, "tile-open") {
			t.Error("dashboard body unexpectedly renders the removed Open CTA")
		}
		for _, hook := range []string{`data-start-command=""`, `data-stop-command=""`, `data-workdir=""`} {
			if got := strings.Count(body, hook); got != 1 {
				t.Errorf("dashboard body has %d %q hooks, want 1 on the tile wrapper", got, hook)
			}
		}
		for _, hook := range []string{
			`class="tile-top"`, `class="tile-bottom"`, `class="tile-meta"`,
			`class="tile-route"`, `class="tile-checked"`,
			`class="tile-art"`, `class="tile-status"`, `class="tile-favorite"`,
			`data-action="favorite"`,
		} {
			if got := strings.Count(body, hook); got != 1 {
				t.Errorf("dashboard body has %d %q hooks, want 1 for the plain tile", got, hook)
			}
		}
	})
}

func TestStaticCSSRunControls(t *testing.T) {
	recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/css/style.css")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /css/style.css status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
		t.Errorf("Content-Type = %q, want text/css", got)
	}

	body := recorder.Body.String()
	// The run pill lives in the bottom action bar (not the old bottom-right
	// absolute slot), stays inside the overlay flow, and re-enables pointer
	// events while .tile-bottom passes clicks through.
	runRule := cssRuleBody(t, body, "\n.tile-run {")
	for _, want := range []string{
		"display: flex;",
		"flex: 0 0 auto;",
		"pointer-events: auto;",
	} {
		if !strings.Contains(runRule, want) {
			t.Errorf("style.css .tile-run rule is missing %q", want)
		}
	}
	for _, removed := range []string{
		"position: absolute;", "right: 12px;", "bottom: 12px;",
	} {
		if strings.Contains(runRule, removed) {
			t.Errorf("style.css .tile-run rule still contains old positioning %q", removed)
		}
	}
	buttonRule := cssRuleBody(t, body, "\n.tile-run-button {")
	for _, want := range []string{
		"display: inline-flex;",
		"align-items: center;",
		"justify-content: center;",
		"height: 36px;",
		"padding: 0 12px;",
		"color: var(--tile-run-text);",
		"background-color: var(--tile-run-bg);",
		"border: 1px solid var(--tile-run-border);",
		"border-radius: 11px;",
	} {
		if !strings.Contains(buttonRule, want) {
			t.Errorf("style.css .tile-run-button rule is missing %q", want)
		}
	}
	for _, removed := range []string{"width: 38px;", "height: 38px;"} {
		if strings.Contains(buttonRule, removed) {
			t.Errorf("style.css .tile-run-button rule still contains old circle size %q", removed)
		}
	}
	assertCSSRule(t, body, `.tile-run-button[data-action="start"] {`,
		"background-color: color-mix(in srgb, var(--tile-accent) 18%, var(--tile-run-bg));",
		"border-color: color-mix(in srgb, var(--tile-accent) 46%, var(--tile-run-border));",
	)
	assertCSSRule(t, body, `.tile-run-button[data-action="stop"] .tile-run-icon-start {`, "display: none;")
	assertCSSRule(t, body, `.tile-run-button[data-action="stop"] .tile-run-icon-stop {`, "display: inline;")
	stopRule := cssRuleBody(t, body, "\n.tile-run-icon-stop {")
	if !strings.Contains(stopRule, "display: none;") {
		t.Errorf("style.css .tile-run-icon-stop rule is missing display: none;")
	}
	assertCSSRule(t, body, `.tile-run-button[hidden] {`, "display: none;")
	labelRule := cssRuleBody(t, body, "\n.tile-run-label {")
	for _, want := range []string{"font-size: 0.72rem;", "font-weight: 650;", "line-height: 1;"} {
		if !strings.Contains(labelRule, want) {
			t.Errorf("style.css .tile-run-label rule is missing %q", want)
		}
	}
	assertCSSRule(t, body, ".tile-run-button:focus-visible {",
		"outline: 2px solid var(--tile-accent-ink);",
		"outline-offset: 2px;",
	)
	assertCSSRule(t, body, ".tile-run-button:active {", "background-color: var(--accent);")
	// Fine-pointer hovers: Start keeps the accent tint, while enabled Stop
	// buttons turn red via danger-bg/on-danger. Touch/no-hover never gets a
	// stop override.
	hoverFine := cssRuleBody(t, body, "@media (hover: hover) and (pointer: fine) {")
	assertCSSRule(t, hoverFine, ".tile-run-button:hover {",
		"background-color: color-mix(in srgb, var(--tile-accent) 22%, var(--tile-run-bg));",
		"border-color: color-mix(in srgb, var(--accent) 45%, var(--tile-run-border));",
		"color: var(--tile-overlay-text);",
	)
	startHoverRule := cssRuleBody(t, hoverFine, ".tile-run-button:hover {")
	if strings.Contains(startHoverRule, "--danger") {
		t.Error("style.css .tile-run-button:hover (start) must stay accent, not danger")
	}
	assertCSSRule(t, hoverFine, `.tile-run-button[data-action="stop"]:not(:disabled):hover {`,
		"color: var(--on-danger);",
		"background-color: var(--danger-bg);",
		"border-color: var(--danger-bg);",
	)
	hoverNone := cssRuleBody(t, body, "@media (hover: none) {")
	if strings.Contains(hoverNone, `data-action="stop"`) || strings.Contains(hoverNone, ".tile-run-button") {
		t.Error("@media (hover: none) unexpectedly adds a stop/run hover override")
	}
	assertCSSRule(t, body, ".tile-ghost .tile-run", "display: none;")
	assertCSSRule(t, body, "\n.tile-bottom {",
		"display: flex;",
		"pointer-events: none;",
	)
	if strings.Contains(body, "tile-open") {
		t.Error("style.css still contains removed .tile-open rules or tokens")
	}
	assertCSSRule(t, body, "\n.run-status {",
		"min-height: 1.2em;",
		"font-size: 0.78rem;",
		"overflow-wrap: anywhere;",
	)
	assertCSSRule(t, body, "\n.run-status:empty {", "display: none;")
	assertCSSRule(t, body, `.run-status[data-tone="error"] {`, "color: var(--danger);")
	assertCSSRule(t, body, ".editor-run {", "display: flex;", "flex-direction: column;")

	for _, removed := range []string{
		`body.is-editing`, `body.is-compact`, `.tile-actions`, `.tile-action`,
		`.edit-toggle`, `.density-toggle`, `.add-tile`, `.tile-copy`, `copy-status`, `tile-open`,
	} {
		if strings.Contains(body, removed) {
			t.Errorf("style.css still contains %q", removed)
		}
	}
	// The single run pill stays visible in every mode (hidden only in
	// .tile-ghost and via the button's own [hidden]); .tile-top is hidden only
	// while reordering. .run-status is never mode-gated.
	for _, rule := range cssRules(body) {
		selector, decls := rule[0], rule[1]
		if strings.Contains(selector, ".run-status") && strings.Contains(selector, "body:not(") {
			t.Errorf("style.css hides .run-status outside a mode with selector %q", strings.TrimSpace(selector))
		}
		if strings.Contains(selector, "body.is-reorder-mode") &&
			regexp.MustCompile(`\.tile-run\b`).MatchString(selector) &&
			(strings.Contains(decls, "display: none") || strings.Contains(decls, "visibility: hidden") || strings.Contains(decls, "opacity: 0")) {
			t.Errorf("style.css hides the run pill in reorder mode with selector %q", strings.TrimSpace(selector))
		}
		if regexp.MustCompile(`(?:^|[ ,])\.tile-run(?:[ ,]|$)`).MatchString(selector) &&
			!strings.Contains(selector, ".tile-ghost") &&
			(strings.Contains(decls, "display: none") || strings.Contains(decls, "visibility: hidden") || strings.Contains(decls, "opacity: 0")) {
			t.Errorf("style.css hides .tile-run outside .tile-ghost with selector %q", strings.TrimSpace(selector))
		}
	}
	// .tile-run-button[hidden] must beat the inline-flex display rule, and the
	// two icons swap under data-action="stop".
	for _, rule := range cssRules(body) {
		selector, decls := strings.TrimSpace(rule[0]), rule[1]
		if selector == ".tile-run-button[hidden]" && !strings.Contains(decls, "display: none;") {
			t.Errorf("style.css %q must set display: none;", selector)
		}
	}
	assertCSSRule(t, body, "body.is-reorder-mode .tile-top {",
		"opacity: 0;",
		"visibility: hidden;",
	)
	if !strings.Contains(body, ".tile-ghost .tile-handle") || !strings.Contains(body, ".tile-ghost .tile-run") {
		t.Error("style.css .tile-ghost does not hide the handle and run pill")
	}
}

func TestDashboardThemeAssets(t *testing.T) {
	t.Run("dashboard markup", func(t *testing.T) {
		recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/")
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()
		for _, want := range []string{
			`class="brand-mark" aria-hidden="true"`,
			`class="fa-solid fa-house brand-icon"`,
			`<span class="dashboard-subtitle">Home lab</span>`,
			`id="theme-toggle"`,
			`aria-label="Switch to light theme"`,
			`title="Switch to light theme"`,
			`class="theme-icon theme-icon-sun"`,
			`class="theme-icon theme-icon-moon"`,
			`<script src="/js/theme.js"></script>`,
			`id="home-card"`,
			`id="home-donut"`,
			`id="home-online"`,
			`id="home-status"`,
			`id="home-detail"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("dashboard body is missing %q", want)
			}
		}
		themeIdx := strings.Index(body, `<script src="/js/theme.js"></script>`)
		styleIdx := strings.Index(body, `<link rel="stylesheet" href="/css/style.css">`)
		if themeIdx < 0 || styleIdx < 0 || themeIdx > styleIdx {
			t.Errorf("theme script index %d must precede /css/style.css link index %d", themeIdx, styleIdx)
		}
		for _, unwanted := range []string{
			`class="tile-copy"`,
			`class="tile-host"`,
			`data-action="copy"`,
			`id="copy-status"`,
			`aria-label="Copy URL`,
			"Copy URL",
			"tile-badge",
			`id="service-favorite"`,
			"Show in Favourites",
			`data-filter="recent"`,
			"recent-strip",
			"recent-link",
			"recent-title",
			"recent-links",
			`id="edit-toggle"`,
			`id="density-toggle"`,
			"density-label",
			`id="online-summary"`,
			`id="online-count"`,
			`id="filter-status"`,
			`class="topline-meta"`,
			`id="add-service"`,
			"add-tile",
			"tile-actions",
			"tile-action",
			"tile-open",
			">Open <svg",
		} {
			if strings.Contains(body, unwanted) {
				t.Errorf("dashboard body unexpectedly contains removed hook %q", unwanted)
			}
		}
	})

	t.Run("theme.js asset", func(t *testing.T) {
		recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/js/theme.js")
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /js/theme.js status = %d, want %d", recorder.Code, http.StatusOK)
		}
		if got := recorder.Header().Get("Content-Type"); !strings.Contains(got, "javascript") {
			t.Errorf("Content-Type = %q, want a JavaScript type", got)
		}
		body := recorder.Body.String()
		for _, want := range []string{"doorward.theme", "theme-toggle", "localStorage", "DOMContentLoaded"} {
			if !strings.Contains(body, want) {
				t.Errorf("theme.js is missing %q", want)
			}
		}
	})

	t.Run("theme CSS", func(t *testing.T) {
		recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/css/style.css")
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /css/style.css status = %d, want %d", recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()
		for _, want := range []string{
			`:root[data-theme="light"]`,
			"color-scheme: dark;",
			"color-scheme: light;",
			".theme-toggle",
			`.tile-run-button[data-action="stop"]`,
			"--tile-accent-ink",
			"--tile-ink-base",
			"--tile-ink-on-art",
			"--tile-art-bg",
			"--tile-scrim-top",
			"--tile-glass-bg",
			"--tile-online-bg",
			"--tile-offline-bg",
			"--tile-unknown-bg",
			"--tile-star",
			"--tile-run-bg",
			"--home-card-bg",
			"--home-card-glow",
			`:root[data-theme="light"] .tile`,
			".brand-mark",
			".home-card",
			".home-donut",
			".tile-top",
			".tile-bottom",
			".tile-art",
			".tile-health-label",
			".tile-favorite",
			`.tile-favorite[aria-pressed="true"]`,
			".tile-favorite:focus-visible",
			".context-menu",
			".context-menu-item",
			".context-menu-item-danger",
			".reorder-done",
			"body.is-reorder-mode .tile-handle",
			"body.is-reorder-mode .tile-top",
			`body:not(.is-reorder-mode) .reorder-status:not([data-tone="error"])`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("style.css is missing %q", want)
			}
		}
		for _, removed := range []string{
			".tile-copy", ".tile-host", "copy-status", ".tile-badge", ".recent-",
			".edit-toggle", ".density-toggle", ".density-label", "is-compact", "is-editing",
			".add-tile", ".tile-actions", ".tile-action", ".filter-status", ".online-summary", ".topline-meta",
			"tile-open", "--tile-open-",
		} {
			if strings.Contains(body, removed) {
				t.Errorf("style.css still contains removed %q rules", removed)
			}
		}
	})
}

// closingDiv returns the offset of the "</div>" that closes the "<div" at
// open in markup.
func closingDiv(t *testing.T, markup string, open int) int {
	t.Helper()
	if open < 0 || !strings.HasPrefix(markup[open:], "<div") {
		t.Fatalf("closingDiv: offset %d does not start a <div", open)
	}
	depth := 0
	for i := open; i < len(markup); {
		nextOpen := strings.Index(markup[i:], "<div")
		nextClose := strings.Index(markup[i:], "</div>")
		if nextClose < 0 {
			t.Fatalf("closingDiv: <div at offset %d is unterminated", open)
		}
		if nextOpen >= 0 && nextOpen < nextClose {
			depth++
			i += nextOpen + len("<div")
			continue
		}
		if depth == 0 {
			t.Fatalf("closingDiv: <div at offset %d closed early at %d", open, i+nextClose)
		}
		depth--
		if depth == 0 {
			return i + nextClose
		}
		i += nextClose + len("</div>")
	}
	t.Fatalf("closingDiv: <div at offset %d is unterminated", open)
	return -1
}

func TestDashboardEditorAdaptiveColumns(t *testing.T) {
	t.Run("static css", func(t *testing.T) {
		recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/css/style.css")
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET /css/style.css status = %d, want %d", recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()

		// The editor body stays the independent scroll container, now a
		// one-column grid at the base viewport.
		assertCSSRule(t, body, "\n.editor-body {",
			"display: grid;",
			"grid-template-columns: minmax(0, 1fr);",
			"align-content: start;",
			"gap: 14px;",
			"min-height: 0;",
			"padding: 22px;",
			"overflow-y: auto;",
			"overscroll-behavior: contain;",
			"-webkit-overflow-scrolling: touch;",
		)
		// The fieldsets stay flex columns; only their new field wrappers grid.
		assertCSSRule(t, body, "\n.editor-proxy,", "display: flex;", "flex-direction: column;")
		assertCSSRule(t, body, "\n.editor-fieldset-fields {",
			"display: grid;",
			"grid-template-columns: minmax(0, 1fr);",
			"gap: 12px;",
			"min-width: 0;",
		)

		spanStart := strings.Index(body, "#service-editor .editor-title,")
		if spanStart < 0 {
			t.Fatal("style.css is missing the adaptive editor full-span selector")
		}
		spanOpen := strings.Index(body[spanStart:], "{")
		if spanOpen < 0 {
			t.Fatal("style.css adaptive editor full-span selector has no opening brace")
		}
		spanSelector := body[spanStart : spanStart+spanOpen]
		for _, want := range []string{
			"#service-editor .editor-title",
			"#service-editor .editor-proxy",
			"#service-editor .editor-run",
		} {
			if !strings.Contains(spanSelector, want) {
				t.Errorf("style.css full-span selector is missing %q", want)
			}
		}
		assertCSSRule(t, body, "#service-editor .editor-title,", "grid-column: 1 / -1;")

		m700 := cssRuleBody(t, body, "@media (min-width: 700px) {")
		assertCSSRule(t, m700, "#service-editor {",
			"width: min(760px, 92vw);",
			"max-width: min(760px, 92vw);",
		)
		assertCSSRule(t, m700, "#service-editor .editor-body {",
			"grid-template-columns: repeat(2, minmax(0, 1fr));",
		)
		assertCSSRule(t, m700, "#service-editor .editor-fieldset-fields {",
			"grid-template-columns: repeat(2, minmax(0, 1fr));",
		)

		m1100 := cssRuleBody(t, body, "@media (min-width: 1100px) {")
		assertCSSRule(t, m1100, "#service-editor {",
			"width: min(1080px, 92vw);",
			"max-width: min(1080px, 92vw);",
		)
		assertCSSRule(t, m1100, "#service-editor .editor-body {",
			"grid-template-columns: repeat(3, minmax(0, 1fr));",
		)
		assertCSSRule(t, m1100, "#service-editor .editor-run .editor-fieldset-fields {",
			"grid-template-columns: repeat(3, minmax(0, 1fr));",
		)

		// The adaptive breakpoints are scoped to #service-editor only; no bare
		// .editor override leaks into the confirm or shortcuts dialogs.
		bareEditor := regexp.MustCompile(`(?:^|[\s,{])\.editor(?:\s*[,{])`)
		for name, block := range map[string]string{"700px": m700, "1100px": m1100} {
			if bareEditor.MatchString(block) {
				t.Errorf("@media (min-width: %s) contains a bare .editor selector", name)
			}
			for _, other := range []string{".confirm-dialog", ".shortcuts-dialog"} {
				if strings.Contains(block, other) {
					t.Errorf("@media (min-width: %s) unexpectedly overrides %s", name, other)
				}
			}
		}
		assertCSSRule(t, body, "\n.confirm-dialog {",
			"width: min(420px, 92vw);",
			"max-width: min(420px, 92vw);",
		)
		assertCSSRule(t, body, "\n.shortcuts-dialog {",
			"width: min(460px, 92vw);",
			"max-width: min(460px, 92vw);",
		)
	})

	t.Run("dashboard markup", func(t *testing.T) {
		recorder := serve(t, mustServer(t, config.Config{}), http.MethodGet, "/")
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
		}
		body := recorder.Body.String()
		editorStart := strings.Index(body, `<dialog class="editor" id="service-editor"`)
		if editorStart < 0 {
			t.Fatal("dashboard is missing the #service-editor dialog")
		}
		editorRest := body[editorStart:]
		editorEnd := strings.Index(editorRest, "</dialog>")
		if editorEnd < 0 {
			t.Fatal("#service-editor dialog is unterminated")
		}
		editor := editorRest[:editorEnd]

		if got := strings.Count(editor, `class="editor-fieldset-fields"`); got != 2 {
			t.Errorf("#service-editor has %d editor-fieldset-fields wrappers, want 2", got)
		}
		for _, fieldset := range []struct {
			name         string
			classes      string
			fields       int
			wrapperHints int
			tailHints    int
		}{
			{name: "proxy", classes: `class="editor-proxy"`, fields: 2, wrapperHints: 0, tailHints: 2},
			{name: "run", classes: `class="editor-run"`, fields: 3, wrapperHints: 1, tailHints: 1},
		} {
			if got := strings.Count(editor, fieldset.classes); got != 1 {
				t.Errorf("#service-editor has %d %s fieldsets, want 1", got, fieldset.classes)
				continue
			}
			start := strings.Index(editor, fieldset.classes)
			rest := editor[start:]
			end := strings.Index(rest, "</fieldset>")
			if end < 0 {
				t.Fatalf("%s fieldset is unterminated", fieldset.name)
			}
			markup := rest[:end]
			wrapOpen := strings.Index(markup, `<div class="editor-fieldset-fields">`)
			if wrapOpen < 0 {
				t.Fatalf("%s fieldset is missing its editor-fieldset-fields wrapper", fieldset.name)
			}
			wrapClose := closingDiv(t, markup, wrapOpen)
			wrapper := markup[wrapOpen:wrapClose]
			tail := markup[wrapClose:]

			if got := strings.Count(wrapper, `class="editor-field"`); got != fieldset.fields {
				t.Errorf("%s wrapper has %d editor-field blocks, want %d", fieldset.name, got, fieldset.fields)
			}
			if got := strings.Count(markup, `class="editor-field"`); got != fieldset.fields {
				t.Errorf("%s fieldset has %d editor-field blocks, want %d (all inside the wrapper)", fieldset.name, got, fieldset.fields)
			}
			if got := strings.Count(wrapper, `class="editor-hint"`); got != fieldset.wrapperHints {
				t.Errorf("%s wrapper has %d editor hints, want %d", fieldset.name, got, fieldset.wrapperHints)
			}
			if got := strings.Count(wrapper, `<p class="editor-hint">`); got != 0 {
				t.Errorf("%s wrapper unexpectedly contains %d paragraph hints", fieldset.name, got)
			}
			if got := strings.Count(tail, `<p class="editor-hint">`); got != fieldset.tailHints {
				t.Errorf("%s fieldset has %d paragraph hints after the wrapper, want %d", fieldset.name, got, fieldset.tailHints)
			}
			if fieldset.name == "proxy" {
				if strings.Contains(wrapper, `id="service-redirect"`) {
					t.Error("proxy wrapper unexpectedly contains #service-redirect")
				}
				redirect := strings.Index(tail, `id="service-redirect"`)
				if redirect < 0 {
					t.Error("proxy fieldset is missing #service-redirect after its fields wrapper")
				}
				check := strings.Index(tail, `class="editor-check"`)
				if check < 0 || check > redirect {
					t.Errorf("proxy #service-redirect must sit inside .editor-check after the wrapper (check=%d redirect=%d)", check, redirect)
				}
			}
		}
	})
}
