//go:build e2e

package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

	// The populated desktop shell keeps the rail and footer, with the drawer
	// toggle reserved for narrow viewports.
	if err := expect.Locator(page.Locator("#dashboard-sidebar")).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-sidebar on a seeded dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#nav-toggle")).ToBeHidden(); err != nil {
		t.Fatalf("#nav-toggle on a seeded desktop: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-footer")).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-footer on a seeded dashboard: %v", err)
	}

	tiles := page.Locator("a.btn")
	if err := expect.Locator(tiles).ToHaveCount(3); err != nil {
		t.Fatal(err)
	}

	// A seeded dashboard hides the intro and shows the live filter.
	if err := expect.Locator(page.Locator("#empty-state")).ToHaveCount(0); err != nil {
		t.Fatalf("#empty-state on a seeded dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-filter")).ToBeVisible(); err != nil {
		t.Fatalf("#service-filter on a seeded dashboard: %v", err)
	}

	// The dashboard opens view-only: no add tile and no tile actions on screen.
	toggle := page.Locator("#edit-toggle")
	if err := expect.Locator(toggle).ToBeVisible(); err != nil {
		t.Fatalf("#edit-toggle on a seeded dashboard: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveText("Edit"); err != nil {
		t.Fatalf("#edit-toggle label: %v", err)
	}
	if err := expect.Locator(page.Locator("#add-service")).ToBeHidden(); err != nil {
		t.Fatalf("#add-service in view mode: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-actions:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile actions in view mode: %v", err)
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

// TestEditModeGatesEditing proves the dashboard starts view-only: the add tile
// and tile actions appear only while the global Edit toggle is on, including at
// a phone width where the old always-visible touch rule used to apply.
func TestEditModeGatesEditing(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	toggle := page.Locator("#edit-toggle")
	add := page.Locator("#add-service")
	actions := page.Locator(".tile-actions:visible")

	if err := expect.Locator(toggle).ToBeVisible(); err != nil {
		t.Fatalf("#edit-toggle: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveText("Edit"); err != nil {
		t.Fatalf("#edit-toggle label: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("#edit-toggle aria-pressed in view mode: %v", err)
	}
	if err := expect.Locator(add).ToBeHidden(); err != nil {
		t.Fatalf("#add-service in view mode: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile actions in view mode: %v", err)
	}

	// Hovering a tile must not reveal the controls; the old hover/focus reveal
	// is gone, so the computed visibility stays hidden.
	if err := page.Locator(`.tile[data-name="Router Admin"]`).Hover(); err != nil {
		t.Fatalf("hover a tile in view mode: %v", err)
	}
	visibility, err := page.Evaluate(`() => getComputedStyle(document.querySelector(".tile-actions")).visibility`)
	if err != nil {
		t.Fatalf("read .tile-actions visibility after hover: %v", err)
	}
	if visibility != "hidden" {
		t.Fatalf(".tile-actions visibility after hover = %v, want hidden", visibility)
	}
	if err := expect.Locator(actions).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile actions after hovering in view mode: %v", err)
	}

	if err := toggle.Click(); err != nil {
		t.Fatalf("click Edit: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveText("Done"); err != nil {
		t.Fatalf("#edit-toggle label in edit mode: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("#edit-toggle aria-pressed in edit mode: %v", err)
	}
	if err := expect.Locator(add).ToBeVisible(); err != nil {
		t.Fatalf("#add-service in edit mode: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(3); err != nil {
		t.Fatalf("visible tile actions in edit mode: %v", err)
	}

	// Opening and cancelling the remove dialog must leave edit mode active.
	if err := page.Locator(`.tile[data-name="Router Admin"] button[data-action="remove"]`).Click(); err != nil {
		t.Fatalf("click remove in edit mode: %v", err)
	}
	confirm := page.Locator("#confirm-dialog")
	if err := expect.Locator(confirm).ToBeVisible(); err != nil {
		t.Fatalf("#confirm-dialog: %v", err)
	}
	if err := page.Locator("#confirm-cancel").Click(); err != nil {
		t.Fatalf("cancel the remove dialog: %v", err)
	}
	if err := expect.Locator(confirm).ToBeHidden(); err != nil {
		t.Fatalf("#confirm-dialog after cancel: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("#edit-toggle after cancelling remove: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(3); err != nil {
		t.Fatalf("visible tile actions after cancelling remove: %v", err)
	}

	if err := toggle.Click(); err != nil {
		t.Fatalf("click Done: %v", err)
	}
	if err := expect.Locator(add).ToBeHidden(); err != nil {
		t.Fatalf("#add-service after Done: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile actions after Done: %v", err)
	}

	// A phone-sized viewport must not resurrect the removed touch rule; only
	// edit mode controls the controls.
	if err := page.SetViewportSize(390, 600); err != nil {
		t.Fatalf("set a 390x600 viewport: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile actions at 390x600 in view mode: %v", err)
	}
	if err := toggle.Click(); err != nil {
		t.Fatalf("click Edit at 390x600: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(3); err != nil {
		t.Fatalf("visible tile actions at 390x600 in edit mode: %v", err)
	}
	if err := expect.Locator(add).ToBeVisible(); err != nil {
		t.Fatalf("#add-service at 390x600 in edit mode: %v", err)
	}
	if err := toggle.Click(); err != nil {
		t.Fatalf("click Done at 390x600: %v", err)
	}
	if err := expect.Locator(add).ToBeHidden(); err != nil {
		t.Fatalf("#add-service after Done at 390x600: %v", err)
	}
	if err := expect.Locator(actions).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile actions after Done at 390x600: %v", err)
	}
}

// TestIconsAreSelfHosted proves the dashboard ships its icon stylesheet and
// both woff2 fonts, and that no request leaves the doorward origin.
func TestIconsAreSelfHosted(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)

	var mu sync.Mutex
	var external []string
	page.OnRequest(func(request playwright.Request) {
		u := request.URL()
		if u == srv.base || strings.HasPrefix(u, srv.base+"/") || strings.HasPrefix(u, "data:") {
			return
		}
		mu.Lock()
		external = append(external, u)
		mu.Unlock()
	})

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	value, err := page.Evaluate(`async () => {
		await document.fonts.ready;
		const tile = document.querySelector('.tile[data-name="Router Admin"]');
		const icon = tile ? tile.querySelector("a.btn i.icon") : null;
		if (!icon) {
			return { error: "Router Admin tile icon not found" };
		}
		const content = getComputedStyle(icon, "::before").content;
		const fontFamily = getComputedStyle(icon).fontFamily;
		const solid = await document.fonts.load('900 16px "Font Awesome 6 Free"');

		// The brand font is not used by the seeded tiles, so render a temporary
		// brand glyph and wait for its face too.
		const brand = document.createElement("i");
		brand.className = "fa-brands fa-github";
		brand.setAttribute("aria-hidden", "true");
		document.body.appendChild(brand);
		const brands = await document.fonts.load('400 16px "Font Awesome 6 Brands"');
		brand.remove();

		const resources = performance.getEntriesByType("resource").map((entry) => entry.name);
		return {
			content: content,
			fontFamily: fontFamily,
			solidFaces: solid.length,
			brandFaces: brands.length,
			resources: resources
		};
	}`)
	if err != nil {
		t.Fatalf("inspect the icon fonts: %v", err)
	}

	result, ok := value.(map[string]interface{})
	if !ok {
		t.Fatalf("icon probe returned %T, want an object", value)
	}
	if msg, _ := result["error"].(string); msg != "" {
		t.Fatal(msg)
	}

	content, _ := result["content"].(string)
	switch content {
	case "", "none", "normal":
		t.Fatalf("fa-wifi ::before content = %q, want a glyph rule", content)
	}

	family, _ := result["fontFamily"].(string)
	if !strings.Contains(family, "Font Awesome 6 Free") {
		t.Fatalf("fa-wifi font-family = %q, want Font Awesome 6 Free", family)
	}

	if faces, ok := intValue(result["solidFaces"]); !ok || faces < 1 {
		t.Fatalf("document.fonts.load for Font Awesome 6 Free returned %v faces, want at least 1", result["solidFaces"])
	}
	if faces, ok := intValue(result["brandFaces"]); !ok || faces < 1 {
		t.Fatalf("document.fonts.load for Font Awesome 6 Brands returned %v faces, want at least 1", result["brandFaces"])
	}

	entries, _ := result["resources"].([]interface{})
	var loaded []string
	for _, entry := range entries {
		if name, ok := entry.(string); ok {
			loaded = append(loaded, name)
		}
	}
	for _, want := range []string{"/css/icons.css", "/css/fa-solid-900.woff2", "/css/fa-brands-400.woff2"} {
		found := false
		for _, name := range loaded {
			if strings.Contains(name, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("loaded resources %v do not include %s; the dashboard is not self-hosted", loaded, want)
		}
	}

	mu.Lock()
	outside := append([]string(nil), external...)
	mu.Unlock()
	if len(outside) != 0 {
		t.Fatalf("dashboard requested external resources: %v", outside)
	}
}

// TestEmptyDashboardIntro covers the first-run dashboard: an empty service list
// renders the intro, hides the filter, and sends Add service to the editor.
func TestEmptyDashboardIntro(t *testing.T) {
	srv := startDoorwardWithSeed(t, []seedService{})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// An empty dashboard has no rail to browse: the sidebar and hamburger stay
	// hidden, the footer remains, and there are no recents to show.
	if err := expect.Locator(page.Locator("#dashboard-sidebar")).ToBeHidden(); err != nil {
		t.Fatalf("#dashboard-sidebar on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#nav-toggle")).ToBeHidden(); err != nil {
		t.Fatalf("#nav-toggle on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-footer")).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-footer on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#recent-strip")).ToBeHidden(); err != nil {
		t.Fatalf("#recent-strip on an empty dashboard: %v", err)
	}

	if err := expect.Locator(page.Locator("#empty-state")).ToBeVisible(); err != nil {
		t.Fatalf("#empty-state: %v", err)
	}
	if err := expect.Locator(page.Locator("#empty-title")).ToHaveText("No services yet"); err != nil {
		t.Fatalf("#empty-title: %v", err)
	}
	if err := expect.Locator(page.Locator("a.btn")).ToHaveCount(0); err != nil {
		t.Fatalf("empty dashboard tiles: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-filter")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-filter on an empty dashboard: %v", err)
	}
	toggle := page.Locator("#edit-toggle")
	add := page.Locator("#add-service")
	if err := expect.Locator(toggle).ToBeVisible(); err != nil {
		t.Fatalf("#edit-toggle on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator(".empty-state-text")).ToContainText("Edit"); err != nil {
		t.Fatalf("empty-state copy: %v", err)
	}
	if err := expect.Locator(add).ToBeHidden(); err != nil {
		t.Fatalf("#add-service in view mode: %v", err)
	}

	if err := toggle.Click(); err != nil {
		t.Fatalf("click Edit on an empty dashboard: %v", err)
	}
	if err := expect.Locator(add).ToBeVisible(); err != nil {
		t.Fatalf("#add-service in edit mode: %v", err)
	}

	if err := add.Click(); err != nil {
		t.Fatalf("click add service: %v", err)
	}
	editor := page.Locator("#service-editor")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after add service: %v", err)
	}

	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("close the empty-state editor: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancel: %v", err)
	}

	if err := toggle.Click(); err != nil {
		t.Fatalf("click Done on an empty dashboard: %v", err)
	}
	if err := expect.Locator(add).ToBeHidden(); err != nil {
		t.Fatalf("#add-service after Done: %v", err)
	}
}

// TestResponsiveShellNavigation covers the desktop rail and footer plus the
// phone drawer: every open/close path, its focus handling and its width.
func TestResponsiveShellNavigation(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	sidebar := page.Locator("#dashboard-sidebar")
	navToggle := page.Locator("#nav-toggle")
	if err := expect.Locator(sidebar).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-sidebar on desktop: %v", err)
	}
	if err := expect.Locator(navToggle).ToBeHidden(); err != nil {
		t.Fatalf("#nav-toggle on desktop: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-footer")).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-footer on desktop: %v", err)
	}
	waitFor(t, "#clock to show the current time", func() bool {
		text, err := page.Locator("#clock").TextContent()
		return err == nil && strings.TrimSpace(text) != ""
	})

	// At phone width the rail leaves the grid and becomes a drawer behind the
	// hamburger; it must not widen the document while open.
	if err := page.SetViewportSize(390, 600); err != nil {
		t.Fatalf("set a 390x600 viewport: %v", err)
	}
	if err := expect.Locator(navToggle).ToBeVisible(); err != nil {
		t.Fatalf("#nav-toggle at 390x600: %v", err)
	}
	if err := expect.Locator(sidebar).ToBeHidden(); err != nil {
		t.Fatalf("#dashboard-sidebar at 390x600: %v", err)
	}

	if err := navToggle.Click(); err != nil {
		t.Fatalf("open the mobile drawer: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-nav-open"); err != nil {
		t.Fatalf("body.is-nav-open after opening the drawer: %v", err)
	}
	if err := expect.Locator(navToggle).ToHaveAttribute("aria-expanded", "true"); err != nil {
		t.Fatalf("#nav-toggle aria-expanded while open: %v", err)
	}
	if err := expect.Locator(sidebar).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-sidebar while open: %v", err)
	}
	if err := expect.Locator(page.Locator(".nav-filter").First()).ToBeFocused(); err != nil {
		t.Fatalf("focus after opening the drawer: %v", err)
	}

	widths, err := page.Evaluate(`() => ({
		scrollWidth: document.documentElement.scrollWidth,
		innerWidth: window.innerWidth
	})`)
	if err != nil {
		t.Fatalf("read the horizontal overflow: %v", err)
	}
	metrics, ok := widths.(map[string]interface{})
	if !ok {
		t.Fatalf("overflow probe returned %T, want an object", widths)
	}
	scrollWidth, ok := intValue(metrics["scrollWidth"])
	if !ok {
		t.Fatalf("document scrollWidth = %v, want a number", metrics["scrollWidth"])
	}
	innerWidth, ok := intValue(metrics["innerWidth"])
	if !ok {
		t.Fatalf("window.innerWidth = %v, want a number", metrics["innerWidth"])
	}
	if scrollWidth > innerWidth+1 {
		t.Fatalf("document scrollWidth %d > innerWidth %d while the drawer is open", scrollWidth, innerWidth)
	}

	// Escape closes the drawer and hands focus back to the hamburger.
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("press Escape in the drawer: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-nav-open"); err != nil {
		t.Fatalf("body.is-nav-open after Escape: %v", err)
	}
	if err := expect.Locator(sidebar).ToBeHidden(); err != nil {
		t.Fatalf("#dashboard-sidebar after Escape: %v", err)
	}
	if err := expect.Locator(navToggle).ToHaveAttribute("aria-expanded", "false"); err != nil {
		t.Fatalf("#nav-toggle aria-expanded after Escape: %v", err)
	}
	if err := expect.Locator(navToggle).ToBeFocused(); err != nil {
		t.Fatalf("focus after Escape: %v", err)
	}

	openDrawer := func() {
		t.Helper()
		if err := navToggle.Click(); err != nil {
			t.Fatalf("open the mobile drawer: %v", err)
		}
		if err := expect.Locator(sidebar).ToBeVisible(); err != nil {
			t.Fatalf("#dashboard-sidebar after reopening: %v", err)
		}
	}

	openDrawer()
	if err := page.Locator("#nav-close").Click(); err != nil {
		t.Fatalf("click #nav-close: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-nav-open"); err != nil {
		t.Fatalf("body.is-nav-open after #nav-close: %v", err)
	}
	if err := expect.Locator(sidebar).ToBeHidden(); err != nil {
		t.Fatalf("#dashboard-sidebar after #nav-close: %v", err)
	}
	if err := expect.Locator(navToggle).ToHaveAttribute("aria-expanded", "false"); err != nil {
		t.Fatalf("#nav-toggle aria-expanded after #nav-close: %v", err)
	}

	// The drawer is at most 280px wide and the backdrop fills the rest, so a
	// click near the right edge is a backdrop click, not a rail click.
	openDrawer()
	if err := page.Mouse().Click(370, 300); err != nil {
		t.Fatalf("click the drawer backdrop: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-nav-open"); err != nil {
		t.Fatalf("body.is-nav-open after clicking the backdrop: %v", err)
	}
	if err := expect.Locator(sidebar).ToBeHidden(); err != nil {
		t.Fatalf("#dashboard-sidebar after clicking the backdrop: %v", err)
	}
	if err := expect.Locator(navToggle).ToHaveAttribute("aria-expanded", "false"); err != nil {
		t.Fatalf("#nav-toggle aria-expanded after clicking the backdrop: %v", err)
	}
}

// TestCategoryFavoriteRecents covers the rail's derived category list, the
// favourite filter, and the recent strip across a real proxy round trip.
func TestCategoryFavoriteRecents(t *testing.T) {
	fb, _ := newStubs(t)
	srv := startDoorwardWithSeed(t, []seedService{
		{Name: "Router Admin", URL: "http://10.28.95.1", Icon: "fa-solid fa-wifi"},
		{Name: "Media Server", URL: "/media/", Icon: "fa-solid fa-film", Category: "Media"},
		{
			Name:     "File Browser",
			URL:      "/filebrowser",
			Icon:     "fa-solid fa-folder",
			Favorite: true,
			Proxy:    "/filebrowser",
			Target:   fb.URL(),
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	visible := page.Locator(".tile:not([hidden])")
	media := page.Locator(`.nav-category[data-category="Media"]`)
	if err := media.Click(); err != nil {
		t.Fatalf("click the Media category: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles in the Media category: %v", err)
	}
	if err := expect.Locator(visible).ToHaveAttribute("data-name", "Media Server"); err != nil {
		t.Fatalf("visible tile in the Media category: %v", err)
	}
	if err := expect.Locator(media).ToHaveAttribute("aria-current", "page"); err != nil {
		t.Fatalf("Media category aria-current: %v", err)
	}

	if err := page.Locator(`.nav-filter[data-filter="favorite"]`).Click(); err != nil {
		t.Fatalf("click Favourites: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles in Favourites: %v", err)
	}
	if err := expect.Locator(visible).ToHaveAttribute("data-name", "File Browser"); err != nil {
		t.Fatalf("visible tile in Favourites: %v", err)
	}

	if err := page.Locator(`.nav-filter[data-filter="all"]`).Click(); err != nil {
		t.Fatalf("click All services: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles after All services: %v", err)
	}

	// Editing the Media tile round-trips the two metadata fields through the
	// API and into the persisted list.
	tile := page.Locator(`.tile[data-name="Media Server"]`)
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before editing Media Server: %v", err)
	}
	if err := tile.Locator(`button[data-action="edit"]`).Click(); err != nil {
		t.Fatalf("click edit on Media Server: %v", err)
	}
	save := page.Locator("#service-save")
	waitFor(t, "the Media Server editor to load its current values", func() bool {
		enabled, err := save.IsEnabled()
		return err == nil && enabled
	})
	if err := page.Locator("#service-category").Fill("Work"); err != nil {
		t.Fatalf("fill #service-category: %v", err)
	}
	if err := page.Locator("#service-favorite").Check(); err != nil {
		t.Fatalf("check #service-favorite: %v", err)
	}

	// A marker set before the save vanishes with the old JS realm, so waiting
	// for it to disappear proves the PUT reached disk before the assertions.
	if _, err := page.Evaluate(`() => { window.__doorwardBeforeCategorySave = true; }`); err != nil {
		t.Fatalf("mark the page before save: %v", err)
	}
	if err := save.Click(); err != nil {
		t.Fatalf("click save on Media Server: %v", err)
	}
	if _, err := page.WaitForFunction("() => window.__doorwardBeforeCategorySave === undefined", nil); err != nil {
		t.Fatalf("wait for the dashboard reload after save: %v", err)
	}

	tile = page.Locator(`.tile[data-name="Media Server"]`)
	if err := expect.Locator(tile).ToHaveAttribute("data-category", "Work"); err != nil {
		t.Fatalf("Media Server data-category after save: %v", err)
	}
	if err := expect.Locator(tile).ToHaveAttribute("data-favorite", "true"); err != nil {
		t.Fatalf("Media Server data-favorite after save: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-category")).ToHaveText("Work"); err != nil {
		t.Fatalf("Media Server .tile-category: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-favorite")).ToHaveCount(1); err != nil {
		t.Fatalf("Media Server .tile-favorite count: %v", err)
	}

	path := servicesFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after save: %v", path, err)
	}
	for _, want := range []string{`"category": "Work"`, `"favorite": true`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("%s after save = %s, want it to contain %s", path, data, want)
		}
	}

	// A tile click records a recent visit without preventing navigation.
	if err := page.Locator(`a.btn[href="/filebrowser"]`).Click(); err != nil {
		t.Fatalf("click File Browser: %v", err)
	}
	if err := expect.Page(page).ToHaveURL(srv.base + "/filebrowser/"); err != nil {
		t.Fatalf("URL after clicking File Browser: %v", err)
	}
	if _, err := page.GoBack(); err != nil {
		t.Fatalf("go back to the dashboard: %v", err)
	}
	if err := expect.Page(page).ToHaveURL(srv.base + "/"); err != nil {
		t.Fatalf("URL after going back: %v", err)
	}
	if err := expect.Locator(page.Locator("#recent-strip")).ToBeVisible(); err != nil {
		t.Fatalf("#recent-strip after visiting File Browser: %v", err)
	}
	value, err := page.Evaluate(`() => document.querySelectorAll("#recent-links a.recent-link").length`)
	if err != nil {
		t.Fatalf("count the recent links: %v", err)
	}
	if count, ok := intValue(value); !ok || count < 1 {
		t.Fatalf("recent links = %v, want at least one", value)
	}

	if err := page.Locator(`.nav-filter[data-filter="recent"]`).Click(); err != nil {
		t.Fatalf("click Recent: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles in Recent: %v", err)
	}
	if err := expect.Locator(visible).ToHaveAttribute("data-name", "File Browser"); err != nil {
		t.Fatalf("visible tile in Recent: %v", err)
	}

	if err := page.Locator("#recent-links a.recent-link").First().Click(); err != nil {
		t.Fatalf("click the File Browser recent chip: %v", err)
	}
	if err := expect.Page(page).ToHaveURL(srv.base + "/filebrowser/"); err != nil {
		t.Fatalf("URL after clicking the recent chip: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainText("STUB-FILEBROWSER"); err != nil {
		t.Fatalf("body after clicking the recent chip: %v", err)
	}
}

// TestDensityAndShortcuts covers the density toggle's persistence and the
// global ? and e keyboard shortcuts.
func TestDensityAndShortcuts(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	density := page.Locator("#density-toggle")
	if err := density.Click(); err != nil {
		t.Fatalf("click #density-toggle: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-compact"); err != nil {
		t.Fatalf("body.is-compact after the density toggle: %v", err)
	}
	if err := expect.Locator(density).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("#density-toggle aria-pressed: %v", err)
	}
	if err := expect.Locator(page.Locator(".density-label")).ToHaveText("Comfortable"); err != nil {
		t.Fatalf(".density-label after the density toggle: %v", err)
	}

	// The choice lives in localStorage, so a reload must keep it.
	if _, err := page.Reload(); err != nil {
		t.Fatalf("reload with compact density: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-compact"); err != nil {
		t.Fatalf("body.is-compact after reload: %v", err)
	}
	if err := expect.Locator(density).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("#density-toggle aria-pressed after reload: %v", err)
	}
	if err := expect.Locator(page.Locator(".density-label")).ToHaveText("Comfortable"); err != nil {
		t.Fatalf(".density-label after reload: %v", err)
	}

	shortcuts := page.Locator("#shortcuts-dialog")
	if err := page.Keyboard().Press("?"); err != nil {
		t.Fatalf("press ?: %v", err)
	}
	if err := expect.Locator(shortcuts).ToBeVisible(); err != nil {
		t.Fatalf("#shortcuts-dialog after ?: %v", err)
	}
	if err := page.Locator("#shortcuts-close").Click(); err != nil {
		t.Fatalf("close #shortcuts-dialog: %v", err)
	}
	if err := expect.Locator(shortcuts).ToBeHidden(); err != nil {
		t.Fatalf("#shortcuts-dialog after Close: %v", err)
	}

	toggle := page.Locator("#edit-toggle")
	if err := page.Keyboard().Press("e"); err != nil {
		t.Fatalf("press e: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveText("Done"); err != nil {
		t.Fatalf("#edit-toggle after the first e: %v", err)
	}
	if err := page.Keyboard().Press("e"); err != nil {
		t.Fatalf("press e again: %v", err)
	}
	if err := expect.Locator(toggle).ToHaveText("Edit"); err != nil {
		t.Fatalf("#edit-toggle after the second e: %v", err)
	}
}

// TestFilterTilesAndSlashShortcut covers live filtering, the "/" shortcut and
// Escape clearing, plus "/" staying literal inside an editor field.
func TestFilterTilesAndSlashShortcut(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	if err := page.Keyboard().Press("/"); err != nil {
		t.Fatalf("press /: %v", err)
	}
	waitFor(t, `"/" to focus #service-filter`, func() bool {
		id, err := page.Evaluate(`() => document.activeElement ? document.activeElement.id : ""`)
		return err == nil && id == "service-filter"
	})

	if err := page.Keyboard().Type("ascii"); err != nil {
		t.Fatalf("type ascii in the filter: %v", err)
	}
	visible := page.Locator(".tile:not([hidden])")
	if err := expect.Locator(visible).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles after typing ascii: %v", err)
	}
	if err := expect.Locator(visible).ToHaveAttribute("data-name", "ASCII Studio"); err != nil {
		t.Fatalf("visible tile after typing ascii: %v", err)
	}
	if err := expect.Locator(page.Locator("#filter-status")).ToHaveText("1 of 3 services"); err != nil {
		t.Fatalf("#filter-status after typing ascii: %v", err)
	}

	filter := page.Locator("#service-filter")
	if err := filter.Fill("zzz"); err != nil {
		t.Fatalf("fill the filter with zzz: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(0); err != nil {
		t.Fatalf("visible tiles after zzz: %v", err)
	}
	filterEmpty := page.Locator("#filter-empty")
	if err := expect.Locator(filterEmpty).ToBeVisible(); err != nil {
		t.Fatalf("#filter-empty after zzz: %v", err)
	}
	if err := expect.Locator(filterEmpty).ToContainText("zzz"); err != nil {
		t.Fatalf("#filter-empty text after zzz: %v", err)
	}

	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("press Escape in the filter: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles after Escape: %v", err)
	}
	if err := expect.Locator(filterEmpty).ToBeHidden(); err != nil {
		t.Fatalf("#filter-empty after Escape: %v", err)
	}
	if value, err := filter.InputValue(); err != nil || value != "" {
		t.Fatalf("#service-filter after Escape = %q, %v; want empty", value, err)
	}

	// A "/" typed inside an editor field belongs to the field: the shortcut must
	// not steal focus or swallow the character.
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before add service: %v", err)
	}
	if err := page.Locator("#add-service").Click(); err != nil {
		t.Fatalf("open add service: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-editor")).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after add service: %v", err)
	}
	name := page.Locator("#service-name")
	if err := name.Press("/"); err != nil {
		t.Fatalf("press / in #service-name: %v", err)
	}
	if value, err := name.InputValue(); err != nil || value != "/" {
		t.Fatalf("#service-name after / = %q, %v; want /", value, err)
	}
	id, err := page.Evaluate(`() => document.activeElement ? document.activeElement.id : ""`)
	if err != nil {
		t.Fatalf("read the active element after /: %v", err)
	}
	if id != "service-name" {
		t.Fatalf("active element after / in the editor = %q, want service-name", id)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel the filter test editor: %v", err)
	}
}

// TestReorderingTilesPersists covers the pointer path: dragging the last tile's
// handle before the first tile rebuilds the list in DOM order and saves it
// without leaving Edit mode, so a second drag can follow in the same session.
func TestReorderingTilesPersists(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	handles := page.Locator(".tile-handle:visible")
	if err := expect.Locator(handles).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles in view mode: %v", err)
	}

	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before dragging: %v", err)
	}
	if err := expect.Locator(handles).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in edit mode: %v", err)
	}

	source, err := page.Locator(`.tile[data-name="ASCII Studio"] .tile-handle`).BoundingBox()
	if err != nil {
		t.Fatalf("ASCII Studio handle bounding box: %v", err)
	}
	if source == nil {
		t.Fatal("ASCII Studio handle has no bounding box")
	}
	sourceTile, err := page.Locator(`.tile[data-name="ASCII Studio"]`).BoundingBox()
	if err != nil {
		t.Fatalf("ASCII Studio tile bounding box: %v", err)
	}
	if sourceTile == nil {
		t.Fatal("ASCII Studio tile has no bounding box")
	}
	target, err := page.Locator(`.tile[data-name="Router Admin"]`).BoundingBox()
	if err != nil {
		t.Fatalf("Router Admin tile bounding box: %v", err)
	}
	if target == nil {
		t.Fatal("Router Admin tile has no bounding box")
	}

	mouse := page.Mouse()
	startX := source.X + source.Width/2
	startY := source.Y + source.Height/2
	endX := target.X + target.Width*0.25
	endY := target.Y + target.Height*0.25
	if err := mouse.Move(startX, startY); err != nil {
		t.Fatalf("move the mouse to the ASCII handle: %v", err)
	}
	if err := mouse.Down(); err != nil {
		t.Fatalf("press the pointer on the ASCII handle: %v", err)
	}
	const steps = 12
	for i := 1; i <= steps; i++ {
		fraction := float64(i) / steps
		if err := mouse.Move(
			startX+(endX-startX)*fraction,
			startY+(endY-startY)*fraction,
		); err != nil {
			t.Fatalf("drag step %d: %v", i, err)
		}
	}

	// The ghost follows the pointer, offset by where inside the tile the grab
	// started. It lives outside the grid and is not a real tile.
	ghost := page.Locator(".tile-ghost")
	if err := expect.Locator(ghost).ToHaveCount(1); err != nil {
		t.Fatalf(".tile-ghost while dragging: %v", err)
	}
	if err := expect.Locator(ghost).ToBeVisible(); err != nil {
		t.Fatalf(".tile-ghost visibility while dragging: %v", err)
	}
	ghostBox, err := ghost.BoundingBox()
	if err != nil {
		t.Fatalf(".tile-ghost bounding box: %v", err)
	}
	if ghostBox == nil {
		t.Fatal(".tile-ghost has no bounding box while dragging")
	}
	grabX := startX - sourceTile.X
	grabY := startY - sourceTile.Y
	if math.Abs(ghostBox.X-(endX-grabX)) > 2 {
		t.Fatalf(".tile-ghost x = %g, want %g within 2px", ghostBox.X, endX-grabX)
	}
	if math.Abs(ghostBox.Y-(endY-grabY)) > 2 {
		t.Fatalf(".tile-ghost y = %g, want %g within 2px", ghostBox.Y, endY-grabY)
	}

	if err := mouse.Up(); err != nil {
		t.Fatalf("release the pointer over Router Admin: %v", err)
	}
	if err := expect.Locator(ghost).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-ghost after releasing the pointer: %v", err)
	}

	waitForOrderSaved(t, page)

	expectTiles := page.Locator("#service-grid .tile")
	if err := expect.Locator(expectTiles).ToHaveCount(3); err != nil {
		t.Fatalf("tile count after drag: %v", err)
	}
	got := dashboardTileNames(t, page)
	want := []string{"ASCII Studio", "Router Admin", "File Browser"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after drag = %v, want %v", got, want)
	}
	if got, want := persistedServiceNames(t), want; !slices.Equal(got, want) {
		t.Fatalf("services.json order after drag = %v, want %v", got, want)
	}
	assertEditModeRetained(t, expect, page)

	// A saved order leaves Edit mode on, so a second drag in the same session
	// must work without clicking Edit again.
	source, err = page.Locator(`.tile[data-name="File Browser"] .tile-handle`).BoundingBox()
	if err != nil {
		t.Fatalf("File Browser handle bounding box: %v", err)
	}
	if source == nil {
		t.Fatal("File Browser handle has no bounding box")
	}
	target, err = page.Locator(`.tile[data-name="Router Admin"]`).BoundingBox()
	if err != nil {
		t.Fatalf("Router Admin tile bounding box after the first drag: %v", err)
	}
	if target == nil {
		t.Fatal("Router Admin tile has no bounding box after the first drag")
	}

	startX = source.X + source.Width/2
	startY = source.Y + source.Height/2
	endX = target.X + target.Width*0.25
	endY = target.Y + target.Height*0.5
	if err := mouse.Move(startX, startY); err != nil {
		t.Fatalf("move the mouse to the File Browser handle: %v", err)
	}
	if err := mouse.Down(); err != nil {
		t.Fatalf("press the pointer on the File Browser handle: %v", err)
	}
	for i := 1; i <= steps; i++ {
		fraction := float64(i) / steps
		if err := mouse.Move(
			startX+(endX-startX)*fraction,
			startY+(endY-startY)*fraction,
		); err != nil {
			t.Fatalf("second drag step %d: %v", i, err)
		}
	}
	if err := mouse.Up(); err != nil {
		t.Fatalf("release the pointer over Router Admin: %v", err)
	}

	waitForOrderSaved(t, page)

	got = dashboardTileNames(t, page)
	want = []string{"ASCII Studio", "File Browser", "Router Admin"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after the second drag = %v, want %v", got, want)
	}
	if got, want := persistedServiceNames(t), want; !slices.Equal(got, want) {
		t.Fatalf("services.json order after the second drag = %v, want %v", got, want)
	}
	assertEditModeRetained(t, expect, page)
}

