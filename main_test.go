package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustMux(t *testing.T, cfg Config) http.Handler {
	t.Helper()
	handler, err := newMux(cfg)
	if err != nil {
		t.Fatalf("newMux: %v", err)
	}
	return handler
}

func serve(t *testing.T, handler http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestDashboard(t *testing.T) {
	recorder := serve(t, mustMux(t, Config{}), http.MethodGet, "/")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("GET / Content-Type = %q, want text/html", got)
	}

	body := recorder.Body.String()
	for _, want := range []string{
		"Dashboard :: Home",
		"Home Network Dashboard",
		"data:image/svg+xml",
		`href="http://10.28.95.1"`,
		`href="/filebrowser"`,
		`href="/ascii/"`,
		"fa-solid fa-wifi",
		"fa-solid fa-folder",
		"fa-solid fa-font",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard body is missing %q", want)
		}
	}
}

func TestASCIIBarePathRedirect(t *testing.T) {
	recorder := serve(t, mustMux(t, Config{}), http.MethodGet, "/ascii?x=1")

	if recorder.Code != http.StatusMovedPermanently {
		t.Fatalf("GET /ascii?x=1 status = %d, want %d", recorder.Code, http.StatusMovedPermanently)
	}
	if got, want := recorder.Header().Get("Location"), "/ascii/?x=1"; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}
}

func TestASCIIProxyPreservesPathAndHost(t *testing.T) {
	var gotPath, gotHost string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHost = r.Host
		_, _ = io.WriteString(w, "ascii backend")
	}))
	defer backend.Close()

	recorder := serve(t, mustMux(t, Config{ASCIIURL: backend.URL}), http.MethodGet, "/ascii/src/main.tsx")

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if want := "/ascii/src/main.tsx"; gotPath != want {
		t.Errorf("backend path = %q, want %q", gotPath, want)
	}
	if want := strings.TrimPrefix(backend.URL, "http://"); gotHost != want {
		t.Errorf("backend Host = %q, want %q", gotHost, want)
	}
	if got := recorder.Body.String(); got != "ascii backend" {
		t.Errorf("body = %q, want %q", got, "ascii backend")
	}
}

func TestFileBrowserProxyPreservesPath(t *testing.T) {
	var gotPath string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	recorder := serve(t, mustMux(t, Config{FileBrowserURL: backend.URL}), http.MethodGet, "/filebrowser/public/x.js")

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if want := "/filebrowser/public/x.js"; gotPath != want {
		t.Errorf("backend path = %q, want %q", gotPath, want)
	}
}

func TestFileBrowserBarePathIsProxied(t *testing.T) {
	var gotPath string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	recorder := serve(t, mustMux(t, Config{FileBrowserURL: backend.URL}), http.MethodGet, "/filebrowser")

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if want := "/filebrowser"; gotPath != want {
		t.Errorf("backend path = %q, want %q", gotPath, want)
	}
}

func TestElectricityIsNotFound(t *testing.T) {
	recorder := serve(t, mustMux(t, Config{}), http.MethodGet, "/electricity")

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("GET /electricity status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func TestStaticCSS(t *testing.T) {
	recorder := serve(t, mustMux(t, Config{}), http.MethodGet, "/css/style.css")

	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /css/style.css status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
		t.Errorf("Content-Type = %q, want text/css", got)
	}
	if body := recorder.Body.String(); !strings.Contains(body, "background-color: #121212") {
		t.Errorf("style.css body does not look like the dashboard stylesheet")
	}
}

func TestStaticDirectoryIsNotFound(t *testing.T) {
	recorder := serve(t, mustMux(t, Config{}), http.MethodGet, "/css/")

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("GET /css/ status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func TestStaticPathTraversalIsRejected(t *testing.T) {
	handler := mustMux(t, Config{})

	for _, target := range []string{"/css/../index.html", "/js/../../go.mod"} {
		recorder := serve(t, handler, http.MethodGet, target)
		if recorder.Code == http.StatusOK {
			t.Errorf("GET %s status = 200, want a redirect or 404", target)
		}
		body := recorder.Body.String()
		for _, leaked := range []string{"Dashboard :: Home", "module github.com"} {
			if strings.Contains(body, leaked) {
				t.Errorf("GET %s leaked %q", target, leaked)
			}
		}
	}
}

func TestNewMuxRejectsInvalidProxyURLs(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantEnv string
	}{
		{"file browser not a URL", Config{FileBrowserURL: "127.0.0.1:2711"}, "FILEBROWSER_URL"},
		{"file browser unparsable", Config{FileBrowserURL: "http://%zz"}, "FILEBROWSER_URL"},
		{"ascii unsupported scheme", Config{ASCIIURL: "ftp://127.0.0.1:2710"}, "ASCII_URL"},
		{"ascii missing host", Config{ASCIIURL: "http://"}, "ASCII_URL"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := newMux(test.cfg)
			if err == nil {
				t.Fatal("newMux accepted an invalid proxy target")
			}
			if !strings.Contains(err.Error(), test.wantEnv) {
				t.Errorf("error %q does not name %s", err, test.wantEnv)
			}
		})
	}
}

func TestLoadServicesFrom(t *testing.T) {
	dir := t.TempDir()
	write := func(t *testing.T, name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return path
	}

	t.Run("valid overrides defaults", func(t *testing.T) {
		path := write(t, "valid.json", `[
			{"name": "Router", "url": "http://10.0.0.1", "icon": "fa-solid fa-wifi"},
			{"name": "Docs", "url": "https://example.test/docs", "icon": "fa-solid fa-book"}
		]`)

		services, err := loadServicesFrom(path)
		if err != nil {
			t.Fatalf("loadServicesFrom: %v", err)
		}
		if len(services) != 2 {
			t.Fatalf("len(services) = %d, want 2", len(services))
		}
		if want := (Service{Name: "Router", URL: "http://10.0.0.1", Icon: "fa-solid fa-wifi"}); services[0] != want {
			t.Errorf("services[0] = %+v, want %+v", services[0], want)
		}
	})

	t.Run("empty list accepted", func(t *testing.T) {
		services, err := loadServicesFrom(write(t, "empty.json", "[]"))
		if err != nil {
			t.Fatalf("loadServicesFrom: %v", err)
		}
		if len(services) != 0 {
			t.Errorf("len(services) = %d, want 0", len(services))
		}
	})

	t.Run("invalid contents", func(t *testing.T) {
		for name, content := range map[string]string{
			"malformed json":     `{"name":`,
			"null is not a list": `null`,
			"incomplete service": `[{"name": "Router"}]`,
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := loadServicesFrom(write(t, "bad.json", content)); err == nil {
					t.Fatal("loadServicesFrom accepted invalid contents")
				}
			})
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := loadServicesFrom(filepath.Join(dir, "absent.json"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist", err)
		}
	})
}

func TestWebSocketUpgradePassesThroughLogger(t *testing.T) {
	release := make(chan struct{})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("backend hijack: %v", err)
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\n" +
			"Upgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		<-release
	}))
	defer backend.Close()
	defer close(release)

	proxyServer := httptest.NewServer(withLogging(mustMux(t, Config{ASCIIURL: backend.URL})))
	defer proxyServer.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(proxyServer.URL, "http://"))
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	_, _ = fmt.Fprintf(conn, "GET /ascii/ws HTTP/1.1\r\nHost: example.com\r\n"+
		"Connection: Upgrade\r\nUpgrade: websocket\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")

	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read upgrade response: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusSwitchingProtocols)
	}
}
