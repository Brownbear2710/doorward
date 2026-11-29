// Package config owns the runtime settings of the portal. The environment is
// read exactly once at startup, so this package also owns the built-in
// defaults and the validation of the upstream URLs.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/Brownbear2710/doorward/internal/services"
)

const (
	defaultPort           = "8080"
	defaultFileBrowserURL = "http://127.0.0.1:2711"
	defaultASCIIURL       = "http://127.0.0.1:2710"
)

// Config holds everything the mux needs; Load fills it from the environment.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port string
	// FileBrowserURL is the upstream the /filebrowser prefix is proxied to.
	FileBrowserURL string
	// ASCIIURL is the upstream the /ascii prefix is proxied to.
	ASCIIURL string
	// ServicesPath is where services.json lives. Empty means the store should
	// resolve it next to the executable.
	ServicesPath string
}

// Load reads the environment once, applying the built-in defaults for unset
// keys, and resolves the services file location.
func Load() Config {
	return Config{
		Port:           envOr("PORT", defaultPort),
		FileBrowserURL: envOr("FILEBROWSER_URL", defaultFileBrowserURL),
		ASCIIURL:       envOr("ASCII_URL", defaultASCIIURL),
		ServicesPath:   services.DefaultPath(),
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// ProxyTargets applies the built-in defaults and parses both upstream URLs.
// Failing here (at startup) is much clearer than a 502 on every request.
func (cfg Config) ProxyTargets() (fileBrowser, ascii *url.URL, err error) {
	fileBrowser, err = parseTarget("FILEBROWSER_URL", cfg.FileBrowserURL, defaultFileBrowserURL)
	if err != nil {
		return nil, nil, err
	}
	ascii, err = parseTarget("ASCII_URL", cfg.ASCIIURL, defaultASCIIURL)
	if err != nil {
		return nil, nil, err
	}
	return fileBrowser, ascii, nil
}

// parseTarget parses one upstream URL, falling back to the built-in default
// when the environment value is blank. The error names the environment
// variable so a bad deploy is obvious from the startup log.
func parseTarget(name, raw, fallback string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		raw = fallback
	}

	target, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("%s: unsupported scheme %q in %q", name, target.Scheme, raw)
	}
	if target.Host == "" {
		return nil, fmt.Errorf("%s: missing host in %q", name, raw)
	}
	return target, nil
}
