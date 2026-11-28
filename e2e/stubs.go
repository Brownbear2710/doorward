//go:build e2e

// Package e2e holds the browser end-to-end suite for doorward. It lives in its
// own module so the root module stays dependency-free, and every file is
// behind the "e2e" build tag so a plain "go test ./..." never compiles it.
package e2e

import (
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// webSocketGUID is the magic value from RFC 6455 section 1.3.
const webSocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// stub is a tiny stand-in backend. It records every request path and every
// upgraded WebSocket path so tests can prove doorward forwards the prefix
// unchanged instead of stripping or rewriting it.
type stub struct {
	srv *httptest.Server

	mu       sync.Mutex
	paths    []string
	upgrades []string
}

func newStub(handler func(s *stub, w http.ResponseWriter, r *http.Request)) *stub {
	s := &stub{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.record(r.URL.Path)
		handler(s, w, r)
	}))
	return s
}

func (s *stub) URL() string { return s.srv.URL }

func (s *stub) Close() { s.srv.Close() }

func (s *stub) record(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths = append(s.paths, path)
}

func (s *stub) recordUpgrade(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upgrades = append(s.upgrades, path)
}

// PathSeen reports whether the stub received a request for exactly path.
func (s *stub) PathSeen(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, got := range s.paths {
		if got == path {
			return true
		}
	}
	return false
}

// UpgradeSeen reports whether the stub completed a WebSocket handshake for
// exactly path.
func (s *stub) UpgradeSeen(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, got := range s.upgrades {
		if got == path {
			return true
		}
	}
	return false
}

// Paths returns a copy of every recorded request path.
func (s *stub) Paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

// newFileBrowserStub mimics File Browser served under baseURL "/filebrowser".
func newFileBrowserStub() *stub {
	return newStub(func(s *stub, w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/filebrowser":
			http.Redirect(w, r, "/filebrowser/", http.StatusMovedPermanently)
		case "/filebrowser/":
			writeContent(w, "text/html; charset=utf-8",
				`<!doctype html><html><head><title>File Browser</title></head>`+
					`<body><div id="app">STUB-FILEBROWSER</div></body></html>`)
		case "/filebrowser/public/static/app.js":
			writeContent(w, "text/javascript; charset=utf-8", "window.__fbLoaded = true;")
		case "/filebrowser/health":
			writeContent(w, "application/json", `{"status":"ok"}`)
		default:
			http.NotFound(w, r)
		}
	})
}

// newASCIIStub mimics Vite served under base "/ascii/" and answers the HMR
// WebSocket handshake on /ascii/ at the raw net.Conn level.
func newASCIIStub() *stub {
	return newStub(func(s *stub, w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			serveWebSocket(s, w, r)
			return
		}
		switch r.URL.Path {
		case "/ascii/":
			writeContent(w, "text/html; charset=utf-8",
				`<!doctype html><html><head><title>ASCII Studio</title></head><body>`+
					`<div id="root">STUB-ASCII</div>`+
					`<script src="/ascii/assets/app.js"></script>`+
					`</body></html>`)
		case "/ascii/assets/app.js":
			writeContent(w, "text/javascript; charset=utf-8", "window.__asciiLoaded = true;")
		default:
			http.NotFound(w, r)
		}
	})
}

// serveWebSocket performs the RFC 6455 server handshake by hand, then holds
// the connection open until the client closes it (or ten seconds pass).
func serveWebSocket(s *stub, w http.ResponseWriter, r *http.Request) {
	conn, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()

	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		_, _ = io.WriteString(rw, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n")
		_ = rw.Flush()
		return
	}

	sum := sha1.Sum([]byte(key + webSocketGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	_, err = fmt.Fprintf(rw,
		"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
			"Sec-WebSocket-Accept: %s\r\n\r\n", accept)
	if err != nil {
		return
	}
	if err := rw.Flush(); err != nil {
		return
	}
	s.recordUpgrade(r.URL.Path)

	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.Copy(io.Discard, conn)
}

func writeContent(w http.ResponseWriter, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	_, _ = io.WriteString(w, body)
}
