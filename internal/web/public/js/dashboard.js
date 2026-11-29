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
    var reservedPrefixes = ["api", "css", "js", "filebrowser", "ascii"];

    function serviceFromTile(tile) {
        return {
            name: tile.dataset.name || "",
            url: tile.dataset.link || "",
            icon: tile.dataset.iconClass || "",
            proxy: tile.dataset.proxy || "",
            target: tile.dataset.target || ""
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
            (a.proxy || "") === (b.proxy || "") &&
            (a.target || "") === (b.target || "");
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
            return "Proxy prefix cannot start with /api, /css, /js, /filebrowser or /ascii.";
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
        if (!values.icon) {
            return "Icon class is required, for example fa-solid fa-wifi.";
        }
        if (values.proxy && !values.target) {
            return "Target origin is required when a proxy prefix is set.";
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
        var iconInput = document.getElementById("service-icon");
        var proxyInput = document.getElementById("service-proxy");
        var targetInput = document.getElementById("service-target");
        var preview = document.getElementById("icon-preview");
        var statusLine = document.getElementById("editor-status");
        var saveButton = document.getElementById("service-save");
        var cancelButton = document.getElementById("service-cancel");
        var addButton = document.getElementById("add-service");

        // The script may be loaded on pages without the dashboard or editor.
        if (!grid || !dialog || !form || !title || !nameInput || !urlInput ||
            !iconInput || !proxyInput || !targetInput || !preview || !statusLine ||
            !saveButton || !cancelButton || !addButton) {
            return;
        }

        var state = {
            mode: null,       // "add" or "edit"
            editTarget: null, // the API record being edited, for stale checks
            ready: false,     // false while an edit is still loading its values
            busy: false       // a fetch or PUT is in flight
        };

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
            addButton.disabled = busy;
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
        }

        // A blank URL is only valid when the prefix supplies the default, so
        // mirror that rule into the browser's own required-field validation.
        function syncURLRequired() {
            urlInput.required = proxyInput.value.trim() === "";
        }

        function readFields() {
            var values = {
                name: nameInput.value.trim(),
                url: urlInput.value.trim(),
                icon: iconInput.value.trim(),
                proxy: proxyInput.value.trim(),
                target: targetInput.value.trim()
            };
            // A proxy prefix is a usable dashboard URL on its own.
            if (!values.url && values.proxy) {
                values.url = values.proxy + "/";
            }
            return values;
        }

        function toPayload(values) {
            var service = { name: values.name, url: values.url, icon: values.icon };
            // The API rejects one proxy field without the other, and empty keys
            // should be omitted from the persisted list.
            if (values.proxy && values.target) {
                service.proxy = values.proxy;
                service.target = values.target;
            }
            return service;
        }

        function openEditor(mode, service) {
            state.mode = mode;
            state.editTarget = null;
            state.ready = mode === "add";

            title.textContent = mode === "add" ? "Add service" : "Edit service";
            nameInput.value = (service && service.name) || "";
            urlInput.value = (service && service.url) || "";
            iconInput.value = (service && service.icon) || "";
            proxyInput.value = (service && service.proxy) || "";
            targetInput.value = (service && service.target) || "";
            updatePreview();
            syncURLRequired();
            setStatus("", "info");

            if (typeof dialog.showModal === "function") {
                if (!dialog.open) {
                    dialog.showModal();
                }
            } else {
                dialog.setAttribute("open", "");
            }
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
            setStatus("", "info");
            preview.className = "editor-preview-icon";
            addButton.disabled = false;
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
                nameInput.value = service.name || "";
                urlInput.value = service.url || "";
                iconInput.value = service.icon || "";
                proxyInput.value = service.proxy || "";
                targetInput.value = service.target || "";
                state.ready = true;
                updatePreview();
                syncURLRequired();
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

        async function removeService(tile) {
            if (state.busy) {
                return;
            }
            var identity = serviceFromTile(tile);
            var name = identity.name || "this service";
            if (!window.confirm('Remove "' + name + '" from the dashboard?')) {
                return;
            }

            setBusy(true);
            try {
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
                window.alert("Could not remove the service:\n\n" + errorMessage(err));
                setBusy(false);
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
            event.preventDefault();
            var action = button.dataset.action;
            if (action === "edit") {
                beginEdit(tile);
            } else if (action === "remove") {
                removeService(tile);
            }
        });

        addButton.addEventListener("click", function () {
            if (!state.busy) {
                openEditor("add", null);
            }
        });

        cancelButton.addEventListener("click", function () {
            if (!state.busy) {
                closeEditor();
            }
        });

        // Escape must not abandon an in-flight PUT; wait for the result.
        dialog.addEventListener("cancel", function (event) {
            if (state.busy) {
                event.preventDefault();
            }
        });

        dialog.addEventListener("close", resetEditor);
        form.addEventListener("submit", onSubmit);
        iconInput.addEventListener("input", updatePreview);
        proxyInput.addEventListener("input", syncURLRequired);

        updateSaveEnabled();
        setStatus("", "info");
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", init);
    } else {
        init();
    }
})();
