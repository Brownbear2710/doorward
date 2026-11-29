// Package proxy provides the prefix-preserving reverse proxy used for the
// dashboard's proxied services. The request path is forwarded unchanged and
// the Host header is rewritten to the target; a dead backend becomes a 502.
package proxy

import (
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// New forwards requests to target unchanged, including the path prefix.
// The target is already validated; runtime upstream failures still become 502.
func New(target *url.URL) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		// Equivalent of http-proxy-middleware's changeOrigin.
		r.Host = target.Host
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("proxy %s %s: %v", r.Method, r.URL.RequestURI(), err)
		badGateway(w, r)
	}

	return proxy
}

func badGateway(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_, _ = io.WriteString(w, "bad gateway")
}
