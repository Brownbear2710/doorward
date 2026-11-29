//go:build e2e

package e2e

import (
	"errors"
	"io/fs"
	"net/http"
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

	// The seed sets redirect only on ASCII Studio; the tile must expose it so
	// the editor can carry the flag back into its next PUT.
	for _, want := range []struct{ name, redirect string }{
		{"ASCII Studio", "true"},
		{"File Browser", "false"},
	} {
		tile := page.Locator(`.tile[data-name="` + want.name + `"]`)
		if err := expect.Locator(tile).ToHaveAttribute("data-redirect", want.redirect); err != nil {
			t.Fatalf("%s data-redirect: %v", want.name, err)
		}
	}
}

// TestEditingASCIIKeepsRedirect proves the editor round trip keeps a service's
// redirect flag: saving ASCII Studio unchanged still yields a bare /ascii 301.
func TestEditingASCIIKeepsRedirect(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	tile := page.Locator(`.tile[data-name="ASCII Studio"]`)
	if err := tile.Hover(); err != nil {
		t.Fatalf("hover ASCII tile: %v", err)
	}
	if err := tile.Locator(`button[data-action="edit"]`).Click(); err != nil {
		t.Fatalf("click edit on ASCII tile: %v", err)
	}

	// beginEdit opens the dialog before its GET /api/services returns; the save
	// button only enables once the record has loaded into the fields.
	save := page.Locator("#service-save")
	waitFor(t, "the ASCII editor to load its current values", func() bool {
		enabled, err := save.IsEnabled()
		return err == nil && enabled
	})

	checked, err := page.Locator("#service-redirect").IsChecked()
	if err != nil {
		t.Fatalf("read #service-redirect: %v", err)
	}
	if !checked {
		t.Fatal("#service-redirect is unchecked for ASCII Studio; editing would drop the 301")
	}

	// The save handler PUTs and then reloads. A marker set now vanishes with the
	// old JS realm, so waiting for it to disappear proves the PUT reached disk
	// before services.json is read below.
	if _, err := page.Evaluate(`() => { window.__doorwardBeforeEditSave = true; }`); err != nil {
		t.Fatalf("mark the page before save: %v", err)
	}
	if err := save.Click(); err != nil {
		t.Fatalf("click save on ASCII tile: %v", err)
	}
	if _, err := page.WaitForFunction("() => window.__doorwardBeforeEditSave === undefined", nil); err != nil {
		t.Fatalf("wait for the dashboard reload after save: %v", err)
	}

	tiles := page.Locator("a.btn")
	if err := expect.Locator(tiles).ToHaveCount(3); err != nil {
		t.Fatalf("tile count after save: %v", err)
	}

	path := servicesFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after save: %v", path, err)
	}
	for _, want := range []string{
		`"redirect": true`,
		`"proxy": "/ascii"`,
		`"target": "` + ascii.URL() + `"`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("%s after save = %s, want it to contain %s", path, data, want)
		}
	}

	// Finally, the behaviour the flag exists for: the bare prefix redirects and
	// keeps the query, instead of proxying to a Vite route that would 404.
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(srv.base + "/ascii?x=1")
	if err != nil {
		t.Fatalf("GET /ascii?x=1: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMovedPermanently {
		t.Fatalf("GET /ascii?x=1 status = %d, want 301", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/ascii/?x=1" {
		t.Fatalf("GET /ascii?x=1 Location = %q, want /ascii/?x=1", loc)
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
	// Every test process resolves services.json next to sharedBinary. Drop the
	// current list so this test starts from the seed startDoorward writes, and
	// drop the list it leaves behind on cleanup; the next test re-seeds.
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
	} {
		if err := page.Locator(field.selector).Fill(field.value); err != nil {
			t.Fatalf("fill %s: %v", field.selector, err)
		}
	}

	if err := page.Locator("#service-icon-choose").Click(); err != nil {
		t.Fatalf("open icon picker: %v", err)
	}
	if err := page.Locator("#icon-search").Fill("flask"); err != nil {
		t.Fatalf("search icons for flask: %v", err)
	}
	if err := page.Locator(`.icon-option[data-icon="fa-solid fa-flask"]`).Click(); err != nil {
		t.Fatalf("pick flask icon: %v", err)
	}

	iconValue, err := page.Locator("#service-icon").InputValue()
	if err != nil {
		t.Fatalf("read #service-icon after pick: %v", err)
	}
	if want := "fa-solid fa-flask"; iconValue != want {
		t.Fatalf("#service-icon after pick = %q, want %q", iconValue, want)
	}
	iconName, err := page.Locator("#icon-name").InnerText()
	if err != nil {
		t.Fatalf("read #icon-name after pick: %v", err)
	}
	if want := "Flask"; iconName != want {
		t.Fatalf("#icon-name after pick = %q, want %q", iconName, want)
	}
	pickerVisible, err := page.Locator("#icon-picker").IsVisible()
	if err != nil {
		t.Fatalf("check #icon-picker visibility after pick: %v", err)
	}
	if pickerVisible {
		t.Fatal("#icon-picker is still visible after picking an icon")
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
	if !strings.Contains(string(data), `"icon": "fa-solid fa-flask"`) {
		t.Fatalf("%s after add = %s, want it to contain the picked icon class", path, data)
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

// removeServicesFile deletes the persisted list. The next startDoorward writes
// a fresh seed, so a missing file cannot leak services between tests.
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
