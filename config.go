package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

const (
	defaultPort           = "8080"
	defaultFileBrowserURL = "http://127.0.0.1:2711"
	defaultASCIIURL       = "http://127.0.0.1:2710"
)

// Config holds everything the mux needs; main fills it from the environment.
type Config struct {
	Port           string
	FileBrowserURL string
	ASCIIURL       string
	Services       []Service
}

func loadConfig() Config {
	return Config{
		Port:           envOr("PORT", defaultPort),
		FileBrowserURL: envOr("FILEBROWSER_URL", defaultFileBrowserURL),
		ASCIIURL:       envOr("ASCII_URL", defaultASCIIURL),
		Services:       loadServices(),
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// proxyTargets applies the built-in defaults and parses both upstream URLs.
// Failing here (at startup) is much clearer than a 502 on every request.
func (cfg Config) proxyTargets() (fileBrowser, ascii *url.URL, err error) {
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
