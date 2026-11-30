// Package health probes dashboard services so the portal can report whether a
// tile's backend is reachable. It is advisory only: routes and proxies never
// depend on a probe result, and a probe cannot change a stored service.
package health

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/Brownbear2710/doorward/internal/services"
)

// The status strings are the stable JSON contract of GET /api/health.
const (
	Up      = "up"
	Down    = "down"
	Unknown = "unknown"
)

// DefaultTimeout bounds one probe so a stalled backend cannot hold an API
// request open for longer than a dashboard refresh would wait.
const DefaultTimeout = 2 * time.Second

// maxConcurrent bounds probes in flight so a long list cannot exhaust sockets
// on a small host.
const maxConcurrent = 8

// maxDrain bounds how much of a probe body is read so the connection can be
// reused without downloading a backend's whole response.
const maxDrain = 4 << 10

// Status is one probe result. It mirrors the tile identity but deliberately
// omits Target: the health API must not reveal more than /api/services does.
type Status struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Proxy  string `json:"proxy,omitempty"`
	Status string `json:"status"`
}

// NewClient returns a probe client that bypasses environment HTTP proxies:
// health checks belong to the portal's services, not to whatever proxy the
// shell that launched doorward happened to set. A redirect is not followed
// because the redirect response itself proves the server answered, and
// following it could probe an unrelated host or loop.
func NewClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Probe checks one service. A proxied service is probed at its target because
// that is the origin the proxy actually talks to; the tile URL is only the
// browser-facing path. Any other service needs an absolute http(s) URL,
// otherwise there is nothing reachable to probe and the result is unknown.
func Probe(ctx context.Context, client *http.Client, service services.Service) Status {
	result := Status{Name: service.Name, URL: service.URL, Proxy: service.Proxy}

	probeURL, ok := probeURL(service)
	if !ok {
		result.Status = Unknown
		return result
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		result.Status = Down
		return result
	}
	req.Header.Set("User-Agent", "doorward-health")

	resp, err := client.Do(req)
	if err != nil {
		result.Status = Down
		return result
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrain))
	_ = resp.Body.Close()

	// Any answer below 500, including a 404 or a redirect, proves the server
	// is up; only a server-side failure means the backend is unhealthy.
	if resp.StatusCode >= 500 {
		result.Status = Down
		return result
	}
	result.Status = Up
	return result
}

// Check probes every service concurrently and returns the results in list
// order so the API response lines up with GET /api/services. The slice is
// always non-nil, which keeps the JSON encoding [] for an empty portal.
func Check(ctx context.Context, client *http.Client, list []services.Service) []Status {
	results := make([]Status, len(list))
	sem := make(chan struct{}, maxConcurrent)

	var wg sync.WaitGroup
	for i, service := range list {
		wg.Add(1)
		go func(i int, service services.Service) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = Probe(ctx, client, service)
		}(i, service)
	}
	wg.Wait()
	return results
}

// probeURL picks what to request. A proxy target wins because that is the
// server side of the route; a plain tile is only probeable if its URL is a
// real absolute http(s) URL rather than a path into the portal itself.
func probeURL(service services.Service) (string, bool) {
	if service.Proxy != "" && service.Target != "" {
		return service.Target, true
	}

	parsed, err := url.Parse(service.URL)
	if err != nil {
		return "", false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	if parsed.Host == "" {
		return "", false
	}
	return service.URL, true
}
