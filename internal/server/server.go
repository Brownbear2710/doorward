// Package server exposes the dashboard over HTTP: the live service list, the
// built-in proxies and the embedded assets. It is the only package that knows
// about routing, so config and services stay transport-agnostic.
package server

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sync"

	"github.com/Brownbear2710/doorward/internal/config"
	"github.com/Brownbear2710/doorward/internal/proxy"
	"github.com/Brownbear2710/doorward/internal/services"
	"github.com/Brownbear2710/doorward/internal/web"
)

// Server is the live handler. The dashboard and the built-in proxies never
// change, but the service list can be replaced at runtime, so the mux that
// routes service prefixes lives behind a mutex and is swapped as a whole.
type Server struct {
	store       *services.Store
	fileBrowser http.Handler
	ascii       http.Handler

	applyMu sync.Mutex
	mu      sync.RWMutex
	handler http.Handler
}

// New wires the dashboard, both proxies and the embedded assets. It returns an
// error when a proxy target is unusable so startup can fail fast.
func New(cfg config.Config) (*Server, error) {
	fileBrowserTarget, asciiTarget, err := cfg.ProxyTargets()
	if err != nil {
		return nil, err
	}

	s := &Server{
		store:       services.NewStore(cfg.ServicesPath),
		fileBrowser: proxy.New(fileBrowserTarget),
		ascii:       proxy.New(asciiTarget),
	}
	handler, err := s.build(s.store.List())
	if err != nil {
		return nil, err
	}
	s.handler = handler
	return s, nil
}

// ServeHTTP copies the current mux before serving so a concurrent apply can
// swap the pointer without racing a request that is already in flight.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	handler := s.handler
	s.mu.RUnlock()
	handler.ServeHTTP(w, r)
}

// build returns a fresh mux for services. It runs before the store is updated,
// so a bad target leaves both the previous routes and list in place.
func (s *Server) build(list []services.Service) (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.dashboard)

	// File Browser uses both the bare path and the subtree; Express's
	// app.use('/filebrowser') proxied both, so keep that behaviour.
	mux.Handle("/filebrowser", s.fileBrowser)
	mux.Handle("/filebrowser/", s.fileBrowser)

	// Vite is built with base "/ascii/", so the prefix must reach it unchanged.
	// A subtree pattern does that; wrapping the proxy in StripPrefix would not.
	mux.Handle("/ascii/", s.ascii)
	mux.HandleFunc("GET /ascii", redirectASCII)

	mux.Handle("GET /css/", web.Static())
	mux.Handle("GET /js/", web.Static())
	mux.HandleFunc("GET /api/services", s.getServices)
	mux.HandleFunc("PUT /api/services", s.putServices)

	// services.Validate only accepts unique, literal, non-reserved prefixes, so
	// every pattern below is a valid, non-conflicting ServeMux pattern and
	// registration cannot panic. A target that still fails to parse is
	// reported instead of being handed to proxy.New.
	for _, service := range list {
		if service.Proxy == "" {
			continue
		}
		target, err := url.Parse(service.Target)
		if err != nil {
			return nil, fmt.Errorf("service %q: parse target: %w", service.Name, err)
		}
		p := proxy.New(target)
		mux.Handle(service.Proxy, p)
		mux.Handle(service.Proxy+"/", p)
	}

	return mux, nil
}

// apply builds the new mux first, then persists, then swaps. If either step
// fails the old handler and the old list both stay live. Serializing apply
// keeps the store and the handler on the same list when PUTs overlap.
func (s *Server) apply(list []services.Service) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	handler, err := s.build(list)
	if err != nil {
		return err
	}
	if err := s.store.Replace(list); err != nil {
		return err
	}
	s.mu.Lock()
	s.handler = handler
	s.mu.Unlock()
	return nil
}

// dashboard reads the store per request so an apply shows up immediately.
func (s *Server) dashboard(w http.ResponseWriter, _ *http.Request) {
	var page bytes.Buffer
	if err := web.Index.Execute(&page, struct{ Services []services.Service }{s.store.List()}); err != nil {
		log.Printf("render dashboard: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = page.WriteTo(w)
}

// redirectASCII sends the bare prefix to the Vite base, keeping the query.
func redirectASCII(w http.ResponseWriter, r *http.Request) {
	location := "/ascii/"
	if r.URL.RawQuery != "" {
		location += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, location, http.StatusMovedPermanently)
}
