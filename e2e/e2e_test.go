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
	"time"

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

	// The editorial header carries the brand mark, title and Home lab
	// subtitle, with the controls grouped in .header-meta.
	header := page.Locator("#dashboard-header")
	if err := expect.Locator(header.Locator(".brand-mark")).ToBeVisible(); err != nil {
		t.Fatalf("header .brand-mark: %v", err)
	}
	if err := expect.Locator(header.Locator(".brand-mark .brand-icon")).ToHaveClass("fa-solid fa-house brand-icon"); err != nil {
		t.Fatalf("header brand icon: %v", err)
	}
	if err := expect.Locator(header.Locator("h1")).ToHaveText("Dashboard"); err != nil {
		t.Fatalf("header h1: %v", err)
	}
	if err := expect.Locator(header.Locator(".dashboard-subtitle")).ToHaveText("Home lab"); err != nil {
		t.Fatalf("header .dashboard-subtitle: %v", err)
	}
	// Header controls are now just the clock and theme toggle.
	meta := header.Locator(".header-meta")
	if err := expect.Locator(meta.Locator("#clock")).ToHaveCount(1); err != nil {
		t.Fatalf("header #clock: %v", err)
	}
	if err := expect.Locator(meta.Locator("#theme-toggle")).ToBeVisible(); err != nil {
		t.Fatalf("header #theme-toggle: %v", err)
	}
	if err := expect.Locator(meta.Locator("button")).ToHaveCount(1); err != nil {
		t.Fatalf("header control buttons after Edit/density removal: %v", err)
	}

	// The populated desktop shell keeps the rail and footer, with the drawer
	// toggle reserved for narrow viewports.
	sidebar := page.Locator("#dashboard-sidebar")
	if err := expect.Locator(sidebar).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-sidebar on a seeded dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#nav-toggle")).ToBeHidden(); err != nil {
		t.Fatalf("#nav-toggle on a seeded desktop: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-footer")).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-footer on a seeded dashboard: %v", err)
	}

	// The rail keeps the brand navigation shape (All services and Favourites;
	// Recent is gone) and pins the Home lab card inside the sidebar.
	for _, item := range []struct{ filter, label, icon string }{
		{"all", "All services", "fa-solid fa-table-columns"},
		{"favorite", "Favourites", "fa-solid fa-heart"},
	} {
		nav := sidebar.Locator(`.nav-filter[data-filter="` + item.filter + `"]`)
		if err := expect.Locator(nav.Locator(".nav-left .nav-ico i")).ToHaveClass(item.icon); err != nil {
			t.Fatalf("nav %s icon: %v", item.filter, err)
		}
		if err := expect.Locator(nav.Locator(".nav-label")).ToHaveText(item.label); err != nil {
			t.Fatalf("nav %s label: %v", item.filter, err)
		}
	}
	for _, gone := range []string{`.nav-filter[data-filter="recent"]`, "#recent-strip", ".recent-link", ".recent-links"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after Recent removal: %v", gone, err)
		}
	}
	if err := expect.Locator(sidebar.Locator(".nav-filter")).ToHaveCount(2); err != nil {
		t.Fatalf("rail nav filter count without Recent: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-all")).ToHaveText("3"); err != nil {
		t.Fatalf("nav #count-all: %v", err)
	}
	homeCard := sidebar.Locator("#home-card")
	if err := expect.Locator(homeCard).ToBeVisible(); err != nil {
		t.Fatalf("#home-card in the sidebar: %v", err)
	}
	if err := expect.Locator(homeCard).ToHaveAttribute("aria-label", "Home lab summary"); err != nil {
		t.Fatalf("#home-card aria-label: %v", err)
	}
	if err := expect.Locator(homeCard.Locator(".home-head h3")).ToHaveText("Home lab"); err != nil {
		t.Fatalf(".home-head h3: %v", err)
	}
	if err := expect.Locator(homeCard.Locator(".home-live")).ToContainText("Live"); err != nil {
		t.Fatalf(".home-live: %v", err)
	}

	tiles := page.Locator("a.btn")
	if err := expect.Locator(tiles).ToHaveCount(3); err != nil {
		t.Fatal(err)
	}

	// A seeded dashboard hides the intro, keeps the filter, and has neither
	// top-right status chips nor the removed Edit/density/Add controls.
	if err := expect.Locator(page.Locator("#empty-state")).ToHaveCount(0); err != nil {
		t.Fatalf("#empty-state on a seeded dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-filter")).ToBeVisible(); err != nil {
		t.Fatalf("#service-filter on a seeded dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#filter-empty")).ToBeHidden(); err != nil {
		t.Fatalf("#filter-empty on a seeded dashboard: %v", err)
	}
	for _, gone := range []string{
		"#online-summary",
		"#online-count",
		"#filter-status",
		".topline-meta",
		"#edit-toggle",
		"#density-toggle",
		".density-label",
		"#add-service",
		".add-tile",
		".tile-actions",
		".tile-open",
	} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after the context-menu redesign: %v", gone, err)
		}
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible tile handles before reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("#context-menu")).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu before right-click: %v", err)
	}
	// The floating Done button exists in the markup but stays hidden outside
	// reorder mode, and the menu reorder item keeps its constant label.
	reorderDone := page.Locator("#reorder-done")
	if err := expect.Locator(reorderDone).ToHaveCount(1); err != nil {
		t.Fatalf("#reorder-done count on the dashboard: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done outside reorder mode: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveText("Done"); err != nil {
		t.Fatalf("#reorder-done text: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveAttribute("aria-label", "Done reordering"); err != nil {
		t.Fatalf("#reorder-done aria-label: %v", err)
	}
	if err := expect.Locator(page.Locator(`#context-menu [data-context-action="reorder"]`)).ToHaveText("Reorder tiles"); err != nil {
		t.Fatalf("context menu reorder label in normal view: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile-badge`)).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge on the dashboard: %v", err)
	}

	for i, want := range []struct{ href, name, route string }{
		{"http://10.28.95.1", "Router Admin", "External link"},
		{"/filebrowser", "File Browser", "/filebrowser"},
		{"/ascii/", "ASCII Studio", "/ascii/"},
	} {
		tile := tiles.Nth(i)
		if err := expect.Locator(tile).ToHaveAttribute("href", want.href); err != nil {
			t.Fatalf("tile %d href: %v", i, err)
		}
		if err := expect.Locator(tile).ToContainText(want.name); err != nil {
			t.Fatalf("tile %d text: %v", i, err)
		}
		if err := expect.Locator(tile).ToHaveAttribute("class", "btn"); err != nil {
			t.Fatalf("plain tile %d class: %v", i, err)
		}

		// Each editorial card renders fallback art and both overlay bars
		// outside the anchor, with the route label visible and no Open CTA.
		wrap := page.Locator(".tile").Nth(i)
		if err := expect.Locator(wrap.Locator(".tile-art")).ToHaveCount(1); err != nil {
			t.Fatalf("tile %d .tile-art: %v", i, err)
		}
		if err := expect.Locator(wrap.Locator(".tile-art i")).ToHaveCount(1); err != nil {
			t.Fatalf("tile %d .tile-art watermark: %v", i, err)
		}
		if err := expect.Locator(wrap.Locator(".tile-cover")).ToHaveCount(0); err != nil {
			t.Fatalf("tile %d .tile-cover: %v", i, err)
		}
		if err := expect.Locator(wrap.Locator(".tile-top .tile-health")).ToHaveCount(1); err != nil {
			t.Fatalf("tile %d health pill: %v", i, err)
		}
		star := wrap.Locator(".tile-top .tile-status .tile-favorite")
		if err := expect.Locator(star).ToHaveCount(1); err != nil {
			t.Fatalf("tile %d favourite star: %v", i, err)
		}
		if err := expect.Locator(star).ToBeVisible(); err != nil {
			t.Fatalf("tile %d favourite star visibility: %v", i, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("data-action", "favorite"); err != nil {
			t.Fatalf("tile %d favourite star data-action: %v", i, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("aria-pressed", "false"); err != nil {
			t.Fatalf("tile %d favourite star initial aria-pressed: %v", i, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("aria-label", "Add "+want.name+" to favourites"); err != nil {
			t.Fatalf("tile %d favourite star aria-label: %v", i, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("title", "Add to favourites"); err != nil {
			t.Fatalf("tile %d favourite star title: %v", i, err)
		}
		if err := expect.Locator(wrap.Locator(".tile-badge")).ToHaveCount(0); err != nil {
			t.Fatalf("tile %d .tile-badge: %v", i, err)
		}
		if err := expect.Locator(wrap.Locator(".tile-bottom .tile-route span")).ToHaveText(want.route); err != nil {
			t.Fatalf("tile %d route label: %v", i, err)
		}
		checkedText, err := wrap.Locator(".tile-bottom .tile-checked-text").TextContent()
		if err != nil {
			t.Fatalf("tile %d checked text: %v", i, err)
		}
		if text := strings.TrimSpace(checkedText); text != "Checking…" && text != "Checked just now" {
			t.Fatalf("tile %d checked text = %q, want Checking… or Checked just now", i, text)
		}
		if err := expect.Locator(wrap.Locator(".tile-bottom .tile-open")).ToHaveCount(0); err != nil {
			t.Fatalf("tile %d .tile-open after Open CTA removal: %v", i, err)
		}
	}

	// Every tile places its top and bottom overlays directly under .tile,
	// outside a.btn, and keeps exactly one .icon (inside .tile-title).
	overlays, err := page.Evaluate(`() => Array.from(document.querySelectorAll(".tile")).every(function (tile) {
		var top = tile.querySelector(".tile-top");
		var bottom = tile.querySelector(".tile-bottom");
		var anchor = tile.querySelector("a.btn");
		return !!top && !!bottom && !!anchor &&
			top.parentElement === tile && bottom.parentElement === tile &&
			!anchor.contains(top) && !anchor.contains(bottom) &&
			anchor.querySelectorAll(".tile-top, .tile-bottom, .tile-category, .tile-favorite, .tile-health, .tile-badge").length === 0 &&
			anchor.querySelectorAll(".icon").length === 1;
	})`)
	if err != nil {
		t.Fatalf("inspect the tile overlay structure: %v", err)
	}
	if ok, _ := overlays.(bool); !ok {
		t.Fatalf("tile overlays are not all outside a.btn: %v", overlays)
	}
	for _, gone := range []string{".tile-copy", "#copy-status", ".tile-host", ".tile-badge"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after the editorial redesign: %v", gone, err)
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

// TestContextMenusAndReorderMode covers the right-click context menus:
// dashboard add/reorder actions, tile edit/remove actions, editor entry points,
// category prefill, and entering/exiting reorder mode via menu and Escape.
func TestContextMenusAndReorderMode(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorwardWithSeed(t, []seedService{
		{Name: "Media Server", URL: "/media/", Icon: "fa-solid fa-film", Category: "Media"},
		{
			Name:     "File Browser",
			URL:      "/filebrowser",
			Icon:     "fa-solid fa-folder",
			Favorite: true,
			Proxy:    "/filebrowser",
			Target:   fb.URL(),
		},
		{
			Name:   "ASCII Studio",
			URL:    "/ascii/",
			Icon:   "fa-solid fa-font",
			Proxy:  "/ascii",
			Target: ascii.URL(),
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// Edit, density, Add tile, tile actions and the toolbar chips are gone;
	// the header keeps only the clock and theme toggle.
	for _, gone := range []string{
		"#edit-toggle",
		"#density-toggle",
		".density-label",
		"#add-service",
		".add-tile",
		".tile-actions",
		"#online-summary",
		"#online-count",
		"#filter-status",
		".topline-meta",
	} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after the context-menu redesign: %v", gone, err)
		}
	}
	meta := page.Locator("#dashboard-header .header-meta")
	if err := expect.Locator(meta.Locator("#clock")).ToHaveCount(1); err != nil {
		t.Fatalf("header #clock: %v", err)
	}
	if err := expect.Locator(meta.Locator("#theme-toggle")).ToBeVisible(); err != nil {
		t.Fatalf("header #theme-toggle: %v", err)
	}
	if err := expect.Locator(meta.Locator("button")).ToHaveCount(1); err != nil {
		t.Fatalf("header buttons without Edit/density: %v", err)
	}

	menu := page.Locator("#context-menu")
	addItem := menu.Locator(`[data-context-action="add"]`)
	reorderItem := menu.Locator(`[data-context-action="reorder"]`)
	editItem := menu.Locator(`[data-context-action="edit"]`)
	removeItem := menu.Locator(`[data-context-action="remove"]`)
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu before right-click: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles before reorder mode: %v", err)
	}
	if err := expect.Locator(menu).ToHaveAttribute("role", "menu"); err != nil {
		t.Fatalf("#context-menu role: %v", err)
	}

	// Right-click empty main space opens the dashboard menu with Add/Reorder.
	rightClickEmptyMain(t, page)
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu on empty main space: %v", err)
	}
	if err := expect.Locator(menu).ToHaveAttribute("aria-label", "Dashboard actions"); err != nil {
		t.Fatalf("dashboard menu aria-label: %v", err)
	}
	if err := expect.Locator(addItem).ToBeVisible(); err != nil {
		t.Fatalf("Add new tile in the dashboard menu: %v", err)
	}
	if err := expect.Locator(addItem).ToHaveText("Add new tile"); err != nil {
		t.Fatalf("Add new tile text: %v", err)
	}
	if err := expect.Locator(addItem).ToHaveAttribute("role", "menuitem"); err != nil {
		t.Fatalf("Add new tile role: %v", err)
	}
	if err := expect.Locator(reorderItem).ToBeVisible(); err != nil {
		t.Fatalf("Reorder tiles in the dashboard menu: %v", err)
	}
	if err := expect.Locator(reorderItem).ToHaveText("Reorder tiles"); err != nil {
		t.Fatalf("Reorder tiles text: %v", err)
	}
	if err := expect.Locator(editItem).ToBeHidden(); err != nil {
		t.Fatalf("Edit tile in the dashboard menu: %v", err)
	}
	if err := expect.Locator(removeItem).ToBeHidden(); err != nil {
		t.Fatalf("Remove tile in the dashboard menu: %v", err)
	}
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to close the dashboard menu: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after Escape: %v", err)
	}

	// Focus restoration on Escape: dispatch the contextmenu event on main while
	// #theme-toggle keeps focus, so the menu records it as the return target.
	if err := page.Locator("#theme-toggle").Focus(); err != nil {
		t.Fatalf("focus #theme-toggle before the menu: %v", err)
	}
	preventedValue, err := page.Evaluate(`() => {
		const main = document.getElementById("dashboard-main");
		const event = new MouseEvent("contextmenu", {
			bubbles: true,
			cancelable: true,
			clientX: 320,
			clientY: 260
		});
		main.dispatchEvent(event);
		return event.defaultPrevented;
	}`)
	if err != nil {
		t.Fatalf("dispatch contextmenu on empty main: %v", err)
	}
	if prevented, _ := preventedValue.(bool); !prevented {
		t.Fatalf("empty-space contextmenu defaultPrevented = %v, want true", preventedValue)
	}
	waitFor(t, "#context-menu after dispatched contextmenu", func() bool {
		visible, err := page.Locator("#context-menu").IsVisible()
		return err == nil && visible
	})
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to close the dispatched dashboard menu: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after dispatched menu Escape: %v", err)
	}
	if err := expect.Locator(page.Locator("#theme-toggle")).ToBeFocused(); err != nil {
		t.Fatalf("focus restored to #theme-toggle after menu Escape: %v", err)
	}

	// An outside click closes the menu too.
	rightClickEmptyMain(t, page)
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu before outside click: %v", err)
	}
	if err := expect.Locator(menu).ToHaveAttribute("aria-label", "Dashboard actions"); err != nil {
		t.Fatalf("dashboard menu aria-label after reopen: %v", err)
	}
	if err := page.Locator("#dashboard-footer .footer-note").Click(); err != nil {
		t.Fatalf("outside click while the menu is open: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after outside click: %v", err)
	}

	// Right-click a tile's text/anchor area shows the tile menu and does not
	// navigate; right-clicking the star pill opens the same tile menu.
	mediaTile := page.Locator(`.tile[data-name="Media Server"]`)
	if err := mediaTile.Locator(".name").Click(playwright.LocatorClickOptions{Button: playwright.MouseButtonRight}); err != nil {
		t.Fatalf("right-click Media Server name: %v", err)
	}
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu on a tile: %v", err)
	}
	if err := expect.Locator(menu).ToHaveAttribute("aria-label", "Tile actions"); err != nil {
		t.Fatalf("tile menu aria-label: %v", err)
	}
	if err := expect.Locator(editItem).ToBeVisible(); err != nil {
		t.Fatalf("Edit tile in the tile menu: %v", err)
	}
	if err := expect.Locator(editItem).ToHaveText("Edit tile"); err != nil {
		t.Fatalf("Edit tile text: %v", err)
	}
	if err := expect.Locator(editItem).ToHaveAttribute("role", "menuitem"); err != nil {
		t.Fatalf("Edit tile role: %v", err)
	}
	if err := expect.Locator(removeItem).ToBeVisible(); err != nil {
		t.Fatalf("Remove tile in the tile menu: %v", err)
	}
	if err := expect.Locator(removeItem).ToHaveText("Remove tile"); err != nil {
		t.Fatalf("Remove tile text: %v", err)
	}
	if err := expect.Locator(removeItem).ToContainClass("context-menu-item-danger"); err != nil {
		t.Fatalf("Remove tile danger class: %v", err)
	}
	if err := expect.Locator(addItem).ToBeHidden(); err != nil {
		t.Fatalf("Add new tile in the tile menu: %v", err)
	}
	if err := expect.Locator(reorderItem).ToBeHidden(); err != nil {
		t.Fatalf("Reorder tiles in the tile menu: %v", err)
	}
	if err := expect.Page(page).ToHaveURL(srv.base + "/"); err != nil {
		t.Fatalf("right-click navigated the tile: %v", err)
	}
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to close the tile menu: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after tile-menu Escape: %v", err)
	}

	if err := mediaTile.Locator(".tile-favorite").Click(playwright.LocatorClickOptions{Button: playwright.MouseButtonRight}); err != nil {
		t.Fatalf("right-click Media Server star: %v", err)
	}
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu on the star pill: %v", err)
	}
	if err := expect.Locator(menu).ToHaveAttribute("aria-label", "Tile actions"); err != nil {
		t.Fatalf("star menu aria-label: %v", err)
	}
	if err := expect.Locator(editItem).ToBeVisible(); err != nil {
		t.Fatalf("Edit tile from the star menu: %v", err)
	}
	if err := expect.Locator(removeItem).ToBeVisible(); err != nil {
		t.Fatalf("Remove tile from the star menu: %v", err)
	}
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to close the star menu: %v", err)
	}

	// Edit tile opens the editor; Cancel closes it.
	rightClickTile(t, page, mediaTile)
	clickContextAction(t, page, "edit")
	editor := page.Locator("#service-editor")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor from Edit tile: %v", err)
	}
	if err := expect.Locator(page.Locator("#editor-title")).ToHaveText("Edit service"); err != nil {
		t.Fatalf("#editor-title from Edit tile: %v", err)
	}
	waitFor(t, "the Media Server editor to load its current values", func() bool {
		enabled, err := page.Locator("#service-save").IsEnabled()
		return err == nil && enabled
	})
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel the Edit tile editor: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancelling Edit tile: %v", err)
	}

	// Remove tile opens the confirm dialog; Cancel keeps the tile.
	rightClickTile(t, page, mediaTile)
	clickContextAction(t, page, "remove")
	confirm := page.Locator("#confirm-dialog")
	if err := expect.Locator(confirm).ToBeVisible(); err != nil {
		t.Fatalf("#confirm-dialog from Remove tile: %v", err)
	}
	if err := expect.Locator(page.Locator("#confirm-message")).ToContainText("Media Server"); err != nil {
		t.Fatalf("#confirm-message from Remove tile: %v", err)
	}
	if err := page.Locator("#confirm-cancel").Click(); err != nil {
		t.Fatalf("cancel the Remove tile dialog: %v", err)
	}
	if err := expect.Locator(confirm).ToBeHidden(); err != nil {
		t.Fatalf("#confirm-dialog after cancelling Remove tile: %v", err)
	}
	if err := expect.Locator(mediaTile).ToHaveCount(1); err != nil {
		t.Fatalf("Media Server after cancelling Remove tile: %v", err)
	}
	if err := expect.Locator(mediaTile).ToBeVisible(); err != nil {
		t.Fatalf("Media Server visibility after cancelling Remove tile: %v", err)
	}

	// Add new tile is empty from All, prefilled from a category tab and empty
	// again from Favourites.
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "add")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor from Add new tile in All: %v", err)
	}
	categoryValue, err := page.Locator("#service-category").InputValue()
	if err != nil {
		t.Fatalf("read #service-category from All: %v", err)
	}
	if categoryValue != "" {
		t.Fatalf("#service-category from All = %q, want empty", categoryValue)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel Add new tile from All: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancelling Add from All: %v", err)
	}

	if err := page.Locator(`.nav-category[data-category="Media"]`).Click(); err != nil {
		t.Fatalf("click the Media category: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile:not([hidden])")).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles in Media category: %v", err)
	}
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "add")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor from Add new tile in Media: %v", err)
	}
	categoryValue, err = page.Locator("#service-category").InputValue()
	if err != nil {
		t.Fatalf("read #service-category from Media: %v", err)
	}
	if categoryValue != "Media" {
		t.Fatalf("#service-category from Media = %q, want Media", categoryValue)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel Add new tile from Media: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancelling Add from Media: %v", err)
	}

	if err := page.Locator(`.nav-filter[data-filter="favorite"]`).Click(); err != nil {
		t.Fatalf("click Favourites: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile:not([hidden])")).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles in Favourites: %v", err)
	}
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "add")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor from Add new tile in Favourites: %v", err)
	}
	categoryValue, err = page.Locator("#service-category").InputValue()
	if err != nil {
		t.Fatalf("read #service-category from Favourites: %v", err)
	}
	if categoryValue != "" {
		t.Fatalf("#service-category from Favourites = %q, want empty", categoryValue)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel Add new tile from Favourites: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancelling Add from Favourites: %v", err)
	}
	if err := page.Locator(`.nav-filter[data-filter="all"]`).Click(); err != nil {
		t.Fatalf("return to All services: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile:not([hidden])")).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles after returning to All: %v", err)
	}

	// Reorder mode: menu entry, body class, handles, hidden top pills, status
	// hint, first-handle focus, the floating Done button and Escape priority.
	topPills := mediaTile.Locator(".tile-top")
	star := mediaTile.Locator(".tile-top .tile-status .tile-favorite")
	bottomBar := mediaTile.Locator(".tile-bottom")
	reorderStatus := page.Locator("#reorder-status")
	reorderDone := page.Locator("#reorder-done")
	if err := expect.Locator(topPills).ToBeVisible(); err != nil {
		t.Fatalf(".tile-top before reorder mode: %v", err)
	}
	if err := expect.Locator(star).ToBeVisible(); err != nil {
		t.Fatalf(".tile-favorite before reorder mode: %v", err)
	}
	if err := expect.Locator(reorderStatus).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-status before reorder mode: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done before reorder mode: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveText("Done"); err != nil {
		t.Fatalf("#reorder-done text: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveAttribute("aria-label", "Done reordering"); err != nil {
		t.Fatalf("#reorder-done aria-label: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveAttribute("type", "button"); err != nil {
		t.Fatalf("#reorder-done type: %v", err)
	}

	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "reorder")
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after choosing Reorder tiles: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after Reorder tiles: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done in reorder mode: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeEnabled(); err != nil {
		t.Fatalf("#reorder-done disabled in idle reorder mode: %v", err)
	}
	geometryValue, err := page.Evaluate(`() => {
		const done = document.getElementById("reorder-done");
		const footer = document.getElementById("dashboard-footer");
		if (!done || !footer) return null;
		const rect = done.getBoundingClientRect();
		const footerRect = footer.getBoundingClientRect();
		const style = getComputedStyle(done);
		return {
			position: style.position,
			rightGap: window.innerWidth - rect.right,
			bottomGap: window.innerHeight - rect.bottom,
			innerWidth: window.innerWidth,
			innerHeight: window.innerHeight,
			doneLeft: rect.left,
			doneTop: rect.top,
			doneRight: rect.right,
			doneBottom: rect.bottom,
			footerTop: footerRect.top,
			footerVisible: footerRect.width > 0 && footerRect.height > 0
		};
	}`)
	if err != nil {
		t.Fatalf("read #reorder-done geometry: %v", err)
	}
	var doneGeometry struct {
		Position      string  `json:"position"`
		RightGap      float64 `json:"rightGap"`
		BottomGap     float64 `json:"bottomGap"`
		InnerWidth    float64 `json:"innerWidth"`
		InnerHeight   float64 `json:"innerHeight"`
		DoneLeft      float64 `json:"doneLeft"`
		DoneTop       float64 `json:"doneTop"`
		DoneRight     float64 `json:"doneRight"`
		DoneBottom    float64 `json:"doneBottom"`
		FooterTop     float64 `json:"footerTop"`
		FooterVisible bool    `json:"footerVisible"`
	}
	decodePageJSON(t, geometryValue, &doneGeometry)
	if doneGeometry.Position != "fixed" {
		t.Fatalf("#reorder-done position = %q, want fixed", doneGeometry.Position)
	}
	if math.Abs(doneGeometry.RightGap-30) > 2 {
		t.Fatalf("#reorder-done right gap = %g, want 30px within 2px", doneGeometry.RightGap)
	}
	if math.Abs(doneGeometry.BottomGap-56) > 2 {
		t.Fatalf("#reorder-done bottom gap = %g, want 56px within 2px", doneGeometry.BottomGap)
	}
	if !doneGeometry.FooterVisible {
		t.Fatal("footer has no rendered box during reorder mode")
	}
	if doneGeometry.DoneBottom > doneGeometry.FooterTop+0.5 {
		t.Fatalf("#reorder-done bottom = %g overlaps footer top = %g", doneGeometry.DoneBottom, doneGeometry.FooterTop)
	}
	if doneGeometry.DoneLeft < 0 || doneGeometry.DoneTop < 0 || doneGeometry.DoneRight > doneGeometry.InnerWidth+0.5 || doneGeometry.DoneBottom > doneGeometry.InnerHeight+0.5 {
		t.Fatalf("#reorder-done outside viewport: %+v", doneGeometry)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in reorder mode: %v", err)
	}
	waitFor(t, "the first visible .tile-handle to receive focus in reorder mode", func() bool {
		value, err := page.Evaluate(`() => {
			const active = document.activeElement;
			const grid = document.getElementById("service-grid");
			const first = document.querySelector(".tile-handle");
			if (!active || !grid || !first) return false;
			const style = getComputedStyle(active);
			return active === first &&
				active.matches(".tile-handle") &&
				grid.contains(active) &&
				active.getBoundingClientRect().width > 0 &&
				style.visibility !== "hidden" &&
				style.display !== "none";
		}`)
		focused, _ := value.(bool)
		return err == nil && focused
	})
	if err := expect.Locator(page.Locator(".tile-handle").First()).ToBeFocused(); err != nil {
		t.Fatalf("first handle focus in reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle").First()).ToHaveAttribute("aria-describedby", "reorder-hint"); err != nil {
		t.Fatalf("handle aria-describedby: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-hint")).ToHaveCount(1); err != nil {
		t.Fatalf("#reorder-hint count: %v", err)
	}
	if err := expect.Locator(reorderStatus).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-status in reorder mode: %v", err)
	}
	if err := expect.Locator(reorderStatus).ToHaveText("Drag a tile handle to reorder, or focus a handle and use the arrow keys."); err != nil {
		t.Fatalf("#reorder-status text in reorder mode: %v", err)
	}
	if err := expect.Locator(topPills).ToBeHidden(); err != nil {
		t.Fatalf(".tile-top in reorder mode: %v", err)
	}
	if err := expect.Locator(star).ToBeHidden(); err != nil {
		t.Fatalf(".tile-favorite in reorder mode: %v", err)
	}
	if err := expect.Locator(bottomBar).ToBeVisible(); err != nil {
		t.Fatalf(".tile-bottom in reorder mode: %v", err)
	}
	topVisibility, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="Media Server"] .tile-top')).visibility`)
	if err != nil {
		t.Fatalf("read .tile-top visibility in reorder mode: %v", err)
	}
	if topVisibility != "hidden" {
		t.Fatalf(".tile-top visibility in reorder mode = %v, want hidden", topVisibility)
	}

	// In reorder mode the empty-space menu shows only Add new tile: Reorder
	// tiles stays hidden with its constant label and no item reads Done
	// reordering. The first Escape closes only the menu; Done and reorder mode
	// remain, and the next Escape exits reorder mode and hides Done.
	rightClickEmptyMain(t, page)
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu on empty space in reorder mode: %v", err)
	}
	if err := expect.Locator(addItem).ToBeVisible(); err != nil {
		t.Fatalf("Add new tile while in reorder mode: %v", err)
	}
	if err := expect.Locator(addItem).ToHaveText("Add new tile"); err != nil {
		t.Fatalf("Add new tile text while in reorder mode: %v", err)
	}
	if err := expect.Locator(reorderItem).ToBeHidden(); err != nil {
		t.Fatalf("Reorder tiles while in reorder mode: %v", err)
	}
	if err := expect.Locator(reorderItem).ToHaveText("Reorder tiles"); err != nil {
		t.Fatalf("Reorder tiles constant label in reorder mode: %v", err)
	}
	if err := expect.Locator(editItem).ToBeHidden(); err != nil {
		t.Fatalf("Edit tile while in reorder mode: %v", err)
	}
	if err := expect.Locator(removeItem).ToBeHidden(); err != nil {
		t.Fatalf("Remove tile while in reorder mode: %v", err)
	}
	menuTextValue, err := menu.Evaluate(`(el) => el.textContent.replace(/\s+/g, " ").trim()`, nil)
	if err != nil {
		t.Fatalf("read #context-menu text in reorder mode: %v", err)
	}
	if menuText, _ := menuTextValue.(string); strings.Contains(menuText, "Done reordering") {
		t.Fatalf("#context-menu still has a Done reordering label: %q", menuText)
	}
	if err := expect.Locator(reorderDone).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done while the menu is open in reorder mode: %v", err)
	}
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to close the menu in reorder mode: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after Escape in reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after closing only the menu: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(3); err != nil {
		t.Fatalf("handles after closing only the menu: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done after closing only the menu: %v", err)
	}
	// Park focus on Done so the Escape exit takes the same focus handoff path as
	// the Done click: focus moves to the first tile anchor instead of stranding.
	if err := reorderDone.Focus(); err != nil {
		t.Fatalf("focus #reorder-done before Escape exit: %v", err)
	}
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to exit reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after Escape: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("handles after Escape exit: %v", err)
	}
	if err := expect.Locator(topPills).ToBeVisible(); err != nil {
		t.Fatalf(".tile-top after Escape exit: %v", err)
	}
	if err := expect.Locator(star).ToBeVisible(); err != nil {
		t.Fatalf(".tile-favorite after Escape exit: %v", err)
	}
	if err := expect.Locator(reorderStatus).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-status after Escape exit: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done after Escape exit: %v", err)
	}
	waitFor(t, "focus to move to the first tile anchor after Escape", func() bool {
		value, err := page.Evaluate(`() => {
			const anchor = document.querySelector("#service-grid .tile a.btn");
			const active = document.activeElement;
			return Boolean(anchor && active && active === anchor && active.matches("#service-grid .tile a.btn"));
		}`)
		focused, _ := value.(bool)
		return err == nil && focused
	})
	if err := expect.Locator(page.Locator("#service-grid .tile a.btn").First()).ToBeFocused(); err != nil {
		t.Fatalf("first tile anchor focus after Escape: %v", err)
	}

	// Enter again and leave through the floating Done button. Clicking Done
	// exits reorder mode, hides the button and handles, restores the top pills,
	// clears the status hint and moves focus to the first tile anchor.
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "reorder")
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode on re-entry: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(3); err != nil {
		t.Fatalf("handles on re-entry: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done on re-entry: %v", err)
	}
	if err := reorderDone.Click(); err != nil {
		t.Fatalf("click #reorder-done: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after Done: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("handles after Done: %v", err)
	}
	if err := expect.Locator(topPills).ToBeVisible(); err != nil {
		t.Fatalf(".tile-top after Done: %v", err)
	}
	if err := expect.Locator(star).ToBeVisible(); err != nil {
		t.Fatalf(".tile-favorite after Done: %v", err)
	}
	if err := expect.Locator(bottomBar).ToBeVisible(); err != nil {
		t.Fatalf(".tile-bottom after Done: %v", err)
	}
	if err := expect.Locator(reorderStatus).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-status after Done: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done after Done: %v", err)
	}
	waitFor(t, "focus to move to the first tile anchor after Done", func() bool {
		value, err := page.Evaluate(`() => {
			const anchor = document.querySelector("#service-grid .tile a.btn");
			const active = document.activeElement;
			return Boolean(anchor && active && active === anchor && active.matches("#service-grid .tile a.btn"));
		}`)
		focused, _ := value.(bool)
		return err == nil && focused
	})
	if err := expect.Locator(page.Locator("#service-grid .tile a.btn").First()).ToBeFocused(); err != nil {
		t.Fatalf("first tile anchor focus after Done: %v", err)
	}

	// Phones keep the single-column 2:1 card geometry (358x179).
	if err := page.SetViewportSize(390, 600); err != nil {
		t.Fatalf("set a 390x600 viewport: %v", err)
	}
	assertPhoneCardGeometry(t, page, "14px")

	// A touch phone shows Done 44px high inside the viewport at the bottom-right
	// above the footer with no horizontal overflow.
	touchPage := newTouchPage(t, srv.base)
	if _, err := touchPage.Goto("/"); err != nil {
		t.Fatalf("goto / in the touch context: %v", err)
	}
	enterReorderMode(t, touchPage)
	touchDone := touchPage.Locator("#reorder-done")
	if err := expect.Locator(touchDone).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done in touch reorder mode: %v", err)
	}
	if err := expect.Locator(touchDone).ToHaveText("Done"); err != nil {
		t.Fatalf("#reorder-done text in touch reorder mode: %v", err)
	}
	if err := expect.Locator(touchDone).ToHaveAttribute("aria-label", "Done reordering"); err != nil {
		t.Fatalf("#reorder-done aria-label in touch reorder mode: %v", err)
	}
	touchValue, err := touchPage.Evaluate(`() => {
		const done = document.getElementById("reorder-done");
		const footer = document.getElementById("dashboard-footer");
		if (!done || !footer) return null;
		const rect = done.getBoundingClientRect();
		const footerRect = footer.getBoundingClientRect();
		const style = getComputedStyle(done);
		return {
			position: style.position,
			height: style.height,
			visibility: style.visibility,
			hidden: done.hidden,
			coarse: matchMedia("(pointer: coarse)").matches,
			rightGap: window.innerWidth - rect.right,
			left: rect.left,
			top: rect.top,
			right: rect.right,
			bottom: rect.bottom,
			width: rect.width,
			rectHeight: rect.height,
			footerTop: footerRect.top,
			footerVisible: footerRect.width > 0 && footerRect.height > 0,
			innerWidth: window.innerWidth,
			innerHeight: window.innerHeight,
			docWidth: document.documentElement.scrollWidth
		};
	}`)
	if err != nil {
		t.Fatalf("read touch #reorder-done metrics: %v", err)
	}
	var touchDoneMetrics struct {
		Position      string  `json:"position"`
		Height        string  `json:"height"`
		Visibility    string  `json:"visibility"`
		Hidden        bool    `json:"hidden"`
		Coarse        bool    `json:"coarse"`
		RightGap      float64 `json:"rightGap"`
		Left          float64 `json:"left"`
		Top           float64 `json:"top"`
		Right         float64 `json:"right"`
		Bottom        float64 `json:"bottom"`
		Width         float64 `json:"width"`
		RectHeight    float64 `json:"rectHeight"`
		FooterTop     float64 `json:"footerTop"`
		FooterVisible bool    `json:"footerVisible"`
		InnerWidth    float64 `json:"innerWidth"`
		InnerHeight   float64 `json:"innerHeight"`
		DocWidth      float64 `json:"docWidth"`
	}
	decodePageJSON(t, touchValue, &touchDoneMetrics)
	if !touchDoneMetrics.Coarse {
		t.Fatal("touch context did not match (pointer: coarse)")
	}
	if touchDoneMetrics.Hidden || touchDoneMetrics.Visibility == "hidden" {
		t.Fatalf("touch #reorder-done hidden=%v visibility=%q in reorder mode", touchDoneMetrics.Hidden, touchDoneMetrics.Visibility)
	}
	if touchDoneMetrics.Position != "fixed" {
		t.Fatalf("touch #reorder-done position = %q, want fixed", touchDoneMetrics.Position)
	}
	if touchDoneMetrics.Height != "44px" || math.Abs(touchDoneMetrics.RectHeight-44) > 0.5 {
		t.Fatalf("touch #reorder-done heights = %q/%g, want 44px/44", touchDoneMetrics.Height, touchDoneMetrics.RectHeight)
	}
	if math.Abs(touchDoneMetrics.RightGap-16) > 2 {
		t.Fatalf("touch #reorder-done right gap = %g, want 16px within 2px", touchDoneMetrics.RightGap)
	}
	if !touchDoneMetrics.FooterVisible {
		t.Fatal("touch footer has no rendered box during reorder mode")
	}
	if touchDoneMetrics.Bottom > touchDoneMetrics.FooterTop+0.5 {
		t.Fatalf("touch #reorder-done bottom = %g overlaps footer top = %g", touchDoneMetrics.Bottom, touchDoneMetrics.FooterTop)
	}
	if touchDoneMetrics.Left < 0 || touchDoneMetrics.Top < 0 || touchDoneMetrics.Right > touchDoneMetrics.InnerWidth+0.5 || touchDoneMetrics.Bottom > touchDoneMetrics.InnerHeight+0.5 {
		t.Fatalf("touch #reorder-done outside viewport: %+v", touchDoneMetrics)
	}
	if touchDoneMetrics.Left <= touchDoneMetrics.InnerWidth/2 {
		t.Fatalf("touch #reorder-done left = %g, want it at the bottom-right (viewport width %g)", touchDoneMetrics.Left, touchDoneMetrics.InnerWidth)
	}
	if touchDoneMetrics.DocWidth > touchDoneMetrics.InnerWidth+1 {
		t.Fatalf("touch reorder-mode horizontal overflow: %g > %g", touchDoneMetrics.DocWidth, touchDoneMetrics.InnerWidth)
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

		// New editorial elements all share the local solid face: the tile icon
		// tile, the plain card's watermark, the header brand mark, the rail
		// icons and the bottom meta link icon.
		const sampleSelectors = [
			'.tile[data-name="Router Admin"] a.btn i.icon',
			'.tile[data-name="Router Admin"] .tile-art i',
			'.brand-mark i.brand-icon',
			'.nav-filter[data-filter="all"] .nav-ico i',
			'.nav-filter[data-filter="favorite"] .nav-ico i',
			'.tile[data-name="Router Admin"] .tile-route .tile-meta-icon'
		];
		const samples = sampleSelectors.map(function (selector) {
			const node = document.querySelector(selector);
			if (!node) {
				return { selector: selector, error: "missing element" };
			}
			const style = getComputedStyle(node);
			return {
				selector: selector,
				content: getComputedStyle(node, "::before").content,
				fontFamily: style.fontFamily
			};
		});

		const resources = performance.getEntriesByType("resource").map((entry) => entry.name);
		return {
			content: content,
			fontFamily: fontFamily,
			solidFaces: solid.length,
			brandFaces: brands.length,
			samples: samples,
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

	var samples []struct {
		Selector   string `json:"selector"`
		Content    string `json:"content"`
		FontFamily string `json:"fontFamily"`
		Error      string `json:"error"`
	}
	decodePageJSON(t, result["samples"], &samples)
	if len(samples) != 6 {
		t.Fatalf("icon samples = %d, want 6 editorial samples after Recent removal", len(samples))
	}
	for _, sample := range samples {
		if sample.Error != "" {
			t.Fatalf("icon sample %s: %s", sample.Selector, sample.Error)
		}
		switch sample.Content {
		case "", "none", "normal":
			t.Fatalf("%s ::before content = %q, want a local glyph rule", sample.Selector, sample.Content)
		}
		if !strings.Contains(sample.FontFamily, "Font Awesome 6 Free") {
			t.Fatalf("%s font-family = %q, want Font Awesome 6 Free", sample.Selector, sample.FontFamily)
		}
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
// renders the intro, hides the rail/tools, and opens Add new tile from the
// right-click context menu.
func TestEmptyDashboardIntro(t *testing.T) {
	srv := startDoorwardWithSeed(t, []seedService{})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// An empty dashboard has no rail to browse: the sidebar and hamburger stay
	// hidden, the footer remains, and the tools block is absent.
	if err := expect.Locator(page.Locator("#dashboard-sidebar")).ToBeHidden(); err != nil {
		t.Fatalf("#dashboard-sidebar on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-card")).ToBeHidden(); err != nil {
		t.Fatalf("#home-card on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator(".rail-foot")).ToBeHidden(); err != nil {
		t.Fatalf(".rail-foot on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-tools")).ToHaveCount(0); err != nil {
		t.Fatalf(".dashboard-tools on an empty dashboard: %v", err)
	}
	// The header keeps the brand mark while the tools block is absent and the
	// controls are only clock + theme.
	if err := expect.Locator(page.Locator(".brand-mark")).ToBeVisible(); err != nil {
		t.Fatalf(".brand-mark on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator(".dashboard-subtitle")).ToHaveText("Home lab"); err != nil {
		t.Fatalf(".dashboard-subtitle on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#nav-toggle")).ToBeHidden(); err != nil {
		t.Fatalf("#nav-toggle on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-footer")).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-footer on an empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#dashboard-header .header-meta button")).ToHaveCount(1); err != nil {
		t.Fatalf("header controls on an empty dashboard: %v", err)
	}
	for _, gone := range []string{
		"#recent-strip",
		".recent-strip",
		".recent-link",
		".recent-links",
		`#sidebar-nav .nav-filter[data-filter="recent"]`,
		"#edit-toggle",
		"#density-toggle",
		".density-label",
		"#add-service",
		".add-tile",
		".tile-actions",
		"#online-summary",
		"#online-count",
		"#filter-status",
		".topline-meta",
	} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s on an empty dashboard: %v", gone, err)
		}
	}

	if err := expect.Locator(page.Locator("#empty-state")).ToBeVisible(); err != nil {
		t.Fatalf("#empty-state: %v", err)
	}
	if err := expect.Locator(page.Locator("#empty-title")).ToHaveText("No services yet"); err != nil {
		t.Fatalf("#empty-title: %v", err)
	}
	if err := expect.Locator(page.Locator(".empty-state-text")).ToHaveText("Right-click anywhere on the dashboard to add your first service."); err != nil {
		t.Fatalf("empty-state copy: %v", err)
	}
	if err := expect.Locator(page.Locator("a.btn")).ToHaveCount(0); err != nil {
		t.Fatalf("empty dashboard tiles: %v", err)
	}
	for _, selector := range []string{"#service-filter", "#filter-empty", "#filter-status", "#online-summary"} {
		if err := expect.Locator(page.Locator(selector)).ToHaveCount(0); err != nil {
			t.Fatalf("%s on an empty dashboard: %v", selector, err)
		}
	}
	if err := expect.Locator(page.Locator("#context-menu")).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu before right-click on an empty dashboard: %v", err)
	}
	// The Done button is hidden on an empty dashboard too.
	reorderDone := page.Locator("#reorder-done")
	if err := expect.Locator(reorderDone).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done on an empty dashboard: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveText("Done"); err != nil {
		t.Fatalf("#reorder-done text on an empty dashboard: %v", err)
	}

	// Right-clicking the empty dashboard shows only Add new tile: Reorder has
	// no tiles to reorder, and Edit/Remove belong to tiles.
	menu := page.Locator("#context-menu")
	addItem := menu.Locator(`[data-context-action="add"]`)
	reorderItem := menu.Locator(`[data-context-action="reorder"]`)
	rightClickEmptyMain(t, page)
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu on the empty dashboard: %v", err)
	}
	if err := expect.Locator(menu).ToHaveAttribute("aria-label", "Dashboard actions"); err != nil {
		t.Fatalf("empty dashboard menu aria-label: %v", err)
	}
	if err := expect.Locator(addItem).ToBeVisible(); err != nil {
		t.Fatalf("Add new tile on an empty dashboard: %v", err)
	}
	if err := expect.Locator(addItem).ToHaveText("Add new tile"); err != nil {
		t.Fatalf("Add new tile text: %v", err)
	}
	if err := expect.Locator(reorderItem).ToBeHidden(); err != nil {
		t.Fatalf("Reorder tiles with zero tiles: %v", err)
	}
	if err := expect.Locator(menu.Locator(`[data-context-action="edit"]`)).ToBeHidden(); err != nil {
		t.Fatalf("Edit tile on an empty dashboard: %v", err)
	}
	if err := expect.Locator(menu.Locator(`[data-context-action="remove"]`)).ToBeHidden(); err != nil {
		t.Fatalf("Remove tile on an empty dashboard: %v", err)
	}

	// Escape and an outside click both close the menu.
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to close the empty dashboard menu: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after Escape on an empty dashboard: %v", err)
	}
	rightClickEmptyMain(t, page)
	if err := expect.Locator(menu).ToBeVisible(); err != nil {
		t.Fatalf("#context-menu before outside click on an empty dashboard: %v", err)
	}
	if err := page.Locator("#dashboard-footer .footer-note").Click(); err != nil {
		t.Fatalf("outside click on an empty dashboard: %v", err)
	}
	if err := expect.Locator(menu).ToBeHidden(); err != nil {
		t.Fatalf("#context-menu after outside click on an empty dashboard: %v", err)
	}

	// Add new tile opens the editor; it has no favourite checkbox, and Cancel
	// closes it cleanly.
	editor := page.Locator("#service-editor")
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "add")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after Add new tile: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-category")).ToHaveValue(""); err != nil {
		t.Fatalf("#service-category from the empty dashboard: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite on the empty-state editor: %v", err)
	}
	if err := expect.Locator(editor).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy on the empty-state editor: %v", err)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("close the empty-state editor: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancel: %v", err)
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
	homeCard := page.Locator("#home-card")
	for _, gone := range []string{"#edit-toggle", "#density-toggle", ".density-label", "#add-service", ".tile-actions", "#online-summary", "#filter-status"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s in the responsive shell: %v", gone, err)
		}
	}
	if err := expect.Locator(sidebar).ToBeVisible(); err != nil {
		t.Fatalf("#dashboard-sidebar on desktop: %v", err)
	}
	if err := expect.Locator(homeCard).ToBeVisible(); err != nil {
		t.Fatalf("#home-card on desktop: %v", err)
	}
	for _, gone := range []string{`.nav-filter[data-filter="recent"]`, "#recent-strip", ".recent-link", ".recent-links"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after Recent removal: %v", gone, err)
		}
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
	if err := expect.Locator(homeCard).ToBeHidden(); err != nil {
		t.Fatalf("#home-card at 390x600: %v", err)
	}
	if err := expect.Locator(page.Locator(".brand-mark")).ToBeHidden(); err != nil {
		t.Fatalf(".brand-mark at 390x600: %v", err)
	}
	if err := expect.Locator(page.Locator(".dashboard-subtitle")).ToBeHidden(); err != nil {
		t.Fatalf(".dashboard-subtitle at 390x600: %v", err)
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
	// The pinned Home lab card opens with the drawer and stays inside its box.
	if err := expect.Locator(homeCard).ToBeVisible(); err != nil {
		t.Fatalf("#home-card while the drawer is open: %v", err)
	}
	homeBox, err := homeCard.BoundingBox()
	if err != nil {
		t.Fatalf("#home-card bounding box: %v", err)
	}
	sidebarBox, err := sidebar.BoundingBox()
	if err != nil {
		t.Fatalf("#dashboard-sidebar bounding box: %v", err)
	}
	if homeBox == nil || sidebarBox == nil {
		t.Fatal("#home-card or #dashboard-sidebar has no bounding box while the drawer is open")
	}
	if homeBox.Y < sidebarBox.Y-1 || homeBox.Y+homeBox.Height > sidebarBox.Y+sidebarBox.Height+1 {
		t.Fatalf("#home-card box %+v is not inside the drawer box %+v", homeBox, sidebarBox)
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

// TestCategoryFavoriteStars covers the rail's derived category list, category
// prefill and filtered 2:1 width, and the view-mode favourite star toggle with
// its PUT persistence, counts, Favourites filtering and edit preservation.
func TestCategoryFavoriteStars(t *testing.T) {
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
	sidebar := page.Locator("#dashboard-sidebar")
	if err := expect.Locator(sidebar.Locator("#count-all")).ToHaveText("3"); err != nil {
		t.Fatalf("nav #count-all before filtering: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-favorites")).ToHaveText("1"); err != nil {
		t.Fatalf("nav #count-favorites before filtering: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-proxied before filtering: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-categories")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-categories before filtering: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-favorites before filtering: %v", err)
	}

	// Category and favourite labels/stars live in .tile-top outside a.btn.
	media := page.Locator(`.nav-category[data-category="Media"]`)
	if err := expect.Locator(media.Locator(".nav-left .nav-ico i")).ToHaveClass("fa-solid fa-film"); err != nil {
		t.Fatalf("Media nav icon: %v", err)
	}
	if err := expect.Locator(media.Locator(".nav-label")).ToHaveText("Media"); err != nil {
		t.Fatalf("Media nav label: %v", err)
	}
	if err := expect.Locator(media.Locator(".nav-count")).ToHaveText("1"); err != nil {
		t.Fatalf("Media nav count: %v", err)
	}
	mediaTile := page.Locator(`.tile[data-name="Media Server"]`)
	if err := expect.Locator(mediaTile.Locator(".tile-top .tile-category")).ToHaveText("Media"); err != nil {
		t.Fatalf("Media Server .tile-top .tile-category: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-favorite")).ToHaveCount(3); err != nil {
		t.Fatalf("always-present favourite star count: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge count before star toggle: %v", err)
	}
	mediaStar := mediaTile.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(mediaStar).ToHaveCount(1); err != nil {
		t.Fatalf("Media Server star count before toggle: %v", err)
	}
	if err := expect.Locator(mediaStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("Media Server star initial aria-pressed: %v", err)
	}
	if err := expect.Locator(mediaStar).ToHaveAttribute("aria-label", "Add Media Server to favourites"); err != nil {
		t.Fatalf("Media Server star initial aria-label: %v", err)
	}
	if err := expect.Locator(mediaStar).ToHaveAttribute("title", "Add to favourites"); err != nil {
		t.Fatalf("Media Server star initial title: %v", err)
	}
	routerStar := page.Locator(`.tile[data-name="Router Admin"] .tile-top .tile-favorite`)
	if err := expect.Locator(routerStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("Router Admin star initial aria-pressed: %v", err)
	}
	if err := expect.Locator(routerStar).ToHaveAttribute("aria-label", "Add Router Admin to favourites"); err != nil {
		t.Fatalf("Router Admin star initial aria-label: %v", err)
	}
	favTile := page.Locator(`.tile[data-name="File Browser"]`)
	favStar := favTile.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(favStar).ToHaveCount(1); err != nil {
		t.Fatalf("File Browser .tile-favorite: %v", err)
	}
	if err := expect.Locator(favStar).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("File Browser star pressed state: %v", err)
	}
	if err := expect.Locator(favStar).ToHaveAttribute("aria-label", "Remove File Browser from favourites"); err != nil {
		t.Fatalf("File Browser star aria-label: %v", err)
	}
	if err := expect.Locator(favStar).ToHaveAttribute("title", "Remove from favourites"); err != nil {
		t.Fatalf("File Browser star title: %v", err)
	}
	if err := expect.Locator(favTile.Locator(".tile-top .tile-category")).ToHaveCount(0); err != nil {
		t.Fatalf("File Browser .tile-category before save: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile a.btn .tile-category, .tile a.btn .tile-favorite, .tile-meta .tile-category, .tile-meta .tile-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("category/favourite rendered inside the anchor or .tile-meta: %v", err)
	}
	fullBox, err := mediaTile.BoundingBox()
	if err != nil {
		t.Fatalf("Media Server full-grid bounding box: %v", err)
	}
	if fullBox == nil {
		t.Fatal("Media Server has no full-grid bounding box")
	}
	if fullBox.Width < 430-0.5 {
		t.Fatalf("full-grid Media Server width = %g, want at least 430px", fullBox.Width)
	}
	assertTwoToOne(t, "full-grid Media Server card", fullBox.Width, fullBox.Height)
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

	// One visible card keeps the auto-fill track width: it must not stretch
	// across the main pane and must stay 2:1.
	filteredBox, err := page.Locator(`.tile:not([hidden])`).BoundingBox()
	if err != nil {
		t.Fatalf("category-filtered Media Server bounding box: %v", err)
	}
	if filteredBox == nil {
		t.Fatal("category-filtered Media Server has no bounding box")
	}
	if math.Abs(filteredBox.Width-fullBox.Width) > 2 {
		t.Fatalf("category-filtered Media Server width = %g, want full-grid width %g within 2px", filteredBox.Width, fullBox.Width)
	}
	assertTwoToOne(t, "category-filtered Media Server card", filteredBox.Width, filteredBox.Height)

	// Add new tile from the empty-space menu prefills #service-category from a
	// category tab and stays empty from All services.
	editor := page.Locator("#service-editor")
	openAddEditorFromEmpty(t, page)
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor from the Media category view: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the Media prefill editor: %v", err)
	}
	if err := expect.Locator(editor).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy in the Media prefill editor: %v", err)
	}
	categoryValue, err := page.Locator("#service-category").InputValue()
	if err != nil {
		t.Fatalf("read #service-category from the Media category view: %v", err)
	}
	if categoryValue != "Media" {
		t.Fatalf("#service-category from the Media category view = %q, want Media", categoryValue)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel the category-prefilled add editor: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancelling the category-prefilled add: %v", err)
	}
	if err := page.Locator(`.nav-filter[data-filter="all"]`).Click(); err != nil {
		t.Fatalf("click All services after the category prefill check: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles after returning to All services: %v", err)
	}
	openAddEditorFromEmpty(t, page)
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor from All services: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the All-services editor: %v", err)
	}
	if err := expect.Locator(editor).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy in the All-services editor: %v", err)
	}
	categoryValue, err = page.Locator("#service-category").InputValue()
	if err != nil {
		t.Fatalf("read #service-category from All services: %v", err)
	}
	if categoryValue != "" {
		t.Fatalf("#service-category from All services = %q, want empty", categoryValue)
	}
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel the All-services add editor: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancelling the All-services add: %v", err)
	}

	// Persisted favourite state is read straight from services.json so the
	// view-mode star toggle proves a real GET/PUT round trip.
	persistedFavorite := func(name string) bool {
		data, err := os.ReadFile(servicesFile(t))
		if err != nil {
			return false
		}
		var services []seedService
		if err := json.Unmarshal(data, &services); err != nil {
			return false
		}
		for _, service := range services {
			if service.Name == name {
				return service.Favorite
			}
		}
		return false
	}
	countPersistedFavorites := func() int {
		data, err := os.ReadFile(servicesFile(t))
		if err != nil {
			return -1
		}
		return strings.Count(string(data), `"favorite": true`)
	}

	// The star works in view mode: clicking Add Media Server to favourites
	// persists favorite: true and updates the tile, counts and status line.
	mediaStar = page.Locator(`.tile[data-name="Media Server"] .tile-top .tile-status .tile-favorite`)
	if err := expect.Locator(mediaStar).ToBeVisible(); err != nil {
		t.Fatalf("Media Server star visibility before toggle: %v", err)
	}
	if err := mediaStar.Click(); err != nil {
		t.Fatalf("click Add Media Server to favourites: %v", err)
	}
	waitFor(t, "services.json to persist Media Server favorite: true", func() bool {
		return persistedFavorite("Media Server") && countPersistedFavorites() == 2
	})
	mediaTile = page.Locator(`.tile[data-name="Media Server"]`)
	if err := expect.Locator(mediaTile).ToHaveAttribute("data-favorite", "true"); err != nil {
		t.Fatalf("Media Server data-favorite after star toggle: %v", err)
	}
	if err := expect.Locator(mediaStar).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("Media Server star aria-pressed after toggle: %v", err)
	}
	if err := expect.Locator(mediaStar).ToHaveAttribute("aria-label", "Remove Media Server from favourites"); err != nil {
		t.Fatalf("Media Server star aria-label after toggle: %v", err)
	}
	if err := expect.Locator(mediaStar).ToHaveAttribute("title", "Remove from favourites"); err != nil {
		t.Fatalf("Media Server star title after toggle: %v", err)
	}
	if err := expect.Locator(page.Locator("#run-status")).ToHaveText("Added Media Server to favourites."); err != nil {
		t.Fatalf("#run-status after adding a favourite: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-favorites")).ToHaveText("2"); err != nil {
		t.Fatalf("#count-favorites after adding a favourite: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("2"); err != nil {
		t.Fatalf("#home-favorites after adding a favourite: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-proxied after adding a favourite: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles in All services after adding a favourite: %v", err)
	}

	// Editing the Media tile from its context menu has no favourite checkbox;
	// the stored favourite survives the category edit and reload.
	tile := page.Locator(`.tile[data-name="Media Server"]`)
	openTileEditor(t, page, tile)
	save := page.Locator("#service-save")
	waitFor(t, "the Media Server editor to load its current values", func() bool {
		enabled, err := save.IsEnabled()
		return err == nil && enabled
	})
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite while editing Media Server: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-editor")).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy while editing Media Server: %v", err)
	}
	storedCategory, err := page.Locator("#service-category").InputValue()
	if err != nil {
		t.Fatalf("read #service-category while editing Media Server: %v", err)
	}
	if storedCategory != "Media" {
		t.Fatalf("#service-category while editing Media Server = %q, want stored Media", storedCategory)
	}
	if err := page.Locator("#service-category").Fill("Work"); err != nil {
		t.Fatalf("fill #service-category: %v", err)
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
	starAfterSave := tile.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(starAfterSave).ToHaveCount(1); err != nil {
		t.Fatalf("Media Server star after save: %v", err)
	}
	if err := expect.Locator(starAfterSave).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("Media Server star aria-pressed after save: %v", err)
	}
	if err := expect.Locator(starAfterSave).ToHaveAttribute("aria-label", "Remove Media Server from favourites"); err != nil {
		t.Fatalf("Media Server star aria-label after save: %v", err)
	}
	if err := expect.Locator(starAfterSave).ToHaveAttribute("title", "Remove from favourites"); err != nil {
		t.Fatalf("Media Server star title after save: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-top .tile-category")).ToHaveText("Work"); err != nil {
		t.Fatalf("Media Server .tile-top .tile-category: %v", err)
	}
	if err := expect.Locator(tile.Locator("a.btn .tile-category, a.btn .tile-favorite, .tile-meta .tile-category, .tile-meta .tile-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("Media Server category/favourite outside .tile-top: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-all")).ToHaveText("3"); err != nil {
		t.Fatalf("nav #count-all after save: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-favorites")).ToHaveText("2"); err != nil {
		t.Fatalf("nav #count-favorites after save: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-proxied after save: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-categories")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-categories after save: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("2"); err != nil {
		t.Fatalf("#home-favorites after save: %v", err)
	}
	workCategory := page.Locator(`.nav-category[data-category="Work"]`)
	if err := expect.Locator(workCategory).ToHaveCount(1); err != nil {
		t.Fatalf("Work nav category count: %v", err)
	}
	if err := expect.Locator(workCategory.Locator(".nav-count")).ToHaveText("1"); err != nil {
		t.Fatalf("Work nav count: %v", err)
	}
	if err := expect.Locator(workCategory.Locator(".nav-ico i")).ToHaveClass("fa-solid fa-film"); err != nil {
		t.Fatalf("Work nav icon: %v", err)
	}
	if err := expect.Locator(page.Locator(`.nav-category[data-category="Media"]`)).ToHaveCount(0); err != nil {
		t.Fatalf("stale Media nav category after save: %v", err)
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
	if !persistedFavorite("Media Server") || countPersistedFavorites() != 2 {
		t.Fatalf("services.json after edit = %s, want both File Browser and Media Server favourite", data)
	}

	// Favourites shows both favourite tiles, each still 2:1 and at the normal
	// auto-fill width.
	if err := page.Locator(`.nav-filter[data-filter="favorite"]`).Click(); err != nil {
		t.Fatalf("click Favourites: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(2); err != nil {
		t.Fatalf("visible tiles in Favourites: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="Media Server"]`)).ToBeVisible(); err != nil {
		t.Fatalf("Media Server in Favourites: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="File Browser"]`)).ToBeVisible(); err != nil {
		t.Fatalf("File Browser in Favourites: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="Router Admin"]`)).ToBeHidden(); err != nil {
		t.Fatalf("Router Admin in Favourites: %v", err)
	}
	for _, name := range []string{"File Browser", "Media Server"} {
		favBox, err := page.Locator(`.tile[data-name="` + name + `"]`).BoundingBox()
		if err != nil {
			t.Fatalf("%s Favourites bounding box: %v", name, err)
		}
		if favBox == nil {
			t.Fatalf("%s has no Favourites bounding box", name)
		}
		if math.Abs(favBox.Width-fullBox.Width) > 2 {
			t.Fatalf("%s Favourites width = %g, want full-grid width %g within 2px", name, favBox.Width, fullBox.Width)
		}
		assertTwoToOne(t, name+" Favourites card", favBox.Width, favBox.Height)
	}

	// Removing a favourite while Favourites is active hides the tile, lowers
	// the counts and persists the removed flag.
	if err := starAfterSave.Click(); err != nil {
		t.Fatalf("click Remove Media Server from favourites: %v", err)
	}
	waitFor(t, "services.json to clear Media Server favourite", func() bool {
		return !persistedFavorite("Media Server") && countPersistedFavorites() == 1
	})
	if err := expect.Locator(page.Locator(`.tile[data-name="Media Server"]`)).ToBeHidden(); err != nil {
		t.Fatalf("Media Server after unstarring in Favourites: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(1); err != nil {
		t.Fatalf("visible tiles in Favourites after unstarring: %v", err)
	}
	if err := expect.Locator(visible).ToHaveAttribute("data-name", "File Browser"); err != nil {
		t.Fatalf("remaining Favourites tile: %v", err)
	}
	if err := expect.Locator(page.Locator("#run-status")).ToHaveText("Removed Media Server from favourites."); err != nil {
		t.Fatalf("#run-status after removing a favourite: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-favorites")).ToHaveText("1"); err != nil {
		t.Fatalf("#count-favorites after unstarring: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-favorites after unstarring: %v", err)
	}
	if err := expect.Locator(starAfterSave).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("Media Server star aria-pressed after unstarring: %v", err)
	}
	if err := expect.Locator(starAfterSave).ToHaveAttribute("aria-label", "Add Media Server to favourites"); err != nil {
		t.Fatalf("Media Server star aria-label after unstarring: %v", err)
	}
	if err := expect.Locator(starAfterSave).ToHaveAttribute("title", "Add to favourites"); err != nil {
		t.Fatalf("Media Server star title after unstarring: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="Media Server"]`)).ToHaveAttribute("data-favorite", "false"); err != nil {
		t.Fatalf("Media Server data-favorite after unstarring: %v", err)
	}

	// Unstarring the last favourite shows the empty Favourites state; returning
	// to All services restores the full view and leaves the dashboard clean.
	lastStar := page.Locator(`.tile[data-name="File Browser"] .tile-top .tile-status .tile-favorite`)
	if err := lastStar.Click(); err != nil {
		t.Fatalf("click Remove File Browser from favourites: %v", err)
	}
	waitFor(t, "services.json to clear the last favourite", func() bool {
		return !persistedFavorite("File Browser") && countPersistedFavorites() == 0
	})
	if err := expect.Locator(visible).ToHaveCount(0); err != nil {
		t.Fatalf("visible tiles in Favourites with no favourites: %v", err)
	}
	filterEmpty := page.Locator("#filter-empty")
	if err := expect.Locator(filterEmpty).ToBeVisible(); err != nil {
		t.Fatalf("#filter-empty with no favourites: %v", err)
	}
	if err := expect.Locator(filterEmpty).ToHaveText("No services in this view."); err != nil {
		t.Fatalf("#filter-empty copy with no favourites: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-favorites")).ToHaveText("0"); err != nil {
		t.Fatalf("#count-favorites with no favourites: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("0"); err != nil {
		t.Fatalf("#home-favorites with no favourites: %v", err)
	}
	if err := expect.Locator(page.Locator("#run-status")).ToHaveText("Removed File Browser from favourites."); err != nil {
		t.Fatalf("#run-status after removing the last favourite: %v", err)
	}
	if err := expect.Locator(lastStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("File Browser star aria-pressed after unstarring: %v", err)
	}
	if err := expect.Locator(lastStar).ToHaveAttribute("aria-label", "Add File Browser to favourites"); err != nil {
		t.Fatalf("File Browser star aria-label after unstarring: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="File Browser"]`)).ToHaveAttribute("data-favorite", "false"); err != nil {
		t.Fatalf("File Browser data-favorite after unstarring: %v", err)
	}

	if err := page.Locator(`.nav-filter[data-filter="all"]`).Click(); err != nil {
		t.Fatalf("click All services after unstarring the last favourite: %v", err)
	}
	if err := expect.Locator(visible).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles after returning to All services: %v", err)
	}
	if err := expect.Locator(filterEmpty).ToBeHidden(); err != nil {
		t.Fatalf("#filter-empty after returning to All services: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile-favorite[aria-pressed="true"]`)).ToHaveCount(0); err != nil {
		t.Fatalf("pressed favourites after unstarring every tile: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-proxied after unstarring every tile: %v", err)
	}
}

// TestShortcutsDialog covers the remaining shortcuts: ? opens/closes the
// dialog, its rows are exactly /, ?, Esc and Arrow keys, and e does nothing.
func TestShortcutsDialog(t *testing.T) {
	fb, ascii := newStubs(t)
	workDir := t.TempDir()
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
			Name:         "ASCII Studio",
			URL:          "/ascii/",
			Icon:         "fa-solid fa-font",
			Proxy:        "/ascii",
			Target:       ascii.URL(),
			Redirect:     true,
			StartCommand: "echo started>started.txt",
			StopCommand:  "echo stopped>stopped.txt",
			WorkDir:      workDir,
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// No Edit/density controls, no add tile, no tile actions and no toolbar
	// chips exist; the dashboard body never gets a compact class.
	for _, gone := range []string{
		"#edit-toggle",
		"#density-toggle",
		".density-label",
		"#add-service",
		".add-tile",
		".tile-actions",
		"#online-summary",
		"#online-count",
		"#filter-status",
		".topline-meta",
	} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after the context-menu redesign: %v", gone, err)
		}
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-compact"); err != nil {
		t.Fatalf("body.is-compact on load: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode on load: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done on load: %v", err)
	}

	// Cards are fixed 2:1 in an auto-fill grid: 20px gaps, no min-height floor,
	// 23px radius and 36px action pills.
	layout := readTileLayout(t, page)
	if layout.RowGap != "20px" || layout.ColumnGap != "20px" {
		t.Fatalf("comfortable .grid gaps = %q/%q, want 20px/20px", layout.RowGap, layout.ColumnGap)
	}
	if !zeroCSSMinHeight(layout.CardMinHeight) {
		t.Fatalf("card min-height = %q, want 0", layout.CardMinHeight)
	}
	if layout.CardAspectRatio != "2 / 1" {
		t.Fatalf("card aspect-ratio = %q, want 2 / 1", layout.CardAspectRatio)
	}
	if layout.CardWidth < 430-0.5 {
		t.Fatalf("card width = %g, want at least 430px", layout.CardWidth)
	}
	assertTwoToOne(t, "tile card", layout.CardWidth, layout.CardHeight)
	if layout.CardRadius != "23px" {
		t.Fatalf("card radius = %q, want 23px", layout.CardRadius)
	}
	if layout.IconWidth != "44px" {
		t.Fatalf(".tile-icon width = %q, want 44px", layout.IconWidth)
	}
	if layout.RunHeight != "36px" {
		t.Fatalf("run pill height = %q, want 36px", layout.RunHeight)
	}
	if layout.TileTop != "17px" {
		t.Fatalf(".tile-top offset = %q, want 17px", layout.TileTop)
	}

	// ? opens the shortcuts dialog; its rows are exactly /, ?, Esc, Arrow keys.
	shortcuts := page.Locator("#shortcuts-dialog")
	if err := page.Keyboard().Press("?"); err != nil {
		t.Fatalf("press ?: %v", err)
	}
	if err := expect.Locator(shortcuts).ToBeVisible(); err != nil {
		t.Fatalf("#shortcuts-dialog after ?: %v", err)
	}
	rowsValue, err := page.Evaluate(`() => ({
		kbds: Array.from(document.querySelectorAll("#shortcuts-dialog .shortcuts-list kbd")).map(function (el) { return el.textContent.trim(); }),
		labels: Array.from(document.querySelectorAll("#shortcuts-dialog .shortcuts-list li span")).map(function (el) { return el.textContent.trim(); }),
		rows: document.querySelectorAll("#shortcuts-dialog .shortcuts-list li").length,
		text: document.querySelector("#shortcuts-dialog .shortcuts-list").textContent.replace(/\s+/g, " ").trim()
	})`)
	if err != nil {
		t.Fatalf("read shortcuts rows: %v", err)
	}
	var rows struct {
		Kbds   []string `json:"kbds"`
		Labels []string `json:"labels"`
		Rows   int      `json:"rows"`
		Text   string   `json:"text"`
	}
	decodePageJSON(t, rowsValue, &rows)
	wantKbds := []string{"/", "?", "Esc", "Arrow keys"}
	wantLabels := []string{
		"Focus the service filter",
		"Open this shortcuts dialog",
		"Close the dialog, drawer, filter or menus",
		"Move the focused tile while reordering",
	}
	if rows.Rows != 4 {
		t.Fatalf("shortcut rows = %d, want 4", rows.Rows)
	}
	if !slices.Equal(rows.Kbds, wantKbds) {
		t.Fatalf("shortcut keys = %v, want %v", rows.Kbds, wantKbds)
	}
	if !slices.Equal(rows.Labels, wantLabels) {
		t.Fatalf("shortcut labels = %v, want %v", rows.Labels, wantLabels)
	}
	if strings.Contains(rows.Text, "Toggle edit mode") || slices.Contains(rows.Kbds, "e") {
		t.Fatalf("shortcut list still has the removed e/edit row: %q (%v)", rows.Text, rows.Kbds)
	}
	if err := page.Locator("#shortcuts-close").Click(); err != nil {
		t.Fatalf("close #shortcuts-dialog: %v", err)
	}
	if err := expect.Locator(shortcuts).ToBeHidden(); err != nil {
		t.Fatalf("#shortcuts-dialog after Close: %v", err)
	}

	// The removed e shortcut does nothing: no mode class, dialog, handle or
	// restored control appears.
	beforeClass, err := page.Evaluate(`() => document.body.className`)
	if err != nil {
		t.Fatalf("read body.className before e: %v", err)
	}
	if err := page.Keyboard().Press("e"); err != nil {
		t.Fatalf("press e: %v", err)
	}
	afterClass, err := page.Evaluate(`() => document.body.className`)
	if err != nil {
		t.Fatalf("read body.className after e: %v", err)
	}
	if afterClass != beforeClass {
		t.Fatalf("body.className after e = %v, want unchanged %v", afterClass, beforeClass)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-compact"); err != nil {
		t.Fatalf("body.is-compact after e: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after e: %v", err)
	}
	for _, hidden := range []string{"#service-editor", "#confirm-dialog", "#shortcuts-dialog", "#context-menu", "#reorder-done"} {
		if err := expect.Locator(page.Locator(hidden)).ToBeHidden(); err != nil {
			t.Fatalf("%s after pressing e: %v", hidden, err)
		}
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles after pressing e: %v", err)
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
	// There is no toolbar status chip; filtering is observed through tile
	// visibility and #filter-empty only.
	for _, gone := range []string{"#filter-status", "#online-summary", "#online-count", ".topline-meta"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s in the filter test: %v", gone, err)
		}
	}
	if err := expect.Locator(page.Locator(".tile:not([hidden])")).ToHaveCount(3); err != nil {
		t.Fatalf("visible tiles before filtering: %v", err)
	}
	if err := expect.Locator(page.Locator("#filter-empty")).ToBeHidden(); err != nil {
		t.Fatalf("#filter-empty before filtering: %v", err)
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
	editor := openAddEditorFromEmpty(t, page)
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after Add new tile: %v", err)
	}
	if err := expect.Locator(page.Locator("#edit-toggle")).ToHaveCount(0); err != nil {
		t.Fatalf("#edit-toggle in the filter test: %v", err)
	}
	if err := expect.Locator(page.Locator("#add-service")).ToHaveCount(0); err != nil {
		t.Fatalf("#add-service in the filter test: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the filter editor: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-editor")).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy in the filter editor: %v", err)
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

// TestReorderingTilesPersists covers the pointer path: entering reorder mode
// from the context menu, dragging the last tile's handle before the first tile
// rebuilds the list and saves it while staying in reorder mode, so a second
// drag can follow and the order survives a reload.
func TestReorderingTilesPersists(t *testing.T) {
	fb, ascii := newStubs(t)
	workDir := t.TempDir()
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
			Name:         "ASCII Studio",
			URL:          "/ascii/",
			Icon:         "fa-solid fa-font",
			Proxy:        "/ascii",
			Target:       ascii.URL(),
			Redirect:     true,
			StartCommand: "echo started>started.txt",
			StopCommand:  "echo stopped>stopped.txt",
			WorkDir:      workDir,
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// ASCII Studio has commands, so the drag ghost must hide the run pill.
	if err := expect.Locator(page.Locator(`.tile[data-name="ASCII Studio"] .tile-run-button`)).ToBeVisible(); err != nil {
		t.Fatalf("ASCII Studio run pill in view mode: %v", err)
	}

	handles := page.Locator(".tile-handle:visible")
	if err := expect.Locator(handles).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles before reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done before reorder mode: %v", err)
	}
	for _, gone := range []string{"#edit-toggle", "#density-toggle", "#add-service", ".tile-actions", "#online-summary", "#filter-status"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s before reorder mode: %v", gone, err)
		}
	}

	enterReorderMode(t, page)
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after menu reorder: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done in reorder mode: %v", err)
	}
	if err := expect.Locator(handles).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="ASCII Studio"] .tile-top`)).ToBeHidden(); err != nil {
		t.Fatalf(".tile-top hidden in reorder mode: %v", err)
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
	layout := readTileLayout(t, page)
	if layout.CardAspectRatio != "2 / 1" || !zeroCSSMinHeight(layout.CardMinHeight) || layout.CardRadius != "23px" {
		t.Fatalf("card aspect-ratio/min-height/radius before drag = %q/%q/%q, want 2 / 1, 0, 23px", layout.CardAspectRatio, layout.CardMinHeight, layout.CardRadius)
	}
	if sourceTile.Width < 430-0.5 {
		t.Fatalf("ASCII Studio tile width = %g, want at least 430px", sourceTile.Width)
	}
	assertTwoToOne(t, "ASCII Studio tile before drag", sourceTile.Width, sourceTile.Height)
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
	// Pointerdown clears #reorder-status, which shrinks the tools block and
	// shifts the grid up; capture the ghost's initial top-left for a delta check.
	ghostStart, err := page.Locator(".tile-ghost").BoundingBox()
	if err != nil {
		t.Fatalf(".tile-ghost drag-start bounding box: %v", err)
	}
	if ghostStart == nil {
		t.Fatal(".tile-ghost has no drag-start bounding box")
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
	if math.Abs(ghostBox.Width-sourceTile.Width) > 2 || math.Abs(ghostBox.Height-sourceTile.Height) > 2 {
		t.Fatalf(".tile-ghost size = %gx%g, want the source card size %gx%g within 2px", ghostBox.Width, ghostBox.Height, sourceTile.Width, sourceTile.Height)
	}
	assertTwoToOne(t, ".tile-ghost", ghostBox.Width, ghostBox.Height)
	ghostState, err := page.Evaluate(`() => {
		const ghost = document.querySelector(".tile-ghost");
		if (!ghost) return null;
		const run = ghost.querySelector(".tile-run");
		const handle = ghost.querySelector(".tile-handle");
		const art = ghost.querySelector(".tile-art");
		const info = ghost.querySelector(".tile-info");
		const bottom = ghost.querySelector(".tile-bottom");
		const top = ghost.querySelector(".tile-top");
		const favorite = ghost.querySelector(".tile-favorite");
		return {
			runDisplay: run ? getComputedStyle(run).display : "missing",
			handleDisplay: handle ? getComputedStyle(handle).display : "missing",
			hasActions: !!ghost.querySelector(".tile-actions"),
			artDisplay: art ? getComputedStyle(art).display : "missing",
			infoVisible: !!info && getComputedStyle(info).visibility !== "hidden",
			bottomDisplay: bottom ? getComputedStyle(bottom).display : "missing",
			topVisibility: top ? getComputedStyle(top).visibility : "missing",
			favoriteVisibility: favorite ? getComputedStyle(favorite).visibility : "missing",
			hasName: ghost.hasAttribute("data-name")
		};
	}`)
	if err != nil {
		t.Fatalf("inspect the drag ghost: %v", err)
	}
	var ghostParts struct {
		RunDisplay         string `json:"runDisplay"`
		HandleDisplay      string `json:"handleDisplay"`
		HasActions         bool   `json:"hasActions"`
		ArtDisplay         string `json:"artDisplay"`
		InfoVisible        bool   `json:"infoVisible"`
		BottomDisplay      string `json:"bottomDisplay"`
		TopVisibility      string `json:"topVisibility"`
		FavoriteVisibility string `json:"favoriteVisibility"`
		HasName            bool   `json:"hasName"`
	}
	decodePageJSON(t, ghostState, &ghostParts)
	if ghostParts.RunDisplay != "none" || ghostParts.HandleDisplay != "none" || ghostParts.HasActions {
		t.Fatalf("ghost controls = run %q handle %q actions %v, want hidden run/handle and no tile-actions", ghostParts.RunDisplay, ghostParts.HandleDisplay, ghostParts.HasActions)
	}
	if ghostParts.TopVisibility != "hidden" || ghostParts.FavoriteVisibility != "hidden" {
		t.Fatalf("ghost reorder-hidden controls = top %q star %q, want hidden/hidden", ghostParts.TopVisibility, ghostParts.FavoriteVisibility)
	}
	if ghostParts.ArtDisplay == "none" || ghostParts.ArtDisplay == "" || !ghostParts.InfoVisible || ghostParts.BottomDisplay == "none" || ghostParts.BottomDisplay == "" {
		t.Fatalf("ghost card content incomplete: art=%q info=%v bottom=%q", ghostParts.ArtDisplay, ghostParts.InfoVisible, ghostParts.BottomDisplay)
	}
	if ghostParts.HasName {
		t.Fatal(".tile-ghost kept data-name; it must stay anonymous")
	}
	wantX := ghostStart.X + (endX - startX)
	wantY := ghostStart.Y + (endY - startY)
	if math.Abs(ghostBox.X-wantX) > 2 {
		t.Fatalf(".tile-ghost x = %g, want %g within 2px", ghostBox.X, wantX)
	}
	if math.Abs(ghostBox.Y-wantY) > 2 {
		t.Fatalf(".tile-ghost y = %g, want %g within 2px", ghostBox.Y, wantY)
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
	assertReorderModeRetained(t, expect, page)

	// A saved order stays in reorder mode, so a second drag in the same session
	// works without reopening the menu. Watch the Done button while that save
	// is in flight: it disables during the PUT and ignores a click while busy.
	if _, err := page.Evaluate(`() => {
		const done = document.getElementById("reorder-done");
		window.__doneBusyAudit = {
			sawDisabledInMode: false,
			busyClickStayedInMode: false,
			log: []
		};
		const audit = window.__doneBusyAudit;
		const observer = new MutationObserver(function () {
			const inMode = document.body.classList.contains("is-reorder-mode");
			const disabled = done.disabled;
			audit.log.push({ disabled: disabled, inMode: inMode });
			if (disabled && inMode && !window.__doneBusyClicked) {
				window.__doneBusyClicked = true;
				audit.sawDisabledInMode = true;
				done.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
				audit.busyClickStayedInMode = document.body.classList.contains("is-reorder-mode") && !done.hidden;
			}
		});
		observer.observe(done, { attributes: true, attributeFilter: ["disabled"] });
		window.__doneBusyObserver = observer;
	}`); err != nil {
		t.Fatalf("install the #reorder-done busy observer: %v", err)
	}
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

	busyValue, err := page.Evaluate(`() => {
		if (window.__doneBusyObserver) {
			window.__doneBusyObserver.disconnect();
		}
		return window.__doneBusyAudit || null;
	}`)
	if err != nil {
		t.Fatalf("read the #reorder-done busy audit: %v", err)
	}
	var busyAudit struct {
		SawDisabledInMode     bool `json:"sawDisabledInMode"`
		BusyClickStayedInMode bool `json:"busyClickStayedInMode"`
		Log                   []struct {
			Disabled bool `json:"disabled"`
			InMode   bool `json:"inMode"`
		} `json:"log"`
	}
	decodePageJSON(t, busyValue, &busyAudit)
	if !busyAudit.SawDisabledInMode {
		t.Fatalf("#reorder-done was never observed disabled while saving in reorder mode: %+v", busyAudit)
	}
	if !busyAudit.BusyClickStayedInMode {
		t.Fatal("clicking #reorder-done while a save was in flight left reorder mode")
	}
	sawEnabledAfter := false
	for _, entry := range busyAudit.Log {
		if entry.Disabled && entry.InMode {
			sawEnabledAfter = false
		} else if !entry.Disabled && entry.InMode {
			sawEnabledAfter = true
		}
	}
	if !sawEnabledAfter {
		t.Fatalf("#reorder-done was not re-enabled after the save: %+v", busyAudit)
	}

	got = dashboardTileNames(t, page)
	want = []string{"ASCII Studio", "File Browser", "Router Admin"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after the second drag = %v, want %v", got, want)
	}
	if got, want := persistedServiceNames(t), want; !slices.Equal(got, want) {
		t.Fatalf("services.json order after the second drag = %v, want %v", got, want)
	}
	assertReorderModeRetained(t, expect, page)

	// Escape exits reorder mode and the saved order survives a reload.
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to exit reorder mode after saving: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after Escape following save: %v", err)
	}
	if err := expect.Locator(handles).ToHaveCount(0); err != nil {
		t.Fatalf("handles after Escape following save: %v", err)
	}
	if err := expect.Locator(page.Locator(`.tile[data-name="ASCII Studio"] .tile-top`)).ToBeVisible(); err != nil {
		t.Fatalf(".tile-top after reorder mode exit: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done after Escape exit: %v", err)
	}
	if _, err := page.Reload(); err != nil {
		t.Fatalf("reload after reordering: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-grid .tile")).ToHaveCount(3); err != nil {
		t.Fatalf("tile count after reload: %v", err)
	}
	got = dashboardTileNames(t, page)
	want = []string{"ASCII Studio", "File Browser", "Router Admin"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after reload = %v, want %v", got, want)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles after reload: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done after reload: %v", err)
	}
}

// TestReorderingTileLaterPersists covers the after-the-target insertion path
// and the append-to-end case without an add button: dragging the first tile
// onto the second tile's right half moves it later, then dragging the middle
// tile past the last appends it.
func TestReorderingTileLaterPersists(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles before reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done before reorder mode: %v", err)
	}
	for _, gone := range []string{"#edit-toggle", "#add-service", ".tile-actions", "#online-summary", "#filter-status"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s before reorder mode: %v", gone, err)
		}
	}
	enterReorderMode(t, page)
	handles := page.Locator(".tile-handle:visible")
	if err := expect.Locator(handles).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done in reorder mode: %v", err)
	}
	layout := readTileLayout(t, page)
	if layout.CardAspectRatio != "2 / 1" || !zeroCSSMinHeight(layout.CardMinHeight) || layout.CardRadius != "23px" {
		t.Fatalf("card aspect-ratio/min-height/radius before drag = %q/%q/%q, want 2 / 1, 0, 23px", layout.CardAspectRatio, layout.CardMinHeight, layout.CardRadius)
	}
	if box, err := page.Locator(`.tile[data-name="File Browser"]`).BoundingBox(); err != nil {
		t.Fatalf("File Browser tile bounding box: %v", err)
	} else if box == nil {
		t.Fatal("File Browser tile has no bounding box")
	} else {
		if box.Width < 430-0.5 {
			t.Fatalf("File Browser tile width = %g, want at least 430px", box.Width)
		}
		assertTwoToOne(t, "File Browser tile before drag", box.Width, box.Height)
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
	assertReorderModeRetained(t, expect, page)

	// Drag the middle tile onto the last tile's right half: nextElementSibling
	// is nil, so this exercises the append-to-end path without an add button.
	source, err = page.Locator(`.tile[data-name="Router Admin"] .tile-handle`).BoundingBox()
	if err != nil {
		t.Fatalf("Router Admin handle bounding box for append: %v", err)
	}
	if source == nil {
		t.Fatal("Router Admin handle has no bounding box for append")
	}
	target, err = page.Locator(`.tile[data-name="ASCII Studio"]`).BoundingBox()
	if err != nil {
		t.Fatalf("ASCII Studio tile bounding box for append: %v", err)
	}
	if target == nil {
		t.Fatal("ASCII Studio tile has no bounding box for append")
	}
	startX = source.X + source.Width/2
	startY = source.Y + source.Height/2
	endX = target.X + target.Width*0.75
	endY = target.Y + target.Height*0.5
	if err := mouse.Move(startX, startY); err != nil {
		t.Fatalf("move the mouse to the Router Admin handle for append: %v", err)
	}
	if err := mouse.Down(); err != nil {
		t.Fatalf("press the pointer on the Router Admin handle for append: %v", err)
	}
	for i := 1; i <= steps; i++ {
		fraction := float64(i) / steps
		if err := mouse.Move(
			startX+(endX-startX)*fraction,
			startY+(endY-startY)*fraction,
		); err != nil {
			t.Fatalf("append drag step %d: %v", i, err)
		}
	}
	if err := mouse.Up(); err != nil {
		t.Fatalf("release the pointer over ASCII Studio: %v", err)
	}
	waitForOrderSaved(t, page)
	got = dashboardTileNames(t, page)
	want = []string{"File Browser", "ASCII Studio", "Router Admin"}
	if !slices.Equal(got, want) {
		t.Fatalf("dashboard tile order after append drag = %v, want %v", got, want)
	}
	if got, want := persistedServiceNames(t), want; !slices.Equal(got, want) {
		t.Fatalf("services.json order after append drag = %v, want %v", got, want)
	}
	assertReorderModeRetained(t, expect, page)

	// Leaving through the floating Done button: reorder mode ends and the Done
	// button, handles and top-pill hiding all clear while the saved order stays.
	reorderDone := page.Locator("#reorder-done")
	if err := reorderDone.Click(); err != nil {
		t.Fatalf("click #reorder-done after append drag: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after Done: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done after Done: %v", err)
	}
	if err := expect.Locator(handles).ToHaveCount(0); err != nil {
		t.Fatalf("handles after Done: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-top").First()).ToBeVisible(); err != nil {
		t.Fatalf(".tile-top after Done: %v", err)
	}
}

// TestKeyboardReorderingPersists covers the arrow-key path: moving a focused
// handle earlier in reorder mode is saved on keyup without leaving reorder mode.
func TestKeyboardReorderingPersists(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(0); err != nil {
		t.Fatalf("visible handles before reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done before reorder mode: %v", err)
	}
	for _, gone := range []string{"#edit-toggle", "#add-service", ".tile-actions", "#online-summary", "#filter-status"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s before reorder mode: %v", gone, err)
		}
	}
	enterReorderMode(t, page)
	// The handle is visibility:hidden until body.is-reorder-mode applies; focus
	// too early would be ignored and the arrow key would not move the tile.
	handles := page.Locator(".tile-handle:visible")
	if err := expect.Locator(handles).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles in reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done in keyboard reorder mode: %v", err)
	}
	layout := readTileLayout(t, page)
	if layout.CardAspectRatio != "2 / 1" || !zeroCSSMinHeight(layout.CardMinHeight) || layout.CardRadius != "23px" {
		t.Fatalf("card aspect-ratio/min-height/radius before keyboard reorder = %q/%q/%q, want 2 / 1, 0, 23px", layout.CardAspectRatio, layout.CardMinHeight, layout.CardRadius)
	}
	if box, err := page.Locator(`.tile[data-name="ASCII Studio"]`).BoundingBox(); err != nil {
		t.Fatalf("ASCII Studio tile bounding box: %v", err)
	} else if box == nil {
		t.Fatal("ASCII Studio tile has no bounding box")
	} else {
		if box.Width < 430-0.5 {
			t.Fatalf("ASCII Studio tile width = %g, want at least 430px", box.Width)
		}
		assertTwoToOne(t, "ASCII Studio tile before keyboard reorder", box.Width, box.Height)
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
	assertReorderModeRetained(t, expect, page)
	if err := page.Keyboard().Press("Escape"); err != nil {
		t.Fatalf("Escape to exit keyboard reorder mode: %v", err)
	}
	if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after Escape: %v", err)
	}
	if err := expect.Locator(handles).ToHaveCount(0); err != nil {
		t.Fatalf("handles after Escape: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-done after Escape: %v", err)
	}
	if err := expect.Locator(page.Locator("#reorder-status")).ToBeHidden(); err != nil {
		t.Fatalf("#reorder-status after Escape: %v", err)
	}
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

// assertReorderModeRetained proves a saved order leaves the dashboard in
// reorder mode: all three handles stay interactive, the top pills hidden and
// the floating Done button still visible and enabled.
func assertReorderModeRetained(t *testing.T, expect playwright.PlaywrightAssertions, page playwright.Page) {
	t.Helper()
	if err := expect.Locator(page.Locator("body")).ToContainClass("is-reorder-mode"); err != nil {
		t.Fatalf("body.is-reorder-mode after saving the order: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-handle:visible")).ToHaveCount(3); err != nil {
		t.Fatalf("visible handles after saving the order: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-top").First()).ToBeHidden(); err != nil {
		t.Fatalf(".tile-top after saving the order: %v", err)
	}
	reorderDone := page.Locator("#reorder-done")
	if err := expect.Locator(reorderDone).ToBeVisible(); err != nil {
		t.Fatalf("#reorder-done after saving the order: %v", err)
	}
	if err := expect.Locator(reorderDone).ToHaveText("Done"); err != nil {
		t.Fatalf("#reorder-done text after saving the order: %v", err)
	}
	if err := expect.Locator(reorderDone).ToBeEnabled(); err != nil {
		t.Fatalf("#reorder-done disabled after saving the order: %v", err)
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
	openTileEditor(t, page, tile)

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

	// Editing ASCII Studio from its context menu has no favourite checkbox.
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the ASCII editor: %v", err)
	}
	if err := expect.Locator(page.Locator("#edit-toggle")).ToHaveCount(0); err != nil {
		t.Fatalf("#edit-toggle after context-menu editing: %v", err)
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
	asciiTile := page.Locator(`.tile[data-name="ASCII Studio"]`)
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge after editing ASCII Studio: %v", err)
	}
	asciiStar := asciiTile.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(asciiStar).ToHaveCount(1); err != nil {
		t.Fatalf("ASCII Studio star after save: %v", err)
	}
	if err := expect.Locator(asciiStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("ASCII Studio star aria-pressed after save: %v", err)
	}
	if err := expect.Locator(asciiStar).ToHaveAttribute("aria-label", "Add ASCII Studio to favourites"); err != nil {
		t.Fatalf("ASCII Studio star aria-label after save: %v", err)
	}
	if err := expect.Locator(asciiStar).ToHaveAttribute("title", "Add to favourites"); err != nil {
		t.Fatalf("ASCII Studio star title after save: %v", err)
	}
	if err := expect.Locator(asciiTile.Locator(".tile-bottom .tile-route span")).ToHaveText("/ascii/"); err != nil {
		t.Fatalf("ASCII Studio route label after save: %v", err)
	}
	if err := expect.Locator(asciiTile.Locator("a.btn .tile-category, a.btn .tile-favorite, a.btn .tile-health")).ToHaveCount(0); err != nil {
		t.Fatalf("ASCII Studio overlays moved inside a.btn after save: %v", err)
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

// TestTileAccentAndFavoriteStars covers the view-mode tile affordances: the
// Proxied card tag is gone, Copy URL is gone, every tile carries the star
// toggle with its seeded pressed state/labels, and a custom accent tints the
// icon through the resolved --tile-accent-ink token rather than the raw colour.
func TestTileAccentAndFavoriteStars(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorwardWithSeed(t, []seedService{
		{Name: "Router Admin", URL: "http://10.28.95.1", Icon: "fa-solid fa-wifi"},
		{
			Name:     "File Browser",
			URL:      "/filebrowser",
			Icon:     "fa-solid fa-folder",
			Favorite: true,
			Proxy:    "/filebrowser",
			Target:   fb.URL(),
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

	// The Proxied card tag is retired everywhere; the Home lab still counts
	// proxied services under its "Proxied services" row. The removed edit,
	// density, add, tile-action and top-chip controls are absent.
	for _, gone := range []string{
		"#edit-toggle",
		"#density-toggle",
		".density-label",
		"#add-service",
		".add-tile",
		".tile-actions",
		"#online-summary",
		"#online-count",
		"#filter-status",
		".topline-meta",
	} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s after the context-menu redesign: %v", gone, err)
		}
	}
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge elements after Proxied tag removal: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-top .tile-status .tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge in .tile-top .tile-status: %v", err)
	}
	proxiedTops, err := page.Evaluate(`() => Array.from(document.querySelectorAll(".tile-top")).filter(function (top) { return (top.textContent || "").indexOf("Proxied") >= 0; }).length`)
	if err != nil {
		t.Fatalf("inspect .tile-top Proxied text: %v", err)
	}
	if count, ok := intValue(proxiedTops); !ok || count != 0 {
		t.Fatalf("tile top overlays containing Proxied = %v, want 0", proxiedTops)
	}
	if err := expect.Locator(page.Locator("#home-card .home-row").First()).ToContainText("Proxied services"); err != nil {
		t.Fatalf("Home lab Proxied services row: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("2"); err != nil {
		t.Fatalf("#home-proxied in the Home lab card: %v", err)
	}

	// Every tile renders the star button in .tile-status, outside a.btn, with
	// the seeded pressed state and exact accessible labels/titles.
	for _, want := range []struct {
		name, pressed, label, title string
	}{
		{"Router Admin", "false", "Add Router Admin to favourites", "Add to favourites"},
		{"File Browser", "true", "Remove File Browser from favourites", "Remove from favourites"},
		{"ASCII Studio", "false", "Add ASCII Studio to favourites", "Add to favourites"},
	} {
		tile := page.Locator(`.tile[data-name="` + want.name + `"]`)
		star := tile.Locator(".tile-top .tile-status .tile-favorite")
		if err := expect.Locator(star).ToHaveCount(1); err != nil {
			t.Fatalf("%s star count: %v", want.name, err)
		}
		if err := expect.Locator(star).ToBeVisible(); err != nil {
			t.Fatalf("%s star visibility: %v", want.name, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("data-action", "favorite"); err != nil {
			t.Fatalf("%s star data-action: %v", want.name, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("aria-pressed", want.pressed); err != nil {
			t.Fatalf("%s star aria-pressed: %v", want.name, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("aria-label", want.label); err != nil {
			t.Fatalf("%s star aria-label: %v", want.name, err)
		}
		if err := expect.Locator(star).ToHaveAttribute("title", want.title); err != nil {
			t.Fatalf("%s star title: %v", want.name, err)
		}
		if err := expect.Locator(star.Locator("svg")).ToHaveCount(1); err != nil {
			t.Fatalf("%s star SVG: %v", want.name, err)
		}
		if err := expect.Locator(tile).ToHaveAttribute("data-favorite", want.pressed); err != nil {
			t.Fatalf("%s data-favorite: %v", want.name, err)
		}
	}
	starTexts, err := page.Evaluate(`() => Array.from(document.querySelectorAll(".tile-favorite")).map(function (button) { return button.textContent.trim(); })`)
	if err != nil {
		t.Fatalf("read star button text: %v", err)
	}
	var texts []string
	decodePageJSON(t, starTexts, &texts)
	if len(texts) != 3 {
		t.Fatalf("star text samples = %d, want 3", len(texts))
	}
	for _, text := range texts {
		if text != "" {
			t.Fatalf("star button has visible text %q, want an SVG-only button", text)
		}
	}

	if err := expect.Locator(page.Locator(`.tile a.btn .tile-health, .tile a.btn .tile-favorite, .tile a.btn .tile-top`)).ToHaveCount(0); err != nil {
		t.Fatalf("top status cluster rendered inside a.btn: %v", err)
	}

	// Copy URL is retired: neither the button nor its status line may return.
	if err := expect.Locator(page.Locator(".tile-copy")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-copy elements after Copy URL removal: %v", err)
	}
	if err := expect.Locator(page.Locator("#copy-status")).ToHaveCount(0); err != nil {
		t.Fatalf("#copy-status after Copy URL removal: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-host")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-host after the editorial redesign: %v", err)
	}

	// The accent is rendered twice: as the tile attribute the editor reads
	// back, and as the custom property that feeds --tile-accent-ink.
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

	// Hover polish is accent-only ambient light: each tile's .tile > .btn gets
	// a hover box-shadow derived from its --tile-accent with no dark shadow,
	// two different accents produce different glow strings, and moving the
	// pointer away restores the shared base card shadow.
	type tileGlowSnapshot struct {
		BoxShadow string `json:"boxShadow"`
		Hovered   bool   `json:"hovered"`
		Accent    string `json:"accent"`
	}
	readTileGlow := func(selector string) (tileGlowSnapshot, error) {
		value, err := page.Evaluate(`(selector) => {
			const tile = document.querySelector(selector);
			const button = tile ? tile.querySelector(":scope > .btn") : null;
			if (!tile || !button) return null;
			return {
				boxShadow: getComputedStyle(button).boxShadow,
				hovered: tile.matches(":hover"),
				accent: getComputedStyle(tile).getPropertyValue("--tile-accent").trim()
			};
		}`, selector)
		if err != nil {
			return tileGlowSnapshot{}, err
		}
		if value == nil {
			return tileGlowSnapshot{}, fmt.Errorf("missing tile %s or its anchor", selector)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return tileGlowSnapshot{}, err
		}
		var snapshot tileGlowSnapshot
		if err := json.Unmarshal(encoded, &snapshot); err != nil {
			return tileGlowSnapshot{}, err
		}
		return snapshot, nil
	}
	hoverTileGlow := func(selector, name string) (base, hover, resolvedAccent string) {
		if err := page.Mouse().Move(2, 2); err != nil {
			t.Fatalf("park the pointer before the %s glow: %v", name, err)
		}
		waitFor(t, name+" to be unhovered before the glow probe", func() bool {
			snapshot, err := readTileGlow(selector)
			return err == nil && !snapshot.Hovered
		})
		baseSnapshot, err := readTileGlow(selector)
		if err != nil {
			t.Fatalf("read the %s base shadow: %v", name, err)
		}
		if baseSnapshot.BoxShadow == "" {
			t.Fatalf("%s base box-shadow is empty", name)
		}
		if err := page.Locator(selector).Hover(); err != nil {
			t.Fatalf("hover %s: %v", name, err)
		}
		waitFor(t, name+" accent ambient glow on hover", func() bool {
			snapshot, err := readTileGlow(selector)
			return err == nil && snapshot.Hovered &&
				snapshot.BoxShadow != "" &&
				snapshot.BoxShadow != baseSnapshot.BoxShadow
		})
		hoverSnapshot, err := readTileGlow(selector)
		if err != nil {
			t.Fatalf("read the %s hover shadow: %v", name, err)
		}
		if hoverSnapshot.BoxShadow == baseSnapshot.BoxShadow {
			t.Fatalf("%s hover box-shadow did not change from the base shadow: %q", name, hoverSnapshot.BoxShadow)
		}
		lowerHover := strings.ToLower(hoverSnapshot.BoxShadow)
		if strings.Contains(lowerHover, "rgba(0, 0, 0") || strings.Contains(lowerHover, "rgb(0, 0, 0") {
			t.Fatalf("%s hover box-shadow still contains a dark shadow: %q", name, hoverSnapshot.BoxShadow)
		}
		if !strings.Contains(lowerHover, "rgb") && !strings.Contains(lowerHover, "color(") {
			t.Fatalf("%s hover box-shadow has no colour notation: %q", name, hoverSnapshot.BoxShadow)
		}
		if err := page.Mouse().Move(2, 2); err != nil {
			t.Fatalf("move the pointer away from %s: %v", name, err)
		}
		waitFor(t, name+" hover glow to reset on mouse-away", func() bool {
			snapshot, err := readTileGlow(selector)
			return err == nil && !snapshot.Hovered && snapshot.BoxShadow == baseSnapshot.BoxShadow
		})
		resetSnapshot, err := readTileGlow(selector)
		if err != nil {
			t.Fatalf("read the reset %s shadow: %v", name, err)
		}
		if resetSnapshot.BoxShadow != baseSnapshot.BoxShadow {
			t.Fatalf("%s box-shadow after mouse-away = %q, want base %q", name, resetSnapshot.BoxShadow, baseSnapshot.BoxShadow)
		}
		return baseSnapshot.BoxShadow, hoverSnapshot.BoxShadow, hoverSnapshot.Accent
	}
	fbBaseGlow, fbHoverGlow, fbAccent := hoverTileGlow(`.tile[data-name="File Browser"]`, "File Browser")
	asciiBaseGlow, asciiHoverGlow, asciiAccent := hoverTileGlow(`.tile[data-name="ASCII Studio"]`, "ASCII Studio")
	if fbBaseGlow != asciiBaseGlow {
		t.Fatalf("base card shadows differ between tiles: %q vs %q, want the shared base shadow", fbBaseGlow, asciiBaseGlow)
	}
	if !strings.Contains(fbBaseGlow, "rgba(0, 0, 0") {
		t.Fatalf("base card shadow = %q, want the preserved dark --tile-shadow", fbBaseGlow)
	}
	if fbAccent == asciiAccent {
		t.Fatalf("tile accents = %q and %q, want two different accents for the glow comparison", fbAccent, asciiAccent)
	}
	if fbHoverGlow == asciiHoverGlow {
		t.Fatalf("hover ambient glow is identical for different accents (%q): %q", asciiAccent, fbHoverGlow)
	}

	// Plain cards keep the oversized watermark in the raw accent and place
	// the title icon inside the 44px accent-tinted .tile-icon tile.
	asciiArt := page.Locator(`.tile[data-name="ASCII Studio"] .tile-art`)
	if err := expect.Locator(asciiArt).ToBeVisible(); err != nil {
		t.Fatalf("ASCII Studio .tile-art: %v", err)
	}
	if err := expect.Locator(asciiArt.Locator("i")).ToHaveClass("fa-solid fa-font"); err != nil {
		t.Fatalf("ASCII Studio watermark icon: %v", err)
	}
	watermarkColor, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="ASCII Studio"] .tile-art i')).color`)
	if err != nil {
		t.Fatalf("read the ASCII Studio watermark colour: %v", err)
	}
	if watermarkColor != "rgb(255, 136, 0)" {
		t.Fatalf("ASCII Studio watermark colour = %v, want the raw accent rgb(255, 136, 0)", watermarkColor)
	}
	iconParent, err := page.Evaluate(`() => {
		const icon = document.querySelector('.tile[data-name="ASCII Studio"] .icon');
		return icon && icon.parentElement ? icon.parentElement.className : "";
	}`)
	if err != nil {
		t.Fatalf("read the ASCII Studio icon parent: %v", err)
	}
	if iconParent != "tile-icon" {
		t.Fatalf("ASCII Studio .icon parent class = %v, want tile-icon", iconParent)
	}

	// The icon paints with the theme-mixed --tile-accent-ink, not the raw
	// accent, and stays at least 3:1 against the icon tile background.
	if _, err := page.Evaluate(contrastHelperScript); err != nil {
		t.Fatalf("install contrast helpers: %v", err)
	}
	value, err := page.Evaluate(
		`(selector) => window.__doorwardContrastTools.iconInk(selector)`,
		`.tile[data-name="ASCII Studio"]`,
	)
	if err != nil {
		t.Fatalf("read the ASCII Studio icon ink: %v", err)
	}
	var ink struct {
		Ink             string  `json:"ink"`
		IconColor       string  `json:"iconColor"`
		BackgroundColor string  `json:"backgroundColor"`
		Ratio           float64 `json:"ratio"`
	}
	decodePageJSON(t, value, &ink)
	if ink.IconColor != ink.Ink {
		t.Fatalf("ASCII Studio icon colour = %s, want the resolved --tile-accent-ink %s", ink.IconColor, ink.Ink)
	}
	if ink.IconColor == "rgb(255, 136, 0)" {
		t.Fatalf("ASCII Studio icon colour is still the raw accent rgb(255, 136, 0)")
	}
	if ink.Ratio < 3 {
		t.Fatalf("ASCII Studio icon %s on icon tile %s contrast = %.3f, want at least 3:1", ink.IconColor, ink.BackgroundColor, ink.Ratio)
	}
}

// TestTileHealthDots covers the health pill labels, the checked-time line and
// the Home lab/online summary for up, down and unknown services, including the
// plural offline copy and donut percentages.
func TestTileHealthDots(t *testing.T) {
	live := newStub(func(_ *stub, w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	t.Cleanup(live.Close)

	dead := newStub(func(_ *stub, _ http.ResponseWriter, _ *http.Request) {})
	dead.Close()

	srv := startDoorwardWithSeed(t, []seedService{
		{Name: "Reachable", URL: live.URL(), Icon: "fa-solid fa-wifi"},
		{Name: "Unreachable", URL: dead.URL(), Icon: "fa-solid fa-plug"},
		{Name: "Relative", URL: "/relative/", Icon: "fa-solid fa-house"},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	pills := page.Locator(".tile-health")
	if err := expect.Locator(pills).ToHaveCount(3); err != nil {
		t.Fatalf(".tile-health count: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := expect.Locator(pills.Nth(i)).ToBeVisible(); err != nil {
			t.Fatalf(".tile-health %d visibility: %v", i, err)
		}
	}

	// ToHaveAttribute auto-waits for the async fetch, so this exercises the
	// initial refresh rather than the 30-second polling interval.
	for _, want := range []struct {
		name, health, label, aria, title string
	}{
		{"Reachable", "up", "Online", "Reachable: Online", "Online"},
		{"Unreachable", "down", "Offline", "Unreachable: Offline", "Offline"},
		{"Relative", "unknown", "Unknown", "Relative: Health unknown", "Health unknown"},
	} {
		pill := page.Locator(`.tile[data-name="` + want.name + `"] .tile-health`)
		if err := expect.Locator(pill).ToHaveAttribute("data-health", want.health); err != nil {
			t.Fatalf("%s data-health: %v", want.name, err)
		}
		if err := expect.Locator(pill).ToHaveAttribute("role", "img"); err != nil {
			t.Fatalf("%s role: %v", want.name, err)
		}
		if err := expect.Locator(pill).ToHaveAttribute("aria-label", want.aria); err != nil {
			t.Fatalf("%s aria-label: %v", want.name, err)
		}
		if err := expect.Locator(pill).ToHaveAttribute("title", want.title); err != nil {
			t.Fatalf("%s title: %v", want.name, err)
		}
		if err := expect.Locator(pill.Locator(".tile-health-label")).ToHaveText(want.label); err != nil {
			t.Fatalf("%s visible label: %v", want.name, err)
		}
		if err := expect.Locator(page.Locator(`.tile[data-name="` + want.name + `"] .tile-top .tile-status .tile-health`)).ToHaveCount(1); err != nil {
			t.Fatalf("%s health pill inside .tile-top .tile-status: %v", want.name, err)
		}
		if err := expect.Locator(page.Locator(`.tile[data-name="` + want.name + `"] a.btn .tile-health`)).ToHaveCount(0); err != nil {
			t.Fatalf("%s health pill inside a.btn: %v", want.name, err)
		}
		if err := expect.Locator(page.Locator(`.tile[data-name="` + want.name + `"] .tile-checked-text`)).ToHaveText("Checked just now"); err != nil {
			t.Fatalf("%s .tile-checked-text: %v", want.name, err)
		}
	}

	// Mixed state: 1 up, 1 down, 1 unknown. The counts feed the exact summary
	// copy and the donut shows 1/3.
	if err := expect.Locator(page.Locator("#home-online")).ToHaveText("1/3"); err != nil {
		t.Fatalf("#home-online in the mixed state: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-status")).ToHaveText("Some services need attention"); err != nil {
		t.Fatalf("#home-status in the mixed state: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-detail")).ToHaveText("1 service offline · 1 unknown"); err != nil {
		t.Fatalf("#home-detail in the mixed state: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("0"); err != nil {
		t.Fatalf("#home-proxied in the mixed state: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-categories")).ToHaveText("0"); err != nil {
		t.Fatalf("#home-categories in the mixed state: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("0"); err != nil {
		t.Fatalf("#home-favorites in the mixed state: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-donut")).ToHaveAttribute("aria-label", "1 of 3 services online"); err != nil {
		t.Fatalf("#home-donut aria-label in the mixed state: %v", err)
	}
	assertDonutPercents(t, page, 100.0/3.0, 200.0/3.0)

	// Plural offline copy with no online services: two down plus one unknown.
	plural := startDoorwardWithSeed(t, []seedService{
		{Name: "Dead A", URL: dead.URL(), Icon: "fa-solid fa-plug"},
		{Name: "Dead B", URL: dead.URL(), Icon: "fa-solid fa-plug"},
		{Name: "Relative Only", URL: "/relative/", Icon: "fa-solid fa-house"},
	})
	pluralPage := newPage(t, plural.base)
	pluralExpect := newExpect()
	if _, err := pluralPage.Goto("/"); err != nil {
		t.Fatalf("goto / on the plural seed: %v", err)
	}
	if err := pluralExpect.Locator(pluralPage.Locator("#home-online")).ToHaveText("0/3"); err != nil {
		t.Fatalf("#home-online on the plural seed: %v", err)
	}
	if err := pluralExpect.Locator(pluralPage.Locator("#home-status")).ToHaveText("Some services need attention"); err != nil {
		t.Fatalf("#home-status on the plural seed: %v", err)
	}
	if err := pluralExpect.Locator(pluralPage.Locator("#home-detail")).ToHaveText("2 services offline · 1 unknown"); err != nil {
		t.Fatalf("#home-detail on the plural seed: %v", err)
	}
	if err := pluralExpect.Locator(pluralPage.Locator("#home-donut")).ToHaveAttribute("aria-label", "0 of 3 services online"); err != nil {
		t.Fatalf("#home-donut aria-label on the plural seed: %v", err)
	}
	assertDonutPercents(t, pluralPage, 0, 200.0/3.0)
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
	openTileEditor(t, page, tile)
	if err := expect.Locator(page.Locator("#edit-toggle")).ToHaveCount(0); err != nil {
		t.Fatalf("#edit-toggle in the accent flow: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-actions")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-actions in the accent flow: %v", err)
	}

	// beginEdit opens the dialog before its GET /api/services returns; the save
	// button only enables once the record has loaded into the fields.
	save := page.Locator("#service-save")
	waitFor(t, "the ASCII editor to load its current values", func() bool {
		enabled, err := save.IsEnabled()
		return err == nil && enabled
	})
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the accent editor: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-editor")).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy in the accent editor: %v", err)
	}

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
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge after accent save: %v", err)
	}
	asciiStar := tile.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(asciiStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("ASCII Studio star aria-pressed after accent save: %v", err)
	}
	if err := expect.Locator(asciiStar).ToHaveAttribute("aria-label", "Add ASCII Studio to favourites"); err != nil {
		t.Fatalf("ASCII Studio star aria-label after accent save: %v", err)
	}
	accent, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="ASCII Studio"]')).getPropertyValue("--tile-accent").trim()`)
	if err != nil {
		t.Fatalf("read the ASCII Studio tile accent after save: %v", err)
	}
	if accent != "#22cc88" {
		t.Fatalf("ASCII Studio --tile-accent after save = %v, want #22cc88", accent)
	}
	watermarkColor, err := page.Evaluate(`() => getComputedStyle(document.querySelector('.tile[data-name="ASCII Studio"] .tile-art i')).color`)
	if err != nil {
		t.Fatalf("read the ASCII Studio watermark colour after save: %v", err)
	}
	if watermarkColor != "rgb(34, 204, 136)" {
		t.Fatalf("ASCII Studio watermark colour after save = %v, want the raw accent rgb(34, 204, 136)", watermarkColor)
	}

	// The icon paints with the mixed --tile-accent-ink on the accent-tinted
	// .tile-icon background, not the raw accent rgb(34, 204, 136), and keeps
	// at least 3:1 contrast.
	if _, err := page.Evaluate(contrastHelperScript); err != nil {
		t.Fatalf("install contrast helpers: %v", err)
	}
	inkValue, err := page.Evaluate(
		`(selector) => window.__doorwardContrastTools.iconInk(selector)`,
		`.tile[data-name="ASCII Studio"]`,
	)
	if err != nil {
		t.Fatalf("read the ASCII Studio icon ink after save: %v", err)
	}
	var ink struct {
		Ink             string  `json:"ink"`
		IconColor       string  `json:"iconColor"`
		BackgroundColor string  `json:"backgroundColor"`
		Ratio           float64 `json:"ratio"`
	}
	decodePageJSON(t, inkValue, &ink)
	if ink.IconColor != ink.Ink {
		t.Fatalf("ASCII Studio icon colour after save = %s, want the resolved --tile-accent-ink %s", ink.IconColor, ink.Ink)
	}
	if ink.IconColor == "rgb(34, 204, 136)" {
		t.Fatalf("ASCII Studio icon colour after save is still the raw accent rgb(34, 204, 136)")
	}
	if ink.Ratio < 3 {
		t.Fatalf("ASCII Studio icon %s on icon tile %s contrast after save = %.3f, want at least 3:1", ink.IconColor, ink.BackgroundColor, ink.Ratio)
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

// TestTileStartStopCommands covers the single view-mode Start/Stop toggle,
// the marker files their commands write in the stored working directory, the
// editor round trip that changes both commands and the working directory, and
// the health-driven mapping that turns an up service into Stop.
func TestTileStartStopCommands(t *testing.T) {
	workDir := t.TempDir()
	srv := startDoorwardWithSeed(t, []seedService{{
		Name:         "Commanded",
		URL:          "/commanded/",
		Icon:         "fa-solid fa-play",
		StartCommand: "echo started>started.txt",
		StopCommand:  "echo stopped>stopped.txt",
		WorkDir:      workDir,
	}})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	statusText := func() string {
		value, err := page.Evaluate(`() => {
			const el = document.getElementById("run-status");
			return el ? el.textContent : "";
		}`)
		if err != nil {
			return ""
		}
		text, _ := value.(string)
		return text
	}

	// The toggle is a view-mode control: one button on the tile, no Copy URL,
	// and the edit-only actions stay hidden. The unproxied relative seed has
	// unknown health, so the template default offers Start.
	tile := page.Locator(`.tile[data-name="Commanded"]`)
	if err := expect.Locator(tile.Locator(".tile-run")).ToBeVisible(); err != nil {
		t.Fatalf(".tile-run in view mode: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-run-button:visible")).ToHaveCount(1); err != nil {
		t.Fatalf("visible .tile-run-button count in view mode: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-copy")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-copy elements in view mode: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-top .tile-status .tile-favorite")).ToHaveCount(1); err != nil {
		t.Fatalf("Commanded favourite star in view mode: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-favorite")).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("Commanded favourite star initial aria-pressed: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge in Commanded test: %v", err)
	}
	runButton := tile.Locator(".tile-run-button")
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "start"); err != nil {
		t.Fatalf("Commanded initial data-action: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("aria-label", "Start Commanded"); err != nil {
		t.Fatalf("Commanded initial aria-label: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("title", "Start"); err != nil {
		t.Fatalf("Commanded initial title: %v", err)
	}
	if err := expect.Locator(runButton.Locator(".tile-run-label")).ToHaveText("Start"); err != nil {
		t.Fatalf("Commanded initial .tile-run-label: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-bottom .tile-run .tile-run-button")).ToHaveCount(1); err != nil {
		t.Fatalf("Commanded run pill inside .tile-bottom: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-open")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-open in the run-command flow: %v", err)
	}
	for _, gone := range []string{".tile-actions", "#edit-toggle", "#density-toggle", "#add-service", "#online-summary", "#filter-status", ".tile-badge"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s in the run-command flow: %v", gone, err)
		}
	}

	// Hover polish for the run pill: Start keeps its accent hover (never the
	// danger red), while an enabled Stop pill turns red (danger-bg/on-danger).
	type runColorSet struct {
		Color           string `json:"color"`
		BackgroundColor string `json:"backgroundColor"`
		BorderColor     string `json:"borderColor"`
	}
	readRunColors := func() (runColorSet, error) {
		value, err := page.Evaluate(`() => {
			const button = document.querySelector('.tile[data-name="Commanded"] .tile-run-button');
			if (!button) return null;
			const style = getComputedStyle(button);
			return {
				color: style.color,
				backgroundColor: style.backgroundColor,
				borderColor: style.borderColor
			};
		}`)
		if err != nil {
			return runColorSet{}, err
		}
		var colors runColorSet
		if value == nil {
			return colors, fmt.Errorf("missing Commanded run button")
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return colors, err
		}
		if err := json.Unmarshal(encoded, &colors); err != nil {
			return colors, err
		}
		return colors, nil
	}
	const dangerRed = "rgb(179, 38, 30)"
	if err := page.Mouse().Move(2, 2); err != nil {
		t.Fatalf("park the pointer before the Start hover: %v", err)
	}
	startBase, err := readRunColors()
	if err != nil {
		t.Fatalf("read the Start baseline colours: %v", err)
	}
	if err := runButton.Hover(); err != nil {
		t.Fatalf("hover the Start pill: %v", err)
	}
	waitFor(t, "the Start pill to be hovered", func() bool {
		value, err := page.Evaluate(`() => {
			const button = document.querySelector('.tile[data-name="Commanded"] .tile-run-button');
			return !!button && button.matches(":hover");
		}`)
		hovered, _ := value.(bool)
		return err == nil && hovered
	})
	startHover, err := readRunColors()
	if err != nil {
		t.Fatalf("read the Start hover colours: %v", err)
	}
	if startHover.BackgroundColor == dangerRed || startHover.BorderColor == dangerRed || startHover.Color == "rgb(255, 255, 255)" {
		t.Fatalf("Start hover colours = %+v, want accent hover rather than danger red", startHover)
	}
	if err := page.Mouse().Move(2, 2); err != nil {
		t.Fatalf("move the pointer away from Start: %v", err)
	}
	waitFor(t, "the Start hover colours to clear", func() bool {
		colors, err := readRunColors()
		if err != nil {
			return false
		}
		return colors == startBase
	})

	// Clicking the single toggle starts the stored command; the status line,
	// marker file and optimistic Stop state are the observable outcomes.
	if err := runButton.Click(); err != nil {
		t.Fatalf("click Start on Commanded: %v", err)
	}
	waitFor(t, "#run-status to report Started Commanded.", func() bool {
		return strings.Contains(statusText(), "Started Commanded.")
	})
	waitFor(t, "started.txt to contain started", func() bool {
		data, err := os.ReadFile(filepath.Join(workDir, "started.txt"))
		return err == nil && strings.Contains(string(data), "started")
	})
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "stop"); err != nil {
		t.Fatalf("Commanded data-action after start: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("aria-label", "Stop Commanded"); err != nil {
		t.Fatalf("Commanded aria-label after start: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("title", "Stop"); err != nil {
		t.Fatalf("Commanded title after start: %v", err)
	}
	if err := expect.Locator(runButton.Locator(".tile-run-label")).ToHaveText("Stop"); err != nil {
		t.Fatalf("Commanded .tile-run-label after start: %v", err)
	}
	stopIcon, err := page.Evaluate(`() => {
		const button = document.querySelector('.tile[data-name="Commanded"] .tile-run-button');
		if (!button) return null;
		return {
			start: getComputedStyle(button.querySelector(".tile-run-icon-start")).display,
			stop: getComputedStyle(button.querySelector(".tile-run-icon-stop")).display
		};
	}`)
	if err != nil {
		t.Fatalf("read the Commanded run icons after start: %v", err)
	}
	var icons struct {
		Start string `json:"start"`
		Stop  string `json:"stop"`
	}
	decodePageJSON(t, stopIcon, &icons)
	if icons.Start != "none" || icons.Stop == "none" {
		t.Fatalf("Commanded run icon display after start = start %q stop %q, want start none and stop visible", icons.Start, icons.Stop)
	}

	// The Stop pill turns red on fine-pointer hover: on-danger text and
	// danger-bg background/border, then clears when the pointer moves away.
	if err := page.Mouse().Move(2, 2); err != nil {
		t.Fatalf("park the pointer before the Stop hover: %v", err)
	}
	waitFor(t, "the Stop pill to be unhovered before the base probe", func() bool {
		value, err := page.Evaluate(`() => {
			const button = document.querySelector('.tile[data-name="Commanded"] .tile-run-button');
			return !!button && !button.matches(":hover");
		}`)
		unhovered, _ := value.(bool)
		return err == nil && unhovered
	})
	// Let the 0.15s background/border/color transition settle before recording
	// the baseline so reset comparisons use the final resting values.
	page.WaitForTimeout(250)
	stopBase, err := readRunColors()
	if err != nil {
		t.Fatalf("read the Stop baseline colours: %v", err)
	}
	if stopBase.BackgroundColor == dangerRed || stopBase.BorderColor == dangerRed {
		t.Fatalf("Stop baseline colours = %+v, want not danger red", stopBase)
	}
	if err := runButton.Hover(); err != nil {
		t.Fatalf("hover the Stop pill: %v", err)
	}
	waitFor(t, "the Stop pill to turn danger red on hover", func() bool {
		colors, err := readRunColors()
		return err == nil &&
			colors.Color == "rgb(255, 255, 255)" &&
			colors.BackgroundColor == dangerRed &&
			colors.BorderColor == dangerRed
	})
	stopHover, err := readRunColors()
	if err != nil {
		t.Fatalf("read the Stop hover colours: %v", err)
	}
	if stopHover.Color != "rgb(255, 255, 255)" ||
		stopHover.BackgroundColor != dangerRed ||
		stopHover.BorderColor != dangerRed {
		t.Fatalf("Stop hover colours = %+v, want white text and danger-red background/border", stopHover)
	}
	if err := page.Mouse().Move(2, 2); err != nil {
		t.Fatalf("move the pointer away from Stop: %v", err)
	}
	waitFor(t, "the Stop hover colours to clear", func() bool {
		colors, err := readRunColors()
		return err == nil && colors == stopBase
	})

	// Clicking the same toggle again stops the service and flips it back to
	// Start.
	if err := runButton.Click(); err != nil {
		t.Fatalf("click Stop on Commanded: %v", err)
	}
	waitFor(t, "#run-status to report Stopped Commanded.", func() bool {
		return strings.Contains(statusText(), "Stopped Commanded.")
	})
	waitFor(t, "stopped.txt to contain stopped", func() bool {
		data, err := os.ReadFile(filepath.Join(workDir, "stopped.txt"))
		return err == nil && strings.Contains(string(data), "stopped")
	})
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "start"); err != nil {
		t.Fatalf("Commanded data-action after stop: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("aria-label", "Start Commanded"); err != nil {
		t.Fatalf("Commanded aria-label after stop: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("title", "Start"); err != nil {
		t.Fatalf("Commanded title after stop: %v", err)
	}
	if err := expect.Locator(runButton.Locator(".tile-run-label")).ToHaveText("Start"); err != nil {
		t.Fatalf("Commanded .tile-run-label after stop: %v", err)
	}

	// Edit round trip from the tile's context menu: the editor preloads the
	// stored values, then saves new commands and a new working directory.
	openTileEditor(t, page, tile)
	if err := expect.Locator(tile.Locator(".tile-run-button:visible")).ToHaveCount(1); err != nil {
		t.Fatalf("Commanded .tile-run-button while editing from its menu: %v", err)
	}
	if err := expect.Locator(tile.Locator(".tile-open")).ToHaveCount(0); err != nil {
		t.Fatalf("Commanded .tile-open while editing from its menu: %v", err)
	}
	save := page.Locator("#service-save")
	waitFor(t, "the Commanded editor to load its current values", func() bool {
		enabled, err := save.IsEnabled()
		return err == nil && enabled
	})
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the Commanded editor: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-editor")).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy in the Commanded editor: %v", err)
	}
	for _, field := range []struct{ selector, want string }{
		{"#service-start-command", "echo started>started.txt"},
		{"#service-stop-command", "echo stopped>stopped.txt"},
		{"#service-workdir", workDir},
	} {
		value, err := page.Locator(field.selector).InputValue()
		if err != nil {
			t.Fatalf("read %s: %v", field.selector, err)
		}
		if value != field.want {
			t.Fatalf("%s preloaded = %q, want %q", field.selector, value, field.want)
		}
	}

	editedDir := t.TempDir()
	for _, field := range []struct{ selector, value string }{
		{"#service-start-command", "echo edited>edited.txt"},
		{"#service-stop-command", "echo halted>halted.txt"},
		{"#service-workdir", editedDir},
	} {
		if err := page.Locator(field.selector).Fill(field.value); err != nil {
			t.Fatalf("fill %s: %v", field.selector, err)
		}
	}

	// A marker set now vanishes with the old JS realm, so waiting for it to
	// disappear proves the PUT reached disk before services.json is read below.
	if _, err := page.Evaluate(`() => { window.__doorwardBeforeCommandSave = true; }`); err != nil {
		t.Fatalf("mark the page before save: %v", err)
	}
	if err := save.Click(); err != nil {
		t.Fatalf("click save on Commanded tile: %v", err)
	}
	if _, err := page.WaitForFunction("() => window.__doorwardBeforeCommandSave === undefined", nil); err != nil {
		t.Fatalf("wait for the dashboard reload after save: %v", err)
	}

	tile = page.Locator(`.tile[data-name="Commanded"]`)
	for _, attr := range []struct{ name, want string }{
		{"data-start-command", "echo edited>edited.txt"},
		{"data-stop-command", "echo halted>halted.txt"},
		{"data-workdir", editedDir},
	} {
		if err := expect.Locator(tile).ToHaveAttribute(attr.name, attr.want); err != nil {
			t.Fatalf("Commanded %s after save: %v", attr.name, err)
		}
	}

	path := servicesFile(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s after save: %v", path, err)
	}
	// Go's JSON encoder HTML-escapes > as \u003e in services.json, so compare
	// the raw entries through the same encoding and decode them for exact values.
	for _, field := range []struct{ key, value string }{
		{"startCommand", "echo edited>edited.txt"},
		{"stopCommand", "echo halted>halted.txt"},
		{"workDir", editedDir},
	} {
		encoded, err := json.Marshal(field.value)
		if err != nil {
			t.Fatalf("encode %s: %v", field.key, err)
		}
		want := `"` + field.key + `": ` + string(encoded)
		if !strings.Contains(string(data), want) {
			t.Fatalf("%s after save = %s, want it to contain %s", path, data, want)
		}
	}
	var persisted []seedService
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("decode %s after save: %v", path, err)
	}
	if len(persisted) != 1 {
		t.Fatalf("%s after save has %d services, want 1", path, len(persisted))
	}
	if got := persisted[0]; got.StartCommand != "echo edited>edited.txt" ||
		got.StopCommand != "echo halted>halted.txt" || got.WorkDir != editedDir {
		t.Fatalf("persisted commands/workDir = %q / %q / %q, want edited commands and %q",
			got.StartCommand, got.StopCommand, got.WorkDir, editedDir)
	}

	// The reloaded tile shows the single toggle again and starts the saved
	// command in the new working directory.
	if err := expect.Locator(tile.Locator(".tile-run-button:visible")).ToHaveCount(1); err != nil {
		t.Fatalf("visible .tile-run-button count after reload: %v", err)
	}
	runButton = tile.Locator(".tile-run-button")
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "start"); err != nil {
		t.Fatalf("Commanded data-action after reload: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("aria-label", "Start Commanded"); err != nil {
		t.Fatalf("Commanded aria-label after reload: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("title", "Start"); err != nil {
		t.Fatalf("Commanded title after reload: %v", err)
	}
	if err := expect.Locator(runButton.Locator(".tile-run-label")).ToHaveText("Start"); err != nil {
		t.Fatalf("Commanded .tile-run-label after reload: %v", err)
	}
	if err := runButton.Click(); err != nil {
		t.Fatalf("click Start after the command edit: %v", err)
	}
	waitFor(t, "#run-status to report Started Commanded. after the edit", func() bool {
		return strings.Contains(statusText(), "Started Commanded.")
	})
	waitFor(t, "edited.txt to contain edited", func() bool {
		data, err := os.ReadFile(filepath.Join(editedDir, "edited.txt"))
		return err == nil && strings.Contains(string(data), "edited")
	})

	// Health drives the toggle: a proxied service whose target answers below
	// 500 is up, so the single button offers Stop on load rather than the
	// template's Start default.
	fb, _ := newStubs(t)
	liveDir := t.TempDir()
	live := startDoorwardWithSeed(t, []seedService{{
		Name:         "Live Commanded",
		URL:          "/live/",
		Icon:         "fa-solid fa-play",
		StartCommand: "echo started>started.txt",
		StopCommand:  "echo stopped>stopped.txt",
		WorkDir:      liveDir,
		Proxy:        "/live",
		Target:       fb.URL(),
	}})
	livePage := newPage(t, live.base)
	liveExpect := newExpect()
	if _, err := livePage.Goto("/"); err != nil {
		t.Fatalf("goto / on the live seeded doorward: %v", err)
	}
	liveTile := livePage.Locator(`.tile[data-name="Live Commanded"]`)
	liveButton := liveTile.Locator(".tile-run-button")
	if err := liveExpect.Locator(liveTile.Locator(".tile-run-button")).ToHaveCount(1); err != nil {
		t.Fatalf("visible .tile-run-button count on the live seed: %v", err)
	}
	if err := liveExpect.Locator(liveTile.Locator(".tile-health")).ToHaveAttribute("data-health", "up"); err != nil {
		t.Fatalf("Live Commanded data-health: %v", err)
	}
	if err := liveExpect.Locator(liveButton).ToHaveAttribute("data-action", "stop"); err != nil {
		t.Fatalf("health up should map the single toggle to Stop: %v", err)
	}
	if err := liveExpect.Locator(liveButton).ToHaveAttribute("aria-label", "Stop Live Commanded"); err != nil {
		t.Fatalf("Live Commanded aria-label after health up: %v", err)
	}
	if err := liveExpect.Locator(liveButton).ToHaveAttribute("title", "Stop"); err != nil {
		t.Fatalf("Live Commanded title after health up: %v", err)
	}
	if err := liveExpect.Locator(liveButton.Locator(".tile-run-label")).ToHaveText("Stop"); err != nil {
		t.Fatalf("Live Commanded .tile-run-label after health up: %v", err)
	}
}

// TestThemeToggleAndPersistence covers the header theme toggle: the dark
// default, the light switch with stored persistence across reloads, and
// theme.js loading in <head> before the stylesheets so the saved theme is
// applied before first paint.
func TestThemeToggleAndPersistence(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	orderValue, err := page.Evaluate(`() => {
		var children = Array.prototype.slice.call(document.head.children);
		var scripts = [];
		var sheets = [];
		for (var i = 0; i < children.length; i++) {
			var el = children[i];
			if (el.tagName === "SCRIPT" && (el.getAttribute("src") || "") === "/js/theme.js") {
				scripts.push(i);
			}
			if (el.tagName === "LINK" && (el.getAttribute("rel") || "").toLowerCase() === "stylesheet") {
				sheets.push({ index: i, href: el.getAttribute("href") || "" });
			}
		}
		return { scripts: scripts, sheets: sheets };
	}`)
	if err != nil {
		t.Fatalf("inspect the document head: %v", err)
	}
	var order struct {
		Scripts []int `json:"scripts"`
		Sheets  []struct {
			Index int    `json:"index"`
			Href  string `json:"href"`
		} `json:"sheets"`
	}
	decodePageJSON(t, orderValue, &order)
	if len(order.Scripts) != 1 {
		t.Fatalf("head has %d <script src=/js/theme.js> elements at %v, want exactly 1", len(order.Scripts), order.Scripts)
	}
	seenSheets := map[string]bool{}
	for _, sheet := range order.Sheets {
		if sheet.Index < order.Scripts[0] {
			t.Fatalf("stylesheet %s at head index %d loads before theme.js at index %d", sheet.Href, sheet.Index, order.Scripts[0])
		}
		seenSheets[sheet.Href] = true
	}
	for _, want := range []string{"/css/icons.css", "/css/style.css"} {
		if !seenSheets[want] {
			t.Fatalf("document head stylesheets %v do not include %s", order.Sheets, want)
		}
	}

	toggle := page.Locator("#theme-toggle")
	if err := expect.Locator(toggle).ToBeVisible(); err != nil {
		t.Fatalf("#theme-toggle on initial load: %v", err)
	}
	if err := expect.Locator(page.Locator(".dashboard-subtitle")).ToHaveText("Home lab"); err != nil {
		t.Fatalf(".dashboard-subtitle on initial load: %v", err)
	}

	initial := themeExpectation{
		theme:          "dark",
		defaultStored:  true,
		label:          "Switch to light theme",
		sunVisible:     true,
		moonVisible:    false,
		bodyBackground: "rgb(30, 32, 35)",
		colorScheme:    "dark",
	}
	checkThemeSnapshot(t, "initial load", readThemeSnapshot(t, page), initial)

	// Switching to light updates the root attribute, storage, labels, icons,
	// body background and computed color-scheme.
	if err := toggle.Click(); err != nil {
		t.Fatalf("click #theme-toggle to light: %v", err)
	}
	light := themeExpectation{
		theme:          "light",
		stored:         "light",
		label:          "Switch to dark theme",
		sunVisible:     false,
		moonVisible:    true,
		bodyBackground: "rgb(242, 244, 246)",
		colorScheme:    "light",
	}
	checkThemeSnapshot(t, "after clicking to light", readThemeSnapshot(t, page), light)

	// The saved theme survives a reload: theme.js reads localStorage and sets
	// the root attribute before the stylesheets apply.
	if _, err := page.Reload(); err != nil {
		t.Fatalf("reload with light theme: %v", err)
	}
	if err := expect.Locator(toggle).ToBeVisible(); err != nil {
		t.Fatalf("#theme-toggle after light reload: %v", err)
	}
	checkThemeSnapshot(t, "after reloading light", readThemeSnapshot(t, page), light)

	// Toggling back stores dark explicitly and reloads dark.
	if err := toggle.Click(); err != nil {
		t.Fatalf("click #theme-toggle back to dark: %v", err)
	}
	dark := themeExpectation{
		theme:          "dark",
		stored:         "dark",
		label:          "Switch to light theme",
		sunVisible:     true,
		moonVisible:    false,
		bodyBackground: "rgb(30, 32, 35)",
		colorScheme:    "dark",
	}
	checkThemeSnapshot(t, "after clicking back to dark", readThemeSnapshot(t, page), dark)

	if _, err := page.Reload(); err != nil {
		t.Fatalf("reload with dark theme: %v", err)
	}
	if err := expect.Locator(toggle).ToBeVisible(); err != nil {
		t.Fatalf("#theme-toggle after dark reload: %v", err)
	}
	checkThemeSnapshot(t, "after reloading dark", readThemeSnapshot(t, page), dark)
}

// TestThemeContrastWCAG audits a representative dashboard in both themes. It
// composites alpha backgrounds by walking ancestors, applies WCAG 2.x relative
// luminance and checks normal text at 4.5:1, large text at 3:1 and non-text
// indicators at 3:1, then writes the full matrix to the verification report.
func TestThemeContrastWCAG(t *testing.T) {
	fb, _ := newStubs(t)
	workDir := t.TempDir()
	srv := startDoorwardWithSeed(t, []seedService{
		{
			Name:        "Accent Note",
			URL:         "/accent/",
			Icon:        "fa-solid fa-star",
			Description: "Warm palette sample for text wrapping.",
			Accent:      "#feba6c",
			Category:    "Reference",
			Favorite:    true,
		},
		{
			Name:         "Proxied Run",
			URL:          "/proxied/",
			Icon:         "fa-solid fa-folder",
			Accent:       "#409fa5",
			Proxy:        "/proxied",
			Target:       fb.URL(),
			StartCommand: "echo started>started.txt",
			StopCommand:  "echo stopped>stopped.txt",
			WorkDir:      workDir,
		},
		{
			Name: "Plain Default",
			URL:  "/plain/",
			Icon: "fa-solid fa-house",
		},
		{
			Name:     "Cover Card",
			URL:      "/cover/",
			Icon:     "fa-solid fa-image",
			Accent:   "#7aa2f7",
			Category: "Cover",
			Cover:    contrastCoverDataURL,
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}
	if _, err := page.Evaluate(contrastHelperScript); err != nil {
		t.Fatalf("install contrast helpers: %v", err)
	}

	// Wait for the proxied tile to come up, then drive the toggle once so the
	// run status line carries visible text for the audit.
	proxied := page.Locator(`.tile[data-name="Proxied Run"]`)
	if err := expect.Locator(proxied.Locator(".tile-health")).ToHaveAttribute("data-health", "up"); err != nil {
		t.Fatalf("Proxied Run data-health: %v", err)
	}
	runButton := proxied.Locator(".tile-run-button")
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "stop"); err != nil {
		t.Fatalf("Proxied Run initial data-action: %v", err)
	}
	if err := runButton.Click(); err != nil {
		t.Fatalf("click the proxied run toggle: %v", err)
	}
	waitFor(t, "#run-status to report Stopped Proxied Run.", func() bool {
		text, err := page.Locator("#run-status").TextContent()
		return err == nil && strings.Contains(text, "Stopped Proxied Run.")
	})
	waitFor(t, "the proxied run toggle to settle back on Stop", func() bool {
		action, err := runButton.GetAttribute("data-action")
		if err != nil || action != "stop" {
			return false
		}
		enabled, err := runButton.IsEnabled()
		return err == nil && enabled
	})
	waitFor(t, "stopped.txt from the contrast seed", func() bool {
		data, err := os.ReadFile(filepath.Join(workDir, "stopped.txt"))
		return err == nil && strings.Contains(string(data), "stopped")
	})

	themeRows := map[string][]contrastRow{}
	var allRows []contrastRow
	for _, theme := range []string{"dark", "light"} {
		if theme == "light" {
			if err := page.Locator("#theme-toggle").Click(); err != nil {
				t.Fatalf("click #theme-toggle to light: %v", err)
			}
			if _, err := page.WaitForFunction(`() => document.documentElement.dataset.theme === "light"`, nil); err != nil {
				t.Fatalf("wait for the light theme: %v", err)
			}
		}
		current, err := page.Evaluate(`() => document.documentElement.dataset.theme`)
		if err != nil {
			t.Fatalf("read dataset.theme for the %s audit: %v", theme, err)
		}
		if current != theme {
			t.Fatalf("active theme = %v, want %s", current, theme)
		}
		// Park the pointer outside the tiles so hover polish never biases the
		// measured palette.
		if err := page.Mouse().Move(2, 2); err != nil {
			t.Fatalf("move the pointer away before the %s audit: %v", theme, err)
		}

		rows := auditContrast(t, page, theme, contrastViewSpecs)

		// Empty-space context menu: Add new tile and Reorder tiles items.
		rightClickEmptyMain(t, page)
		if err := expect.Locator(page.Locator("#context-menu")).ToBeVisible(); err != nil {
			t.Fatalf("#context-menu (empty space) during the %s audit: %v", theme, err)
		}
		rows = append(rows, auditContrast(t, page, theme, contrastContextEmptySpecs)...)
		if err := page.Keyboard().Press("Escape"); err != nil {
			t.Fatalf("close the empty-space context menu during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#context-menu")).ToBeHidden(); err != nil {
			t.Fatalf("#context-menu after Escape during the %s audit: %v", theme, err)
		}

		// Tile context menu: normal Edit tile and danger Remove tile items.
		rightClickTile(t, page, page.Locator(`.tile[data-name="Accent Note"]`))
		if err := expect.Locator(page.Locator("#context-menu")).ToBeVisible(); err != nil {
			t.Fatalf("#context-menu (tile) during the %s audit: %v", theme, err)
		}
		rows = append(rows, auditContrast(t, page, theme, contrastContextSpecs)...)
		if err := page.Keyboard().Press("Escape"); err != nil {
			t.Fatalf("close the tile context menu during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#context-menu")).ToBeHidden(); err != nil {
			t.Fatalf("#context-menu after tile Escape during the %s audit: %v", theme, err)
		}

		// Editor opened from Edit tile.
		openTileEditor(t, page, page.Locator(`.tile[data-name="Accent Note"]`))
		if err := expect.Locator(page.Locator("#service-editor")).ToBeVisible(); err != nil {
			t.Fatalf("#service-editor during the %s audit: %v", theme, err)
		}
		waitFor(t, "the Accent Note editor during the audit to load", func() bool {
			enabled, err := page.Locator("#service-save").IsEnabled()
			return err == nil && enabled
		})
		rows = append(rows, auditContrast(t, page, theme, contrastEditorSpecs)...)
		if err := page.Locator("#service-cancel").Click(); err != nil {
			t.Fatalf("close the editor during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#service-editor")).ToBeHidden(); err != nil {
			t.Fatalf("#service-editor after cancel during the %s audit: %v", theme, err)
		}

		// Confirm dialog opened from Remove tile.
		rightClickTile(t, page, page.Locator(`.tile[data-name="Plain Default"]`))
		clickContextAction(t, page, "remove")
		if err := expect.Locator(page.Locator("#confirm-dialog")).ToBeVisible(); err != nil {
			t.Fatalf("#confirm-dialog during the %s audit: %v", theme, err)
		}
		rows = append(rows, auditContrast(t, page, theme, contrastConfirmSpecs)...)
		if err := page.Locator("#confirm-cancel").Click(); err != nil {
			t.Fatalf("cancel the confirm dialog during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#confirm-dialog")).ToBeHidden(); err != nil {
			t.Fatalf("#confirm-dialog after cancel during the %s audit: %v", theme, err)
		}

		if err := page.Locator("#shortcuts-help").Click(); err != nil {
			t.Fatalf("open the shortcuts dialog during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#shortcuts-dialog")).ToBeVisible(); err != nil {
			t.Fatalf("#shortcuts-dialog during the %s audit: %v", theme, err)
		}
		rows = append(rows, auditContrast(t, page, theme, contrastShortcutsSpecs)...)
		if err := page.Locator("#shortcuts-close").Click(); err != nil {
			t.Fatalf("close the shortcuts dialog during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#shortcuts-dialog")).ToBeHidden(); err != nil {
			t.Fatalf("#shortcuts-dialog after close during the %s audit: %v", theme, err)
		}

		// Reorder mode: the floating Done button against its accent surface.
		enterReorderMode(t, page)
		if err := expect.Locator(page.Locator("#reorder-done")).ToBeVisible(); err != nil {
			t.Fatalf("#reorder-done during the %s audit: %v", theme, err)
		}
		rows = append(rows, auditContrast(t, page, theme, contrastReorderSpecs)...)
		if err := page.Locator("#reorder-done").Click(); err != nil {
			t.Fatalf("click #reorder-done during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("body")).Not().ToContainClass("is-reorder-mode"); err != nil {
			t.Fatalf("body.is-reorder-mode after Done during the %s audit: %v", theme, err)
		}
		if err := expect.Locator(page.Locator("#reorder-done")).ToBeHidden(); err != nil {
			t.Fatalf("#reorder-done after Done during the %s audit: %v", theme, err)
		}

		themeRows[theme] = rows
		allRows = append(allRows, rows...)
	}

	failures := make([]contrastFailure, 0)
	for _, row := range allRows {
		if !row.Pass {
			failures = append(failures, contrastFailure{
				Theme:      row.Theme,
				Key:        row.Key,
				Label:      row.Label,
				Selector:   row.Selector,
				Foreground: row.Foreground,
				Background: row.Background,
				Ratio:      row.Ratio,
				Required:   row.Required,
				Kind:       row.Kind,
			})
		}
	}
	report := contrastReport{
		Test:        "TestThemeContrastWCAG",
		Standard:    "WCAG 2.2 AA relative-luminance contrast with alpha-composited backgrounds",
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Thresholds: contrastThresholds{
			NormalText:          4.5,
			LargeText:           3.0,
			NonText:             3.0,
			LargeTextDefinition: "font-size >= 24px, or >= 18.66px with font-weight >= 700",
		},
		Themes:   map[string]contrastThemeReport{},
		Rows:     allRows,
		Failures: failures,
	}
	for _, theme := range []string{"dark", "light"} {
		report.Themes[theme] = contrastThemeReport{
			Rows:    themeRows[theme],
			Summary: summarizeContrast(themeRows[theme]),
		}
	}
	report.Summary = summarizeContrast(allRows)
	reportPath := writeContrastReport(t, report)

	for _, theme := range []string{"dark", "light"} {
		summary := report.Themes[theme].Summary
		t.Logf("theme=%s %s: %d/%d pairs pass, failed=%d, min=%.3f, minText=%.3f, minNonText=%.3f",
			theme, summary.Status, summary.Passed, summary.Total, summary.Failed,
			summary.MinRatio, summary.MinTextRatio, summary.MinNonTextRatio)
		for _, row := range themeRows[theme] {
			t.Logf("[%s] %-24s kind=%-8s req=%.1f ratio=%6.3f %s fg=%s bg=%s (%s)",
				theme, row.Key, row.Kind, row.Required, row.Ratio, row.Status,
				row.Foreground, row.Background, row.Selector)
		}
	}
	t.Logf("contrast report written to %s", reportPath)

	if len(failures) > 0 {
		lines := make([]string, 0, len(failures))
		for _, failure := range failures {
			lines = append(lines, fmt.Sprintf("[%s] %s (%s) fg=%s bg=%s ratio=%.3f required=%.1f",
				failure.Theme, failure.Label, failure.Selector, failure.Foreground,
				failure.Background, failure.Ratio, failure.Required))
		}
		t.Fatalf("%d contrast pair(s) below WCAG 2.2 AA threshold:\n%s",
			len(failures), strings.Join(lines, "\n"))
	}
}

// TestHomeLabSummaryAndEditorialCards covers the all-up Home lab summary,
// route labels, fallback art/top/bottom anatomy, the single labelled run pill
// and cover card, plus the incomplete and all-unknown summary copy.
func TestHomeLabSummaryAndEditorialCards(t *testing.T) {
	fb, ascii := newStubs(t)
	workDir := t.TempDir()
	srv := startDoorwardWithSeed(t, []seedService{
		{
			Name:         "File Browser",
			URL:          "/filebrowser",
			Icon:         "fa-solid fa-folder",
			Description:  "Browse shared files.",
			Category:     "Tools",
			Favorite:     true,
			Proxy:        "/filebrowser",
			Target:       fb.URL(),
			StartCommand: "echo started>started.txt",
			StopCommand:  "echo stopped>stopped.txt",
			WorkDir:      workDir,
		},
		{
			Name:        "ASCII Studio",
			URL:         "/ascii/",
			Icon:        "fa-solid fa-font",
			Description: "Retro text studio.",
			Category:    "Creative",
			Cover:       contrastCoverDataURL,
			Proxy:       "/ascii",
			Target:      ascii.URL(),
			Redirect:    true,
		},
	})
	page := newPage(t, srv.base)
	expect := newExpect()

	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// Both proxied targets answer below 500, so every tile comes up.
	for _, name := range []string{"File Browser", "ASCII Studio"} {
		tile := page.Locator(`.tile[data-name="` + name + `"]`)
		if err := expect.Locator(tile.Locator(".tile-health")).ToHaveAttribute("data-health", "up"); err != nil {
			t.Fatalf("%s data-health: %v", name, err)
		}
		if err := expect.Locator(tile.Locator(".tile-health")).ToHaveAttribute("aria-label", name+": Online"); err != nil {
			t.Fatalf("%s health aria-label: %v", name, err)
		}
		if err := expect.Locator(tile.Locator(".tile-health-label")).ToHaveText("Online"); err != nil {
			t.Fatalf("%s health visible label: %v", name, err)
		}
		if err := expect.Locator(tile.Locator(".tile-checked-text")).ToHaveText("Checked just now"); err != nil {
			t.Fatalf("%s checked text: %v", name, err)
		}
	}

	// All-proxied all-up Home lab summary and tools chips.
	if err := expect.Locator(page.Locator("#home-online")).ToHaveText("2/2"); err != nil {
		t.Fatalf("#home-online: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-status")).ToHaveText("All systems nominal"); err != nil {
		t.Fatalf("#home-status: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-detail")).ToHaveText("Every proxied service answered its last health check."); err != nil {
		t.Fatalf("#home-detail: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-proxied")).ToHaveText("2"); err != nil {
		t.Fatalf("#home-proxied: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-card .home-row").First()).ToContainText("Proxied services"); err != nil {
		t.Fatalf("Home lab Proxied services row: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-categories")).ToHaveText("2"); err != nil {
		t.Fatalf("#home-categories: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-favorites")).ToHaveText("1"); err != nil {
		t.Fatalf("#home-favorites: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-card")).ToHaveAttribute("aria-label", "Home lab summary"); err != nil {
		t.Fatalf("#home-card aria-label: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-card .home-head h3")).ToHaveText("Home lab"); err != nil {
		t.Fatalf(".home-head h3: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-card .home-live")).ToContainText("Live"); err != nil {
		t.Fatalf(".home-live: %v", err)
	}
	if err := expect.Locator(page.Locator("#home-donut")).ToHaveAttribute("aria-label", "2 of 2 services online"); err != nil {
		t.Fatalf("#home-donut aria-label: %v", err)
	}
	assertDonutPercents(t, page, 100, 100)

	// Sidebar counts and category nav items are derived from the rendered tiles.
	sidebar := page.Locator("#dashboard-sidebar")
	if err := expect.Locator(sidebar.Locator("#count-all")).ToHaveText("2"); err != nil {
		t.Fatalf("#count-all: %v", err)
	}
	if err := expect.Locator(sidebar.Locator("#count-favorites")).ToHaveText("1"); err != nil {
		t.Fatalf("#count-favorites: %v", err)
	}
	for _, category := range []struct{ name, icon string }{
		{"Tools", "fa-solid fa-folder"},
		{"Creative", "fa-solid fa-font"},
	} {
		nav := page.Locator(`.nav-category[data-category="` + category.name + `"]`)
		if err := expect.Locator(nav).ToHaveCount(1); err != nil {
			t.Fatalf("%s nav category: %v", category.name, err)
		}
		if err := expect.Locator(nav.Locator(".nav-left .nav-ico i")).ToHaveClass(category.icon); err != nil {
			t.Fatalf("%s nav category icon: %v", category.name, err)
		}
		if err := expect.Locator(nav.Locator(".nav-label")).ToHaveText(category.name); err != nil {
			t.Fatalf("%s nav category label: %v", category.name, err)
		}
		if err := expect.Locator(nav.Locator(".nav-count")).ToHaveText("1"); err != nil {
			t.Fatalf("%s nav category count: %v", category.name, err)
		}
	}

	// Plain tile anatomy: generated fallback art, exact class="btn", route and
	// checked meta, top pills outside the anchor and a single labelled run pill.
	plain := page.Locator(`.tile[data-name="File Browser"]`)
	plainAnchor := plain.Locator("a.btn")
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge on the editorial dashboard: %v", err)
	}
	if err := expect.Locator(plainAnchor).ToHaveAttribute("class", "btn"); err != nil {
		t.Fatalf("File Browser anchor class: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-art")).ToHaveCount(1); err != nil {
		t.Fatalf("File Browser .tile-art: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-art i")).ToHaveClass("fa-solid fa-folder"); err != nil {
		t.Fatalf("File Browser watermark icon: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-cover")).ToHaveCount(0); err != nil {
		t.Fatalf("File Browser .tile-cover: %v", err)
	}
	if err := expect.Locator(plainAnchor.Locator(".icon")).ToHaveCount(1); err != nil {
		t.Fatalf("File Browser anchor .icon count: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-icon .icon")).ToHaveClass("fa-solid fa-folder icon"); err != nil {
		t.Fatalf("File Browser tile icon: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-title .name")).ToHaveText("File Browser"); err != nil {
		t.Fatalf("File Browser .name: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-info .tile-description")).ToHaveText("Browse shared files."); err != nil {
		t.Fatalf("File Browser .tile-description: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-meta .tile-route span")).ToHaveText("/filebrowser"); err != nil {
		t.Fatalf("File Browser .tile-route: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-bottom .tile-checked-text")).ToHaveText("Checked just now"); err != nil {
		t.Fatalf("File Browser checked text: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-meta .tile-category, .tile-meta .tile-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("File Browser meta row gained category/favourite: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-top .tile-category")).ToHaveText("Tools"); err != nil {
		t.Fatalf("File Browser category pill: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-top .tile-status .tile-health")).ToHaveCount(1); err != nil {
		t.Fatalf("File Browser health pill in .tile-top: %v", err)
	}
	if err := expect.Locator(plain.Locator(".tile-top .tile-status .tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf("File Browser Proxied badge: %v", err)
	}
	plainStar := plain.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(plainStar).ToHaveCount(1); err != nil {
		t.Fatalf("File Browser favourite star: %v", err)
	}
	if err := expect.Locator(plainStar).ToHaveAttribute("aria-pressed", "true"); err != nil {
		t.Fatalf("File Browser star pressed state: %v", err)
	}
	if err := expect.Locator(plainStar).ToHaveAttribute("aria-label", "Remove File Browser from favourites"); err != nil {
		t.Fatalf("File Browser star aria-label: %v", err)
	}
	if err := expect.Locator(plainStar).ToHaveAttribute("title", "Remove from favourites"); err != nil {
		t.Fatalf("File Browser star title: %v", err)
	}
	if err := expect.Locator(plainAnchor.Locator(".tile-top, .tile-bottom, .tile-category, .tile-favorite, .tile-health, .tile-badge, .tile-run")).ToHaveCount(0); err != nil {
		t.Fatalf("File Browser overlays inside a.btn: %v", err)
	}
	plainBox, err := plainAnchor.BoundingBox()
	if err != nil {
		t.Fatalf("File Browser card bounding box: %v", err)
	}
	if plainBox == nil {
		t.Fatal("File Browser card has no bounding box")
	}
	if plainBox.Width < 430-0.5 {
		t.Fatalf("File Browser card width = %g, want at least 430px", plainBox.Width)
	}
	assertTwoToOne(t, "File Browser card", plainBox.Width, plainBox.Height)

	// The bottom bar passes clicks through to the full-card anchor: .tile-meta
	// and .tile-route hit the anchor, and the run pill is the only interactive
	// bottom control, right-aligned with no Open CTA.
	overlayState, err := page.Evaluate(`() => {
		const tile = document.querySelector('.tile[data-name="File Browser"]');
		const top = tile.querySelector(".tile-top");
		const bottom = tile.querySelector(".tile-bottom");
		const meta = tile.querySelector(".tile-meta");
		const route = tile.querySelector(".tile-route");
		const run = tile.querySelector(".tile-run");
		const anchor = tile.querySelector("a.btn");
		const bottomRect = bottom.getBoundingClientRect();
		const metaRect = meta.getBoundingClientRect();
		const runRect = run.getBoundingClientRect();
		const hitAt = (el) => {
			const b = el.getBoundingClientRect();
			const hit = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
			return !!hit && (hit === anchor || anchor.contains(hit));
		};
		return {
			topPointer: getComputedStyle(top).pointerEvents,
			bottomPointer: getComputedStyle(bottom).pointerEvents,
			metaPointer: getComputedStyle(meta).pointerEvents,
			routePointer: getComputedStyle(route).pointerEvents,
			runPointer: getComputedStyle(run).pointerEvents,
			openCount: document.querySelectorAll(".tile-open").length,
			metaHitsAnchor: hitAt(meta),
			routeHitsAnchor: hitAt(route),
			bottomLeft: bottomRect.left,
			bottomRight: bottomRect.right,
			bottomMid: bottomRect.left + bottomRect.width / 2,
			metaLeft: metaRect.left,
			metaRight: metaRect.right,
			runLeft: runRect.left,
			runRight: runRect.right
		};
	}`)
	if err != nil {
		t.Fatalf("inspect File Browser pointer events: %v", err)
	}
	var overlay struct {
		TopPointer      string  `json:"topPointer"`
		BottomPointer   string  `json:"bottomPointer"`
		MetaPointer     string  `json:"metaPointer"`
		RoutePointer    string  `json:"routePointer"`
		RunPointer      string  `json:"runPointer"`
		OpenCount       int     `json:"openCount"`
		MetaHitsAnchor  bool    `json:"metaHitsAnchor"`
		RouteHitsAnchor bool    `json:"routeHitsAnchor"`
		BottomLeft      float64 `json:"bottomLeft"`
		BottomRight     float64 `json:"bottomRight"`
		BottomMid       float64 `json:"bottomMid"`
		MetaLeft        float64 `json:"metaLeft"`
		MetaRight       float64 `json:"metaRight"`
		RunLeft         float64 `json:"runLeft"`
		RunRight        float64 `json:"runRight"`
	}
	decodePageJSON(t, overlayState, &overlay)
	if overlay.TopPointer != "none" || overlay.BottomPointer != "none" || overlay.MetaPointer != "none" || overlay.RoutePointer != "none" {
		t.Fatalf("overlay pointer-events = top %q bottom %q meta %q route %q, want none", overlay.TopPointer, overlay.BottomPointer, overlay.MetaPointer, overlay.RoutePointer)
	}
	if overlay.RunPointer != "auto" {
		t.Fatalf(".tile-run pointer-events = %q, want auto", overlay.RunPointer)
	}
	if overlay.OpenCount != 0 {
		t.Fatalf(".tile-open count = %d, want 0", overlay.OpenCount)
	}
	if !overlay.MetaHitsAnchor {
		t.Fatal("clicking through .tile-meta did not hit the tile anchor")
	}
	if !overlay.RouteHitsAnchor {
		t.Fatal("clicking through .tile-route did not hit the tile anchor")
	}
	if math.Abs(overlay.RunRight-overlay.BottomRight) > 2 {
		t.Fatalf("run pill right = %g, want bottom bar right %g within 2px (right-aligned)", overlay.RunRight, overlay.BottomRight)
	}
	if overlay.RunLeft <= overlay.BottomMid {
		t.Fatalf("run pill left = %g, want it on the right half of the bottom bar (mid %g)", overlay.RunLeft, overlay.BottomMid)
	}
	if math.Abs(overlay.MetaLeft-overlay.BottomLeft) > 2 {
		t.Fatalf("meta left = %g, want bottom bar left %g within 2px", overlay.MetaLeft, overlay.BottomLeft)
	}
	if overlay.MetaRight > overlay.RunLeft+0.5 {
		t.Fatalf("meta right = %g overlaps run pill left = %g", overlay.MetaRight, overlay.RunLeft)
	}

	// One state-aware run pill labelled Stop while the live service is up.
	runButton := plain.Locator(".tile-run-button")
	if err := expect.Locator(runButton).ToHaveCount(1); err != nil {
		t.Fatalf("File Browser run button count: %v", err)
	}
	if err := expect.Locator(runButton).ToBeVisible(); err != nil {
		t.Fatalf("File Browser run button visibility: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "stop"); err != nil {
		t.Fatalf("File Browser run data-action when up: %v", err)
	}
	if err := expect.Locator(runButton).ToHaveAttribute("aria-label", "Stop File Browser"); err != nil {
		t.Fatalf("File Browser run aria-label when up: %v", err)
	}
	if err := expect.Locator(runButton.Locator(".tile-run-label")).ToHaveText("Stop"); err != nil {
		t.Fatalf("File Browser run label when up: %v", err)
	}
	if err := runButton.Click(); err != nil {
		t.Fatalf("click Stop on File Browser: %v", err)
	}
	if err := expect.Locator(page.Locator("#run-status")).ToContainText("Stopped File Browser."); err != nil {
		t.Fatalf("#run-status after stopping File Browser: %v", err)
	}
	waitFor(t, "stopped.txt in the File Browser working directory", func() bool {
		data, err := os.ReadFile(filepath.Join(workDir, "stopped.txt"))
		return err == nil && strings.Contains(string(data), "stopped")
	})
	// The live target still answers, so the follow-up health refresh returns
	// the pill to Stop.
	if err := expect.Locator(runButton).ToHaveAttribute("data-action", "stop"); err != nil {
		t.Fatalf("File Browser run data-action after health refresh: %v", err)
	}
	if err := expect.Locator(runButton.Locator(".tile-run-label")).ToHaveText("Stop"); err != nil {
		t.Fatalf("File Browser run label after health refresh: %v", err)
	}

	// Cover tile keeps the full-bleed cover instead of fallback art, with the
	// same overlays and title icon tile.
	cover := page.Locator(`.tile[data-name="ASCII Studio"]`)
	coverAnchor := cover.Locator("a.btn")
	if err := expect.Locator(coverAnchor).ToHaveAttribute("class", "btn has-cover"); err != nil {
		t.Fatalf("ASCII Studio anchor class: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-cover img")).ToHaveCount(1); err != nil {
		t.Fatalf("ASCII Studio .tile-cover img: %v", err)
	}
	coverSrc, err := cover.Locator(".tile-cover img").GetAttribute("src")
	if err != nil {
		t.Fatalf("read ASCII Studio cover src: %v", err)
	}
	if !strings.HasPrefix(coverSrc, "data:image/png;base64,") {
		t.Fatalf("ASCII Studio cover src = %q, want an inline PNG data URL", coverSrc)
	}
	if err := expect.Locator(cover.Locator(".tile-art")).ToHaveCount(0); err != nil {
		t.Fatalf("ASCII Studio .tile-art with a cover: %v", err)
	}
	if err := expect.Locator(coverAnchor.Locator(".icon")).ToHaveCount(1); err != nil {
		t.Fatalf("ASCII Studio anchor .icon count: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-top .tile-category")).ToHaveText("Creative"); err != nil {
		t.Fatalf("ASCII Studio category pill: %v", err)
	}
	coverStar := cover.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(coverStar).ToHaveCount(1); err != nil {
		t.Fatalf("ASCII Studio favourite star: %v", err)
	}
	if err := expect.Locator(coverStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("ASCII Studio star pressed state: %v", err)
	}
	if err := expect.Locator(coverStar).ToHaveAttribute("aria-label", "Add ASCII Studio to favourites"); err != nil {
		t.Fatalf("ASCII Studio star aria-label: %v", err)
	}
	if err := expect.Locator(coverStar).ToHaveAttribute("title", "Add to favourites"); err != nil {
		t.Fatalf("ASCII Studio star title: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-top .tile-status .tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf("ASCII Studio Proxied badge: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-bottom .tile-route span")).ToHaveText("/ascii/"); err != nil {
		t.Fatalf("ASCII Studio route label: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-bottom .tile-checked-text")).ToHaveText("Checked just now"); err != nil {
		t.Fatalf("ASCII Studio checked text: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-run")).ToHaveCount(0); err != nil {
		t.Fatalf("ASCII Studio run pill without commands: %v", err)
	}
	if err := expect.Locator(cover.Locator(".tile-bottom .tile-open")).ToHaveCount(0); err != nil {
		t.Fatalf("ASCII Studio .tile-open after Open CTA removal: %v", err)
	}
	coverRoute, err := cover.Locator(".tile-bottom .tile-route span").TextContent()
	if err != nil {
		t.Fatalf("read the ASCII Studio route label: %v", err)
	}
	if strings.Contains(coverRoute, "127.0.0.1") || strings.Contains(coverRoute, "http") {
		t.Fatalf("route label = %q, want no absolute external host", coverRoute)
	}
	coverBox, err := coverAnchor.BoundingBox()
	if err != nil {
		t.Fatalf("ASCII Studio card bounding box: %v", err)
	}
	if coverBox == nil {
		t.Fatal("ASCII Studio card has no bounding box")
	}
	if coverBox.Width < 430-0.5 {
		t.Fatalf("ASCII Studio card width = %g, want at least 430px", coverBox.Width)
	}
	assertTwoToOne(t, "ASCII Studio cover card", coverBox.Width, coverBox.Height)

	// Phones keep the 2:1 card and all rich overlays contained; both the plain
	// and cover tiles pass the same 390x600 containment checks.
	if err := page.SetViewportSize(390, 600); err != nil {
		t.Fatalf("set the main dashboard to 390x600: %v", err)
	}
	assertPhoneCardGeometry(t, page, "14px")
	assertMobileTileContained(t, page, `.tile[data-name="File Browser"]`)
	assertMobileTileContained(t, page, `.tile[data-name="ASCII Studio"]`)

	// A touch/coarse 390x600 context restores the 44px run-pill target while
	// keeping the phone 12/14px geometry and 60px bottom clearance inside the
	// 2:1 card.
	touchPage := newTouchPage(t, srv.base)
	if _, err := touchPage.Goto("/"); err != nil {
		t.Fatalf("goto / in the touch context: %v", err)
	}
	if err := expect.Locator(touchPage.Locator(`.tile[data-name="File Browser"] .tile-run-button`)).ToBeVisible(); err != nil {
		t.Fatalf("File Browser run pill in the touch context: %v", err)
	}
	coarseValue, err := touchPage.Evaluate(`() => matchMedia("(pointer: coarse)").matches`)
	if err != nil {
		t.Fatalf("read pointer:coarse in the touch context: %v", err)
	}
	var coarse bool
	decodePageJSON(t, coarseValue, &coarse)
	if !coarse {
		t.Fatal("touch context did not match (pointer: coarse)")
	}
	assertPhoneCardGeometry(t, touchPage, "14px")
	touchMetrics, err := touchPage.Evaluate(`() => {
		const tile = document.querySelector('.tile[data-name="File Browser"]');
		const top = getComputedStyle(tile.querySelector(".tile-top"));
		const bottom = getComputedStyle(tile.querySelector(".tile-bottom"));
		const info = getComputedStyle(tile.querySelector(".tile-info"));
		return {
			runHeight: getComputedStyle(tile.querySelector(".tile-run-button")).height,
			openCount: tile.querySelectorAll(".tile-open").length,
			infoPaddingBottom: info.paddingBottom,
			topTop: top.top,
			topLeft: top.left,
			bottomLeft: bottom.left,
			bottomRight: bottom.right,
			bottomBottom: bottom.bottom
		};
	}`)
	if err != nil {
		t.Fatalf("read coarse phone metrics: %v", err)
	}
	var touchGot struct {
		RunHeight         string `json:"runHeight"`
		OpenCount         int    `json:"openCount"`
		InfoPaddingBottom string `json:"infoPaddingBottom"`
		TopTop            string `json:"topTop"`
		TopLeft           string `json:"topLeft"`
		BottomLeft        string `json:"bottomLeft"`
		BottomRight       string `json:"bottomRight"`
		BottomBottom      string `json:"bottomBottom"`
	}
	decodePageJSON(t, touchMetrics, &touchGot)
	if touchGot.RunHeight != "44px" {
		t.Fatalf("coarse phone run height = %q, want 44px", touchGot.RunHeight)
	}
	if touchGot.OpenCount != 0 {
		t.Fatalf("coarse phone .tile-open count = %d, want 0", touchGot.OpenCount)
	}
	if touchGot.InfoPaddingBottom != "60px" {
		t.Fatalf("coarse phone .tile-info padding-bottom = %q, want the phone 60px override", touchGot.InfoPaddingBottom)
	}
	if touchGot.TopTop != "12px" || touchGot.TopLeft != "14px" {
		t.Fatalf("coarse phone .tile-top inset = %q/%q, want 12px/14px", touchGot.TopTop, touchGot.TopLeft)
	}
	if touchGot.BottomLeft != "14px" || touchGot.BottomRight != "14px" || touchGot.BottomBottom != "12px" {
		t.Fatalf("coarse phone .tile-bottom insets = %q/%q/%q, want 14px/14px/12px", touchGot.BottomLeft, touchGot.BottomRight, touchGot.BottomBottom)
	}
	assertMobileTileContained(t, touchPage, `.tile[data-name="File Browser"]`)

	// Tiny 360px phones hide the description/route, right-align the bottom bar
	// and still keep 2:1 cards without horizontal overflow.
	if err := page.SetViewportSize(360, 600); err != nil {
		t.Fatalf("set the main dashboard to 360x600: %v", err)
	}
	assertTinyPhoneRules(t, page)

	// Incomplete state: a reachable absolute tile plus one relative unknown.
	live := newStub(func(_ *stub, w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	t.Cleanup(live.Close)
	incomplete := startDoorwardWithSeed(t, []seedService{
		{Name: "Live Only", URL: live.URL(), Icon: "fa-solid fa-wifi"},
		{Name: "Unknown Only", URL: "/unknown/", Icon: "fa-solid fa-house"},
	})
	incompletePage := newPage(t, incomplete.base)
	incompleteExpect := newExpect()
	if _, err := incompletePage.Goto("/"); err != nil {
		t.Fatalf("goto / on the incomplete seed: %v", err)
	}
	if err := incompleteExpect.Locator(incompletePage.Locator("#home-online")).ToHaveText("1/2"); err != nil {
		t.Fatalf("#home-online on the incomplete seed: %v", err)
	}
	if err := incompleteExpect.Locator(incompletePage.Locator("#home-status")).ToHaveText("Health check incomplete"); err != nil {
		t.Fatalf("#home-status on the incomplete seed: %v", err)
	}
	if err := incompleteExpect.Locator(incompletePage.Locator("#home-detail")).ToHaveText("1 service unknown"); err != nil {
		t.Fatalf("#home-detail on the incomplete seed: %v", err)
	}
	if err := incompleteExpect.Locator(incompletePage.Locator("#home-donut")).ToHaveAttribute("aria-label", "1 of 2 services online"); err != nil {
		t.Fatalf("#home-donut aria-label on the incomplete seed: %v", err)
	}
	assertDonutPercents(t, incompletePage, 50, 50)

	// All-unknown state: no service answered its health check.
	unknown := startDoorwardWithSeed(t, []seedService{
		{Name: "Relative One", URL: "/one/", Icon: "fa-solid fa-house"},
		{Name: "Relative Two", URL: "/two/", Icon: "fa-solid fa-house"},
	})
	unknownPage := newPage(t, unknown.base)
	unknownExpect := newExpect()
	if _, err := unknownPage.Goto("/"); err != nil {
		t.Fatalf("goto / on the all-unknown seed: %v", err)
	}
	if err := unknownExpect.Locator(unknownPage.Locator("#home-online")).ToHaveText("0/2"); err != nil {
		t.Fatalf("#home-online on the all-unknown seed: %v", err)
	}
	if err := unknownExpect.Locator(unknownPage.Locator("#home-status")).ToHaveText("Health unknown"); err != nil {
		t.Fatalf("#home-status on the all-unknown seed: %v", err)
	}
	if err := unknownExpect.Locator(unknownPage.Locator("#home-detail")).ToHaveText("No service answered its health check."); err != nil {
		t.Fatalf("#home-detail on the all-unknown seed: %v", err)
	}
	if err := unknownExpect.Locator(unknownPage.Locator("#home-donut")).ToHaveAttribute("aria-label", "0 of 2 services online"); err != nil {
		t.Fatalf("#home-donut aria-label on the all-unknown seed: %v", err)
	}
	assertDonutPercents(t, unknownPage, 0, 0)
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
	for _, gone := range []string{"#edit-toggle", "#density-toggle", "#add-service", ".tile-actions", "#online-summary", "#filter-status"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s before adding a service: %v", gone, err)
		}
	}

	openAddEditorFromEmpty(t, page)
	for _, field := range []struct{ selector, value string }{
		{"#service-name", "E2E Service"},
		{"#service-url", "/demo/"},
	} {
		if err := page.Locator(field.selector).Fill(field.value); err != nil {
			t.Fatalf("fill %s: %v", field.selector, err)
		}
	}
	if err := expect.Locator(page.Locator("#service-favorite")).ToHaveCount(0); err != nil {
		t.Fatalf("#service-favorite in the add editor: %v", err)
	}
	if err := expect.Locator(page.Locator("#service-editor")).Not().ToContainText("Show in Favourites"); err != nil {
		t.Fatalf("Show in Favourites copy in the add editor: %v", err)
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
	if err := expect.Locator(newTile).ToHaveAttribute("class", "btn"); err != nil {
		t.Fatalf("new tile anchor class: %v", err)
	}
	newTileWrap := page.Locator(`.tile[data-name="E2E Service"]`)
	if err := expect.Locator(newTileWrap.Locator(".tile-art i")).ToHaveClass("fa-solid fa-flask"); err != nil {
		t.Fatalf("new tile watermark icon: %v", err)
	}
	if err := expect.Locator(newTileWrap.Locator(".tile-top .tile-health")).ToHaveCount(1); err != nil {
		t.Fatalf("new tile health pill: %v", err)
	}
	newStar := newTileWrap.Locator(".tile-top .tile-status .tile-favorite")
	if err := expect.Locator(newStar).ToHaveCount(1); err != nil {
		t.Fatalf("new tile favourite star: %v", err)
	}
	if err := expect.Locator(newStar).ToHaveAttribute("aria-pressed", "false"); err != nil {
		t.Fatalf("new tile star aria-pressed: %v", err)
	}
	if err := expect.Locator(newStar).ToHaveAttribute("aria-label", "Add E2E Service to favourites"); err != nil {
		t.Fatalf("new tile star aria-label: %v", err)
	}
	if err := expect.Locator(newStar).ToHaveAttribute("title", "Add to favourites"); err != nil {
		t.Fatalf("new tile star title: %v", err)
	}
	if err := expect.Locator(newTileWrap).ToHaveAttribute("data-favorite", "false"); err != nil {
		t.Fatalf("new tile data-favorite: %v", err)
	}
	if err := expect.Locator(page.Locator(".tile-badge")).ToHaveCount(0); err != nil {
		t.Fatalf(".tile-badge after adding a service: %v", err)
	}
	if err := expect.Locator(newTileWrap.Locator(".tile-bottom .tile-route span")).ToHaveText("/demo/"); err != nil {
		t.Fatalf("new tile route label: %v", err)
	}
	if err := expect.Locator(newTileWrap.Locator(".tile-bottom .tile-open")).ToHaveCount(0); err != nil {
		t.Fatalf("new tile .tile-open after Open CTA removal: %v", err)
	}
	for _, absent := range []string{".tile-cover", ".tile-category", ".tile-badge", ".tile-run", ".tile-description", ".tile-open"} {
		if err := expect.Locator(newTileWrap.Locator(absent)).ToHaveCount(0); err != nil {
			t.Fatalf("new tile unexpected %s: %v", absent, err)
		}
	}
	newTileBox, err := newTile.BoundingBox()
	if err != nil {
		t.Fatalf("new tile bounding box: %v", err)
	}
	if newTileBox == nil {
		t.Fatal("new tile has no bounding box")
	}
	if newTileBox.Width < 430-0.5 {
		t.Fatalf("new tile width = %g, want at least 430px", newTileBox.Width)
	}
	assertTwoToOne(t, "new E2E Service card", newTileBox.Width, newTileBox.Height)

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

	// The tile context menu's Remove tile opens dialog#confirm-dialog. Cancel
	// must leave the tile alone; Remove performs the PUT and reload.
	tile := page.Locator(`.tile[data-name="E2E Service"]`)
	confirm := page.Locator("#confirm-dialog")
	openRemove := func() {
		rightClickTile(t, page, tile)
		clickContextAction(t, page, "remove")
		if err := expect.Locator(confirm).ToBeVisible(); err != nil {
			t.Fatalf("#confirm-dialog after Remove tile: %v", err)
		}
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
	for _, gone := range []string{"#edit-toggle", "#density-toggle", "#add-service", ".tile-actions", "#online-summary", "#filter-status"} {
		if err := expect.Locator(page.Locator(gone)).ToHaveCount(0); err != nil {
			t.Fatalf("%s on the mobile dashboard: %v", gone, err)
		}
	}

	// Add new tile from the right-click menu; Cancel closes the editor.
	openAddEditorFromEmpty(t, page)
	editor := page.Locator("#service-editor")
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after Add new tile: %v", err)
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

// editorLayoutBox is one bounding box in #service-editor's adaptive layout.
type editorLayoutBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// editorLayoutSnapshot is the computed grid, dialog and field geometry read
// from the open service editor at a given viewport size.
type editorLayoutSnapshot struct {
	Columns          int               `json:"columns"`
	Tracks           []string          `json:"tracks"`
	BodyClientWidth  float64           `json:"bodyClientWidth"`
	DialogWidth      float64           `json:"dialogWidth"`
	Overflow         bool              `json:"overflow"`
	ScrollWidth      float64           `json:"scrollWidth"`
	InnerWidth       float64           `json:"innerWidth"`
	FieldsetWrappers int               `json:"fieldsetWrappers"`
	Main             []editorLayoutBox `json:"main"`
	Proxy            []editorLayoutBox `json:"proxy"`
	Run              []editorLayoutBox `json:"run"`
	ProxyFieldset    editorLayoutBox   `json:"proxyFieldset"`
	RunFieldset      editorLayoutBox   `json:"runFieldset"`
}

// readEditorLayout reads the open editor's grid track count, dialog width,
// field boxes and overflow state from the page.
func readEditorLayout(t *testing.T, page playwright.Page) editorLayoutSnapshot {
	t.Helper()

	value, err := page.Evaluate(`() => {
		const body = document.querySelector("#service-editor .editor-body");
		const box = (selector) => {
			const el = document.querySelector(selector);
			if (!el) return { x: 0, y: 0, width: 0, height: 0 };
			const rect = el.getBoundingClientRect();
			return { x: rect.x, y: rect.y, width: rect.width, height: rect.height };
		};
		const tracks = getComputedStyle(body).gridTemplateColumns.trim().split(/\s+/).filter(Boolean);
		return {
			columns: tracks.length,
			tracks: tracks,
			bodyClientWidth: body.clientWidth,
			dialogWidth: box("#service-editor").width,
			overflow: document.documentElement.scrollWidth > window.innerWidth,
			scrollWidth: document.documentElement.scrollWidth,
			innerWidth: window.innerWidth,
			fieldsetWrappers: document.querySelectorAll("#service-editor .editor-fieldset-fields").length,
			main: ["#service-name", "#service-url", "#service-description"].map(box),
			proxy: ["#service-proxy", "#service-target"].map(box),
			run: ["#service-start-command", "#service-stop-command", "#service-workdir"].map(box),
			proxyFieldset: box("#service-editor .editor-proxy"),
			runFieldset: box("#service-editor .editor-run")
		};
	}`)
	if err != nil {
		t.Fatalf("read the editor layout: %v", err)
	}
	var snapshot editorLayoutSnapshot
	decodePageJSON(t, value, &snapshot)
	return snapshot
}

// waitForEditorColumns waits for the open editor to settle on want columns at
// a viewport width after a resize.
func waitForEditorColumns(t *testing.T, page playwright.Page, width int, want int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("the editor to lay out in %d columns at %dpx", want, width), func() bool {
		value, err := page.Evaluate(`(probe) => {
			const body = document.querySelector("#service-editor .editor-body");
			if (!body || window.innerWidth !== probe.width) return false;
			const tracks = getComputedStyle(body).gridTemplateColumns.trim().split(/\s+/).filter(Boolean);
			return tracks.length === probe.columns;
		}`, map[string]interface{}{"width": width, "columns": want})
		ok, _ := value.(bool)
		return err == nil && ok
	})
}

// assertBoxesSameRow requires positive boxes that share a top edge within 1px
// and step strictly left-to-right.
func assertBoxesSameRow(t *testing.T, what string, boxes []editorLayoutBox) {
	t.Helper()
	if len(boxes) == 0 {
		t.Fatalf("%s: no boxes", what)
	}
	for i, box := range boxes {
		if box.Width <= 0 || box.Height <= 0 {
			t.Fatalf("%s[%d] box = %+v, want a positive size", what, i, box)
		}
		if math.Abs(box.Y-boxes[0].Y) > 1 {
			t.Fatalf("%s[%d] top = %g, want %g within 1px (boxes %+v)", what, i, box.Y, boxes[0].Y, boxes)
		}
		if i > 0 && box.X <= boxes[i-1].X+1 {
			t.Fatalf("%s[%d] x = %g, want strictly right of %s[%d] x = %g", what, i, box.X, what, i-1, boxes[i-1].X)
		}
	}
}

// assertBoxesStacked requires positive boxes that share a left edge within 1px
// and step strictly top-to-bottom.
func assertBoxesStacked(t *testing.T, what string, boxes []editorLayoutBox) {
	t.Helper()
	if len(boxes) == 0 {
		t.Fatalf("%s: no boxes", what)
	}
	for i, box := range boxes {
		if box.Width <= 0 || box.Height <= 0 {
			t.Fatalf("%s[%d] box = %+v, want a positive size", what, i, box)
		}
		if math.Abs(box.X-boxes[0].X) > 1 {
			t.Fatalf("%s[%d] left = %g, want %g within 1px (boxes %+v)", what, i, box.X, boxes[0].X, boxes)
		}
		if i > 0 && box.Y <= boxes[i-1].Y+1 {
			t.Fatalf("%s[%d] top = %g, want strictly below %s[%d] top = %g", what, i, box.Y, what, i-1, boxes[i-1].Y)
		}
	}
}

// TestEditorAdaptiveColumns proves the Add/Edit service dialog switches its
// grid between 3, 2 and 1 columns at 1440, 800 and 600px, widens its own
// dialog only, keeps the fieldset wrappers in step and leaves the shortcuts
// and confirm dialogs at their fixed widths.
func TestEditorAdaptiveColumns(t *testing.T) {
	fb, ascii := newStubs(t)
	srv := startDoorward(t, fb, ascii)
	page := newPage(t, srv.base)
	expect := newExpect()

	var mu sync.Mutex
	var consoleErrors []string
	var pageErrors []string
	var failedRequests []string
	page.OnConsole(func(msg playwright.ConsoleMessage) {
		if msg.Type() == "error" {
			mu.Lock()
			consoleErrors = append(consoleErrors, msg.Text())
			mu.Unlock()
		}
	})
	page.OnPageError(func(err error) {
		mu.Lock()
		pageErrors = append(pageErrors, err.Error())
		mu.Unlock()
	})
	page.OnRequestFailed(func(req playwright.Request) {
		mu.Lock()
		failure := ""
		if err := req.Failure(); err != nil {
			failure = ": " + err.Error()
		}
		failedRequests = append(failedRequests, req.Method()+" "+req.URL()+failure)
		mu.Unlock()
	})

	if err := page.SetViewportSize(1440, 1000); err != nil {
		t.Fatalf("set a 1440x1000 viewport: %v", err)
	}
	if _, err := page.Goto("/"); err != nil {
		t.Fatalf("goto /: %v", err)
	}

	// 1440x1000: three columns in a 1080px dialog. The first row is Name, URL
	// and Description; both fieldsets span the body content width.
	editor := openAddEditorFromEmpty(t, page)
	if err := expect.Locator(editor).ToBeVisible(); err != nil {
		t.Fatalf("#service-editor after Add new tile: %v", err)
	}
	waitForEditorColumns(t, page, 1440, 3)
	wide := readEditorLayout(t, page)
	if wide.Columns != 3 {
		t.Fatalf("1440px .editor-body columns = %d (%v), want 3", wide.Columns, wide.Tracks)
	}
	if wide.DialogWidth < 1040 || wide.DialogWidth > 1082 {
		t.Fatalf("1440px #service-editor width = %g, want within [1040, 1082]", wide.DialogWidth)
	}
	if wide.Overflow {
		t.Fatalf("1440px horizontal overflow: scrollWidth %g > innerWidth %g", wide.ScrollWidth, wide.InnerWidth)
	}
	if wide.FieldsetWrappers != 2 {
		t.Fatalf("1440px .editor-fieldset-fields count = %d, want 2", wide.FieldsetWrappers)
	}
	assertBoxesSameRow(t, "1440px main fields (Name, URL, Description)", wide.Main)
	assertBoxesSameRow(t, "1440px proxy fields (Prefix, Target)", wide.Proxy)
	assertBoxesSameRow(t, "1440px run fields (Start, Stop, WorkDir)", wide.Run)
	contentWidth := wide.BodyClientWidth - 44
	if math.Abs(wide.ProxyFieldset.Width-contentWidth) > 2 {
		t.Fatalf("1440px .editor-proxy width = %g, want body content width %g within 2px", wide.ProxyFieldset.Width, contentWidth)
	}
	if math.Abs(wide.RunFieldset.Width-contentWidth) > 2 {
		t.Fatalf("1440px .editor-run width = %g, want body content width %g within 2px", wide.RunFieldset.Width, contentWidth)
	}
	assertEditorActionsHittable(t, page, 1440, 1000)

	// 800x900: two columns in a <=760px dialog. Name and URL share the first
	// row with Description below; Prefix/Target stay side by side while Start
	// and Stop share a row with Working directory wrapping to the next.
	if err := page.SetViewportSize(800, 900); err != nil {
		t.Fatalf("resize the viewport to 800x900: %v", err)
	}
	waitForEditorColumns(t, page, 800, 2)
	medium := readEditorLayout(t, page)
	if medium.Columns != 2 {
		t.Fatalf("800px .editor-body columns = %d (%v), want 2", medium.Columns, medium.Tracks)
	}
	if medium.DialogWidth < 700 || medium.DialogWidth > 762 {
		t.Fatalf("800px #service-editor width = %g, want within [700, 762]", medium.DialogWidth)
	}
	if medium.Overflow {
		t.Fatalf("800px horizontal overflow: scrollWidth %g > innerWidth %g", medium.ScrollWidth, medium.InnerWidth)
	}
	assertBoxesSameRow(t, "800px Name and URL", medium.Main[:2])
	if math.Abs(medium.Main[2].X-medium.Main[0].X) > 1 {
		t.Fatalf("800px Description left = %g, want %g (new row below Name)", medium.Main[2].X, medium.Main[0].X)
	}
	if medium.Main[2].Y <= medium.Main[1].Y+1 {
		t.Fatalf("800px Description top = %g, want below URL top = %g", medium.Main[2].Y, medium.Main[1].Y)
	}
	assertBoxesSameRow(t, "800px proxy fields (Prefix, Target)", medium.Proxy)
	assertBoxesSameRow(t, "800px run fields Start and Stop", medium.Run[:2])
	if medium.Run[2].Y <= medium.Run[0].Y+1 {
		t.Fatalf("800px WorkDir top = %g, want below Start top = %g", medium.Run[2].Y, medium.Run[0].Y)
	}
	if math.Abs(medium.Run[2].X-medium.Run[0].X) > 1 {
		t.Fatalf("800px WorkDir left = %g, want %g on the next row", medium.Run[2].X, medium.Run[0].X)
	}
	assertEditorActionsHittable(t, page, 800, 900)

	// 600x900: one column in a <=460px dialog; all main fields stack.
	if err := page.SetViewportSize(600, 900); err != nil {
		t.Fatalf("resize the viewport to 600x900: %v", err)
	}
	waitForEditorColumns(t, page, 600, 1)
	narrow := readEditorLayout(t, page)
	if narrow.Columns != 1 {
		t.Fatalf("600px .editor-body columns = %d (%v), want 1", narrow.Columns, narrow.Tracks)
	}
	if narrow.DialogWidth > 462 || narrow.DialogWidth < 400 {
		t.Fatalf("600px #service-editor width = %g, want within [400, 462]", narrow.DialogWidth)
	}
	if narrow.Overflow {
		t.Fatalf("600px horizontal overflow: scrollWidth %g > innerWidth %g", narrow.ScrollWidth, narrow.InnerWidth)
	}
	assertBoxesStacked(t, "600px main fields (Name, URL, Description)", narrow.Main)
	assertBoxesStacked(t, "600px run fields (Start, Stop, WorkDir)", narrow.Run)
	assertEditorActionsHittable(t, page, 600, 900)

	// Close the editor; the shortcuts and confirm dialogs keep their own widths.
	if err := page.Locator("#service-cancel").Click(); err != nil {
		t.Fatalf("cancel the editor at 600x900: %v", err)
	}
	if err := expect.Locator(editor).ToBeHidden(); err != nil {
		t.Fatalf("#service-editor after cancel: %v", err)
	}

	if err := page.SetViewportSize(1440, 1000); err != nil {
		t.Fatalf("resize the viewport back to 1440x1000: %v", err)
	}
	waitFor(t, "the viewport to return to 1440px", func() bool {
		value, err := page.Evaluate(`() => window.innerWidth === 1440`)
		ok, _ := value.(bool)
		return err == nil && ok
	})
	if err := page.Locator("#shortcuts-help").Click(); err != nil {
		t.Fatalf("open the shortcuts dialog: %v", err)
	}
	shortcuts := page.Locator("#shortcuts-dialog")
	if err := expect.Locator(shortcuts).ToBeVisible(); err != nil {
		t.Fatalf("#shortcuts-dialog: %v", err)
	}
	shortcutsBox, err := shortcuts.BoundingBox()
	if err != nil {
		t.Fatalf("#shortcuts-dialog bounding box: %v", err)
	}
	if shortcutsBox == nil {
		t.Fatal("#shortcuts-dialog has no bounding box")
	}
	if shortcutsBox.Width < 400 || shortcutsBox.Width > 461 {
		t.Fatalf("#shortcuts-dialog width = %g, want within [400, 461]", shortcutsBox.Width)
	}
	if err := page.Locator("#shortcuts-close").Click(); err != nil {
		t.Fatalf("close the shortcuts dialog: %v", err)
	}
	if err := expect.Locator(shortcuts).ToBeHidden(); err != nil {
		t.Fatalf("#shortcuts-dialog after close: %v", err)
	}

	rightClickTile(t, page, page.Locator(`.tile[data-name="File Browser"]`))
	clickContextAction(t, page, "remove")
	confirm := page.Locator("#confirm-dialog")
	if err := expect.Locator(confirm).ToBeVisible(); err != nil {
		t.Fatalf("#confirm-dialog after Remove tile: %v", err)
	}
	confirmBox, err := confirm.BoundingBox()
	if err != nil {
		t.Fatalf("#confirm-dialog bounding box: %v", err)
	}
	if confirmBox == nil {
		t.Fatal("#confirm-dialog has no bounding box")
	}
	if confirmBox.Width > 421 || confirmBox.Width < 380 {
		t.Fatalf("#confirm-dialog width = %g, want within [380, 421]", confirmBox.Width)
	}
	if err := page.Locator("#confirm-cancel").Click(); err != nil {
		t.Fatalf("cancel the remove dialog: %v", err)
	}
	if err := expect.Locator(confirm).ToBeHidden(); err != nil {
		t.Fatalf("#confirm-dialog after cancel: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(consoleErrors) > 0 {
		t.Fatalf("console errors: %v", consoleErrors)
	}
	if len(pageErrors) > 0 {
		t.Fatalf("page errors: %v", pageErrors)
	}
	if len(failedRequests) > 0 {
		t.Fatalf("failed requests: %v", failedRequests)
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

// contrastCoverDataURL is a canonical base64 1x1 PNG data URL so the contrast
// audit can exercise a cover tile without touching the network.
const contrastCoverDataURL = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADUlEQVR4nGP438HwHwAGmAKHfbWTmQAAAABJRU5ErkJggg=="

// themeSnapshot mirrors the theme hooks theme.js drives.
type themeSnapshot struct {
	Theme          string  `json:"theme"`
	Stored         *string `json:"stored"`
	Label          string  `json:"label"`
	Title          string  `json:"title"`
	SunDisplay     string  `json:"sunDisplay"`
	MoonDisplay    string  `json:"moonDisplay"`
	BodyBackground string  `json:"bodyBackground"`
	TileBackground string  `json:"tileBackground"`
	ColorScheme    string  `json:"colorScheme"`
}

// themeExpectation is the state the toggle assertions expect for one step.
type themeExpectation struct {
	theme          string
	stored         string
	defaultStored  bool
	label          string
	sunVisible     bool
	moonVisible    bool
	bodyBackground string
	tileBackground string
	colorScheme    string
}

func readThemeSnapshot(t *testing.T, page playwright.Page) themeSnapshot {
	t.Helper()
	value, err := page.Evaluate(`() => {
		var root = document.documentElement;
		var toggle = document.getElementById("theme-toggle");
		var card = document.querySelector(".tile .btn");
		var stored = null;
		try {
			stored = window.localStorage.getItem("doorward.theme");
		} catch (err) {
			stored = null;
		}
		return {
			theme: root.dataset.theme || "",
			stored: stored,
			label: toggle ? (toggle.getAttribute("aria-label") || "") : "",
			title: toggle ? (toggle.getAttribute("title") || "") : "",
			sunDisplay: getComputedStyle(document.querySelector(".theme-icon-sun")).display,
			moonDisplay: getComputedStyle(document.querySelector(".theme-icon-moon")).display,
			bodyBackground: getComputedStyle(document.body).backgroundColor,
			tileBackground: card ? getComputedStyle(card).backgroundColor : "",
			colorScheme: getComputedStyle(root).colorScheme
		};
	}`)
	if err != nil {
		t.Fatalf("read the theme snapshot: %v", err)
	}
	var snapshot themeSnapshot
	decodePageJSON(t, value, &snapshot)
	return snapshot
}

func checkThemeSnapshot(t *testing.T, when string, got themeSnapshot, want themeExpectation) {
	t.Helper()
	if got.Theme != want.theme {
		t.Fatalf("%s: document.documentElement.dataset.theme = %q, want %q", when, got.Theme, want.theme)
	}
	if want.defaultStored {
		if got.Stored != nil && *got.Stored != "" && *got.Stored != "dark" {
			t.Fatalf("%s: localStorage[doorward.theme] = %q, want unset or dark", when, *got.Stored)
		}
	} else if got.Stored == nil || *got.Stored != want.stored {
		actual := "<unset>"
		if got.Stored != nil {
			actual = fmt.Sprintf("%q", *got.Stored)
		}
		t.Fatalf("%s: localStorage[doorward.theme] = %s, want %q", when, actual, want.stored)
	}
	if got.Label != want.label {
		t.Fatalf("%s: #theme-toggle aria-label = %q, want %q", when, got.Label, want.label)
	}
	if got.Title != want.label {
		t.Fatalf("%s: #theme-toggle title = %q, want %q", when, got.Title, want.label)
	}
	if sunVisible := got.SunDisplay != "none" && got.SunDisplay != ""; sunVisible != want.sunVisible {
		t.Fatalf("%s: sun icon display = %q (visible=%v), want visible=%v", when, got.SunDisplay, sunVisible, want.sunVisible)
	}
	if moonVisible := got.MoonDisplay != "none" && got.MoonDisplay != ""; moonVisible != want.moonVisible {
		t.Fatalf("%s: moon icon display = %q (visible=%v), want visible=%v", when, got.MoonDisplay, moonVisible, want.moonVisible)
	}
	if got.BodyBackground != want.bodyBackground {
		t.Fatalf("%s: body background = %q, want %q", when, got.BodyBackground, want.bodyBackground)
	}
	// The editorial overlay cards stay dark in both themes.
	wantTile := want.tileBackground
	if wantTile == "" {
		wantTile = "rgb(18, 21, 25)"
	}
	if got.TileBackground != wantTile {
		t.Fatalf("%s: tile card background = %q, want %q", when, got.TileBackground, wantTile)
	}
	if got.ColorScheme != want.colorScheme {
		t.Fatalf("%s: computed color-scheme = %q, want %q", when, got.ColorScheme, want.colorScheme)
	}
}

// decodePageJSON converts a Playwright page value through JSON into dst.
func decodePageJSON(t *testing.T, value interface{}, dst interface{}) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode the page value: %v", err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("decode the page value %s: %v", data, err)
	}
}

// rightClickEmptyMain opens the dashboard context menu from an empty point in
// #dashboard-main (grid empty cell, padding or empty-state area).
func rightClickEmptyMain(t *testing.T, page playwright.Page) {
	t.Helper()
	value, err := page.Evaluate(`() => {
		const main = document.getElementById("dashboard-main");
		if (!main) return null;
		const rect = main.getBoundingClientRect();
		const blocked = (el) => !el || !main.contains(el) ||
			!!el.closest(".tile, a, button, input, textarea, select, dialog, .context-menu");
		const candidates = [];
		for (let y = rect.top + 12; y < rect.bottom - 12; y += 20) {
			for (let x = rect.left + 20; x < rect.right - 12; x += 24) {
				candidates.push([x, y]);
			}
		}
		for (let y = rect.top + 12; y < rect.bottom - 12; y += 20) {
			for (let x = rect.left + 4; x < rect.left + 20 && x < rect.right - 4; x += 4) {
				candidates.push([x, y]);
			}
		}
		for (const [x, y] of candidates) {
			const el = document.elementFromPoint(x, y);
			if (el && main.contains(el) && !blocked(el)) {
				const style = getComputedStyle(el);
				if (style.pointerEvents !== "none") {
					return { x: x, y: y };
				}
			}
		}
		return null;
	}`)
	if err != nil {
		t.Fatalf("find empty main space: %v", err)
	}
	if value == nil {
		t.Fatal("could not find empty #dashboard-main space")
	}
	var point struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	decodePageJSON(t, value, &point)
	if point.X <= 0 || point.Y <= 0 {
		t.Fatalf("empty main point = %+v, want positive coordinates", point)
	}
	if err := page.Mouse().Click(point.X, point.Y, playwright.MouseClickOptions{Button: playwright.MouseButtonRight}); err != nil {
		t.Fatalf("right-click empty main space at (%g,%g): %v", point.X, point.Y, err)
	}
	waitFor(t, "#context-menu to open from empty main space", func() bool {
		visible, err := page.Locator("#context-menu").IsVisible()
		return err == nil && visible
	})
}

// rightClickTile opens the tile context menu on tile via a real right-click on
// its name/anchor area. The target is scrolled into view first and the scroll
// event is allowed to settle, so the menu's main-scroll close handler does not
// fire after the menu opens.
func rightClickTile(t *testing.T, page playwright.Page, tile playwright.Locator) {
	t.Helper()
	target := tile.Locator(".name")
	if count, err := target.Count(); err != nil || count == 0 {
		target = tile
	}
	if _, err := target.Evaluate(`(el) => { el.scrollIntoView({ block: "nearest", inline: "nearest" }); return true; }`, nil); err != nil {
		t.Fatalf("scroll tile target into view: %v", err)
	}
	if _, err := page.Evaluate(`() => new Promise(function (resolve) {
		requestAnimationFrame(function () { requestAnimationFrame(function () { resolve(true); }); });
	})`); err != nil {
		t.Fatalf("wait for tile scroll to settle: %v", err)
	}
	box, err := target.BoundingBox()
	if err != nil {
		t.Fatalf("right-click tile target bounding box: %v", err)
	}
	if box == nil {
		t.Fatal("right-click tile target has no bounding box")
	}
	if err := page.Mouse().Click(box.X+box.Width/2, box.Y+box.Height/2, playwright.MouseClickOptions{Button: playwright.MouseButtonRight}); err != nil {
		t.Fatalf("right-click tile: %v", err)
	}
	waitFor(t, "#context-menu to open from a tile", func() bool {
		visible, err := page.Locator("#context-menu").IsVisible()
		return err == nil && visible
	})
}

// clickContextAction chooses a visible #context-menu item by action.
func clickContextAction(t *testing.T, page playwright.Page, action string) {
	t.Helper()
	item := page.Locator(`#context-menu [data-context-action="` + action + `"]`)
	if err := item.Click(); err != nil {
		t.Fatalf("click context action %s: %v", action, err)
	}
}

// openAddEditorFromEmpty opens Add new tile from the empty-space menu.
func openAddEditorFromEmpty(t *testing.T, page playwright.Page) playwright.Locator {
	t.Helper()
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "add")
	editor := page.Locator("#service-editor")
	waitFor(t, "#service-editor to open from Add new tile", func() bool {
		visible, err := editor.IsVisible()
		return err == nil && visible
	})
	return editor
}

// openTileEditor opens Edit tile from the tile's context menu.
func openTileEditor(t *testing.T, page playwright.Page, tile playwright.Locator) playwright.Locator {
	t.Helper()
	rightClickTile(t, page, tile)
	clickContextAction(t, page, "edit")
	editor := page.Locator("#service-editor")
	waitFor(t, "#service-editor to open from Edit tile", func() bool {
		visible, err := editor.IsVisible()
		return err == nil && visible
	})
	return editor
}

// enterReorderMode opens Reorder tiles from the empty-space context menu.
func enterReorderMode(t *testing.T, page playwright.Page) {
	t.Helper()
	rightClickEmptyMain(t, page)
	clickContextAction(t, page, "reorder")
	waitFor(t, "body.is-reorder-mode", func() bool {
		value, err := page.Evaluate(`() => document.body.classList.contains("is-reorder-mode")`)
		ok, _ := value.(bool)
		return err == nil && ok
	})
}

// tileLayoutSnapshot is the computed editorial grid/card layout read by the
// layout and reorder tests.
type tileLayoutSnapshot struct {
	RowGap          string  `json:"rowGap"`
	ColumnGap       string  `json:"columnGap"`
	CardMinHeight   string  `json:"cardMinHeight"`
	CardAspectRatio string  `json:"cardAspectRatio"`
	CardWidth       float64 `json:"cardWidth"`
	CardHeight      float64 `json:"cardHeight"`
	CardRadius      string  `json:"cardRadius"`
	IconWidth       string  `json:"iconWidth"`
	RunHeight       string  `json:"runHeight"`
	TileTop         string  `json:"tileTop"`
}

func readTileLayout(t *testing.T, page playwright.Page) tileLayoutSnapshot {
	t.Helper()
	value, err := page.Evaluate(`() => {
		const grid = document.querySelector(".grid");
		const card = document.querySelector(".tile .btn");
		const top = document.querySelector(".tile .tile-top");
		const icon = document.querySelector(".tile .tile-icon");
		const run = document.querySelector(".tile-run-button");
		if (!grid || !card || !top || !icon) {
			return { error: "missing editorial layout element" };
		}
		const gridStyle = getComputedStyle(grid);
		const cardStyle = getComputedStyle(card);
		const cardBox = card.getBoundingClientRect();
		return {
			rowGap: gridStyle.rowGap,
			columnGap: gridStyle.columnGap,
			cardMinHeight: cardStyle.minHeight,
			cardAspectRatio: cardStyle.aspectRatio,
			cardWidth: cardBox.width,
			cardHeight: cardBox.height,
			cardRadius: cardStyle.borderRadius,
			iconWidth: getComputedStyle(icon).width,
			runHeight: run ? getComputedStyle(run).height : "",
			tileTop: getComputedStyle(top).top
		};
	}`)
	if err != nil {
		t.Fatalf("read the tile layout: %v", err)
	}
	var snapshot tileLayoutSnapshot
	decodePageJSON(t, value, &snapshot)
	if snapshot.CardWidth <= 0 || snapshot.CardAspectRatio == "" {
		t.Fatalf("tile layout probe failed: %v", value)
	}
	return snapshot
}

// zeroCSSMinHeight accepts the computed forms of an unset min-height.
func zeroCSSMinHeight(value string) bool {
	switch value {
	case "", "0", "0px", "none":
		return true
	default:
		return false
	}
}

// assertTwoToOne checks a rendered card/ghost box keeps the 2:1 ratio.
func assertTwoToOne(t *testing.T, what string, width, height float64) {
	t.Helper()
	if width <= 0 || height <= 0 {
		t.Fatalf("%s box = %gx%g, want positive 2:1 dimensions", what, width, height)
	}
	ratio := width / height
	if math.Abs(ratio-2) > 0.03 {
		t.Fatalf("%s ratio = %.4f (%gx%g), want 2:1 within 0.03", what, ratio, width, height)
	}
}

// assertPhoneCardGeometry checks the <=640px 2:1 card geometry: the card keeps
// aspect-ratio: 2 / 1 with no min-height, the grid stays single-column with
// wantGap, and the 390x600 card measures 358x179.
func assertPhoneCardGeometry(t *testing.T, page playwright.Page, wantGap string) {
	t.Helper()
	value, err := page.Evaluate(`() => {
		const grid = document.querySelector(".grid");
		const card = document.querySelector(".tile .btn");
		if (!grid || !card) {
			return null;
		}
		const gridStyle = getComputedStyle(grid);
		const cardStyle = getComputedStyle(card);
		const cardBox = card.getBoundingClientRect();
		const gridBox = grid.getBoundingClientRect();
		return {
			rowGap: gridStyle.rowGap,
			columnGap: gridStyle.columnGap,
			tracks: gridStyle.gridTemplateColumns.trim().split(/\s+/).filter(Boolean).length,
			cardRatio: cardStyle.aspectRatio,
			cardMinHeight: cardStyle.minHeight,
			cardWidth: cardBox.width,
			cardHeight: cardBox.height,
			gridWidth: gridBox.width
		};
	}`)
	if err != nil {
		t.Fatalf("read the phone card geometry: %v", err)
	}
	if value == nil {
		t.Fatal("phone card geometry probe missing .grid or .tile .btn")
	}
	var got struct {
		RowGap        string  `json:"rowGap"`
		ColumnGap     string  `json:"columnGap"`
		Tracks        int     `json:"tracks"`
		CardRatio     string  `json:"cardRatio"`
		CardMinHeight string  `json:"cardMinHeight"`
		CardWidth     float64 `json:"cardWidth"`
		CardHeight    float64 `json:"cardHeight"`
		GridWidth     float64 `json:"gridWidth"`
	}
	decodePageJSON(t, value, &got)
	if got.RowGap != wantGap || got.ColumnGap != wantGap {
		t.Fatalf("phone .grid gaps = %q/%q, want %s/%s", got.RowGap, got.ColumnGap, wantGap, wantGap)
	}
	if got.Tracks != 1 {
		t.Fatalf("phone .grid tracks = %d, want a single column", got.Tracks)
	}
	if got.CardRatio != "2 / 1" {
		t.Fatalf("phone card aspect-ratio = %q, want 2 / 1", got.CardRatio)
	}
	if !zeroCSSMinHeight(got.CardMinHeight) {
		t.Fatalf("phone card min-height = %q, want 0", got.CardMinHeight)
	}
	if math.Abs(got.CardWidth-got.GridWidth) > 1 {
		t.Fatalf("phone card width = %g, want the single grid track width %g", got.CardWidth, got.GridWidth)
	}
	if math.Abs(got.CardWidth-358) > 2 || math.Abs(got.CardHeight-179) > 2 {
		t.Fatalf("phone card box = %gx%g, want 358x179 within 2px", got.CardWidth, got.CardHeight)
	}
	assertTwoToOne(t, "phone card", got.CardWidth, got.CardHeight)
}

// assertMobileTileContained checks a rich 390x600 tile: top/bottom pills,
// title, clamped description, meta and run pill stay inside the 2:1 card
// without overlapping, no Open CTA exists, and the page has no horizontal overflow.
func assertMobileTileContained(t *testing.T, page playwright.Page, selector string) {
	t.Helper()
	value, err := page.Evaluate(`(selector) => {
		const tile = document.querySelector(selector);
		if (!tile) {
			return { problems: ["missing tile " + selector] };
		}
		const card = tile.querySelector("a.btn");
		if (!card) {
			return { problems: ["missing a.btn in " + selector] };
		}
		const cardBox = card.getBoundingClientRect();
		const problems = [];
		const visible = (el) => {
			if (!el) return false;
			const style = getComputedStyle(el);
			return style.display !== "none" && style.visibility !== "hidden" && parseFloat(style.opacity || "1") > 0;
		};
		const box = (el) => el.getBoundingClientRect();
		const tol = 1.5;
		const inside = (name, el, outer, outerName) => {
			const b = box(el);
			if (b.width <= 0 || b.height <= 0) {
				problems.push(name + " has no rendered box");
				return;
			}
			if (b.left < outer.left - tol || b.right > outer.right + tol ||
				b.top < outer.top - tol || b.bottom > outer.bottom + tol) {
				problems.push(name + " escapes " + outerName +
					" (" + [b.left, b.top, b.right, b.bottom].map((n) => Math.round(n)).join(",") +
					" vs " + [outer.left, outer.top, outer.right, outer.bottom].map((n) => Math.round(n)).join(",") + ")");
			}
		};
		const overlap = (aName, aEl, bName, bEl) => {
			if (!visible(aEl) || !visible(bEl)) return;
			const a = box(aEl);
			const b = box(bEl);
			const overlapW = Math.min(a.right, b.right) - Math.max(a.left, b.left);
			const overlapH = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
			if (overlapW > 1 && overlapH > 1) {
				problems.push(aName + " overlaps " + bName + " (" + Math.round(overlapW) + "x" + Math.round(overlapH) + ")");
			}
		};

		const top = tile.querySelector(".tile-top");
		const bottom = tile.querySelector(".tile-bottom");
		const info = tile.querySelector(".tile-info");
		const title = tile.querySelector(".tile-title");
		const desc = tile.querySelector(".tile-description");
		const meta = tile.querySelector(".tile-meta");
		const run = tile.querySelector(".tile-run");
		const category = tile.querySelector(".tile-category");
		const status = tile.querySelector(".tile-status");
		const favorite = tile.querySelector(".tile-favorite");

		if (tile.querySelector(".tile-badge")) {
			problems.push(".tile-badge is present on the phone card");
		}
		if (tile.querySelector(".tile-open") || document.querySelector(".tile-open")) {
			problems.push(".tile-open is present on the phone card");
		}
		for (const [name, el] of [
			[".tile-top", top],
			[".tile-bottom", bottom],
			[".tile-info", info],
			[".tile-title", title],
			[".tile-description", desc],
			[".tile-favorite", favorite]
		]) {
			if (!el) {
				problems.push("missing " + name);
				continue;
			}
			if (!visible(el)) {
				problems.push(name + " is not visible on the phone card");
				continue;
			}
			inside(name, el, cardBox, "the card");
		}
		// The run pill is optional (only tiles with commands render it), but a
		// rendered run pill must be visible and contained.
		if (run) {
			if (!visible(run)) problems.push(".tile-run is not visible on the phone card");
			else inside(".tile-run", run, cardBox, "the card");
		}
		if (top && visible(top)) {
			if (category) {
				if (!visible(category)) problems.push(".tile-category is not visible");
				else inside(".tile-category", category, box(top), ".tile-top");
			}
			if (status) {
				if (!visible(status)) problems.push(".tile-status is not visible");
				else inside(".tile-status", status, box(top), ".tile-top");
			}
			if (favorite && status && visible(status)) {
				inside(".tile-favorite", favorite, box(status), ".tile-status");
			}
		}
		overlap(".tile-category", category, ".tile-status", status);
		overlap(".tile-category", category, ".tile-favorite", favorite);
		if (bottom && visible(bottom)) {
			for (const [name, el] of [[".tile-meta", meta], [".tile-run", run]]) {
				if (el && visible(el)) {
					inside(name + " in the bottom bar", el, box(bottom), ".tile-bottom");
				}
			}
		}
		overlap(".tile-top", top, ".tile-title", title);
		overlap(".tile-top", top, ".tile-description", desc);
		overlap(".tile-title", title, ".tile-bottom", bottom);
		overlap(".tile-description", desc, ".tile-bottom", bottom);
		overlap(".tile-meta", meta, ".tile-run", run);

		if (!desc) {
			problems.push("missing .tile-description");
		} else {
			const ds = getComputedStyle(desc);
			if (ds.display === "none") {
				problems.push(".tile-description is hidden on the phone card");
			}
			const clamp = ds.webkitLineClamp || ds.getPropertyValue("-webkit-line-clamp");
			if (String(clamp).trim() !== "2") {
				problems.push(".tile-description line clamp = " + clamp + ", want 2");
			}
			if (ds.overflow !== "hidden") {
				problems.push(".tile-description overflow = " + ds.overflow + ", want hidden");
			}
			const lineHeight = parseFloat(ds.lineHeight) || 0;
			if (box(desc).height > lineHeight*2 + 2) {
				problems.push(".tile-description exceeds two clamped lines");
			}
		}

		if (document.documentElement.scrollWidth > window.innerWidth + 1) {
			problems.push("document horizontal overflow: " + document.documentElement.scrollWidth + " > " + window.innerWidth);
		}
		const main = document.getElementById("dashboard-main");
		if (main && main.scrollWidth > main.clientWidth + 1) {
			problems.push("main horizontal overflow: " + main.scrollWidth + " > " + main.clientWidth);
		}
		if (cardBox.left < -1 || cardBox.right > window.innerWidth + 1) {
			problems.push("card lies outside the viewport horizontally");
		}
		return { problems: problems, width: cardBox.width, height: cardBox.height };
	}`, selector)
	if err != nil {
		t.Fatalf("inspect the mobile tile containment: %v", err)
	}
	var result struct {
		Problems []string `json:"problems"`
		Width    float64  `json:"width"`
		Height   float64  `json:"height"`
	}
	decodePageJSON(t, value, &result)
	if len(result.Problems) > 0 {
		t.Fatalf("mobile tile %s containment problems:\n%s", selector, strings.Join(result.Problems, "\n"))
	}
	assertTwoToOne(t, "mobile tile "+selector, result.Width, result.Height)
}

// assertTinyPhoneRules checks the <=360px tiny-phone rules: hidden
// description/route, right-aligned bottom bar, 84px category cap, 58px
// clearance and 2:1 cards.
func assertTinyPhoneRules(t *testing.T, page playwright.Page) {
	t.Helper()
	value, err := page.Evaluate(`() => {
		const tile = document.querySelector(".tile");
		if (!tile) return null;
		const card = tile.querySelector("a.btn");
		const box = card.getBoundingClientRect();
		const desc = getComputedStyle(tile.querySelector(".tile-description"));
		const route = getComputedStyle(tile.querySelector(".tile-route"));
		const bottom = getComputedStyle(tile.querySelector(".tile-bottom"));
		const category = getComputedStyle(tile.querySelector(".tile-category"));
		const info = getComputedStyle(tile.querySelector(".tile-info"));
		return {
			width: box.width,
			height: box.height,
			descriptionDisplay: desc.display,
			routeDisplay: route.display,
			bottomJustify: bottom.justifyContent,
			categoryMaxWidth: category.maxWidth,
			infoPaddingBottom: info.paddingBottom,
			documentWidth: document.documentElement.scrollWidth,
			viewportWidth: window.innerWidth
		};
	}`)
	if err != nil {
		t.Fatalf("read the tiny-phone rules: %v", err)
	}
	if value == nil {
		t.Fatal("tiny-phone probe missing .tile")
	}
	var got struct {
		Width              float64 `json:"width"`
		Height             float64 `json:"height"`
		DescriptionDisplay string  `json:"descriptionDisplay"`
		RouteDisplay       string  `json:"routeDisplay"`
		BottomJustify      string  `json:"bottomJustify"`
		CategoryMaxWidth   string  `json:"categoryMaxWidth"`
		InfoPaddingBottom  string  `json:"infoPaddingBottom"`
		DocumentWidth      int     `json:"documentWidth"`
		ViewportWidth      int     `json:"viewportWidth"`
	}
	decodePageJSON(t, value, &got)
	if got.DescriptionDisplay != "none" || got.RouteDisplay != "none" {
		t.Fatalf("tiny-phone description/route display = %q/%q, want none/none", got.DescriptionDisplay, got.RouteDisplay)
	}
	if got.BottomJustify != "flex-end" {
		t.Fatalf("tiny-phone bottom bar justify-content = %q, want flex-end", got.BottomJustify)
	}
	if got.CategoryMaxWidth != "84px" {
		t.Fatalf("tiny-phone category max-width = %q, want 84px", got.CategoryMaxWidth)
	}
	if got.InfoPaddingBottom != "58px" {
		t.Fatalf("tiny-phone .tile-info padding-bottom = %q, want 58px", got.InfoPaddingBottom)
	}
	if got.DocumentWidth > got.ViewportWidth+1 {
		t.Fatalf("tiny-phone horizontal overflow: %d > %d", got.DocumentWidth, got.ViewportWidth)
	}
	if math.Abs(got.Width-328) > 2 || math.Abs(got.Height-164) > 2 {
		t.Fatalf("tiny-phone card box = %gx%g, want 328x164 within 2px", got.Width, got.Height)
	}
	assertTwoToOne(t, "tiny-phone card", got.Width, got.Height)
}

// newTouchPage opens an offline phone context with touch input so the
// coarse-pointer media queries apply while checking the 2:1 phone geometry.
func newTouchPage(t *testing.T, base string) playwright.Page {
	t.Helper()
	ctx, err := sharedBrowser.NewContext(playwright.BrowserNewContextOptions{
		BaseURL:  playwright.String(base),
		HasTouch: playwright.Bool(true),
		IsMobile: playwright.Bool(true),
		Viewport: &playwright.Size{Width: 390, Height: 600},
	})
	if err != nil {
		t.Fatalf("new touch browser context: %v", err)
	}
	t.Cleanup(func() { _ = ctx.Close() })
	page, err := ctx.NewPage()
	if err != nil {
		t.Fatalf("new touch page: %v", err)
	}
	if err := page.Route("**/*", func(route playwright.Route) {
		u := route.Request().URL()
		if u == base || strings.HasPrefix(u, base+"/") || strings.HasPrefix(u, "data:") {
			_ = route.Continue()
			return
		}
		_ = route.Abort()
	}); err != nil {
		t.Fatalf("route touch same-origin requests: %v", err)
	}
	return page
}

// assertDonutPercents checks the Home lab conic-gradient stops written as CSS
// custom properties.
func assertDonutPercents(t *testing.T, page playwright.Page, wantUp, wantDownEnd float64) {
	t.Helper()
	value, err := page.Evaluate(`() => {
		const donut = document.getElementById("home-donut");
		if (!donut) return null;
		const style = getComputedStyle(donut);
		return {
			up: parseFloat(style.getPropertyValue("--home-up-pct")),
			downEnd: parseFloat(style.getPropertyValue("--home-down-end"))
		};
	}`)
	if err != nil {
		t.Fatalf("read the Home lab donut percentages: %v", err)
	}
	if value == nil {
		t.Fatal("#home-donut is missing so its percentages cannot be read")
	}
	var got struct {
		Up      float64 `json:"up"`
		DownEnd float64 `json:"downEnd"`
	}
	decodePageJSON(t, value, &got)
	if math.Abs(got.Up-wantUp) > 0.05 {
		t.Fatalf("--home-up-pct = %g, want %g", got.Up, wantUp)
	}
	if math.Abs(got.DownEnd-wantDownEnd) > 0.05 {
		t.Fatalf("--home-down-end = %g, want %g", got.DownEnd, wantDownEnd)
	}
}

type contrastSpec struct {
	Key      string
	Label    string
	Selector string
	FG       string
	BG       string
	Kind     string
}

var contrastViewSpecs = []contrastSpec{
	{Key: "body_text", Label: "Body text", Selector: "body", FG: "color", BG: "auto", Kind: "text"},
	{Key: "header_title", Label: "Header title", Selector: ".dashboard-header h1", FG: "color", BG: "auto", Kind: "text"},
	{Key: "dashboard_subtitle", Label: "Header Home lab subtitle", Selector: ".dashboard-subtitle", FG: "color", BG: "auto", Kind: "text"},
	{Key: "clock", Label: "Header clock", Selector: "#clock", FG: "color", BG: "auto", Kind: "text"},
	{Key: "sidebar_title", Label: "Sidebar title", Selector: ".sidebar-title", FG: "color", BG: "auto", Kind: "text"},
	{Key: "nav_filter_inactive", Label: "Inactive nav filter", Selector: `.nav-filter[data-filter="favorite"]`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "nav_filter_active", Label: "Active nav filter", Selector: `.nav-filter[aria-current="page"]`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "nav_count", Label: "Active nav count pill", Selector: `.nav-filter[data-filter="all"] .nav-count`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "tile_name", Label: "Tile name (Accent Note)", Selector: `.tile[data-name="Accent Note"] .name`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "tile_description", Label: "Tile description", Selector: `.tile[data-name="Accent Note"] .tile-description`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "tile_category", Label: "Tile category pill", Selector: `.tile[data-name="Accent Note"] .tile-category`, FG: "color", BG: "tile-overlay", Kind: "text"},
	{Key: "tile_favorite", Label: "Tile favourite star (pressed)", Selector: `.tile[data-name="Accent Note"] .tile-favorite`, FG: "svg", BG: "tile-overlay", Kind: "non-text"},
	{Key: "tile_favorite_unpressed", Label: "Tile favourite star (unpressed)", Selector: `.tile[data-name="Plain Default"] .tile-favorite`, FG: "svg", BG: "tile-overlay", Kind: "non-text"},
	{Key: "tile_route", Label: "Tile route label", Selector: `.tile[data-name="Proxied Run"] .tile-route`, FG: "color", BG: "tile-overlay", Kind: "text"},
	{Key: "tile_checked", Label: "Tile checked label", Selector: `.tile[data-name="Proxied Run"] .tile-checked`, FG: "color", BG: "tile-overlay", Kind: "text"},
	{Key: "tile_icon_accent", Label: "Tile icon ink on accent icon tile (#feba6c)", Selector: `.tile[data-name="Accent Note"] .icon`, FG: "color", BG: "medallion", Kind: "non-text"},
	{Key: "tile_icon_teal", Label: "Tile icon ink on accent icon tile (#409fa5)", Selector: `.tile[data-name="Proxied Run"] .icon`, FG: "color", BG: "medallion", Kind: "non-text"},
	{Key: "tile_icon_default", Label: "Tile icon default ink on accent icon tile", Selector: `.tile[data-name="Plain Default"] .icon`, FG: "color", BG: "medallion", Kind: "non-text"},
	{Key: "tile_icon_cover", Label: "Cover tile icon ink on accent icon tile", Selector: `.tile[data-name="Cover Card"] .icon`, FG: "color", BG: "medallion", Kind: "non-text"},
	{Key: "run_button_icon", Label: "Run pill icon vs pill bg", Selector: `.tile[data-name="Proxied Run"] .tile-run-button`, FG: "svg", BG: "tile-overlay", Kind: "non-text"},
	{Key: "run_label_text", Label: "Run pill label text", Selector: `.tile[data-name="Proxied Run"] .tile-run-label`, FG: "color", BG: "tile-overlay", Kind: "text"},
	{Key: "health_dot_up", Label: "Health dot (up) vs pill bg", Selector: `.tile[data-name="Proxied Run"] .tile-health`, FG: "pseudo", BG: "tile-overlay", Kind: "non-text"},
	{Key: "health_dot_unknown", Label: "Health dot (unknown) vs pill bg", Selector: `.tile[data-name="Plain Default"] .tile-health`, FG: "pseudo", BG: "tile-overlay", Kind: "non-text"},
	{Key: "tile_health_up_text", Label: "Health pill text (up)", Selector: `.tile[data-name="Proxied Run"] .tile-health`, FG: "color", BG: "tile-overlay", Kind: "text"},
	{Key: "tile_health_unknown_text", Label: "Health pill text (unknown)", Selector: `.tile[data-name="Plain Default"] .tile-health`, FG: "color", BG: "tile-overlay", Kind: "text"},
	{Key: "home_title", Label: "Home lab card title", Selector: ".home-head h3", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_live", Label: "Home lab Live pill", Selector: ".home-live", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_online", Label: "Home lab donut count", Selector: "#home-online", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_donut_label", Label: "Home lab donut label", Selector: ".home-donut span", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_status", Label: "Home lab status", Selector: "#home-status", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_detail", Label: "Home lab detail", Selector: "#home-detail", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_row_label", Label: "Home lab row label", Selector: ".home-row span", FG: "color", BG: "home", Kind: "text"},
	{Key: "home_row_value", Label: "Home lab row value", Selector: ".home-row b", FG: "color", BG: "home", Kind: "text"},
	{Key: "filter_input_text", Label: "Filter input text", Selector: "#service-filter", FG: "color", BG: "auto", Kind: "text"},
	{Key: "run_status_text", Label: "Run status text vs main bg", Selector: "#run-status", FG: "color", BG: "auto", Kind: "text"},
	{Key: "footer_text", Label: "Footer text vs footer bg", Selector: "#dashboard-footer", FG: "color", BG: "auto", Kind: "text"},
}

var contrastContextEmptySpecs = []contrastSpec{
	{Key: "context_menu_add", Label: "Context menu item (Add new tile)", Selector: `#context-menu [data-context-action="add"]`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "context_menu_reorder", Label: "Context menu item (Reorder tiles)", Selector: `#context-menu [data-context-action="reorder"]`, FG: "color", BG: "auto", Kind: "text"},
}

var contrastContextSpecs = []contrastSpec{
	{Key: "context_menu_item", Label: "Context menu item (Edit tile)", Selector: `#context-menu [data-context-action="edit"]`, FG: "color", BG: "auto", Kind: "text"},
	{Key: "context_menu_danger", Label: "Context menu danger item (Remove tile)", Selector: `#context-menu .context-menu-item-danger`, FG: "color", BG: "auto", Kind: "text"},
}

var contrastReorderSpecs = []contrastSpec{
	{Key: "reorder_done", Label: "Reorder mode Done button", Selector: "#reorder-done", FG: "color", BG: "auto", Kind: "text"},
}

var contrastEditorSpecs = []contrastSpec{
	{Key: "editor_title", Label: "Editor dialog title", Selector: "#service-editor .editor-title", FG: "color", BG: "auto", Kind: "text"},
	{Key: "editor_label", Label: "Editor field label", Selector: "#service-editor .editor-label", FG: "color", BG: "auto", Kind: "text"},
	{Key: "editor_input_text", Label: "Editor input text", Selector: "#service-name", FG: "color", BG: "auto", Kind: "text"},
	{Key: "editor_hint", Label: "Editor hint text", Selector: "#service-editor .editor-hint", FG: "color", BG: "auto", Kind: "text"},
	{Key: "editor_primary_button", Label: "Editor primary button (Save)", Selector: "#service-save", FG: "color", BG: "auto", Kind: "text"},
	{Key: "editor_ghost_button", Label: "Editor ghost button (Cancel)", Selector: "#service-cancel", FG: "color", BG: "auto", Kind: "text"},
}

var contrastConfirmSpecs = []contrastSpec{
	{Key: "confirm_title", Label: "Confirm dialog title", Selector: "#confirm-title", FG: "color", BG: "auto", Kind: "text"},
	{Key: "confirm_message", Label: "Confirm dialog message", Selector: "#confirm-message", FG: "color", BG: "auto", Kind: "text"},
	{Key: "confirm_ghost_button", Label: "Confirm ghost button (Cancel)", Selector: "#confirm-cancel", FG: "color", BG: "auto", Kind: "text"},
	{Key: "confirm_danger_button", Label: "Confirm danger button (Remove)", Selector: "#confirm-remove", FG: "color", BG: "auto", Kind: "text"},
}

var contrastShortcutsSpecs = []contrastSpec{
	{Key: "shortcuts_title", Label: "Shortcuts dialog title", Selector: "#shortcuts-title", FG: "color", BG: "auto", Kind: "text"},
	{Key: "shortcuts_item_text", Label: "Shortcuts dialog item text", Selector: ".shortcuts-list li span", FG: "color", BG: "auto", Kind: "text"},
	{Key: "shortcuts_kbd_text", Label: "Shortcuts dialog kbd text", Selector: ".shortcuts-list kbd", FG: "color", BG: "auto", Kind: "text"},
}

type contrastRawRow struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Selector   string  `json:"selector"`
	FG         string  `json:"fg"`
	BG         string  `json:"bg"`
	Ratio      float64 `json:"ratio"`
	FontSizePx float64 `json:"fontSizePx"`
	FontWeight int     `json:"fontWeight"`
	Kind       string  `json:"kind"`
}

type contrastRow struct {
	Theme      string  `json:"theme"`
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Selector   string  `json:"selector"`
	Foreground string  `json:"foreground"`
	Background string  `json:"background"`
	Ratio      float64 `json:"ratio"`
	Kind       string  `json:"kind"`
	FontSizePx float64 `json:"fontSizePx,omitempty"`
	FontWeight int     `json:"fontWeight,omitempty"`
	LargeText  bool    `json:"largeText,omitempty"`
	Required   float64 `json:"required"`
	Pass       bool    `json:"pass"`
	Status     string  `json:"status"`
}

type contrastSummary struct {
	Total           int     `json:"total"`
	Passed          int     `json:"passed"`
	Failed          int     `json:"failed"`
	Status          string  `json:"status"`
	MinRatio        float64 `json:"minRatio"`
	MinTextRatio    float64 `json:"minTextRatio"`
	MinNonTextRatio float64 `json:"minNonTextRatio"`
}

type contrastThemeReport struct {
	Rows    []contrastRow   `json:"rows"`
	Summary contrastSummary `json:"summary"`
}

type contrastFailure struct {
	Theme      string  `json:"theme"`
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Selector   string  `json:"selector"`
	Foreground string  `json:"foreground"`
	Background string  `json:"background"`
	Ratio      float64 `json:"ratio"`
	Required   float64 `json:"required"`
	Kind       string  `json:"kind"`
}

type contrastThresholds struct {
	NormalText          float64 `json:"normalText"`
	LargeText           float64 `json:"largeText"`
	NonText             float64 `json:"nonText"`
	LargeTextDefinition string  `json:"largeTextDefinition"`
}

type contrastReport struct {
	Test        string                         `json:"test"`
	Standard    string                         `json:"standard"`
	GeneratedAt string                         `json:"generatedAt"`
	Thresholds  contrastThresholds             `json:"thresholds"`
	Summary     contrastSummary                `json:"summary"`
	Themes      map[string]contrastThemeReport `json:"themes"`
	Rows        []contrastRow                  `json:"rows"`
	Failures    []contrastFailure              `json:"failures"`
}

func auditContrast(t *testing.T, page playwright.Page, theme string, specs []contrastSpec) []contrastRow {
	t.Helper()
	waitForCssAnimations(t, page)
	payload := make([]interface{}, 0, len(specs))
	for _, spec := range specs {
		payload = append(payload, map[string]interface{}{
			"key":      spec.Key,
			"label":    spec.Label,
			"selector": spec.Selector,
			"fg":       spec.FG,
			"bg":       spec.BG,
			"kind":     spec.Kind,
		})
	}
	value, err := page.Evaluate(`(specs) => window.__doorwardContrastAudit(specs)`, payload)
	if err != nil {
		t.Fatalf("contrast audit (%s): %v", theme, err)
	}
	var raw []contrastRawRow
	decodePageJSON(t, value, &raw)
	if len(raw) != len(specs) {
		t.Fatalf("contrast audit (%s) returned %d rows, want %d", theme, len(raw), len(specs))
	}
	rows := make([]contrastRow, 0, len(raw))
	for _, item := range raw {
		required, large := requiredContrast(item.Kind, item.FontSizePx, item.FontWeight)
		pass := item.Ratio+1e-9 >= required
		status := "PASS"
		if !pass {
			status = "FAIL"
		}
		rows = append(rows, contrastRow{
			Theme:      theme,
			Key:        item.Key,
			Label:      item.Label,
			Selector:   item.Selector,
			Foreground: item.FG,
			Background: item.BG,
			Ratio:      round3(item.Ratio),
			Kind:       item.Kind,
			FontSizePx: round3(item.FontSizePx),
			FontWeight: item.FontWeight,
			LargeText:  large,
			Required:   required,
			Pass:       pass,
			Status:     status,
		})
	}
	return rows
}

// waitForCssAnimations waits for running CSS transitions (for example the
// tile colour transition after a theme switch) so computed colours are final.
func waitForCssAnimations(t *testing.T, page playwright.Page) {
	t.Helper()
	value, err := page.Evaluate(`async () => {
		var deadline = Date.now() + 5000;
		while (Date.now() < deadline) {
			var running = document.getAnimations().filter(function (animation) {
				return animation.playState === "running";
			});
			if (running.length === 0) {
				return true;
			}
			await new Promise(function (resolve) { setTimeout(resolve, 25); });
		}
		return false;
	}`)
	if err != nil {
		t.Fatalf("wait for CSS transitions: %v", err)
	}
	if done, ok := value.(bool); !ok || !done {
		t.Fatal("CSS transitions did not finish within 5s")
	}
}

func requiredContrast(kind string, fontSizePx float64, fontWeight int) (float64, bool) {
	if kind == "non-text" {
		return 3.0, false
	}
	large := fontSizePx >= 24 || (fontWeight >= 700 && fontSizePx >= 18.66)
	if large {
		return 3.0, true
	}
	return 4.5, false
}

func round3(value float64) float64 {
	if math.IsInf(value, 1) || math.IsNaN(value) {
		return 0
	}
	return math.Round(value*1000) / 1000
}

func summarizeContrast(rows []contrastRow) contrastSummary {
	summary := contrastSummary{Total: len(rows), Status: "PASS"}
	minRatio := math.Inf(1)
	minTextRatio := math.Inf(1)
	minNonTextRatio := math.Inf(1)
	for _, row := range rows {
		if row.Pass {
			summary.Passed++
		} else {
			summary.Failed++
		}
		if row.Ratio < minRatio {
			minRatio = row.Ratio
		}
		if row.Kind == "non-text" {
			if row.Ratio < minNonTextRatio {
				minNonTextRatio = row.Ratio
			}
		} else if row.Ratio < minTextRatio {
			minTextRatio = row.Ratio
		}
	}
	if summary.Failed > 0 {
		summary.Status = "FAIL"
	}
	summary.MinRatio = round3(minRatio)
	summary.MinTextRatio = round3(minTextRatio)
	summary.MinNonTextRatio = round3(minNonTextRatio)
	return summary
}

func contrastReportPath(t *testing.T) string {
	t.Helper()
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("locate the repository root: %v", err)
	}
	return filepath.Join(filepath.Dir(root), ".project-manager", "verification", "doorward-theme-contrast.json")
}

func writeContrastReport(t *testing.T, report contrastReport) string {
	t.Helper()
	path := contrastReportPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create the verification directory: %v", err)
	}
	var buf strings.Builder
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		t.Fatalf("encode the contrast report: %v", err)
	}
	if err := os.WriteFile(path, []byte(buf.String()), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// contrastHelperScript installs window.__doorwardContrastTools and
// window.__doorwardContrastAudit. It parses computed rgb()/color(srgb ...)
// values, composites translucent ancestor backgrounds down to an opaque base
// and computes WCAG 2.x contrast ratios in the page.
const contrastHelperScript = `(() => {
	"use strict";
	if (window.__doorwardContrastTools) {
		return true;
	}

	function parseAlpha(token) {
		var text = String(token).trim();
		if (text.slice(-1) === "%") {
			return parseFloat(text) / 100;
		}
		return parseFloat(text);
	}

	function parseColor(input) {
		if (input === null || input === undefined) {
			return null;
		}
		var text = String(input).trim().toLowerCase();
		if (text === "" || text === "none") {
			return null;
		}
		if (text === "transparent") {
			return { r: 0, g: 0, b: 0, a: 0 };
		}
		var match = text.match(/^rgba?\(([^)]+)\)$/);
		if (match) {
			var parts = match[1].trim().split(/\s*[,/]\s*|\s+/).filter(function (part) { return part !== ""; });
			if (parts.length < 3) {
				return null;
			}
			var red = parseFloat(parts[0]);
			var green = parseFloat(parts[1]);
			var blue = parseFloat(parts[2]);
			var alpha = parts.length > 3 ? parseAlpha(parts[3]) : 1;
			if (isNaN(red) || isNaN(green) || isNaN(blue) || isNaN(alpha)) {
				return null;
			}
			return { r: red, g: green, b: blue, a: alpha };
		}
		match = text.match(/^color\(\s*srgb\s+([^)]+)\)$/);
		if (match) {
			var body = match[1].trim();
			var colorAlpha = 1;
			var slash = body.split("/");
			if (slash.length > 1) {
				colorAlpha = parseAlpha(slash[1].trim());
				body = slash[0].trim();
			}
			var comps = body.split(/\s+/).filter(function (part) { return part !== ""; });
			if (comps.length < 3) {
				return null;
			}
			var convert = function (token) {
				var value = parseFloat(token);
				if (isNaN(value)) {
					return 0;
				}
				return token.indexOf("%") !== -1 ? value * 2.55 : value * 255;
			};
			return { r: convert(comps[0]), g: convert(comps[1]), b: convert(comps[2]), a: colorAlpha };
		}
		match = text.match(/^#([0-9a-f]{3,8})$/);
		if (match) {
			var hex = match[1];
			if (hex.length === 3 || hex.length === 4) {
				return {
					r: parseInt(hex.charAt(0) + hex.charAt(0), 16),
					g: parseInt(hex.charAt(1) + hex.charAt(1), 16),
					b: parseInt(hex.charAt(2) + hex.charAt(2), 16),
					a: hex.length === 4 ? parseInt(hex.charAt(3) + hex.charAt(3), 16) / 255 : 1
				};
			}
			if (hex.length === 6 || hex.length === 8) {
				return {
					r: parseInt(hex.slice(0, 2), 16),
					g: parseInt(hex.slice(2, 4), 16),
					b: parseInt(hex.slice(4, 6), 16),
					a: hex.length === 8 ? parseInt(hex.slice(6, 8), 16) / 255 : 1
				};
			}
		}
		return null;
	}

	function formatColor(color) {
		if (!color) {
			return "none";
		}
		return "rgb(" + Math.round(color.r) + ", " + Math.round(color.g) + ", " + Math.round(color.b) + ")";
	}

	function composite(top, bottom) {
		var alpha = top.a === undefined ? 1 : top.a;
		if (alpha < 0) {
			alpha = 0;
		}
		if (alpha > 1) {
			alpha = 1;
		}
		return {
			r: top.r * alpha + bottom.r * (1 - alpha),
			g: top.g * alpha + bottom.g * (1 - alpha),
			b: top.b * alpha + bottom.b * (1 - alpha),
			a: 1
		};
	}

	function effectiveBg(el) {
		var layers = [];
		var node = el;
		while (node && node.nodeType === 1) {
			var computed = getComputedStyle(node);
			var color = parseColor(computed.backgroundColor);
			if (color && color.a > 0) {
				layers.push(color);
				if (color.a >= 0.9999) {
					break;
				}
			}
			node = node.parentElement;
		}
		var result = { r: 255, g: 255, b: 255, a: 1 };
		for (var i = layers.length - 1; i >= 0; i--) {
			result = composite(layers[i], result);
		}
		return result;
	}

	// overlayBg composites the element's own translucent layers (glass pills,
	// run pill, etc.) over the opaque card/Home lab base, stopping at the
	// tile, anchor or home-card boundary instead of walking out to the shell.
	function overlayBg(el, base) {
		var layers = [];
		var node = el;
		while (node && node.nodeType === 1) {
			if (node.classList && (node.classList.contains("tile") || node.classList.contains("btn") || node.classList.contains("home-card"))) {
				break;
			}
			var color = parseColor(getComputedStyle(node).backgroundColor);
			if (color && color.a > 0) {
				layers.push(color);
				if (color.a >= 0.9999) {
					break;
				}
			}
			node = node.parentElement;
		}
		var result = base;
		for (var i = layers.length - 1; i >= 0; i--) {
			result = composite(layers[i], result);
		}
		return result;
	}

	function gradientStops(value) {
		var stops = [];
		var re = /(#[0-9a-fA-F]{3,8}|rgba?\([^)]*\)|color\(\s*srgb\s+[^)]*\))/g;
		var match;
		while ((match = re.exec(String(value || "")))) {
			var parsed = parseColor(match[1]);
			if (parsed) {
				stops.push(parsed);
			}
		}
		return stops;
	}

	function homeCandidates(el) {
		var card = el.closest ? el.closest(".home-card") : null;
		if (!card) {
			card = document.querySelector(".home-card");
		}
		if (!card) {
			return [];
		}
		var stops = gradientStops(getComputedStyle(card).getPropertyValue("--home-card-bg"));
		var candidates = [];
		for (var i = 0; i < stops.length; i++) {
			candidates.push(overlayBg(el, stops[i]));
		}
		return candidates;
	}

	function probeToken(host, token) {
		var probe = document.createElement("span");
		probe.style.backgroundColor = "var(" + token + ")";
		probe.style.position = "absolute";
		probe.style.visibility = "hidden";
		probe.style.pointerEvents = "none";
		host.appendChild(probe);
		var color = parseColor(getComputedStyle(probe).backgroundColor);
		host.removeChild(probe);
		return color;
	}

	function linearChannel(channel) {
		var value = channel / 255;
		return value <= 0.04045 ? value / 12.92 : Math.pow((value + 0.055) / 1.055, 2.4);
	}

	function luminance(color) {
		return 0.2126 * linearChannel(color.r) +
			0.7152 * linearChannel(color.g) +
			0.0722 * linearChannel(color.b);
	}

	function contrast(a, b) {
		var first = luminance(a);
		var second = luminance(b);
		var lighter = Math.max(first, second);
		var darker = Math.min(first, second);
		return (lighter + 0.05) / (darker + 0.05);
	}

	function parseFontWeight(value) {
		var numeric = parseInt(value, 10);
		if (!isNaN(numeric)) {
			return numeric;
		}
		return value === "bold" ? 700 : 400;
	}

	function visibleSvgPaint(host) {
		var fallback = parseColor(getComputedStyle(host).color);
		var svgs = host.querySelectorAll("svg");
		for (var i = 0; i < svgs.length; i++) {
			var svgStyle = getComputedStyle(svgs[i]);
			if (svgStyle.display === "none" || svgStyle.visibility === "hidden") {
				continue;
			}
			var shapes = svgs[i].querySelectorAll("path, rect, circle, line, polyline, polygon");
			for (var j = 0; j < shapes.length; j++) {
				var shapeStyle = getComputedStyle(shapes[j]);
				var fill = parseColor(shapeStyle.fill);
				if (fill) {
					return fill;
				}
				var stroke = parseColor(shapeStyle.stroke);
				if (stroke) {
					return stroke;
				}
			}
			return fallback;
		}
		return fallback;
	}

	function probeColorMix(host, declaration) {
		var probe = document.createElement("span");
		probe.style.backgroundColor = declaration;
		probe.style.position = "absolute";
		probe.style.visibility = "hidden";
		probe.style.pointerEvents = "none";
		host.appendChild(probe);
		var color = parseColor(getComputedStyle(probe).backgroundColor);
		host.removeChild(probe);
		return color;
	}

	function audit(specs) {
		var rows = [];
		for (var i = 0; i < specs.length; i++) {
			var spec = specs[i];
			var el = document.querySelector(spec.selector);
			if (!el) {
				throw new Error("contrast audit: missing element for " + spec.key + " (" + spec.selector + ")");
			}
			var computed = getComputedStyle(el);
			var fg = null;
			if (spec.fg === "background") {
				fg = parseColor(computed.backgroundColor);
			} else if (spec.fg === "pseudo") {
				fg = parseColor(getComputedStyle(el, "::before").backgroundColor);
			} else if (spec.fg === "svg") {
				fg = visibleSvgPaint(el);
			} else {
				fg = parseColor(computed.color);
			}
			if (!fg) {
				throw new Error("contrast audit: unreadable foreground for " + spec.key + " (" + spec.selector + "): " + String(computed.color));
			}
			var candidates = [];
			var tile = el.closest ? el.closest(".tile") : null;
			var button = tile ? tile.querySelector(".btn") : null;
			if (spec.bg === "tile") {
				if (!button) {
					throw new Error("contrast audit: missing tile link for " + spec.key);
				}
				candidates.push(effectiveBg(button));
			} else if (spec.bg === "tile-overlay") {
				if (!button) {
					throw new Error("contrast audit: missing tile link for " + spec.key);
				}
				candidates.push(overlayBg(el, effectiveBg(button)));
			} else if (spec.bg === "medallion") {
				var host = tile || el;
				var iconStops = [
					"color-mix(in srgb, var(--tile-accent) 34%, var(--tile-art-bg))",
					"color-mix(in srgb, var(--tile-accent) 18%, var(--tile-art-bg))"
				];
				for (var s = 0; s < iconStops.length; s++) {
					var mixed = probeColorMix(host, iconStops[s]);
					if (mixed) {
						candidates.push(mixed);
					}
				}
				if (candidates.length === 0) {
					candidates.push(effectiveBg(el));
				}
			} else if (spec.bg === "home") {
				var homeColors = homeCandidates(el);
				for (var h = 0; h < homeColors.length; h++) {
					candidates.push(homeColors[h]);
				}
				if (candidates.length === 0) {
					candidates.push(effectiveBg(el));
				}
			} else {
				candidates.push(effectiveBg(el));
			}
			var worst = candidates[0];
			var worstRatio = contrast(fg, worst);
			for (var c = 1; c < candidates.length; c++) {
				var ratio = contrast(fg, candidates[c]);
				if (ratio < worstRatio) {
					worstRatio = ratio;
					worst = candidates[c];
				}
			}
			rows.push({
				key: spec.key,
				label: spec.label,
				selector: spec.selector,
				fg: formatColor(fg),
				bg: formatColor(worst),
				ratio: worstRatio,
				fontSizePx: parseFloat(computed.fontSize) || 0,
				fontWeight: parseFontWeight(computed.fontWeight),
				kind: spec.kind || "text"
			});
		}
		return rows;
	}

	window.__doorwardContrastTools = {
		parseColor: parseColor,
		formatColor: formatColor,
		effectiveBg: effectiveBg,
		contrast: contrast,
		iconInk: function (selector) {
			var tile = document.querySelector(selector);
			if (!tile) {
				return { error: "missing tile " + selector };
			}
			var icon = tile.querySelector(".icon");
			var button = tile.querySelector(".btn");
			if (!icon || !button) {
				return { error: "missing icon or tile link in " + selector };
			}
			var probe = document.createElement("span");
			probe.style.color = "var(--tile-accent-ink)";
			probe.style.position = "absolute";
			probe.style.visibility = "hidden";
			probe.style.pointerEvents = "none";
			tile.appendChild(probe);
			var inkValue = getComputedStyle(probe).color;
			tile.removeChild(probe);
			var ink = parseColor(inkValue);
			var iconColor = parseColor(getComputedStyle(icon).color);
			var backgrounds = [];
			var iconStops = [
				"color-mix(in srgb, var(--tile-accent) 34%, var(--tile-art-bg))",
				"color-mix(in srgb, var(--tile-accent) 18%, var(--tile-art-bg))"
			];
			for (var s = 0; s < iconStops.length; s++) {
				var mixed = probeColorMix(tile, iconStops[s]);
				if (mixed) {
					backgrounds.push(mixed);
				}
			}
			if (backgrounds.length === 0) {
				backgrounds.push(effectiveBg(button));
			}
			var worstBg = backgrounds[0];
			var worstRatio = iconColor ? contrast(iconColor, worstBg) : 0;
			for (var b = 1; b < backgrounds.length; b++) {
				var ratio = iconColor ? contrast(iconColor, backgrounds[b]) : 0;
				if (ratio < worstRatio) {
					worstRatio = ratio;
					worstBg = backgrounds[b];
				}
			}
			return {
				ink: formatColor(ink),
				iconColor: formatColor(iconColor),
				backgroundColor: formatColor(worstBg),
				ratio: worstRatio
			};
		}
	};
	window.__doorwardContrastAudit = audit;
	return true;
})()`