// TestReorderingTileLaterPersists covers the after-the-target insertion path:
// dragging the first tile onto the second tile's right half must move it later,
// not append it at the end or leave it in place.
func TestReorderingTileLaterPersists(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before dragging: %v", err)
	}
	handles := page.Locator(".tile-handle:visible")
	if err := expect.Locator(handles).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in edit mode: %v", err)
	}

	source, err := page.Locator(`.tile[data-name="Router Admin"] .tile-handle`).BoundingBox()
	if err != nil {
		t.Fatalf("Router Admin handle bounding box: %v", err)
	}
	if source == nil {
		t.Fatal("Router Admin handle has no bounding box")
	}
	target, err := page.Locator(`.tile[data-name="File Browser"]`).BoundingBox()
	if err != nil {
		t.Fatalf("File Browser tile bounding box: %v", err)
	}
	if target == nil {
		t.Fatal("File Browser tile has no bounding box")
	}

	mouse := page.Mouse()
	startX := source.X + source.Width/2
	startY := source.Y + source.Height/2
	endX := target.X + target.Width*0.75
	endY := target.Y + target.Height*0.5
	if err := mouse.Move(startX, startY); err != nil {
		t.Fatalf("move the mouse to the Router Admin handle: %v", err)
	}
	if err := mouse.Down(); err != nil {
		t.Fatalf("press the pointer on the Router Admin handle: %v", err)
	}
	const steps = 12
	for i := 1; i <= steps; i++ {
		fraction := float64(i) / steps
		if err := mouse.Move(
			startX+(endX-startX)*fraction,
			startY+(endY-startY)*fraction,
		); err != nil {
			t.Fatalf("drag step %d: %v", i, err)
		}
	}
	if err := mouse.Up(); err != nil {
		t.Fatalf("release the pointer over File Browser: %v", err)
	}

	waitForOrderSaved(t, page)

	expectTiles := page.Locator("#service-grid .tile")
	if err := expect.Locator(expectTiles).ToHaveCount(3); err != nil {
		t.Fatalf("tile count after drag: %v", err)
	}
	got := dashboardTileNames(t, page)
	want := []string{"File Browser", "Router Admin", "ASCII Studio"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after drag = %v, want %v", got, want)
	}
	if got, want := persistedServiceNames(t), want; !slices.Equal(got, want) {
		t.Fatalf("services.json order after drag = %v, want %v", got, want)
	}
	assertEditModeRetained(t, expect, page)
}

