/**
 * Dashboard service editor.
 *
 * Add, edit and remove tiles through GET/PUT /api/services. This is a classic
 * script (no modules, no dependencies) and it is safe to include on pages that
 * do not render the dashboard: it exits when the expected elements are absent.
 */
(function () {
    "use strict";

    // Pages may include the same script twice; the second copy must not wire a
    // second set of listeners or a second fetch/mutation loop.
    if (window.__doorwardDashboardLoaded) {
        return;
    }
    window.__doorwardDashboardLoaded = true;

    var apiURL = "/api/services";
    var actionURL = "/api/services/action";
    var reservedPrefixes = ["api", "css", "js"];
    var staleListMessage = "The service list was changed elsewhere. Reload the page and try again.";
    var defaultAccent = "#ffffff";
    var maxDescriptionLength = 120;
    var maxCommandLength = 500;
    var coverMimeTypes = ["image/png", "image/jpeg", "image/webp", "image/gif"];
    var coverMaxLength = 300 * 1024;
    var coverWidth = 800;
    var coverHeight = 400;

    function serviceFromTile(tile) {
        var coverImage = tile.querySelector(".tile-cover img");
        return {
            name: tile.dataset.name || "",
            url: tile.dataset.link || "",
            icon: tile.dataset.iconClass || "",
            accent: tile.dataset.accent || "",
            category: tile.dataset.category || "",
            favorite: tile.dataset.favorite === "true",
            proxy: tile.dataset.proxy || "",
            target: tile.dataset.target || "",
            redirect: tile.dataset.redirect === "true",
            startCommand: tile.dataset.startCommand || "",
            stopCommand: tile.dataset.stopCommand || "",
            workDir: tile.dataset.workdir || "",
            cover: coverImage ? (coverImage.getAttribute("src") || "") : ""
        };
    }

    function findServiceIndex(services, target) {
        for (var i = 0; i < services.length; i++) {
            if (sameService(services[i], target)) {
                return i;
            }
        }
        return -1;
    }

    function sameService(a, b) {
        return Boolean(a && b) &&
            a.name === b.name &&
            a.url === b.url &&
            a.icon === b.icon &&
            (a.accent || "") === (b.accent || "") &&
            (a.category || "") === (b.category || "") &&
            Boolean(a.favorite) === Boolean(b.favorite) &&
            (a.proxy || "") === (b.proxy || "") &&
            (a.target || "") === (b.target || "") &&
            Boolean(a.redirect) === Boolean(b.redirect) &&
            (a.startCommand || "") === (b.startCommand || "") &&
            (a.stopCommand || "") === (b.stopCommand || "") &&
            (a.workDir || "") === (b.workDir || "") &&
            (a.cover || "") === (b.cover || "");
    }

    function isUsableURL(value) {
        if (/\s/.test(value)) {
            return false;
        }
        if (value.charAt(0) === "/") {
            return value.charAt(1) !== "/";
        }
        return /^[a-z][a-z0-9+.-]*:\/\//i.test(value);
    }

    function prefixError(prefix) {
        if (!/^\/(?:[A-Za-z0-9._~-]+)(?:\/[A-Za-z0-9._~-]+)*$/.test(prefix)) {
            return "Proxy prefix must start with /, have no trailing slash, and use simple path segments.";
        }
        var segments = prefix.slice(1).split("/");
        for (var i = 0; i < segments.length; i++) {
            if (segments[i] === "." || segments[i] === "..") {
                return "Proxy prefix cannot contain . or .. segments.";
            }
        }
        if (reservedPrefixes.indexOf(segments[0]) >= 0) {
            return "Proxy prefix cannot start with /api, /css or /js.";
        }
        return "";
    }

    function targetError(target) {
        var parsed;
        try {
            parsed = new URL(target);
        } catch (err) {
            return "Target origin must be an absolute http or https URL.";
        }
        if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
            return "Target origin must use http or https.";
        }
        if (!parsed.hostname) {
            return "Target origin needs a host.";
        }
        if (parsed.username || parsed.password) {
            return "Target origin cannot include credentials.";
        }
        if (parsed.pathname !== "" && parsed.pathname !== "/") {
            return "Target origin must not include a path.";
        }
        if (parsed.search || parsed.hash) {
            return "Target origin must not include a query or fragment.";
        }
        return "";
    }

    function isValidCover(value) {
        if (!value || value.length > coverMaxLength) {
            return false;
        }
        return /^data:image\/(?:png|jpeg|webp|gif);base64,[A-Za-z0-9+/]+={0,2}$/.test(value);
    }

    function validationError(values) {
        if (!values.name) {
            return "Name is required.";
        }
        if (!values.url) {
            return "URL is required, or set a proxy prefix to default it.";
        }
        if (!isUsableURL(values.url)) {
            return "URL must be absolute (https://host) or a path starting with /.";
        }
        if (values.description.length > maxDescriptionLength) {
            return "Description must be 120 characters or fewer.";
        }
        if (values.cover && values.cover.length > coverMaxLength) {
            return "Cover image is too large. Choose an image under 300 KiB.";
        }
        if (values.cover && !isValidCover(values.cover)) {
            return "Cover image must be a PNG, JPEG, WebP or GIF data URL.";
        }
        if (values.startCommand && values.startCommand.length > maxCommandLength) {
            return "Start command must be 500 characters or fewer.";
        }
        if (values.stopCommand && values.stopCommand.length > maxCommandLength) {
            return "Stop command must be 500 characters or fewer.";
        }
        if (values.workDir && !/^(?:[A-Za-z]:[\\/]|[\\/])/.test(values.workDir)) {
            return "Working directory must be an absolute path.";
        }
        if (!values.icon) {
            return "Choose an icon.";
        }
        if (values.proxy && !values.target) {
            return "Target origin is required when a proxy prefix is set.";
        }
        if (values.redirect && !values.proxy) {
            return "Proxy prefix is required when redirect is enabled.";
        }
        if (values.target && !values.proxy) {
            return "Proxy prefix is required when a target origin is set.";
        }
        if (values.proxy) {
            var problem = prefixError(values.proxy);
            if (problem) {
                return problem;
            }
        }
        if (values.target) {
            return targetError(values.target);
        }
        return "";
    }

    function errorMessage(error) {
        if (error && typeof error.message === "string" && error.message) {
            return error.message;
        }
        if (typeof error === "string" && error) {
            return error;
        }
        return "Something went wrong. Please try again.";
    }

    // Command output can be long and multi-line; keep a compact one-line
    // snippet for the run status line.
    function compactSnippet(text) {
        var snippet = String(text || "").replace(/\s+/g, " ").trim();
        if (snippet.length > 160) {
            return snippet.slice(0, 160) + "…";
        }
        return snippet;
    }

    // The API documents plain-text errors, so prefer the body and only fall
    // back to the status line when the body is empty.
    async function responseError(response, fallback) {
        var detail = "";
        try {
            detail = (await response.text()).trim();
        } catch (err) {
            detail = "";
        }
        if (detail) {
            return detail;
        }
        return fallback + " (HTTP " + response.status + ")";
    }

    async function loadServices() {
        var response = await fetch(apiURL, {
            method: "GET",
            headers: { "Accept": "application/json" },
            cache: "no-store"
        });
        if (!response.ok) {
            throw new Error(await responseError(response, "Could not load services"));
        }

        var data;
        try {
            data = await response.json();
        } catch (err) {
            throw new Error("The server did not return a readable service list.");
        }
        if (!Array.isArray(data)) {
            throw new Error("The server did not return a service list.");
        }
        return data;
    }

    async function putServices(services) {
        var response = await fetch(apiURL, {
            method: "PUT",
            headers: {
                "Content-Type": "application/json",
                "Accept": "application/json"
            },
            body: JSON.stringify(services)
        });
        if (!response.ok) {
            throw new Error(await responseError(response, "Saving failed"));
        }
    }

    function init() {
        var grid = document.getElementById("service-grid");
        var dialog = document.getElementById("service-editor");
        var form = document.getElementById("service-form");
        var title = document.getElementById("editor-title");
        var nameInput = document.getElementById("service-name");
        var urlInput = document.getElementById("service-url");
        var descriptionInput = document.getElementById("service-description");
        var categoryInput = document.getElementById("service-category");
        var categoryOptions = document.getElementById("category-options");
        var iconInput = document.getElementById("service-icon");
        var accentInput = document.getElementById("service-accent");
        var proxyInput = document.getElementById("service-proxy");
        var targetInput = document.getElementById("service-target");
        var redirectInput = document.getElementById("service-redirect");
        var startCommandInput = document.getElementById("service-start-command");
        var stopCommandInput = document.getElementById("service-stop-command");
        var workDirInput = document.getElementById("service-workdir");
        var coverInput = document.getElementById("service-cover");
        var coverFile = document.getElementById("service-cover-file");
        var coverPreview = document.getElementById("service-cover-preview");
        var coverPreviewImage = document.getElementById("service-cover-preview-image");
        var coverPick = document.getElementById("service-cover-pick");
        var coverRemove = document.getElementById("service-cover-remove");
        var preview = document.getElementById("icon-preview");
        var iconChoose = document.getElementById("service-icon-choose");
        var iconName = document.getElementById("icon-name");
        var iconPicker = document.getElementById("icon-picker");
        var iconSearch = document.getElementById("icon-search");
        var iconList = document.getElementById("icon-picker-list");
        var iconEmpty = document.getElementById("icon-picker-empty");
        var statusLine = document.getElementById("editor-status");
        var saveButton = document.getElementById("service-save");
        var cancelButton = document.getElementById("service-cancel");
        var filterInput = document.getElementById("service-filter");
        var filterEmpty = document.getElementById("filter-empty");
        var reorderStatus = document.getElementById("reorder-status");
        var reorderDone = document.getElementById("reorder-done");
        // The run status line is optional: an empty dashboard has no tiles to
        // start or stop, so the toolbar may be absent.
        var runStatus = document.getElementById("run-status");
        // Sidebar counts and the Home lab summary are optional too, so the
        // script still runs on the empty dashboard and on partial markup.
        var countAll = document.getElementById("count-all");
        var countFavorites = document.getElementById("count-favorites");
        var homeCard = document.getElementById("home-card");
        var homeDonut = document.getElementById("home-donut");
        var homeOnline = document.getElementById("home-online");
        var homeStatus = document.getElementById("home-status");
        var homeDetail = document.getElementById("home-detail");
        var homeProxied = document.getElementById("home-proxied");
        var homeCategories = document.getElementById("home-categories");
        var homeFavorites = document.getElementById("home-favorites");
        var navToggle = document.getElementById("nav-toggle");
        var sidebar = document.getElementById("dashboard-sidebar");
        var navClose = document.getElementById("nav-close");
        var navBackdrop = document.getElementById("nav-backdrop");
        var categoryList = document.getElementById("category-list");
        var categoryHeading = document.getElementById("category-heading");
        var clock = document.getElementById("clock");
        var shortcutsHelp = document.getElementById("shortcuts-help");
        var shortcutsDialog = document.getElementById("shortcuts-dialog");
        var shortcutsClose = document.getElementById("shortcuts-close");
        var confirmDialog = document.getElementById("confirm-dialog");
        var confirmTitle = document.getElementById("confirm-title");
        var confirmMessage = document.getElementById("confirm-message");
        var confirmStatus = document.getElementById("confirm-status");
        var confirmCancel = document.getElementById("confirm-cancel");
        var confirmRemove = document.getElementById("confirm-remove");
        var main = document.getElementById("dashboard-main");
        var contextMenu = document.getElementById("context-menu");
        var contextItems = contextMenu
            ? contextMenu.querySelectorAll(".context-menu-item")
            : null;

        // The script may be loaded on pages without the dashboard or editor.
        if (!grid || !dialog || !form || !title || !nameInput || !urlInput || !descriptionInput ||
            !categoryInput || !categoryOptions ||
            !iconInput || !accentInput || !proxyInput || !targetInput || !redirectInput ||
            !startCommandInput || !stopCommandInput || !workDirInput ||
            !coverInput || !coverFile || !coverPreview || !coverPreviewImage || !coverPick || !coverRemove ||
            !preview || !iconChoose ||
            !iconName || !iconPicker || !iconSearch || !iconList || !iconEmpty ||
            !statusLine || !saveButton || !cancelButton ||
            !confirmDialog || !confirmTitle || !confirmMessage || !confirmStatus ||
            !confirmCancel || !confirmRemove ||
            !main || !contextMenu || !contextItems || !reorderDone) {
            return;
        }
        // The filter bar is absent on an empty dashboard, but when it is present
        // its empty-state element must be too.
        if (filterInput && !filterEmpty) {
            return;
        }

        // Health polling only decorates tiles that already rendered. An empty
        // dashboard has nothing to check, and a failed poll keeps the dots.
        var healthURL = "/api/health";
        var healthIntervalMs = 30000;
        var healthLoaded = false;

        function normalizeHealth(value) {
            return value === "up" || value === "down" ? value : "unknown";
        }

        function healthKey(name, url, proxy) {
            return JSON.stringify([name || "", url || "", proxy || ""]);
        }

        function setSummaryText(element, text) {
            if (element) {
                element.textContent = text;
            }
        }

        // Counts are always taken from the rendered tiles, never from the
        // active filter, so they describe the whole dashboard.
        function updateSidebarCounts() {
            var tiles = grid.querySelectorAll(".tile");
            var favorites = 0;
            var proxied = 0;
            for (var i = 0; i < tiles.length; i++) {
                if (tiles[i].dataset.favorite === "true") {
                    favorites++;
                }
                if ((tiles[i].dataset.proxy || "").trim() !== "") {
                    proxied++;
                }
            }
            setSummaryText(countAll, String(tiles.length));
            setSummaryText(countFavorites, String(favorites));
            setSummaryText(homeProxied, String(proxied));
            setSummaryText(homeCategories, String(tileCategories().length));
            setSummaryText(homeFavorites, String(favorites));
        }

        // The Home lab card summarizes all tiles. The checking
        // (loaded=false, failed=false) and first-failure states show neutral
        // copy until a health refresh succeeds at least once.
        function updateHealthSummary(loaded, failed) {
            updateSidebarCounts();
            var tiles = grid.querySelectorAll(".tile");
            var total = tiles.length;
            var up = 0;
            var down = 0;
            var unknown = 0;
            var proxied = 0;
            for (var i = 0; i < tiles.length; i++) {
                var tile = tiles[i];
                if ((tile.dataset.proxy || "").trim() !== "") {
                    proxied++;
                }
                if (!loaded) {
                    continue;
                }
                var dot = tile.querySelector(".tile-health");
                var status = dot ? normalizeHealth(dot.dataset.health) : "unknown";
                if (status === "up") {
                    up++;
                } else if (status === "down") {
                    down++;
                } else {
                    unknown++;
                }
            }

            if (!loaded) {
                if (homeDonut) {
                    homeDonut.style.setProperty("--home-up-pct", "0%");
                    homeDonut.style.setProperty("--home-down-end", "0%");
                }
                setSummaryText(homeOnline, "–");
                if (failed) {
                    setSummaryText(homeStatus, "Health unavailable");
                    setSummaryText(homeDetail, "Health check failed.");
                    if (homeDonut) {
                        homeDonut.setAttribute("aria-label", "Service health unavailable");
                    }
                } else {
                    setSummaryText(homeStatus, "Checking services…");
                    setSummaryText(homeDetail, "Running health checks.");
                    if (homeDonut) {
                        homeDonut.setAttribute("aria-label", "Service health pending");
                    }
                }
                return;
            }

            var upPct = total ? (up / total) * 100 : 0;
            var downEndPct = total ? ((up + down) / total) * 100 : 0;
            if (homeDonut) {
                homeDonut.style.setProperty("--home-up-pct", upPct + "%");
                homeDonut.style.setProperty("--home-down-end", downEndPct + "%");
                homeDonut.setAttribute("aria-label", up + " of " + total + " services online");
            }
            setSummaryText(homeOnline, up + "/" + total);

            var statusText;
            var detailText;
            if (total > 0 && up === total) {
                statusText = "All systems nominal";
                detailText = proxied === total
                    ? "Every proxied service answered its last health check."
                    : "Every service answered its last health check.";
            } else if (down > 0) {
                statusText = "Some services need attention";
                detailText = (down === 1 ? "1 service offline" : down + " services offline") +
                    (unknown > 0 ? " · " + unknown + " unknown" : "");
            } else if (up === 0 && down === 0) {
                statusText = "Health unknown";
                detailText = "No service answered its health check.";
            } else {
                statusText = "Health check incomplete";
                detailText = unknown === 1 ? "1 service unknown" : unknown + " services unknown";
            }
            setSummaryText(homeStatus, statusText);
            setSummaryText(homeDetail, detailText);
        }

        // The single run button mirrors the tile's running state: it offers
        // Stop while the service is up and Start while it is down, and hides
        // itself when the corresponding command is not configured.
        function applyRunState(tile, running) {
            var button = tile.querySelector(".tile-run-button");
            if (!button) {
                return;
            }
            var name = tile.dataset.name || "";
            var startCommand = tile.dataset.startCommand || "";
            var stopCommand = tile.dataset.stopCommand || "";
            var label = button.querySelector(".tile-run-label");
            if (running) {
                if (!stopCommand) {
                    button.hidden = true;
                    return;
                }
                button.hidden = false;
                button.dataset.action = "stop";
                button.setAttribute("aria-label", "Stop " + name);
                button.title = "Stop";
                if (label) {
                    label.textContent = "Stop";
                }
            } else {
                if (!startCommand) {
                    button.hidden = true;
                    return;
                }
                button.hidden = false;
                button.dataset.action = "start";
                button.setAttribute("aria-label", "Start " + name);
                button.title = "Start";
                if (label) {
                    label.textContent = "Start";
                }
            }
        }

        function setTileHealth(tile, dot, status) {
            var label = status === "up" ? "Online" : (status === "down" ? "Offline" : "Health unknown");
            var shortLabel = status === "up" ? "Online" : (status === "down" ? "Offline" : "Unknown");
            var name = tile.dataset.name || "Service";
            dot.dataset.health = status;
            dot.setAttribute("aria-label", name + ": " + label);
            dot.title = label;
            var visibleLabel = dot.querySelector(".tile-health-label");
            if (visibleLabel) {
                visibleLabel.textContent = shortLabel;
            }
            if (status === "up") {
                applyRunState(tile, true);
            } else if (status === "down") {
                applyRunState(tile, false);
            }
        }

        async function refreshHealth() {
            if (!grid.querySelector(".tile")) {
                return;
            }

            var success = false;
            try {
                var response = await fetch(healthURL, {
                    headers: { "Accept": "application/json" },
                    cache: "no-store"
                });
                if (!response.ok) {
                    throw new Error("Health check failed");
                }
                var entries = await response.json();
                if (!Array.isArray(entries)) {
                    throw new Error("Health check failed");
                }

                var lookup = Object.create(null);
                for (var i = 0; i < entries.length; i++) {
                    var entry = entries[i];
                    if (!entry || typeof entry !== "object") {
                        continue;
                    }
                    lookup[healthKey(entry.name, entry.url, entry.proxy)] = entry;
                }

                var tiles = grid.querySelectorAll(".tile");
                for (var j = 0; j < tiles.length; j++) {
                    var tile = tiles[j];
                    var dot = tile.querySelector(".tile-health");
                    if (!dot) {
                        continue;
                    }
                    var match = lookup[healthKey(tile.dataset.name, tile.dataset.link, tile.dataset.proxy)];
                    if (!match) {
                        continue;
                    }
                    setTileHealth(tile, dot, normalizeHealth(match.status));
                    var checked = tile.querySelector(".tile-checked-text");
                    if (checked) {
                        checked.textContent = "Checked just now";
                    }
                }
                success = true;
            } catch (err) {
                // The health endpoint is optional: keep the last known dots.
                success = false;
            }

            if (success) {
                healthLoaded = true;
                updateHealthSummary(true);
            } else if (!healthLoaded) {
                updateHealthSummary(false, true);
            }
        }

        var state = {
            mode: null,                // "add" or "edit"
            editTarget: null,          // the API record being edited, for stale checks
            ready: false,              // false while an edit is still loading its values
            busy: false,               // a fetch or PUT is in flight
            favorite: false,           // stored favourite preserved while editing
            favoriteBusy: false,       // a star toggle PUT is in flight
            reorderMode: false,        // drag handles and keyboard reorder visible
            contextTargetTile: null,   // tile whose context menu is open
            contextOpen: false,        // the dashboard context menu is visible
            contextReturnFocus: null   // element to focus when the menu closes
        };

        // The nav filter and the text query are deliberately separate: the
        // query refines whichever view (all, favourites, category) is active.
        // Sync both into applyFilter instead of rewriting the input.
        var activeFilter = { type: "all", value: "" };
        var navOpen = false;
        var mobileNavQuery = typeof window.matchMedia === "function"
            ? window.matchMedia("(max-width: 900px)")
            : null;

        function anyDialogOpen() {
            return Boolean((dialog && dialog.open) ||
                (confirmDialog && confirmDialog.open) ||
                (shortcutsDialog && shortcutsDialog.open));
        }

        function navFilterMatches(button) {
            var filter = button.dataset.filter || "";
            if (filter === "all" || filter === "favorite") {
                return activeFilter.type === filter;
            }
            if (button.dataset.category !== undefined) {
                return activeFilter.type === "category" &&
                    activeFilter.value === button.dataset.category;
            }
            return false;
        }

        function syncNavCurrent() {
            if (!sidebar) {
                return;
            }
            var filters = sidebar.querySelectorAll(".nav-filter");
            for (var i = 0; i < filters.length; i++) {
                if (navFilterMatches(filters[i])) {
                    filters[i].setAttribute("aria-current", "page");
                } else {
                    filters[i].removeAttribute("aria-current");
                }
            }
        }

        function setActiveFilter(type, value) {
            activeFilter = { type: type, value: value || "" };
            syncNavCurrent();
            applyFilter();
        }

        function tileCategories() {
            var seen = Object.create(null);
            var categories = [];
            var tiles = grid.querySelectorAll(".tile");
            for (var i = 0; i < tiles.length; i++) {
                var category = (tiles[i].dataset.category || "").trim();
                if (!category || seen[category]) {
                    continue;
                }
                seen[category] = true;
                categories.push(category);
            }
            return categories;
        }

        // Categories are derived from the rendered tiles, so the nav and the
        // editor datalist can never disagree with the services on this page.
        function buildCategoryList() {
            var categories = tileCategories();
            if (categoryList) {
                categoryList.textContent = "";
                var tiles = grid.querySelectorAll(".tile");
                for (var i = 0; i < categories.length; i++) {
                    var count = 0;
                    var firstIcon = "";
                    for (var t = 0; t < tiles.length; t++) {
                        if ((tiles[t].dataset.category || "").trim() !== categories[i]) {
                            continue;
                        }
                        if (count === 0) {
                            firstIcon = tiles[t].dataset.iconClass || "";
                        }
                        count++;
                    }

                    var button = document.createElement("button");
                    button.type = "button";
                    button.className = "nav-filter nav-category";
                    button.dataset.category = categories[i];

                    var left = document.createElement("span");
                    left.className = "nav-left";
                    var ico = document.createElement("span");
                    ico.className = "nav-ico";
                    ico.setAttribute("aria-hidden", "true");
                    var glyph = document.createElement("i");
                    glyph.className = firstIcon;
                    glyph.setAttribute("aria-hidden", "true");
                    ico.appendChild(glyph);
                    var label = document.createElement("span");
                    label.className = "nav-label";
                    label.textContent = categories[i];
                    left.appendChild(ico);
                    left.appendChild(label);

                    var countEl = document.createElement("span");
                    countEl.className = "nav-count";
                    countEl.textContent = String(count);

                    button.appendChild(left);
                    button.appendChild(countEl);
                    categoryList.appendChild(button);
                }
                categoryList.hidden = categories.length === 0;
            }
            if (categoryHeading) {
                categoryHeading.hidden = categories.length === 0;
            }
            if (categoryOptions) {
                categoryOptions.textContent = "";
                for (var j = 0; j < categories.length; j++) {
                    var option = document.createElement("option");
                    option.value = categories[j];
                    option.textContent = categories[j];
                    categoryOptions.appendChild(option);
                }
            }
            syncNavCurrent();
            updateSidebarCounts();
        }

        function navFocusable() {
            if (!sidebar) {
                return [];
            }
            var nodes = sidebar.querySelectorAll(
                'a[href], button:not([disabled]), input:not([disabled]), ' +
                'select:not([disabled]), textarea:not([disabled]), ' +
                '[tabindex]:not([tabindex="-1"])'
            );
            var focusable = [];
            for (var i = 0; i < nodes.length; i++) {
                if (nodes[i].hidden || nodes[i].getAttribute("aria-hidden") === "true") {
                    continue;
                }
                focusable.push(nodes[i]);
            }
            return focusable;
        }

        function openNav() {
            if (navOpen || !sidebar || sidebar.hidden || !navToggle || navToggle.hidden) {
                return;
            }
            navOpen = true;
            document.body.classList.add("is-nav-open");
            navToggle.setAttribute("aria-expanded", "true");
            if (navBackdrop) {
                navBackdrop.hidden = false;
            }
            var focusFirstFilter = function () {
                if (!navOpen) {
                    return;
                }
                var first = sidebar.querySelector(".nav-filter");
                if (first) {
                    first.focus();
                } else if (navClose) {
                    navClose.focus();
                }
            };
            // The drawer transitions visibility, so wait for the next frame to
            // apply body.is-nav-open before moving focus. The second frame
            // lets the browser recalculate visibility before focus is called;
            // a fast close is caught by the navOpen check inside the callback.
            if (typeof window.requestAnimationFrame === "function") {
                window.requestAnimationFrame(function () {
                    window.requestAnimationFrame(focusFirstFilter);
                });
            } else {
                window.setTimeout(focusFirstFilter, 0);
            }
        }

        function closeNav(restoreFocus) {
            if (!navOpen) {
                return;
            }
            navOpen = false;
            document.body.classList.remove("is-nav-open");
            if (navToggle) {
                navToggle.setAttribute("aria-expanded", "false");
            }
            if (navBackdrop) {
                navBackdrop.hidden = true;
            }
            if (restoreFocus && navToggle && !navToggle.hidden) {
                navToggle.focus();
            }
        }

        function trapNavFocus(event) {
            if (event.defaultPrevented || !navOpen || anyDialogOpen()) {
                return;
            }
            if (event.key === "Escape") {
                event.preventDefault();
                closeNav(true);
                return;
            }
            if (event.key !== "Tab") {
                return;
            }
            var focusable = navFocusable();
            if (!focusable.length) {
                event.preventDefault();
                return;
            }
            var first = focusable[0];
            var last = focusable[focusable.length - 1];
            var active = document.activeElement;
            if (event.shiftKey) {
                if (active === first || !sidebar.contains(active)) {
                    event.preventDefault();
                    last.focus();
                }
            } else if (active === last || !sidebar.contains(active)) {
                event.preventDefault();
                first.focus();
            }
        }

        var clockFormatter = null;
        if (clock && typeof Intl === "object" && typeof Intl.DateTimeFormat === "function") {
            try {
                clockFormatter = new Intl.DateTimeFormat(undefined, {
                    weekday: "short",
                    day: "numeric",
                    month: "short",
                    hour: "2-digit",
                    minute: "2-digit"
                });
            } catch (err) {
                clockFormatter = null;
            }
        }

        function updateClock() {
            if (!clock) {
                return;
            }
            if (clockFormatter) {
                clock.textContent = clockFormatter.format(new Date());
            } else {
                clock.textContent = new Date().toLocaleString();
            }
        }

        function openShortcuts() {
            if (!shortcutsDialog) {
                return;
            }
            // A dialog in the top layer cannot share the drawer's focus trap.
            closeNav(true);
            if (typeof shortcutsDialog.showModal === "function") {
                if (!shortcutsDialog.open) {
                    shortcutsDialog.showModal();
                }
            } else {
                shortcutsDialog.setAttribute("open", "");
            }
            syncDialogViewport();
        }

        function closeShortcuts() {
            if (!shortcutsDialog) {
                return;
            }
            if (typeof shortcutsDialog.close === "function") {
                shortcutsDialog.close();
            } else {
                shortcutsDialog.removeAttribute("open");
            }
        }

        var reorder = {
            tile: null,           // tile under an active pointer drag
            handle: null,         // handle that holds the pointer capture
            pointerId: null,      // capture id, so foreign pointers are ignored
            startX: 0,
            startY: 0,
            moved: false,         // pointer passed the drag threshold
            original: [],         // tile order when the drag began, for rollback
            ghost: null,          // pointer-following copy of the dragged tile
            grabX: 0,             // pointer offset inside the ghost, in px
            grabY: 0,
            saving: false,        // a reorder PUT is in flight
            keyboardOriginal: [], // order before the keyboard move
            keyboardMoved: false
        };

        // Reorder mode reveals the drag handles and hides the top pills; it is
        // entered from the context menu and left with the Done button or Escape.
        function setReorderMode(on) {
            var activeBefore = document.activeElement;
            var focusWasInReorder = activeBefore === reorderDone ||
                Boolean(activeBefore && activeBefore.classList &&
                    activeBefore.classList.contains("tile-handle") &&
                    grid.contains(activeBefore));
            state.reorderMode = Boolean(on);
            document.body.classList.toggle("is-reorder-mode", state.reorderMode);
            reorderDone.hidden = !state.reorderMode;
            if (state.reorderMode) {
                setReorderStatus("Drag a tile handle to reorder, or focus a handle and use the arrow keys.", "info");
                // Focus after the reorder-mode class has been applied so the
                // now-visible handle can actually take focus.
                var focusFirstHandle = function () {
                    var handle = grid.querySelector(".tile-handle");
                    if (handle) {
                        handle.focus({ preventScroll: true });
                    }
                };
                if (typeof window.requestAnimationFrame === "function") {
                    window.requestAnimationFrame(function () {
                        window.requestAnimationFrame(focusFirstHandle);
                    });
                } else {
                    window.setTimeout(focusFirstHandle, 0);
                }
            } else {
                setReorderStatus("");
                if (focusWasInReorder) {
                    var firstLink = grid.querySelector(".tile a.btn");
                    if (firstLink) {
                        firstLink.focus({ preventScroll: true });
                    } else {
                        grid.focus({ preventScroll: true });
                    }
                }
            }
        }

        function contextItem(action) {
            if (!contextItems) {
                return null;
            }
            for (var i = 0; i < contextItems.length; i++) {
                if (contextItems[i].dataset.contextAction === action) {
                    return contextItems[i];
                }
            }
            return null;
        }

        function visibleContextItems() {
            var items = [];
            if (!contextItems) {
                return items;
            }
            for (var i = 0; i < contextItems.length; i++) {
                if (!contextItems[i].hidden && !contextItems[i].disabled) {
                    items.push(contextItems[i]);
                }
            }
            return items;
        }

        function openContextMenu(x, y, tile) {
            if (!contextMenu || anyDialogOpen() || reorder.tile) {
                return;
            }
            var tileMenu = Boolean(tile);
            var addItem = contextItem("add");
            var reorderItem = contextItem("reorder");
            var editItem = contextItem("edit");
            var removeItem = contextItem("remove");
            state.contextTargetTile = tile || null;
            state.contextReturnFocus = document.activeElement;
            if (tileMenu) {
                if (addItem) {
                    addItem.hidden = true;
                }
                if (reorderItem) {
                    reorderItem.hidden = true;
                }
                if (editItem) {
                    editItem.hidden = false;
                }
                if (removeItem) {
                    removeItem.hidden = false;
                }
                contextMenu.setAttribute("aria-label", "Tile actions");
            } else {
                var hasTiles = Boolean(grid.querySelector(".tile"));
                if (editItem) {
                    editItem.hidden = true;
                }
                if (removeItem) {
                    removeItem.hidden = true;
                }
                if (addItem) {
                    addItem.hidden = false;
                }
                if (reorderItem) {
                    reorderItem.hidden = !hasTiles || state.reorderMode;
                }
                contextMenu.setAttribute("aria-label", "Dashboard actions");
            }

            contextMenu.hidden = false;
            state.contextOpen = true;
            var width = contextMenu.offsetWidth;
            var height = contextMenu.offsetHeight;
            var viewportWidth = window.innerWidth || document.documentElement.clientWidth || 0;
            var viewportHeight = window.innerHeight || document.documentElement.clientHeight || 0;
            var maxLeft = Math.max(8, viewportWidth - width - 8);
            var maxTop = Math.max(8, viewportHeight - height - 8);
            contextMenu.style.left = Math.max(8, Math.min(x, maxLeft)) + "px";
            contextMenu.style.top = Math.max(8, Math.min(y, maxTop)) + "px";
            var items = visibleContextItems();
            if (items.length) {
                items[0].focus();
            }
        }

        function closeContextMenu(restoreFocus) {
            if (!contextMenu) {
                return;
            }
            contextMenu.hidden = true;
            var target = state.contextReturnFocus;
            state.contextTargetTile = null;
            state.contextOpen = false;
            state.contextReturnFocus = null;
            if (restoreFocus && target && typeof target.focus === "function" &&
                document.contains(target)) {
                target.focus();
            }
        }

        var removal = {
            target: null, // the API record awaiting confirmation
            busy: false   // a DELETE-style PUT is in flight
        };

        var iconOptions = [];
        var iconGroups = [];
        var iconOptionsByClass = Object.create(null);

        // Modal dialogs live in the top layer, where their containing block is
        // the layout viewport. On phones the visual viewport shrinks for the
        // keyboard without changing vh/dvh, so mirror it into CSS variables.
        function syncDialogViewport() {
            var viewport = window.visualViewport;
            if (!viewport) {
                return;
            }
            document.documentElement.style.setProperty("--doorward-viewport-height",
                Math.max(0, Math.round(viewport.height) - 16) + "px");
            document.documentElement.style.setProperty("--doorward-viewport-top",
                Math.max(0, Math.round(viewport.offsetTop) + 8) + "px");
        }

        function iconClass(style, name) {
            return "fa-" + style + " fa-" + name;
        }

        // Services may carry a class that is not in the curated catalogue; keep
        // showing a readable label by naming it after its last fa-* token.
        function iconLabel(className) {
            if (!className) {
                return "Choose an icon";
            }
            if (iconOptionsByClass[className]) {
                return iconOptionsByClass[className].dataset.label;
            }
            var tokens = className.split(/\s+/);
            for (var i = tokens.length - 1; i >= 0; i--) {
                if (tokens[i].indexOf("fa-") !== 0) {
                    continue;
                }
                var words = tokens[i].slice(3).split("-");
                var label = "";
                for (var j = 0; j < words.length; j++) {
                    if (!words[j]) {
                        continue;
                    }
                    if (label) {
                        label += " ";
                    }
                    label += words[j].charAt(0).toUpperCase() + words[j].slice(1);
                }
                return label || "Icon";
            }
            return className;
        }

        function buildIconPicker() {
            var groups = Array.isArray(window.DOORWARD_ICON_GROUPS)
                ? window.DOORWARD_ICON_GROUPS
                : [];
            var fragment = document.createDocumentFragment();

            for (var g = 0; g < groups.length; g++) {
                var group = groups[g];
                if (!group || !Array.isArray(group.icons)) {
                    continue;
                }
                var groupEl = document.createElement("div");
                groupEl.className = "icon-picker-group";
                groupEl.setAttribute("role", "group");
                var titleId = "icon-group-" + g;
                groupEl.setAttribute("aria-labelledby", titleId);

                var heading = document.createElement("p");
                heading.className = "icon-picker-group-title";
                heading.id = titleId;
                heading.textContent = group.title || "Icons";
                groupEl.appendChild(heading);

                for (var i = 0; i < group.icons.length; i++) {
                    var entry = group.icons[i];
                    if (!Array.isArray(entry) || !entry[0]) {
                        continue;
                    }
                    var name = String(entry[0]);
                    var label = String(entry[1] || name);
                    var keywords = String(entry[2] || "");
                    var fullClass = iconClass(group.style, name);

                    var option = document.createElement("button");
                    option.type = "button";
                    option.className = "icon-option";
                    option.setAttribute("role", "option");
                    option.setAttribute("aria-selected", "false");
                    // One Tab stop (the search field); arrows move focus here.
                    option.tabIndex = -1;
                    option.dataset.icon = fullClass;
                    option.dataset.label = label;
                    option.dataset.search = (name + " " + label + " " + keywords).toLowerCase();
                    option.title = label;

                    var glyph = document.createElement("i");
                    glyph.className = fullClass;
                    glyph.setAttribute("aria-hidden", "true");
                    var text = document.createElement("span");
                    text.className = "icon-option-label";
                    text.textContent = label;
                    option.appendChild(glyph);
                    option.appendChild(text);

                    groupEl.appendChild(option);
                    iconOptions.push(option);
                    if (!Object.prototype.hasOwnProperty.call(iconOptionsByClass, fullClass)) {
                        iconOptionsByClass[fullClass] = option;
                    }
                }

                iconGroups.push(groupEl);
                fragment.appendChild(groupEl);
            }

            iconList.appendChild(fragment);
        }

        function filterIconOptions(query) {
            var terms = String(query || "").toLowerCase().split(/\s+/);
            var visible = 0;

            for (var g = 0; g < iconGroups.length; g++) {
                var groupEl = iconGroups[g];
                var groupVisible = false;
                var options = groupEl.querySelectorAll(".icon-option");
                for (var i = 0; i < options.length; i++) {
                    var option = options[i];
                    var matches = true;
                    for (var t = 0; t < terms.length; t++) {
                        if (terms[t] && option.dataset.search.indexOf(terms[t]) < 0) {
                            matches = false;
                            break;
                        }
                    }
                    option.hidden = !matches;
                    if (matches) {
                        groupVisible = true;
                        visible++;
                    }
                }
                groupEl.hidden = !groupVisible;
            }

            iconEmpty.hidden = visible > 0;
        }

        function visibleIconOptions() {
            var visible = [];
            for (var i = 0; i < iconOptions.length; i++) {
                if (!iconOptions[i].hidden) {
                    visible.push(iconOptions[i]);
                }
            }
            return visible;
        }

        function markSelectedOption(selected) {
            for (var i = 0; i < iconOptions.length; i++) {
                iconOptions[i].setAttribute("aria-selected", iconOptions[i] === selected ? "true" : "false");
            }
        }

        function currentIconOption() {
            return iconOptionsByClass[iconInput.value.trim()] || null;
        }

        function closePicker(focusTrigger) {
            iconPicker.hidden = true;
            iconChoose.setAttribute("aria-expanded", "false");
            if (focusTrigger) {
                iconChoose.focus();
            }
        }

        function openPicker() {
            if (state.busy) {
                return;
            }
            iconSearch.value = "";
            filterIconOptions("");
            var selected = currentIconOption();
            markSelectedOption(selected);

            iconPicker.hidden = false;
            iconChoose.setAttribute("aria-expanded", "true");
            iconSearch.focus();
            if (selected && typeof selected.scrollIntoView === "function") {
                selected.scrollIntoView({ block: "nearest" });
            }
        }

        function chooseIcon(option) {
            iconInput.value = option.dataset.icon || "";
            markSelectedOption(option);
            updatePreview();
            closePicker(true);
        }

        function applyFilter() {
            if (!filterInput || !filterEmpty) {
                return;
            }
            var query = filterInput.value.trim();
            var terms = query ? query.toLowerCase().split(/\s+/) : [];
            var tiles = grid.querySelectorAll(".tile");
            var matches = 0;

            for (var i = 0; i < tiles.length; i++) {
                var tile = tiles[i];
                var label = tile.querySelector("a.btn .name");
                var haystack = ((tile.dataset.name || "") + " " +
                    (label ? label.textContent : "")).toLowerCase();
                var visible = true;
                for (var t = 0; t < terms.length; t++) {
                    if (haystack.indexOf(terms[t]) < 0) {
                        visible = false;
                        break;
                    }
                }
                if (visible) {
                    if (activeFilter.type === "favorite") {
                        visible = tile.dataset.favorite === "true";
                    } else if (activeFilter.type === "category") {
                        visible = (tile.dataset.category || "").trim() === activeFilter.value;
                    }
                }
                tile.hidden = !visible;
                if (visible) {
                    matches++;
                }
            }

            var filtering = terms.length > 0 || activeFilter.type !== "all";
            if (filtering && matches === 0) {
                filterEmpty.textContent = terms.length
                    ? 'No services match "' + query + '".'
                    : "No services in this view.";
                filterEmpty.hidden = false;
            } else {
                filterEmpty.textContent = "";
                filterEmpty.hidden = true;
            }
        }

        // A filtered grid hides tiles, which would make a drag's insertion
        // point ambiguous. Clearing both the query and the nav filter keeps
        // every tile available as a drop target before the move starts.
        function clearServiceFilter() {
            var changed = false;
            if (filterInput && filterInput.value) {
                filterInput.value = "";
                changed = true;
            }
            if (activeFilter.type !== "all" || activeFilter.value) {
                activeFilter = { type: "all", value: "" };
                syncNavCurrent();
                changed = true;
            }
            if (changed) {
                applyFilter();
            }
        }

        function tilesInGrid() {
            return Array.prototype.slice.call(grid.querySelectorAll(".tile"));
        }

        function sameTileOrder(a, b) {
            if (!a || !b || a.length !== b.length) {
                return false;
            }
            for (var i = 0; i < a.length; i++) {
                if (a[i] !== b[i]) {
                    return false;
                }
            }
            return true;
        }

        // Appending each snapshot tile in order rebuilds the original order.
        function restoreTileOrder(originalTiles) {
            for (var i = 0; i < originalTiles.length; i++) {
                grid.appendChild(originalTiles[i]);
            }
        }

        function setReorderStatus(text, tone) {
            if (!reorderStatus) {
                return;
            }
            reorderStatus.textContent = text || "";
            reorderStatus.dataset.tone = text ? (tone || "error") : "info";
        }

        function setRunStatus(text, tone) {
            if (!runStatus) {
                return;
            }
            runStatus.textContent = text || "";
            runStatus.dataset.tone = text ? (tone || "error") : "info";
        }

        function applyFavoriteState(tile, favorite) {
            var on = Boolean(favorite);
            var name = tile.dataset.name || "";
            tile.dataset.favorite = on ? "true" : "false";
            var button = tile.querySelector(".tile-favorite");
            if (!button) {
                return;
            }
            button.setAttribute("aria-pressed", on ? "true" : "false");
            button.setAttribute("aria-label",
                on ? "Remove " + name + " from favourites" : "Add " + name + " to favourites");
            button.title = on ? "Remove from favourites" : "Add to favourites";
        }

        // Toggling a star is view-mode behaviour: save the list, then update
        // the tile, counts and active filter in place without reloading.
        async function toggleFavorite(tile, button) {
            if (state.favoriteBusy || state.busy) {
                return;
            }
            state.favoriteBusy = true;
            button.disabled = true;
            var name = tile.dataset.name || "";
            try {
                var services = await loadServices();
                var index = findServiceIndex(services, serviceFromTile(tile));
                if (index < 0) {
                    throw new Error("This service was changed or removed elsewhere. Reload the page and try again.");
                }
                var next = !Boolean(services[index].favorite);
                services[index].favorite = next;
                await putServices(services);
                applyFavoriteState(tile, next);
                updateSidebarCounts();
                applyFilter();
                setRunStatus(next
                    ? "Added " + name + " to favourites."
                    : "Removed " + name + " from favourites.", "info");
            } catch (err) {
                setRunStatus(errorMessage(err), "error");
            } finally {
                button.disabled = false;
                state.favoriteBusy = false;
            }
        }

        // The run toggle is a view-mode control. Only the buttons on the
        // clicked tile are disabled while its request is in flight.
        async function runServiceAction(tile, action) {
            var buttons = tile.querySelectorAll(".tile-run-button");
            var i;
            for (i = 0; i < buttons.length; i++) {
                if (buttons[i].disabled) {
                    return;
                }
            }
            var name = tile.dataset.name || "";
            var verb = action === "start" ? "Start" : "Stop";
            for (i = 0; i < buttons.length; i++) {
                buttons[i].disabled = true;
            }
            setRunStatus((action === "start" ? "Starting " : "Stopping ") + name + "…", "info");
            try {
                var response = await fetch(actionURL, {
                    method: "POST",
                    headers: {
                        "Content-Type": "application/json",
                        "Accept": "application/json"
                    },
                    body: JSON.stringify({ name: name, action: action })
                });
                if (!response.ok) {
                    throw new Error(await responseError(response, verb + " failed"));
                }
                var result = null;
                try {
                    result = await response.json();
                } catch (err) {
                    result = null;
                }
                if (!result || typeof result !== "object") {
                    result = {};
                }
                var output = typeof result.output === "string" ? result.output : "";
                var exitCode = typeof result.exitCode === "number" && isFinite(result.exitCode)
                    ? result.exitCode
                    : 0;
                var timedOut = result.timedOut === true;
                var snippet = compactSnippet(output);
                if (timedOut) {
                    setRunStatus((action === "start" ? "Started " : "Stopped ") + name +
                        " (command still running).", "info");
                } else if (exitCode !== 0) {
                    setRunStatus(verb + " failed (exit " + exitCode + ")" +
                        (snippet ? ": " + snippet : "."), "error");
                } else {
                    setRunStatus((action === "start" ? "Started " : "Stopped ") + name + ".", "info");
                }
                // Optimistically mirror the action that just succeeded; a
                // timed-out start is still running, so it counts as started.
                if (exitCode === 0) {
                    applyRunState(tile, action === "start");
                } else if (timedOut && action === "start") {
                    applyRunState(tile, true);
                }
            } catch (err) {
                setRunStatus(errorMessage(err), "error");
            } finally {
                for (i = 0; i < buttons.length; i++) {
                    buttons[i].disabled = false;
                }
                refreshHealth();
            }
        }

        // Reordering saves the whole list, like the editor. Fetching the list
        // first means another tab's change is detected instead of overwritten;
        // a missing or leftover service fails the save rather than being
        // silently dropped or appended. Success stays in Edit mode so the next
        // drag can start immediately.
        async function persistOrder(originalTiles) {
            var tiles = tilesInGrid();
            if (reorder.saving || sameTileOrder(tiles, originalTiles)) {
                setReorderStatus("");
                return;
            }

            reorder.saving = true;
            setBusy(true);
            setReorderStatus("Saving order…", "info");
            try {
                var services = await loadServices();
                var remaining = services.slice();
                var next = [];
                for (var i = 0; i < tiles.length; i++) {
                    var identity = serviceFromTile(tiles[i]);
                    var index = findServiceIndex(remaining, identity);
                    if (index < 0) {
                        throw new Error(staleListMessage);
                    }
                    next.push(remaining[index]);
                    remaining.splice(index, 1);
                }
                if (remaining.length) {
                    throw new Error(staleListMessage);
                }
                await putServices(next);
                reorder.saving = false;
                setBusy(false);
                setReorderStatus("Order saved.", "info");
                return;
            } catch (err) {
                restoreTileOrder(originalTiles);
                setBusy(false);
                reorder.saving = false;
                setReorderStatus(errorMessage(err), "error");
            }
        }

        // The ghost is a pointer-following copy appended outside the grid.
        // Stripping the data attributes keeps test selectors and
        // serviceFromTile from ever seeing it as a real tile.
        function createDragGhost(tile, event) {
            var rect = tile.getBoundingClientRect();
            var ghost = tile.cloneNode(true);
            ghost.classList.add("tile-ghost");
            ghost.classList.remove("is-dragging");
            ghost.removeAttribute("data-name");
            ghost.removeAttribute("data-link");
            ghost.removeAttribute("data-icon-class");
            ghost.removeAttribute("data-accent");
            ghost.removeAttribute("data-category");
            ghost.removeAttribute("data-favorite");
            ghost.removeAttribute("data-proxy");
            ghost.removeAttribute("data-target");
            ghost.removeAttribute("data-redirect");
            ghost.removeAttribute("data-start-command");
            ghost.removeAttribute("data-stop-command");
            ghost.removeAttribute("data-workdir");
            ghost.setAttribute("aria-hidden", "true");
            var focusable = ghost.querySelectorAll("a, button");
            for (var i = 0; i < focusable.length; i++) {
                focusable[i].setAttribute("tabindex", "-1");
            }
            ghost.style.width = rect.width + "px";
            ghost.style.height = rect.height + "px";
            ghost.style.left = rect.left + "px";
            ghost.style.top = rect.top + "px";
            reorder.grabX = event.clientX - rect.left;
            reorder.grabY = event.clientY - rect.top;
            reorder.ghost = ghost;
            document.body.appendChild(ghost);
        }

        function moveDragGhost(x, y) {
            if (!reorder.ghost) {
                return;
            }
            reorder.ghost.style.left = (x - reorder.grabX) + "px";
            reorder.ghost.style.top = (y - reorder.grabY) + "px";
        }

        function removeDragGhost() {
            if (reorder.ghost && reorder.ghost.parentNode) {
                reorder.ghost.parentNode.removeChild(reorder.ghost);
            }
            reorder.ghost = null;
            reorder.grabX = 0;
            reorder.grabY = 0;
        }

        function releasePointerCapture() {
            if (!reorder.handle || reorder.pointerId === null) {
                return;
            }
            try {
                reorder.handle.releasePointerCapture(reorder.pointerId);
            } catch (err) {
                // The browser drops capture by itself on pointercancel.
            }
        }

        function endDrag() {
            if (reorder.tile) {
                reorder.tile.classList.remove("is-dragging");
            }
            removeDragGhost();
            document.body.classList.remove("is-reordering");
            releasePointerCapture();
            reorder.tile = null;
            reorder.handle = null;
            reorder.pointerId = null;
            reorder.moved = false;
            reorder.original = [];
        }

        // Elements under the pointer include the dragged tile itself, so walk
        // the stack until another tile in this grid is found.
        function dropTargetAt(x, y) {
            var stack = document.elementsFromPoint(x, y);
            for (var i = 0; i < stack.length; i++) {
                var candidate = stack[i].closest ? stack[i].closest(".tile") : null;
                if (candidate && candidate !== reorder.tile && grid.contains(candidate)) {
                    return candidate;
                }
            }
            return null;
        }

        function moveDragTo(x, y) {
            var target = dropTargetAt(x, y);
            if (!target) {
                return;
            }
            var rect = target.getBoundingClientRect();
            var before = x < rect.left + rect.width / 2;
            var reference = before ? target : target.nextElementSibling;
            // The tile is already directly after the target: this is a no-op,
            // not a request to append it at the end of the grid.
            if (reference === reorder.tile) {
                return;
            }
            if (reference) {
                grid.insertBefore(reorder.tile, reference);
            } else {
                grid.appendChild(reorder.tile);
            }
        }

        // Pointer events instead of HTML5 drag: they work with touch and let
        // the handle own capture for the whole gesture.
        grid.addEventListener("pointerdown", function (event) {
            var handle = event.target && event.target.closest
                ? event.target.closest(".tile-handle")
                : null;
            if (!handle || !grid.contains(handle) || !state.reorderMode || state.busy) {
                return;
            }
            if (event.isPrimary === false) {
                return;
            }
            if (event.pointerType === "mouse" && event.button !== 0) {
                return;
            }
            var tile = handle.closest(".tile");
            if (!tile) {
                return;
            }

            // Focus explicitly: preventDefault suppresses the browser's own
            // pointerdown focus, and the arrow-key path needs the handle.
            event.preventDefault();
            handle.focus();
            clearServiceFilter();
            setReorderStatus("");

            reorder.tile = tile;
            reorder.handle = handle;
            reorder.pointerId = event.pointerId;
            reorder.startX = event.clientX;
            reorder.startY = event.clientY;
            reorder.moved = false;
            reorder.original = tilesInGrid();
            createDragGhost(tile, event);
            tile.classList.add("is-dragging");
            document.body.classList.add("is-reordering");
            try {
                handle.setPointerCapture(event.pointerId);
            } catch (err) {
                // Capture can fail if the pointer is already gone; dragging
                // still works while the pointer stays over the grid.
            }
        });

        grid.addEventListener("pointermove", function (event) {
            if (!reorder.tile || event.pointerId !== reorder.pointerId) {
                return;
            }
            moveDragGhost(event.clientX, event.clientY);
            if (!reorder.moved) {
                var dx = event.clientX - reorder.startX;
                var dy = event.clientY - reorder.startY;
                if (Math.abs(dx) < 4 && Math.abs(dy) < 4) {
                    return;
                }
                reorder.moved = true;
            }
            event.preventDefault();
            moveDragTo(event.clientX, event.clientY);
        });

        grid.addEventListener("pointerup", function (event) {
            if (!reorder.tile || event.pointerId !== reorder.pointerId) {
                return;
            }
            var original = reorder.original;
            var moved = reorder.moved;
            endDrag();
            if (moved) {
                persistOrder(original);
            }
        });

        grid.addEventListener("pointercancel", function (event) {
            if (!reorder.tile || event.pointerId !== reorder.pointerId) {
                return;
            }
            var original = reorder.original;
            endDrag();
            restoreTileOrder(original);
            setReorderStatus("");
        });

        grid.addEventListener("keydown", function (event) {
            var handle = event.target && event.target.closest
                ? event.target.closest(".tile-handle")
                : null;
            if (!handle || !grid.contains(handle) || !state.reorderMode || state.busy) {
                return;
            }
            var delta = 0;
            if (event.key === "ArrowUp" || event.key === "ArrowLeft") {
                delta = -1;
            } else if (event.key === "ArrowDown" || event.key === "ArrowRight") {
                delta = 1;
            } else {
                return;
            }
            // Prevent scrolling even when the tile is already at a boundary.
            event.preventDefault();
            setReorderStatus("");
            clearServiceFilter();

            var tile = handle.closest(".tile");
            var tiles = tilesInGrid();
            var index = tiles.indexOf(tile);
            var nextIndex = index + delta;
            if (index < 0 || nextIndex < 0 || nextIndex >= tiles.length) {
                return;
            }
            if (!reorder.keyboardMoved) {
                reorder.keyboardOriginal = tiles.slice();
            }
            var reference = delta < 0 ? tiles[nextIndex] : tiles[nextIndex].nextElementSibling;
            if (reference === tile) {
                return;
            }
            if (reference) {
                grid.insertBefore(tile, reference);
            } else {
                grid.appendChild(tile);
            }
            reorder.keyboardMoved = true;
            if (document.activeElement !== handle) {
                handle.focus();
            }
        });

        // A held arrow repeats keydown; persisting on keyup keeps that to one
        // PUT per gesture. Listening on the document survives a lost focus.
        document.addEventListener("keyup", function (event) {
            if (!reorder.keyboardMoved) {
                return;
            }
            if (event.key !== "ArrowUp" && event.key !== "ArrowDown" &&
                event.key !== "ArrowLeft" && event.key !== "ArrowRight") {
                return;
            }
            var original = reorder.keyboardOriginal;
            reorder.keyboardOriginal = [];
            reorder.keyboardMoved = false;
            persistOrder(original);
        });

        function isEditableTarget(target) {
            if (!target || typeof target.closest !== "function") {
                return false;
            }
            if (target.isContentEditable) {
                return true;
            }
            return Boolean(target.closest(
                'input, textarea, select, [contenteditable]:not([contenteditable="false"])'
            ));
        }

        function setStatus(text, tone) {
            statusLine.textContent = text || "";
            statusLine.dataset.tone = text ? (tone || "error") : "info";
        }

        function updateSaveEnabled() {
            saveButton.disabled = state.busy || !state.ready;
        }

        function setBusy(busy, message) {
            state.busy = busy;
            dialog.classList.toggle("is-busy", busy);
            reorderDone.disabled = busy;
            iconChoose.disabled = busy;
            coverFile.disabled = busy;
            coverPick.disabled = busy;
            coverRemove.disabled = busy;
            if (busy) {
                closePicker();
            }
            var actions = grid.querySelectorAll("button[data-action]");
            for (var i = 0; i < actions.length; i++) {
                actions[i].disabled = busy;
            }
            updateSaveEnabled();
            if (message !== undefined) {
                setStatus(message, "info");
            }
        }

        function updatePreview() {
            var icon = iconInput.value.trim();
            preview.className = icon ? "editor-preview-icon " + icon : "editor-preview-icon";
            preview.style.color = accentInput.value || defaultAccent;
            iconName.textContent = iconLabel(icon);
        }

        function syncCoverPreview() {
            var cover = coverInput.value.trim();
            if (cover) {
                coverPreviewImage.src = cover;
                coverPreview.hidden = false;
                coverRemove.hidden = false;
                coverPick.textContent = "Change image";
            } else {
                coverPreviewImage.removeAttribute("src");
                coverPreview.hidden = true;
                coverRemove.hidden = true;
                coverPick.textContent = "Choose image";
            }
        }

        function coverLoadError() {
            return new Error("Could not read that image. Choose a PNG, JPEG, WebP or GIF file.");
        }

        function loadCoverImage(file) {
            return new Promise(function (resolve, reject) {
                if (typeof URL === "undefined" || typeof URL.createObjectURL !== "function") {
                    reject(coverLoadError());
                    return;
                }
                var objectURL = URL.createObjectURL(file);
                var image = new Image();
                image.onload = function () {
                    URL.revokeObjectURL(objectURL);
                    resolve(image);
                };
                image.onerror = function () {
                    URL.revokeObjectURL(objectURL);
                    reject(coverLoadError());
                };
                image.src = objectURL;
            });
        }

        function coverCrop(image) {
            var width = image.naturalWidth || image.width || 1;
            var height = image.naturalHeight || image.height || 1;
            var targetRatio = coverWidth / coverHeight;
            var sourceRatio = width / height;
            var sw;
            var sh;
            if (sourceRatio > targetRatio) {
                sh = height;
                sw = height * targetRatio;
            } else {
                sw = width;
                sh = width / targetRatio;
            }
            return {
                x: Math.max(0, (width - sw) / 2),
                y: Math.max(0, (height - sh) / 2),
                width: Math.max(1, sw),
                height: Math.max(1, sh)
            };
        }

        function encodeCover(image, quality) {
            var canvas = document.createElement("canvas");
            canvas.width = coverWidth;
            canvas.height = coverHeight;
            var context = canvas.getContext("2d");
            if (!context) {
                return "";
            }
            var crop = coverCrop(image);
            context.drawImage(image, crop.x, crop.y, crop.width, crop.height, 0, 0, coverWidth, coverHeight);
            var data = canvas.toDataURL("image/webp", quality);
            if (data.indexOf("data:image/webp;base64,") !== 0) {
                data = canvas.toDataURL("image/jpeg", quality);
            }
            return data;
        }

        async function processCoverFile(file) {
            if (!file) {
                return;
            }
            if (coverMimeTypes.indexOf(file.type) < 0) {
                setStatus("Choose a PNG, JPEG, WebP or GIF image.", "error");
                return;
            }
            setBusy(true, "Preparing cover image…");
            try {
                var image = await loadCoverImage(file);
                var cover = encodeCover(image, 0.82);
                if (cover.length > coverMaxLength) {
                    cover = encodeCover(image, 0.60);
                }
                if (cover.length > coverMaxLength) {
                    throw new Error("That image is too large even after compression. Choose a smaller image.");
                }
                if (!isValidCover(cover)) {
                    throw new Error("Could not compress that image. Choose a PNG, JPEG, WebP or GIF file.");
                }
                coverInput.value = cover;
                setStatus("", "info");
                syncCoverPreview();
            } catch (err) {
                setStatus(errorMessage(err), "error");
            } finally {
                setBusy(false);
            }
        }

        // A blank URL is only valid when the prefix supplies the default, so
        // mirror that rule into the browser's own required-field validation.
        function syncURLRequired() {
            urlInput.required = proxyInput.value.trim() === "";
        }

        // The redirect only makes sense with a proxy prefix, so keep the
        // checkbox disabled and unchecked until one is present.
        function syncRedirect() {
            var hasProxy = proxyInput.value.trim() !== "";
            redirectInput.disabled = !hasProxy;
            if (!hasProxy) {
                redirectInput.checked = false;
            }
        }

        function readFields() {
            var values = {
                name: nameInput.value.trim(),
                url: urlInput.value.trim(),
                description: descriptionInput.value.trim(),
                category: categoryInput.value.trim(),
                favorite: Boolean(state.favorite),
                icon: iconInput.value.trim(),
                accent: accentInput.value.trim() || defaultAccent,
                proxy: proxyInput.value.trim(),
                target: targetInput.value.trim(),
                redirect: redirectInput.checked,
                startCommand: startCommandInput.value.trim(),
                stopCommand: stopCommandInput.value.trim(),
                workDir: workDirInput.value.trim(),
                cover: coverInput.value.trim()
            };
            // A proxy prefix is a usable dashboard URL on its own.
            if (!values.url && values.proxy) {
                values.url = values.proxy + "/";
            }
            return values;
        }

        function toPayload(values) {
            var service = { name: values.name, url: values.url, icon: values.icon };
            // The default accent is what an unset tile already renders, so it
            // is omitted and keeps the persisted list unchanged.
            var accent = String(values.accent || "").toLowerCase();
            if (accent && accent !== defaultAccent) {
                service.accent = accent;
            }
            // Optional metadata is omitted when unset so existing service
            // records stay as small as they were before these fields existed.
            if (values.description) {
                service.description = values.description;
            }
            if (values.category) {
                service.category = values.category;
            }
            if (values.favorite) {
                service.favorite = true;
            }
            if (values.cover) {
                service.cover = values.cover;
            }
            // The API rejects one proxy field without the other, and empty keys
            // should be omitted from the persisted list.
            if (values.proxy && values.target) {
                service.proxy = values.proxy;
                service.target = values.target;
                if (values.redirect) {
                    service.redirect = true;
                }
            }
            // Start/stop commands and their working directory are optional;
            // omit them when empty so existing records stay unchanged.
            if (values.startCommand) {
                service.startCommand = values.startCommand;
            }
            if (values.stopCommand) {
                service.stopCommand = values.stopCommand;
            }
            if (values.workDir) {
                service.workDir = values.workDir;
            }
            return service;
        }

        function openEditor(mode, service, categoryPrefill) {
            closePicker();
            state.mode = mode;
            state.editTarget = null;
            state.ready = mode === "add";
            state.favorite = mode === "edit" && service ? Boolean(service.favorite) : false;

            title.textContent = mode === "add" ? "Add service" : "Edit service";
            nameInput.value = (service && service.name) || "";
            urlInput.value = (service && service.url) || "";
            descriptionInput.value = (service && service.description) || "";
            categoryInput.value = (service && service.category) || "";
            // Adding from a category tab starts with that category selected;
            // other views leave Category empty.
            if (mode === "add" && categoryPrefill) {
                categoryInput.value = categoryPrefill;
            }
            iconInput.value = (service && service.icon) || "";
            accentInput.value = (service && service.accent) || defaultAccent;
            proxyInput.value = (service && service.proxy) || "";
            targetInput.value = (service && service.target) || "";
            redirectInput.checked = Boolean(service && service.redirect);
            startCommandInput.value = (service && service.startCommand) || "";
            stopCommandInput.value = (service && service.stopCommand) || "";
            workDirInput.value = (service && service.workDir) || "";
            coverInput.value = (service && service.cover) || "";
            syncCoverPreview();
            updatePreview();
            syncURLRequired();
            syncRedirect();
            setStatus("", "info");

            if (typeof dialog.showModal === "function") {
                if (!dialog.open) {
                    dialog.showModal();
                }
            } else {
                dialog.setAttribute("open", "");
            }
            syncDialogViewport();
            updateSaveEnabled();
            nameInput.focus();
        }

        function closeEditor() {
            if (typeof dialog.close === "function") {
                dialog.close();
            } else {
                dialog.removeAttribute("open");
            }
        }

        function resetEditor() {
            state.mode = null;
            state.editTarget = null;
            state.ready = false;
            state.busy = false;
            state.favorite = false;
            setStatus("", "info");
            closePicker();
            preview.className = "editor-preview-icon";
            preview.style.color = "";
            accentInput.value = defaultAccent;
            descriptionInput.value = "";
            categoryInput.value = "";
            startCommandInput.value = "";
            stopCommandInput.value = "";
            workDirInput.value = "";
            iconName.textContent = "Choose an icon";
            coverInput.value = "";
            coverFile.value = "";
            coverPreviewImage.removeAttribute("src");
            coverPreview.hidden = true;
            coverRemove.hidden = true;
            coverPick.textContent = "Choose image";
            coverPick.disabled = false;
            coverRemove.disabled = false;
            coverFile.disabled = false;
            reorderDone.disabled = false;
            iconChoose.disabled = false;
            redirectInput.checked = false;
            redirectInput.disabled = true;
            var actions = grid.querySelectorAll("button[data-action]");
            for (var i = 0; i < actions.length; i++) {
                actions[i].disabled = false;
            }
            updateSaveEnabled();
        }

        async function beginEdit(tile) {
            var identity = serviceFromTile(tile);
            openEditor("edit", identity);
            setBusy(true, "Loading the current values…");
            try {
                var services = await loadServices();
                var index = findServiceIndex(services, identity);
                if (index < 0) {
                    throw new Error("This service was changed or removed elsewhere. Close the dialog and reload the page.");
                }
                var service = services[index];
                state.editTarget = service;
                state.favorite = Boolean(service.favorite);
                nameInput.value = service.name || "";
                urlInput.value = service.url || "";
                descriptionInput.value = service.description || "";
                categoryInput.value = service.category || "";
                iconInput.value = service.icon || "";
                accentInput.value = service.accent || defaultAccent;
                proxyInput.value = service.proxy || "";
                targetInput.value = service.target || "";
                redirectInput.checked = Boolean(service.redirect);
                startCommandInput.value = service.startCommand || "";
                stopCommandInput.value = service.stopCommand || "";
                workDirInput.value = service.workDir || "";
                coverInput.value = service.cover || "";
                syncCoverPreview();
                state.ready = true;
                updatePreview();
                syncURLRequired();
                syncRedirect();
                setStatus("", "info");
            } catch (err) {
                state.ready = false;
                setStatus(errorMessage(err), "error");
            } finally {
                setBusy(false);
            }
        }

        async function onSubmit(event) {
            event.preventDefault();
            if (state.busy || !state.mode) {
                return;
            }

            var values = readFields();
            var problem = validationError(values);
            if (problem) {
                setStatus(problem, "error");
                return;
            }
            if (state.mode === "edit" && !state.editTarget) {
                setStatus("Wait for the current values to load, or close and reopen the editor.", "error");
                return;
            }

            setBusy(true, "Saving…");
            try {
                // Always rebuild from the server's list; the DOM (or another
                // tab) may be stale, and a partial PUT would drop services.
                var services = await loadServices();
                var next;
                if (state.mode === "add") {
                    next = services.slice();
                    next.push(toPayload(values));
                } else {
                    var index = findServiceIndex(services, state.editTarget);
                    if (index < 0) {
                        throw new Error("This service was changed or removed elsewhere. Close the dialog and reload the page.");
                    }
                    next = services.slice();
                    next[index] = toPayload(values);
                }

                await putServices(next);
                closeEditor();
                window.location.reload();
            } catch (err) {
                setStatus(errorMessage(err), "error");
                setBusy(false);
            }
        }

        function resetConfirmDialog() {
            removal.target = null;
            removal.busy = false;
            confirmStatus.textContent = "";
            confirmStatus.dataset.tone = "info";
            confirmCancel.disabled = false;
            confirmRemove.disabled = false;
        }

        function openConfirmDialog(tile) {
            if (state.busy || removal.busy) {
                return;
            }
            var identity = serviceFromTile(tile);
            var name = identity.name || "this service";
            removal.target = identity;
            removal.busy = false;
            confirmMessage.textContent = 'Remove "' + name + '" from the dashboard? ' +
                "This only removes the tile; the service itself is not deleted.";
            confirmStatus.textContent = "";
            confirmStatus.dataset.tone = "info";
            confirmCancel.disabled = false;
            confirmRemove.disabled = false;

            if (typeof confirmDialog.showModal === "function") {
                if (!confirmDialog.open) {
                    confirmDialog.showModal();
                }
            } else {
                confirmDialog.setAttribute("open", "");
            }
            syncDialogViewport();
            confirmCancel.focus();
        }

        function closeConfirmDialog() {
            if (removal.busy) {
                return;
            }
            if (typeof confirmDialog.close === "function") {
                confirmDialog.close();
            } else {
                confirmDialog.removeAttribute("open");
                resetConfirmDialog();
            }
        }

        async function confirmRemoval() {
            if (!removal.target || removal.busy) {
                return;
            }
            var identity = removal.target;
            removal.busy = true;
            confirmCancel.disabled = true;
            confirmRemove.disabled = true;
            confirmStatus.dataset.tone = "info";
            confirmStatus.textContent = "Removing…";

            try {
                // Reload the server's list first so a stale page cannot delete
                // the wrong service or drop one added in another tab.
                var services = await loadServices();
                var index = findServiceIndex(services, identity);
                if (index < 0) {
                    throw new Error("That service was already changed or removed. Reload the page to see the current list.");
                }
                var next = services.slice();
                next.splice(index, 1);
                await putServices(next);
                window.location.reload();
            } catch (err) {
                confirmStatus.dataset.tone = "error";
                confirmStatus.textContent = errorMessage(err);
                removal.busy = false;
                confirmCancel.disabled = false;
                confirmRemove.disabled = false;
            }
        }

        grid.addEventListener("click", function (event) {
            var button = event.target && event.target.closest
                ? event.target.closest("button[data-action]")
                : null;
            if (!button || !grid.contains(button) || state.busy) {
                return;
            }
            var tile = button.closest(".tile");
            if (!tile) {
                return;
            }
            var action = button.dataset.action;
            // Commands and favourites are view-mode actions.
            if (action === "start" || action === "stop") {
                event.preventDefault();
                runServiceAction(tile, action);
                return;
            }
            if (action === "favorite") {
                event.preventDefault();
                toggleFavorite(tile, button);
                return;
            }
        });

        cancelButton.addEventListener("click", function () {
            if (!state.busy) {
                closeEditor();
            }
        });

        reorderDone.addEventListener("click", function () {
            if (!state.busy && state.reorderMode) {
                setReorderMode(false);
            }
        });

        confirmCancel.addEventListener("click", closeConfirmDialog);
        confirmRemove.addEventListener("click", confirmRemoval);

        // Escape must not abandon an in-flight PUT; wait for the result.
        confirmDialog.addEventListener("cancel", function (event) {
            if (removal.busy) {
                event.preventDefault();
            }
        });

        confirmDialog.addEventListener("close", resetConfirmDialog);

        main.addEventListener("contextmenu", function (event) {
            if (anyDialogOpen() || reorder.tile) {
                return;
            }
            var target = event.target;
            var tile = target && target.closest ? target.closest(".tile") : null;
            if (tile && grid.contains(tile)) {
                event.preventDefault();
                openContextMenu(event.clientX, event.clientY, tile);
                return;
            }
            if (target && target.closest &&
                target.closest("input, textarea, select, [contenteditable='true'], a, button")) {
                return;
            }
            event.preventDefault();
            openContextMenu(event.clientX, event.clientY, null);
        });

        contextMenu.addEventListener("click", function (event) {
            var item = event.target && event.target.closest
                ? event.target.closest("[data-context-action]")
                : null;
            if (!item || !contextMenu.contains(item) || item.hidden || item.disabled) {
                return;
            }
            event.preventDefault();
            var action = item.dataset.contextAction;
            var tile = state.contextTargetTile;
            closeContextMenu(false);
            if (action === "add") {
                if (!state.busy) {
                    var categoryPrefill = activeFilter.type === "category" ? activeFilter.value : "";
                    openEditor("add", null, categoryPrefill);
                }
            } else if (action === "reorder") {
                setReorderMode(true);
            } else if (action === "edit") {
                if (tile && !state.busy) {
                    beginEdit(tile);
                }
            } else if (action === "remove") {
                if (tile) {
                    openConfirmDialog(tile);
                }
            }
        });

        contextMenu.addEventListener("keydown", function (event) {
            if (!state.contextOpen) {
                return;
            }
            if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                closeContextMenu(true);
                return;
            }
            if (event.key === "Tab") {
                closeContextMenu(false);
                return;
            }
            var items = visibleContextItems();
            if (!items.length) {
                return;
            }
            var index = items.indexOf(document.activeElement);
            if (index < 0) {
                index = 0;
            }
            var nextIndex = -1;
            if (event.key === "ArrowDown") {
                nextIndex = (index + 1) % items.length;
            } else if (event.key === "ArrowUp") {
                nextIndex = (index - 1 + items.length) % items.length;
            } else if (event.key === "Home") {
                nextIndex = 0;
            } else if (event.key === "End") {
                nextIndex = items.length - 1;
            }
            if (nextIndex >= 0) {
                event.preventDefault();
                items[nextIndex].focus();
            }
        });

        document.addEventListener("keydown", function (event) {
            if (event.key !== "Escape" || !state.contextOpen) {
                return;
            }
            event.preventDefault();
            event.stopPropagation();
            closeContextMenu(true);
        });

        document.addEventListener("pointerdown", function (event) {
            if (!state.contextOpen) {
                return;
            }
            var target = event.target;
            if (contextMenu && target && contextMenu.contains(target)) {
                return;
            }
            closeContextMenu(false);
        });

        main.addEventListener("scroll", function () {
            if (state.contextOpen) {
                closeContextMenu(false);
            }
        });
        window.addEventListener("resize", function () {
            if (state.contextOpen) {
                closeContextMenu(false);
            }
        });
        window.addEventListener("blur", function () {
            if (state.contextOpen) {
                closeContextMenu(false);
            }
        });

        if (sidebar) {
            sidebar.addEventListener("click", function (event) {
                var button = event.target && event.target.closest
                    ? event.target.closest(".nav-filter")
                    : null;
                if (!button || !sidebar.contains(button)) {
                    return;
                }
                var filter = button.dataset.filter || "";
                if (filter === "all" || filter === "favorite") {
                    setActiveFilter(filter, "");
                } else if (button.dataset.category) {
                    setActiveFilter("category", button.dataset.category);
                } else {
                    return;
                }
                closeNav(true);
            });
        }

        if (navToggle) {
            navToggle.addEventListener("click", function () {
                if (navOpen) {
                    closeNav(true);
                } else {
                    openNav();
                }
            });
        }
        if (navClose) {
            navClose.addEventListener("click", function () {
                closeNav(true);
            });
        }
        if (navBackdrop) {
            navBackdrop.addEventListener("click", function () {
                closeNav(true);
            });
        }
        document.addEventListener("keydown", trapNavFocus);
        if (mobileNavQuery) {
            var onNavBreakpointChange = function (event) {
                if (!event.matches) {
                    closeNav(false);
                }
            };
            if (typeof mobileNavQuery.addEventListener === "function") {
                mobileNavQuery.addEventListener("change", onNavBreakpointChange);
            } else if (typeof mobileNavQuery.addListener === "function") {
                mobileNavQuery.addListener(onNavBreakpointChange);
            }
        }

        if (shortcutsHelp) {
            shortcutsHelp.addEventListener("click", openShortcuts);
        }
        if (shortcutsClose) {
            shortcutsClose.addEventListener("click", closeShortcuts);
        }

        // Global letter shortcuts stay out of text fields and modal dialogs so
        // they never steal a keystroke from the editor or its icon search.
        document.addEventListener("keydown", function (event) {
            if (event.defaultPrevented || event.repeat ||
                event.ctrlKey || event.metaKey || event.altKey) {
                return;
            }
            if (isEditableTarget(event.target) || anyDialogOpen()) {
                return;
            }
            if (event.key === "?") {
                event.preventDefault();
                openShortcuts();
            } else if (event.key === "Escape" && state.reorderMode) {
                if (navOpen || reorder.tile) {
                    return;
                }
                event.preventDefault();
                setReorderMode(false);
            }
        });

        if (filterInput) {
            filterInput.addEventListener("input", applyFilter);
            filterInput.addEventListener("keydown", function (event) {
                if (event.key !== "Escape") {
                    return;
                }
                event.preventDefault();
                if (filterInput.value) {
                    filterInput.value = "";
                    applyFilter();
                } else {
                    filterInput.blur();
                }
            });

            // A bare "/" jumps to the filter unless the user is typing in a
            // field or editing content directly.
            document.addEventListener("keydown", function (event) {
                if (event.defaultPrevented || event.key !== "/" ||
                    event.ctrlKey || event.metaKey || event.altKey ||
                    anyDialogOpen()) {
                    return;
                }
                if (isEditableTarget(event.target)) {
                    return;
                }
                event.preventDefault();
                closeNav(false);
                filterInput.focus();
            });
        }

        buildIconPicker();
        buildCategoryList();
        updateSidebarCounts();
        updateHealthSummary(false, false);

        iconChoose.addEventListener("click", function () {
            if (state.busy) {
                return;
            }
            if (iconPicker.hidden) {
                openPicker();
            } else {
                closePicker(true);
            }
        });

        iconSearch.addEventListener("input", function () {
            filterIconOptions(iconSearch.value);
        });

        iconSearch.addEventListener("keydown", function (event) {
            if (event.key === "Enter") {
                // Keep Enter in the search field from submitting the form.
                event.preventDefault();
                var visible = visibleIconOptions();
                if (visible.length) {
                    chooseIcon(visible[0]);
                }
            } else if (event.key === "ArrowDown") {
                event.preventDefault();
                var visible = visibleIconOptions();
                if (visible.length) {
                    visible[0].focus();
                }
            }
        });

        iconList.addEventListener("click", function (event) {
            var option = event.target && event.target.closest
                ? event.target.closest('[role="option"]')
                : null;
            if (!option || !iconList.contains(option) || state.busy) {
                return;
            }
            event.preventDefault();
            chooseIcon(option);
        });

        iconList.addEventListener("keydown", function (event) {
            var option = event.target && event.target.closest
                ? event.target.closest('[role="option"]')
                : null;
            if (!option || !iconList.contains(option)) {
                return;
            }

            var options = visibleIconOptions();
            if (!options.length) {
                return;
            }
            var index = options.indexOf(option);
            if (index < 0) {
                index = 0;
            }

            var nextIndex = -1;
            if (event.key === "ArrowDown" || event.key === "ArrowRight") {
                nextIndex = (index + 1) % options.length;
            } else if (event.key === "ArrowUp" || event.key === "ArrowLeft") {
                nextIndex = (index - 1 + options.length) % options.length;
            } else if (event.key === "Home") {
                nextIndex = 0;
            } else if (event.key === "End") {
                nextIndex = options.length - 1;
            } else if (event.key === "Enter" || event.key === " ") {
                event.preventDefault();
                chooseIcon(option);
                return;
            }

            if (nextIndex >= 0) {
                event.preventDefault();
                options[nextIndex].focus();
            }
        });

        // Capture Escape before the dialog's native close request so the panel
        // closes first and the dialog stays open.
        dialog.addEventListener("keydown", function (event) {
            if (event.key !== "Escape" || iconPicker.hidden) {
                return;
            }
            event.preventDefault();
            event.stopPropagation();
            closePicker(true);
        }, true);

        // Escape must not abandon an in-flight PUT; wait for the result.
        dialog.addEventListener("cancel", function (event) {
            if (!iconPicker.hidden) {
                event.preventDefault();
                closePicker(true);
                return;
            }
            if (state.busy) {
                event.preventDefault();
            }
        });

        dialog.addEventListener("close", resetEditor);
        form.addEventListener("submit", onSubmit);
        iconInput.addEventListener("input", updatePreview);
        accentInput.addEventListener("input", updatePreview);
        proxyInput.addEventListener("input", function () {
            syncURLRequired();
            syncRedirect();
        });

        coverPick.addEventListener("click", function () {
            if (!state.busy) {
                coverFile.click();
            }
        });

        coverFile.addEventListener("change", function () {
            var file = coverFile.files && coverFile.files[0];
            coverFile.value = "";
            if (file) {
                processCoverFile(file);
            }
        });

        coverRemove.addEventListener("click", function () {
            if (state.busy) {
                return;
            }
            coverInput.value = "";
            coverFile.value = "";
            setStatus("", "info");
            syncCoverPreview();
        });

        // The dialog starts closed with no prefix, so the redirect cannot apply.
        syncRedirect();
        updateSaveEnabled();
        setStatus("", "info");
        syncDialogViewport();
        if (window.visualViewport) {
            window.visualViewport.addEventListener("resize", syncDialogViewport);
            window.visualViewport.addEventListener("scroll", syncDialogViewport);
        }

        if (clock) {
            updateClock();
            setInterval(updateClock, 30000);
        }
        if (filterInput) {
            applyFilter();
        }

        refreshHealth();
        setInterval(refreshHealth, healthIntervalMs);
        document.addEventListener("visibilitychange", function () {
            if (!document.hidden) {
                refreshHealth();
            }
        });
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", init);
    } else {
        init();
    }
})();
