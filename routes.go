package main

import (
	"bytes"
	"log"
	"net/http"
)

// newMux wires the dashboard, both proxies and the embedded assets. It returns
// an error when a proxy target is unusable so startup can fail fast.
func newMux(cfg Config) (http.Handler, error) {
	fileBrowserTarget, asciiTarget, err := cfg.proxyTargets()
	if err != nil {
		return nil, err
	}

	services := cfg.Services
	if services == nil {
		services = defaultServices()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", dashboard(services))

	// File Browser uses both the bare path and the subtree; Express's
	// app.use('/filebrowser') proxied both, so keep that behaviour.
	fileBrowser := newProxy(fileBrowserTarget)
	mux.Handle("/filebrowser", fileBrowser)
	mux.Handle("/filebrowser/", fileBrowser)

	// Vite is built with base "/ascii/", so the prefix must reach it unchanged.
	// A subtree pattern does that; wrapping the proxy in StripPrefix would not.
	mux.Handle("/ascii/", newProxy(asciiTarget))
	mux.HandleFunc("GET /ascii", redirectASCII)

	mux.Handle("GET /css/", staticHandler())
	mux.Handle("GET /js/", staticHandler())

	return mux, nil
}

func dashboard(services []Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var page bytes.Buffer
		if err := indexTemplate.Execute(&page, struct{ Services []Service }{services}); err != nil {
			log.Printf("render dashboard: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = page.WriteTo(w)
	}
}

// redirectASCII sends the bare prefix to the Vite base, keeping the query.
func redirectASCII(w http.ResponseWriter, r *http.Request) {
	location := "/ascii/"
	if r.URL.RawQuery != "" {
		location += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, location, http.StatusMovedPermanently)
}