// TestKeyboardReorderingPersists covers the arrow-key path: moving a focused
// handle earlier is saved on keyup without leaving Edit mode.
func TestKeyboardReorderingPersists(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before keyboard reordering: %v", err)
	}
	// The handle is visibility:hidden until the edit-mode style applies; focus
	// too early would be ignored and the arrow key would hit #edit-toggle.
	handles := page.Locator(".tile-handle:visible")
	if err := expect.Locator(handles).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in edit mode: %v", err)
	}

	handle := page.Locator(`.tile[data-name="ASCII Studio"] .tile-handle`)
	if err := handle.Focus(); err != nil {
		t.Fatalf("focus the ASCII Studio handle: %v", err)
	}

	if err := page.Keyboard().Press("ArrowUp"); err != nil {
		t.Fatalf("press ArrowUp on the ASCII Studio handle: %v", err)
	}

	waitForOrderSaved(t, page)

	expectTiles := page.Locator("#service-grid .tile")
	if err := expect.Locator(expectTiles).ToHaveCount(3); err != nil {
		t.Fatalf("tile count after ArrowUp: %v", err)
	}
	got := dashboardTileNames(t, page)
	want := []string{"Router Admin", "ASCII Studio", "File Browser"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after ArrowUp = %v, want %v", got, want)
	}
	if got, want := persistedServiceNames(t), want; !slices.Equal(got, want) {
		t.Fatalf("services.json order after ArrowUp = %v, want %v", got, want)
	}
	assertEditModeRetained(t, expect, page)
}

