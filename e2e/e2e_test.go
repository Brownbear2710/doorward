//go:build e2e

package e2e

import (
	"strings"
	"testing"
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

func newStubs(t *testing.T) (*stub, *stub) {
	t.Helper()
	fb := newFileBrowserStub()
	ascii := newASCIIStub()
	t.Cleanup(fb.Close)
	t.Cleanup(ascii.Close)
	return fb, ascii
}
