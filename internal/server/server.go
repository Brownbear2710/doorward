// Package server exposes the dashboard over HTTP: the live service list, the
// data-driven proxies and the embedded assets. It is the only package that
// knows about routing, so config and services stay transport-agnostic.
package server

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sync"

	"github.com/Brownbear2710/doorward/internal/config"
	"github.com/Brownbear2710/doorward/internal/health"
	"github.com/Brownbear2710/doorward/internal/proxy"
	"github.com/Brownbear2710/doorward/internal/services"
	"github.com/Brownbear2710/doorward/internal/web"
)

// Server is the live handler. The dashboard and static assets never change,
// but the service list can be replaced at runtime, so the mux that routes
// service prefixes lives behind a mutex and is swapped as a whole.
type Server struct {
	store        *services.Store
	healthClient *http.Client

	applyMu sync.Mutex
	mu      sync.RWMutex
	handler http.Handler
}

// New loads the service list and builds the mux from it; stored targets are
// validated by the store before they reach build.
func New(cfg config.Config) (*Server, error) {
	s := &Server{
		store:        services.NewStore(cfg.ServicesPath),
		healthClient: health.NewClient(health.DefaultTimeout),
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
	mux.Handle("GET /css/", web.Static())
	mux.Handle("GET /js/", web.Static())
	mux.HandleFunc("GET /api/services", s.getServices)
	mux.HandleFunc("PUT /api/services", s.putServices)
	mux.HandleFunc("POST /api/services/action", s.runServiceAction)
	mux.HandleFunc("GET /api/health", s.getHealth)

	// services.Validate only accepts unique, literal, non-reserved prefixes, so
	// every pattern below is a valid, non-conflicting ServeMux pattern and
	// registration cannot panic. A target that still fails to parse is
	// reported instead of being handed to proxy.New.
	//
	// The prefix is forwarded unchanged; wrapping p in StripPrefix would break
	// backends that keep their own base path, like File Browser and Vite.
	for _, service := range list {
		if service.Proxy == "" {
			continue
		}
		target, err := url.Parse(service.Target)
		if err != nil {
			return nil, fmt.Errorf("service %q: parse target: %w", service.Name, err)
		}
		p := proxy.New(target)
		if service.Redirect {
			// Only the bare prefix redirects: Vite is built for "/ascii/" and
			// cannot serve the no-slash form, while the subtree still proxies.
			mux.HandleFunc("GET "+service.Proxy, redirectPrefix(service.Proxy))
			mux.Handle(service.Proxy+"/", p)
			continue
		}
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

// redirectPrefix sends the bare prefix to the subtree form, keeping the query.
// It is built per service because each proxy prefix needs its own target path.
func redirectPrefix(prefix string) http.HandlerFunc {
	target := prefix + "/"
	return func(w http.ResponseWriter, r *http.Request) {
		location := target
		if r.URL.RawQuery != "" {
			location += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, location, http.StatusMovedPermanently)
	}
}
