//go:build e2e

package e2e

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
)

// TestDashboardShowsTiles covers GET /: title and the three exact tile links.
func TestDashboardShowsTiles(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	expect := newExpect()
	if err := expect.Page(page).ToHaveTitle("Dashboard :: Home"); err != nil {
		t.Fatal(err)
	}

	tiles := page.Locator("a.btn")
	if err := expect.Locator(tiles).ToHaveCount(3); err != nil {
		t.Fatal(err)
	}

	for i, want := range []struct{ href, name string }{
		{"http://10.28.95.1", "Router Admin"},
		{"/filebrowser", "File Browser"},
		{"/ascii/", "ASCII Studio"},
	} {
		tile := tiles.Nth(i)
		if err := expect.Locator(tile).ToHaveAttribute("href", want.href); err != nil {
			t.Fatalf("tile %d href: %v", i, err)
		}
		if err := expect.Locator(tile).ToContainText(want.name); err != nil {
			t.Fatalf("tile %d text: %v", i, err)
		}
	}
}

// TestASCIITileNavigates covers clicking the ASCII tile through the proxy.
func TestASCIITileNavigates(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if err := page.Locator(`a[href="/ascii/"]`).Click(); err != nil {
		t.Fatalf("click ASCII tile: %v", err)
	}

	expect := newExpect()
	if err := expect.Page(page).ToHaveURL(srv.base + "/ascii/"); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainText("STUB-ASCII"); err != nil {
		t.Fatal(err)
	}
}

// TestASCIIAssetKeepsPrefix covers the Vite base path: the page's script tag is
// fetched through doorward and the stub sees /ascii/assets/app.js unchanged.
func TestASCIIAssetKeepsPrefix(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	if _, err := page.Goto("/ascii/"); err != nil {
		t.Fatalf("goto /ascii/: %v", err)
	}
	if _, err := page.WaitForFunction("() => window.__asciiLoaded === true", nil); err != nil {
		t.Fatalf("page never executed /ascii/assets/app.js: %v", err)
	}

	resp, err := page.Context().Request().Get(srv.base + "/ascii/assets/app.js")
	if err != nil {
		t.Fatalf("GET /ascii/assets/app.js: %v", err)
	}
	body, err := resp.Body()
	if err != nil {
		t.Fatalf("read asset body: %v", err)
	}
	if resp.Status() != 200 {
		t.Fatalf("GET /ascii/assets/app.js status = %d, want 200", resp.Status())
	}
	if !strings.Contains(string(body), "__asciiLoaded") {
		t.Fatalf("asset body = %q, want it to contain __asciiLoaded", body)
	}
	waitFor(t, "ASCII stub to record /ascii/assets/app.js", func() bool {
		return ascii.PathSeen("/ascii/assets/app.js")
	})
}

// TestBareASCIIRedirectPreservesQuery covers GET /ascii?x=1 -> /ascii/?x=1.
func TestBareASCIIRedirectPreservesQuery(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	if _, err := page.Goto("/ascii?x=1"); err != nil {
		t.Fatalf("goto /ascii?x=1: %v", err)
	}

	expect := newExpect()
	if err := expect.Page(page).ToHaveURL(srv.base + "/ascii/?x=1"); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainText("STUB-ASCII"); err != nil {
		t.Fatal(err)
	}
}

// TestASCIIWebSocketPassesThrough proves doorward upgrades and tunnels the
// Vite HMR-style WebSocket instead of answering the handshake itself.
func TestASCIIWebSocketPassesThrough(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	result, err := page.Evaluate(`() => new Promise((resolve) => {
		const ws = new WebSocket("ws://" + location.host + "/ascii/");
		const timer = setTimeout(() => resolve("timeout"), 2000);
		ws.addEventListener("open", () => {
			clearTimeout(timer);
			ws.close();
			resolve(true);
		});
		ws.addEventListener("error", () => {
			clearTimeout(timer);
			resolve("error");
		});
	})`)
	if err != nil {
		t.Fatalf("evaluate WebSocket probe: %v", err)
	}
	opened, ok := result.(bool)
	if !ok || !opened {
		t.Fatalf("WebSocket to %s/ascii/ did not open: %v", srv.base, result)
	}
	waitFor(t, "ASCII stub to record a WebSocket upgrade on /ascii/", func() bool {
		return ascii.UpgradeSeen("/ascii/")
	})
}

