package health

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Brownbear2710/doorward/internal/services"
)

// newStub starts a backend that answers every request with code and closes it
// when the test ends.
func newStub(t *testing.T, code int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestProbeReachableIsUp(t *testing.T) {
	// A 404 still means the server answered, so only 5xx is unhealthy.
	for _, code := range []int{http.StatusOK, http.StatusNotFound} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			backend := newStub(t, code)
			service := services.Service{Name: "Docs", URL: backend.URL, Icon: "fa-solid fa-book"}

			got := Probe(context.Background(), NewClient(DefaultTimeout), service)

			if got.Status != Up {
				t.Fatalf("Status = %q, want %q", got.Status, Up)
			}
			if got.Name != service.Name || got.URL != service.URL || got.Proxy != "" {
				t.Errorf("result = %+v, want identity copied from %+v", got, service)
			}
		})
	}
}

func TestProbeServerErrorIsDown(t *testing.T) {
	backend := newStub(t, http.StatusServiceUnavailable)
	service := services.Service{Name: "API", URL: backend.URL, Icon: "i"}

	got := Probe(context.Background(), NewClient(DefaultTimeout), service)

	if got.Status != Down {
		t.Fatalf("Status = %q, want %q", got.Status, Down)
	}
}

func TestProbeClosedBackendIsDown(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := backend.URL
	backend.Close()

	got := Probe(context.Background(), NewClient(DefaultTimeout), services.Service{Name: "Gone", URL: closedURL, Icon: "i"})

	if got.Status != Down {
		t.Fatalf("Status = %q, want %q", got.Status, Down)
	}
}

func TestProbeRelativeTileIsUnknown(t *testing.T) {
	// A relative tile points back into the portal, so there is no independent
	// backend to probe.
	for name, service := range map[string]services.Service{
		"relative path": {Name: "Media", URL: "/media/", Icon: "i"},
		"non-http":      {Name: "Files", URL: "file:///srv/files", Icon: "i"},
		"missing host":  {Name: "Odd", URL: "http:///path", Icon: "i"},
	} {
		t.Run(name, func(t *testing.T) {
			got := Probe(context.Background(), NewClient(DefaultTimeout), service)
			if got.Status != Unknown {
				t.Fatalf("Status = %q, want %q", got.Status, Unknown)
			}
			if got.Name != service.Name || got.URL != service.URL {
				t.Errorf("result = %+v, want identity copied from %+v", got, service)
			}
		})
	}
}

func TestProbeProxyServiceUsesTarget(t *testing.T) {
	backend := newStub(t, http.StatusOK)
	service := services.Service{
		Name:   "ASCII Studio",
		URL:    "http://unreachable.invalid/ascii/",
		Icon:   "fa-solid fa-font",
		Proxy:  "/ascii",
		Target: backend.URL,
	}

	got := Probe(context.Background(), NewClient(DefaultTimeout), service)

	if got.Status != Up {
		t.Fatalf("Status = %q, want %q from the target", got.Status, Up)
	}
	if got.Proxy != service.Proxy || got.URL != service.URL {
		t.Errorf("result = %+v, want proxy and tile URL copied from %+v", got, service)
	}
}

func TestCheckPreservesOrder(t *testing.T) {
	up := newStub(t, http.StatusOK)
	down := newStub(t, http.StatusInternalServerError)
	list := []services.Service{
		{Name: "First", URL: up.URL, Icon: "i"},
		{Name: "Second", URL: "/relative/", Icon: "i"},
		{Name: "Third", URL: down.URL, Icon: "i"},
	}
	wantStatus := []string{Up, Unknown, Down}

	got := Check(context.Background(), NewClient(DefaultTimeout), list)

	if len(got) != len(list) {
		t.Fatalf("len(Check) = %d, want %d", len(got), len(list))
	}
	for i := range list {
		if got[i].Name != list[i].Name {
			t.Errorf("result[%d].Name = %q, want %q", i, got[i].Name, list[i].Name)
		}
		if got[i].Status != wantStatus[i] {
			t.Errorf("result[%d].Status = %q, want %q", i, got[i].Status, wantStatus[i])
		}
	}
}

func TestCheckEmptyListEncodesAsArray(t *testing.T) {
	for name, list := range map[string][]services.Service{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			got := Check(context.Background(), NewClient(DefaultTimeout), list)
			if got == nil {
				t.Fatal("Check returned nil, want a non-nil empty slice")
			}
			if len(got) != 0 {
				t.Fatalf("len(Check) = %d, want 0", len(got))
			}

			data, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(data) != "[]" {
				t.Errorf("JSON = %s, want []", data)
			}
		})
	}
}

func TestProbeShortTimeoutIsDown(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	// Deferred after Close, so this unblocks the handler first.
	defer close(release)

	client := NewClient(50 * time.Millisecond)

	start := time.Now()
	got := Probe(context.Background(), client, services.Service{Name: "Slow", URL: slow.URL, Icon: "i"})
	elapsed := time.Since(start)

	if got.Status != Down {
		t.Fatalf("Status = %q, want %q", got.Status, Down)
	}
	if elapsed >= DefaultTimeout {
		t.Fatalf("probe took %v, want less than the %v default timeout", elapsed, DefaultTimeout)
	}
}