// waitForOrderSaved waits for the reorder PUT to finish. Unlike the old reload
// marker, the save completes in place, so the status line is the only signal.
func waitForOrderSaved(t *testing.T, page playwright.Page) {
	t.Helper()
	waitFor(t, "the reorder save status", func() bool {
		text, err := page.Locator("#reorder-status").TextContent()
		return err == nil && strings.TrimSpace(text) == "Order saved."
	})
}

// assertEditModeRetained proves a saved order leaves the dashboard in Edit
// mode: the toggle still offers Done and all three handles stay interactive.
func assertEditModeRetained(t *testing.T, expect playwright.PlaywrightAssertions, page playwright.Page) {
	t.Helper()
	if err := expect.Locator(page.Locator("#edit-toggle")).ToHaveText("Done"); err != nil {
		t.Fatalf("#edit-toggle after saving the order: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles after saving the order: %v", err)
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
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before editing ASCII: %v", err)
	}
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

// TestTileCopyAndProxiedBadge covers the view-mode tile affordances: only
// proxied services carry the badge, Copy works without Edit mode, and a custom
// accent tints the icon through the tile's own custom property.
func TestTileCopyAndProxiedBadge(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorwardWithSeed(t, []seedService{
		{Name: "Router Admin", URL: "http://10.28.95.1", Icon: "fa-solid fa-wifi"},
		{
			Name:   "File Browser",
			URL:    "/filebrowser",
			Icon:   "fa-solid fa-folder",
			Proxy:  "/filebrowser",
			Target: fb.URL(),
		},
		{
			Name:     "ASCII Studio",
			URL:      "/ascii/",
			Icon:     "fa-solid fa-font",
			Accent:   "#ff8800",
			Proxy:    "/ascii",
			Target:   ascii.URL(),
			Redirect: true,
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// The dashboard opens view-only, so both controls have to work there: the
	// badge marks exactly the services doorward proxies, and Copy is available
	// on every tile without revealing the edit actions.
	if err := expect.Locator(page.Locator(".tile-badge:visible")).ToHaveCount(2); err != nil {
		t.Fatalf("visible Proxied badges: %v", err)
	}
	for _, name := range []string{"File Browser", "ASCII Studio"} {
		badge := page.Locator(`.tile[data-name="` + name + `"] .tile-badge`)
		if err := expect.Locator(badge).ToBeVisible(); err != nil {
			t.Fatalf("%s .tile-badge: %v", name, err)
		}
		if err := expect.Locator(badge).ToHaveText("Proxied"); err != nil {
			t.Fatalf("%s .tile-badge text: %v", name, err)
		}
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="Router Admin"] .tile-badge`)).ToHaveCount(0); err != nil {
		t.Fatalf("Router Admin .tile-badge: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-copy:visible")).ToHaveCount(3); err != nil {
		t.Fatalf("visible Copy buttons in view mode: %v", err)
	}

	// Stub the async clipboard after load. The dashboard reads it at click
	// time, so this exercises the same view-mode path a user hits.
	if _, err := page.Evaluate(`() => {
		window.__doorwardCopied = null;
		var stub = { writeText: function (text) { window.__doorwardCopied = text; return Promise.resolve(); } };
		try { Object.defineProperty(navigator, "clipboard", { configurable: true, value: stub }); }
		catch (err) { navigator.clipboard.writeText = stub.writeText; }
	}`); err != nil {
		t.Fatalf("stub the clipboard: %v", err)
	}

	if err := page.Locator(`.tile[data-name="ASCII Studio"] .tile-copy`).Click(); err != nil {
		t.Fatalf("click Copy on ASCII Studio: %v", err)
	}
	if _, err := page.WaitForFunction("() => window.__doorwardCopied !== null", nil); err != nil {
		t.Fatalf("wait for the copied URL: %v", err)
	}
	copied, err := page.Evaluate(`() => window.__doorwardCopied`)
	if err != nil {
		t.Fatalf("read the copied URL: %v", err)
	}
	if text, ok := copied.(string); !ok || text != srv.base+"/ascii/" {
		t.Fatalf("copied URL = %v, want %s/ascii/", copied, srv.base)
	}
	if err := expect.Locator(page.Locator("#copy-status")).ToHaveText("URL copied."); err != nil {
		t.Fatalf("#copy-status after Copy: %v", err)
	}

	// The accent is rendered twice: as the tile attribute the editor reads
	// back, and as the custom property that colours the icon.
	tile := page.Locator(`.tile[data-name="ASCII Studio"]`)
	if err := expect.Locator(tile).ToHaveAttribute("data-accent", "#ff8800"); err != nil {
		t.Fatalf("ASCII Studio data-accent: %v", err)
	}
	accent, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="ASCII Studio"]')).getPropertyValue("--tile-accent").trim()`)
	if err != nil {
		t.Fatalf("read the ASCII Studio tile accent: %v", err)
	}
	if accent != "#ff8800" {
		t.Fatalf("ASCII Studio --tile-accent = %v, want #ff8800", accent)
	}
	iconColor, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="ASCII Studio"] .icon')).color`)
	if err != nil {
		t.Fatalf("read the ASCII Studio icon colour: %v", err)
	}
	if iconColor != "rgb(255, 136, 0)" {
		t.Fatalf("ASCII Studio icon colour = %v, want rgb(255, 136, 0)", iconColor)
	}
}

// TestTileHealthDots covers the initial /api/health refresh: a reachable
// absolute tile is Online, a dead one is Offline, and a portal-relative tile
// has nothing to probe, so it stays Health unknown.
func TestTileHealthDots(t *testing.T) {
	live := newStub(func(_ *stub, w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	t.Cleanup(live.Close)

	dead := newStub(func(_ *stub, _ http.ResponseWriter, _ *http.Request) {})
	dead.Close()

	srv := startDoorwardWithSeed(t, []seedService{
		{Name: "Online", URL: live.URL(), Icon: "fa-solid fa-wifi"},
		{Name: "Offline", URL: dead.URL(), Icon: "fa-solid fa-plug"},
		{Name: "Local", URL: "/local", Icon: "fa-solid fa-house"},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	dots := page.Locator(".tile-health")
	if err := expect.Locator(dots).ToHaveCount(3); err != nil {
		t.Fatalf(".tile-health count: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := expect.Locator(dots.Nth(i)).ToBeVisible(); err != nil {
			t.Fatalf(".tile-health %d visibility: %v", i, err)
		}
	}

	// ToHaveAttribute auto-waits for the async fetch, so this exercises the
	// initial refresh rather than the 30-second polling interval.
	for _, want := range []struct{ name, health string }{
		{"Online", "up"},
		{"Offline", "down"},
		{"Local", "unknown"},
	} {
		dot := page.Locator(`.tile[data-name="` + want.name + `"] .tile-health`)
		if err := expect.Locator(dot).ToHaveAttribute("data-health", want.health); err != nil {
			t.Fatalf("%s data-health: %v", want.name, err)
		}
	}

	// The accessible label names the service so a screen reader can tell the
	// dots apart; the title is the hover fallback.
	for _, name := range []string{"Online", "Offline"} {
		dot := page.Locator(`.tile[data-name="` + name + `"] .tile-health`)
		label, err := dot.GetAttribute("aria-label")
		if err != nil {
			t.Fatalf("%s aria-label: %v", name, err)
		}
		title, err := dot.GetAttribute("title")
		if err != nil {
			t.Fatalf("%s title: %v", name, err)
		}
		if !strings.Contains(label, name) && !strings.Contains(title, name) {
			t.Fatalf("%s dot label = %q, title = %q; want one to mention %s", name, label, title, name)
		}
	}
}

// TestEditingTileAccent covers the accent field round trip: editing ASCII
// Studio saves a custom colour, keeps its redirect flag, and the reloaded tile
// renders the new tint.
func TestEditingTileAccent(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	tile := page.Locator(`.tile[data-name="ASCII Studio"]`)
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before editing ASCII: %v", err)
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

	// The seed leaves ASCII Studio unset, so the editor shows the default white.
	accentInput := page.Locator("#service-accent")
	value, err := accentInput.InputValue()
	if err != nil {
		t.Fatalf("read #service-accent: %v", err)
	}
	if value != "#ffffff" {
		t.Fatalf("#service-accent for an unset tile = %q, want #ffffff", value)
	}

	// input[type=color] cannot be filled as text, so set it in-page and fire
	// the input event that updates the preview and the save state.
	if _, err := page.Evaluate(`() => {
		var input = document.getElementById("service-accent");
		input.value = "#22cc88";
		input.dispatchEvent(new Event("input", { bubbles: true }));
	}`); err != nil {
		t.Fatalf("set #service-accent: %v", err)
	}

	// The save handler PUTs and then reloads. A marker set now vanishes with
	// the old JS realm, so waiting for it to disappear proves the PUT reached
	// disk before services.json is read below.
	if _, err := page.Evaluate(`() => { window.__doorwardBeforeAccentSave = true; }`); err != nil {
		t.Fatalf("mark the page before save: %v", err)
	}
	if err := save.Click(); err != nil {
		t.Fatalf("click save on ASCII tile: %v", err)
	}
	if _, err := page.WaitForFunction("() => window.__doorwardBeforeAccentSave === undefined", nil); err != nil {
		t.Fatalf("wait for the dashboard reload after save: %v", err)
	}

	tile = page.Locator(`.tile[data-name="ASCII Studio"]`)
	if err := expect.Locator(tile).ToHaveAttribute("data-accent", "#22cc88"); err != nil {
		t.Fatalf("ASCII Studio data-accent after save: %v", err)
	}
	iconColor, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="ASCII Studio"] .icon')).color`)
	if err != nil {
		t.Fatalf("read the ASCII Studio icon colour after save: %v", err)
	}
	if iconColor != "rgb(34, 204, 136)" {
		t.Fatalf("ASCII Studio icon colour after save = %v, want rgb(34, 204, 136)", iconColor)
	}

	path := servicesFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after save: %v", path, err)
	}
	for _, want := range []string{
		`"accent": "#22cc88"`,
		`"redirect": true`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("%s after save = %s, want it to contain %s", path, data, want)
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

	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before add service: %v", err)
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

	// The remove button opens dialog#confirm-dialog. Cancel must leave the tile
	// alone; Remove performs the PUT and reload.
	tile := page.Locator(`.tile[data-name="E2E Service"]`)
	removeButton := tile.Locator(`button[data-action="remove"]`)
	confirm := page.Locator("#confirm-dialog")
	openRemove := func() {
		if err := tile.Hover(); err != nil {
			t.Fatalf("hover new tile: %v", err)
		}
		if err := removeButton.Click(); err != nil {
			t.Fatalf("click remove on new tile: %v", err)
		}
		if err := expect.Locator(confirm).ToBeVisible(); err != nil {
			t.Fatalf("#confirm-dialog after remove: %v", err)
		}
	}

	// The reload after the add landed view-only, so reveal the tile controls.
	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit after the post-add reload: %v", err)
	}

	openRemove()
	if err := expect.Locator(page.Locator("#confirm-message")).ToContainText("E2E Service"); err != nil {
		t.Fatalf("#confirm-message: %v", err)
	}
	if err := page.Locator("#confirm-cancel").Click(); err != nil {
		t.Fatalf("cancel the remove dialog: %v", err)
	}
	if err := expect.Locator(confirm).ToBeHidden(); err != nil {
		t.Fatalf("#confirm-dialog after cancel: %v", err)
	}
	if err := expect.Locator(tiles).ToHaveCount(4); err != nil {
		t.Fatalf("tile count after cancelling remove: %v", err)
	}

	openRemove()
	if err := page.Locator("#confirm-remove").Click(); err != nil {
		t.Fatalf("confirm remove: %v", err)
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

// TestEditorActionsStayVisibleOnMobile proves the editor footer follows a
// shrinking phone viewport: the fields scroll inside .editor-body while Save
// and Cancel stay inside the visual viewport and receive their own hit test.
func TestEditorActionsStayVisibleOnMobile(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	// The phone size has to exist before the first navigation, or the
	// dashboard would lay out at the default desktop width.
	if err := page.SetViewportSize(390, 600); err != nil {
		t.Fatalf("set a 390x600 viewport: %v", err)
	}
	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	if err := page.Locator("#edit-toggle").Click(); err != nil {
		t.Fatalf("click Edit before add service: %v", err)
	}
	if err := page.Locator("#add-service").Click(); err != nil {
		t.Fatalf("open add service: %v", err)
	}
	editor := page.Locator("#service-editor")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after add service: %v", err)
	}

	assertEditorActionsHittable(t, page, 390, 600)

	// The editor is taller than the phone, so only the body may scroll; the
	// footer must stay outside that scroll container.
	metrics, err := page.Evaluate(`() => {
		const body = document.querySelector("#service-editor .editor-body");
		const style = getComputedStyle(body);
		return {
			overflowY: style.overflowY,
			scrollHeight: body.scrollHeight,
			clientHeight: body.clientHeight
		};
	}`)
	if err != nil {
		t.Fatalf("read .editor-body metrics: %v", err)
	}
	body, ok := metrics.(map[string]interface{})
	if !ok {
		t.Fatalf(".editor-body metrics returned %T, want an object", metrics)
	}
	if overflow, _ := body["overflowY"].(string); overflow != "auto" {
		t.Fatalf(".editor-body overflow-y = %q, want auto", overflow)
	}
	scrollHeight, ok := intValue(body["scrollHeight"])
	if !ok {
		t.Fatalf(".editor-body scrollHeight = %v, want a number", body["scrollHeight"])
	}
	clientHeight, ok := intValue(body["clientHeight"])
	if !ok {
		t.Fatalf(".editor-body clientHeight = %v, want a number", body["clientHeight"])
	}
	if scrollHeight <= clientHeight {
		t.Fatalf(".editor-body scrollHeight %d <= clientHeight %d; the fields do not scroll independently", scrollHeight, clientHeight)
	}

	// Shrinking the viewport simulates the software keyboard. The dialog is
	// pinned to the visual viewport, so the footer has to move up with it.
	if err := page.SetViewportSize(390, 400); err != nil {
		t.Fatalf("shrink the viewport to 390x400: %v", err)
	}
	waitFor(t, "the visual viewport to shrink to 400px", func() bool {
		value, err := page.Evaluate(`() => !!(window.visualViewport && window.visualViewport.height <= 400)`)
		shrunk, _ := value.(bool)
		return err == nil && shrunk
	})

	assertEditorActionsHittable(t, page, 390, 400)

	// An extreme keyboard leaves barely 200px of visual viewport. The footer
	// still has to fit, so the dialog's max-height must follow the viewport all
	// the way down instead of stopping at a fixed floor.
	if err := page.SetViewportSize(390, 220); err != nil {
		t.Fatalf("shrink the viewport to 390x220: %v", err)
	}
	waitFor(t, "the visual viewport to shrink to 220px", func() bool {
		value, err := page.Evaluate(`() => !!(window.visualViewport && window.visualViewport.height <= 220)`)
		shrunk, _ := value.(bool)
		return err == nil && shrunk
	})

	assertEditorActionsHittable(t, page, 390, 220)

	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel the mobile editor: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancel at 390x220: %v", err)
	}
}

// assertEditorActionsHittable proves Save and Cancel render fully inside a
// width x height viewport and are the topmost node at their own centre.
func assertEditorActionsHittable(t *testing.T, page playwright.Page, width, height float64) {
	t.Helper()

	// The visualViewport resize listener updates the dialog's CSS variables on
	// the next frame. Waiting for the dialog itself to fit the target viewport
	// keeps the measurement deterministic and still fails when a stale height
	// would leave the footer off screen.
	waitFor(t, fmt.Sprintf("the editor to fit inside %gx%g", width, height), func() bool {
		value, err := page.Evaluate(`(height) => {
			const viewport = window.visualViewport;
			if (!viewport || viewport.height > height) {
				return false;
			}
			const box = document.querySelector("#service-editor").getBoundingClientRect();
			return box.top >= 0 && box.bottom <= viewport.height;
		}`, height)
		fits, _ := value.(bool)
		return err == nil && fits
	})

	for _, selector := range []string{"#service-save", "#service-cancel"} {
		box, err := page.Locator(selector).BoundingBox()
		if err != nil {
			t.Fatalf("%s bounding box: %v", selector, err)
		}
		if box == nil {
			t.Fatalf("%s has no bounding box; the action is not rendered", selector)
		}
		if box.Width <= 0 || box.Height <= 0 {
			t.Fatalf("%s bounding box = %gx%g, want a positive size", selector, box.Width, box.Height)
		}
		if box.X < 0 || box.Y < 0 || box.X+box.Width > width || box.Y+box.Height > height {
			t.Fatalf("%s box = (%g, %g, %gx%g), want it fully inside %gx%g",
				selector, box.X, box.Y, box.Width, box.Height, width, height)
		}

		hit, err := page.Evaluate(`(probe) => {
			const button = document.querySelector(probe.selector);
			if (!button) {
				return "missing";
			}
			const node = document.elementFromPoint(probe.x, probe.y);
			if (!node) {
				return "none";
			}
			return node === button || button.contains(node) ? "button" : node.tagName;
		}`, map[string]interface{}{
			"selector": selector,
			"x":        box.X + box.Width/2,
			"y":        box.Y + box.Height/2,
		})
		if err != nil {
			t.Fatalf("hit test %s: %v", selector, err)
		}
		if hit != "button" {
			t.Fatalf("elementFromPoint at the centre of %s = %v, want the button", selector, hit)
		}
	}
}

// intValue normalises a numeric page value: Playwright returns integral JS
// numbers as int and fractions as float64.
func intValue(value interface{}) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

// dashboardTileNames reads the rendered tile order, which is the order the
// reorder handler would PUT back to the server.
func dashboardTileNames(t *testing.T, page playwright.Page) []string {
	t.Helper()

	value, err := page.Evaluate(`() => Array.from(document.querySelectorAll("#service-grid .tile")).map(function (tile) { return tile.dataset.name; })`)
	if err != nil {
		t.Fatalf("read the dashboard tile order: %v", err)
	}
	items, ok := value.([]interface{})
	if !ok {
		t.Fatalf("dashboard tile order = %T, want an array", value)
	}
	names := make([]string, 0, len(items))
	for i, item := range items {
		name, ok := item.(string)
		if !ok {
			t.Fatalf("dashboard tile %d name = %T, want a string", i, item)
		}
		names = append(names, name)
	}
	return names
}

// persistedServiceNames reads the order the server saved to services.json.
func persistedServiceNames(t *testing.T) []string {
	t.Helper()

	path := servicesFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var services []seedService
	if err := json.Unmarshal(data, &services); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	names := make([]string, 0, len(services))
	for _, service := range services {
		names = append(names, service.Name)
	}
	return names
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