// TestFileBrowserTileAndHealth covers the File Browser proxy, including a
// subpath whose prefix must arrive untouched.
func TestFileBrowserTileAndHealth(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if err := page.Locator(`a[href="/filebrowser"]`).Click(); err != nil {
		t.Fatalf("click File Browser tile: %v", err)
	}

	expect := newExpect()
	if err := expect.Page(page).ToHaveURL(srv.base + "/filebrowser/"); err != nil {
		t.Fatal(err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainText("STUB-FILEBROWSER"); err != nil {
		t.Fatal(err)
	}

	resp, err := page.Context().Request().Get(srv.base + "/filebrowser/health")
	if err != nil {
		t.Fatalf("GET /filebrowser/health: %v", err)
	}
	if resp.Status() != 200 {
		t.Fatalf("GET /filebrowser/health status = %d, want 200", resp.Status())
	}
	if ct := headerValue(resp.Headers(), "content-type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("health content-type = %q, want application/json", ct)
	}
	var health struct {
		Status string `json:"status"`
	}
	if err := resp.JSON(&health); err != nil {
		t.Fatalf("decode health JSON: %v", err)
	}
	if health.Status != "ok" {
		t.Fatalf("health status = %q, want ok", health.Status)
	}
	waitFor(t, "File Browser stub to record /filebrowser/health", func() bool {
		return fb.PathSeen("/filebrowser/health")
	})
}

// TestElectricityRemainsUnmounted documents the Express parity decision.
func TestElectricityRemainsUnmounted(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	resp, err := page.Goto("/electricity")
	if err != nil {
		t.Fatalf("goto /electricity: %v", err)
	}
	if resp == nil {
		t.Fatal("goto /electricity returned no response")
	}
	if resp.Status() != 404 {
		t.Fatalf("GET /electricity status = %d, want 404", resp.Status())
	}
}

// TestStaticCSSIsServed covers the embedded /css/ tree.
func TestStaticCSSIsServed(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	resp, err := page.Goto("/css/style.css")
	if err != nil {
		t.Fatalf("goto /css/style.css: %v", err)
	}
	if resp == nil {
		t.Fatal("goto /css/style.css returned no response")
	}
	if resp.Status() != 200 {
		t.Fatalf("GET /css/style.css status = %d, want 200", resp.Status())
	}
	ct, err := resp.HeaderValue("content-type")
	if err != nil {
		t.Fatalf("read content-type: %v", err)
	}
	if !strings.HasPrefix(strings.ToLower(ct), "text/css") {
		t.Fatalf("GET /css/style.css content-type = %q, want text/css", ct)
	}
}

// TestDashboardAddsAndRemovesService drives the editor through the dashboard:
// a new tile is persisted to services.json, survives a reload, then is removed
// through its own controls.
func TestDashboardAddsAndRemovesService(t *testing.T) {
	// Every test process resolves services.json next to sharedBinary, so the
	// file must be absent before this test starts and after it ends. Otherwise
	// TestDashboardShowsTiles (which expects exactly three tiles) breaks.
	removeServicesFile(t)
	t.Cleanup(func() { removeServicesFile(t) })

	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	tiles := page.Locator("a.btn")
	if err := expect.Locator(tiles).ToHaveCount(3); err != nil {
		t.Fatalf("initial tile count: %v", err)
	}

	if err := page.Locator("#add-service").Click(); err != nil {
		t.Fatalf("click add service: %v", err)
	}
	for _, field := range []struct{ selector, value string }{
		{"#service-name", "E2E Service"},
		{"#service-url", "/demo/"},
		{"#service-icon", "fa-solid fa-flask"},
	} {
		if err := page.Locator(field.selector).Fill(field.value); err != nil {
			t.Fatalf("fill %s: %v", field.selector, err)
		}
	}
	if err := page.Locator("#service-save").Click(); err != nil {
		t.Fatalf("click save service: %v", err)
	}

	// A successful PUT is followed by window.location.reload(); the count
	// assertion auto-waits through that navigation.
	if err := expect.Locator(tiles).ToHaveCount(4); err != nil {
		t.Fatalf("tile count after add: %v", err)
	}
	newTile := page.Locator(`a.btn[href="/demo/"]`)
	if err := expect.Locator(newTile).ToHaveCount(1); err != nil {
		t.Fatalf("new tile count: %v", err)
	}
	if err := expect.Locator(newTile).ToHaveAttribute("href", "/demo/"); err != nil {
		t.Fatalf("new tile href: %v", err)
	}
	if err := expect.Locator(newTile).ToContainText("E2E Service"); err != nil {
		t.Fatalf("new tile text: %v", err)
	}

	path := servicesFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after add: %v", path, err)
	}
	if !strings.Contains(string(data), "E2E Service") {
		t.Fatalf("%s after add = %s, want it to contain E2E Service", path, data)
	}

	// Persistence, not just DOM state: a second GET / must render the stored
	// list from disk.
	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto / after add: %v", err)
	}
	if err := expect.Locator(tiles).ToHaveCount(4); err != nil {
		t.Fatalf("tile count after reload: %v", err)
	}
	if err := expect.Locator(page.Locator(`a.btn[href="/demo/"]`)).ToContainText("E2E Service"); err != nil {
		t.Fatalf("tile after reload: %v", err)
	}

	// window.confirm gates removal; accepting it lets the PUT and reload run.
	page.OnDialog(func(dialog playwright.Dialog) {
		if err := dialog.Accept(); err != nil {
			t.Errorf("accept remove confirmation: %v", err)
		}
	})
	tile := page.Locator(`.tile[data-name="E2E Service"]`)
	if err := tile.Hover(); err != nil {
		t.Fatalf("hover new tile: %v", err)
	}
	if err := tile.Locator(`button[data-action="remove"]`).Click(); err != nil {
		t.Fatalf("click remove on new tile: %v", err)
	}
	if err := expect.Locator(tiles).ToHaveCount(3); err != nil {
		t.Fatalf("tile count after remove: %v", err)
	}
	if err := expect.Locator(page.Locator(`a.btn[href="/demo/"]`)).ToHaveCount(0); err != nil {
		t.Fatalf("removed tile still present: %v", err)
	}

	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after remove: %v", path, err)
	}
	if strings.Contains(string(data), "E2E Service") {
		t.Fatalf("%s after remove = %s, want E2E Service gone", path, data)
	}
}

// servicesFile is the persisted list shared by every test process: the binary
// is built once into dir(sharedBinary) and the store resolves services.json
// next to that executable.
func servicesFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(filepath.Dir(sharedBinary), "services.json")
}

// removeServicesFile deletes the persisted list so a process started
// afterwards falls back to the built-in three tiles. A missing file is fine.
func removeServicesFile(t *testing.T) {
	t.Helper()
	path := servicesFile(t)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("remove %s: %v", path, err)
	}
}

func newStubs(t *testing.T) (*stub, *stub) {
	t.Helper()
	fb := newFileBrowserStub()
	ascii := newASCIIStub()
	t.Cleanup(fb.Close)
	t.Cleanup(ascii.Close)
	return fb, ascii
}
