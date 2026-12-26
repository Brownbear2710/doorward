/**
 * Dashboard theme toggle.
 *
 * Applies the saved theme before first paint (this classic script loads in
 * <head> before the stylesheets) and wires #theme-toggle once the document is
 * parsed. Storage may be unavailable, in which case the greyish dark default
 * still works for the current page.
 */
(function () {
    "use strict";

    if (window.__doorwardThemeLoaded) {
        return;
    }
    window.__doorwardThemeLoaded = true;

    var storageKey = "doorward.theme";
    var root = document.documentElement;

    function readTheme() {
        try {
            return window.localStorage.getItem(storageKey) === "light" ? "light" : "dark";
        } catch (err) {
            return "dark";
        }
    }

    function writeTheme(theme) {
        try {
            window.localStorage.setItem(storageKey, theme);
        } catch (err) {
            // Storage can be disabled; the toggle still works for this page.
        }
    }

    function applyTheme(theme) {
        var value = theme === "light" ? "light" : "dark";
        if (root.dataset) {
            root.dataset.theme = value;
        } else {
            root.setAttribute("data-theme", value);
        }
    }

    function currentTheme() {
        return root.getAttribute("data-theme") === "light" ? "light" : "dark";
    }

    function syncToggle() {
        var toggle = document.getElementById("theme-toggle");
        if (!toggle) {
            return;
        }
        var label = currentTheme() === "light" ? "Switch to dark theme" : "Switch to light theme";
        toggle.setAttribute("aria-label", label);
        toggle.setAttribute("title", label);
    }

    applyTheme(readTheme());

    function init() {
        syncToggle();
        var toggle = document.getElementById("theme-toggle");
        if (!toggle) {
            return;
        }
        toggle.addEventListener("click", function () {
            var next = currentTheme() === "light" ? "dark" : "light";
            applyTheme(next);
            writeTheme(next);
            syncToggle();
        });
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", init);
    } else {
        init();
    }
}());
