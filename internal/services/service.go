// Package services owns the dashboard service list: the tile shape the JSON
// API encodes, the validation the dashboard relies on, and the persistence of
// services.json. It deliberately knows nothing about HTTP so the server
// package can stay a thin transport layer over this model.
package services

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// maxCoverLength caps the stored cover data URL so services.json stays small.
const maxCoverLength = 300 * 1024

// Service is one dashboard tile; the JSON tags match an optional services.json.
// Proxy and Target are an optional pair that routes a path prefix to a backend.
type Service struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Icon string `json:"icon"`
	// Description is an optional one-line subtitle shown on the tile.
	Description string `json:"description,omitempty"`
	// Accent is an optional "#rrggbb" tile tint; empty means the dashboard
	// default white #ffffff.
	Accent string `json:"accent,omitempty"`
	// Category is an optional free-form grouping label; empty means
	// uncategorised.
	Category string `json:"category,omitempty"`
	// Favorite marks a tile the user pinned as a favourite.
	Favorite bool `json:"favorite,omitempty"`
	// Cover is an optional base64 image data URL shown as the tile cover; empty
	// means no cover.
	Cover string `json:"cover,omitempty"`
	// StartCommand is an optional shell command run from the tile to start its
	// service; empty means the tile has no start action.
	StartCommand string `json:"startCommand,omitempty"`
	// StopCommand is an optional shell command run from the tile to stop its
	// service; empty means the tile has no stop action.
	StopCommand string `json:"stopCommand,omitempty"`
	// WorkDir is the optional absolute working directory for the start and stop
	// commands; empty means the runner's default directory.
	WorkDir string `json:"workDir,omitempty"`
	Proxy   string `json:"proxy,omitempty"`
	Target  string `json:"target,omitempty"`
	// Redirect 301s the bare proxy prefix to prefix + "/" instead of proxying it,
	// for backends like Vite that only serve the subtree under a trailing slash.
	Redirect bool `json:"redirect,omitempty"`
}

// LoadFile parses one services.json. An empty list is valid. Read errors are
// returned unwrapped so callers can test errors.Is(err, fs.ErrNotExist) and
// treat a missing file as an empty list rather than a failure.
func LoadFile(path string) ([]Service, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var services []Service
	if err := json.Unmarshal(data, &services); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if services == nil {
		return nil, fmt.Errorf("%s is not a service list", path)
	}
	if err := Validate(services); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return services, nil
}

// Validate rejects a list the dashboard cannot safely serve. The payload is
// cosmetic, but a bad proxy prefix would shadow routes or loop.
func Validate(services []Service) error {
	seen := make(map[string]int, len(services))
	for i, service := range services {
		n := i + 1
		if strings.TrimSpace(service.Name) == "" ||
			strings.TrimSpace(service.URL) == "" ||
			strings.TrimSpace(service.Icon) == "" {
			return fmt.Errorf("service %d is missing name, url or icon", n)
		}
		if service.Accent != "" && !validAccent(service.Accent) {
			return fmt.Errorf("service %d: accent must be a #rrggbb colour", n)
		}
		if service.Category != "" &&
			(service.Category != strings.TrimSpace(service.Category) || utf8.RuneCountInString(service.Category) > 40) {
			return fmt.Errorf("service %d: category must be 1-40 characters without surrounding whitespace", n)
		}
		if service.Description != "" &&
			(service.Description != strings.TrimSpace(service.Description) || utf8.RuneCountInString(service.Description) > 120) {
			return fmt.Errorf("service %d: description must be 1-120 characters without surrounding whitespace", n)
		}
		if service.Cover != "" && !validCover(service.Cover) {
			return fmt.Errorf("service %d: cover must be a base64 png, jpeg, webp or gif data URL up to 300 KiB", n)
		}
		if service.StartCommand != "" &&
			(service.StartCommand != strings.TrimSpace(service.StartCommand) || utf8.RuneCountInString(service.StartCommand) > 500) {
			return fmt.Errorf("service %d: startCommand must be 1-500 characters without surrounding whitespace", n)
		}
		if service.StopCommand != "" &&
			(service.StopCommand != strings.TrimSpace(service.StopCommand) || utf8.RuneCountInString(service.StopCommand) > 500) {
			return fmt.Errorf("service %d: stopCommand must be 1-500 characters without surrounding whitespace", n)
		}
		if service.WorkDir != "" &&
			(service.WorkDir != strings.TrimSpace(service.WorkDir) || !filepath.IsAbs(service.WorkDir)) {
			return fmt.Errorf("service %d: workDir must be an absolute path without surrounding whitespace", n)
		}
		// Check this before the empty-pair skip: a redirect with no proxy would
		// otherwise be accepted and then silently do nothing.
		if service.Redirect && service.Proxy == "" {
			return fmt.Errorf("service %d: redirect requires proxy", n)
		}
		if service.Proxy == "" && service.Target == "" {
			continue
		}
		if service.Proxy == "" {
			return fmt.Errorf("service %d: target requires proxy", n)
		}
		if service.Target == "" {
			return fmt.Errorf("service %d: proxy requires target", n)
		}
		if err := validateProxy(service.Proxy); err != nil {
			return fmt.Errorf("service %d: proxy %w", n, err)
		}
		if err := validateTarget(service.Target); err != nil {
			return fmt.Errorf("service %d: %w", n, err)
		}
		if previous, ok := seen[service.Proxy]; ok {
			return fmt.Errorf("service %d: duplicate proxy %s (also service %d)", n, service.Proxy, previous)
		}
		seen[service.Proxy] = n
	}
	return nil
}

// validAccent reports whether accent is "#" followed by six hex digits,
// case-insensitively. It never normalises the stored value, so the dashboard
// sees exactly what the JSON contained.
func validAccent(accent string) bool {
	if len(accent) != 7 || accent[0] != '#' {
		return false
	}
	for i := 1; i < len(accent); i++ {
		c := accent[i]
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// validCover accepts a canonical base64 data URL for a png, jpeg, webp or gif
// image within maxCoverLength, without whitespace in the payload. It never
// normalises the stored value.
func validCover(cover string) bool {
	if len(cover) > maxCoverLength {
		return false
	}
	rest, ok := strings.CutPrefix(cover, "data:image/")
	if !ok {
		return false
	}
	mime, payload, ok := strings.Cut(rest, ";base64,")
	if !ok {
		return false
	}
	switch mime {
	case "png", "jpeg", "webp", "gif":
	default:
		return false
	}
	if payload == "" || strings.ContainsAny(payload, " \t\r\n") {
		return false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(payload)
	if err != nil || len(decoded) == 0 {
		return false
	}
	return base64.StdEncoding.EncodeToString(decoded) == payload
}

// validateProxy checks the prefix rules; the messages are appended to
// "service N: proxy ..." so they stay short and name the offending value.
func validateProxy(proxy string) error {
	if !strings.HasPrefix(proxy, "/") {
		return errors.New("must start with /")
	}
	if strings.HasSuffix(proxy, "/") {
		return errors.New("must not end with /")
	}
	if strings.Contains(proxy, "//") {
		return errors.New("must not contain //")
	}
	if strings.ContainsAny(proxy, " \t\r\n") {
		return errors.New("must not contain whitespace")
	}
	if strings.ContainsAny(proxy, "?#") {
		return errors.New(`must not contain "?" or "#"`)
	}

	segments := strings.Split(proxy[1:], "/")
	for _, segment := range segments {
		if !validProxySegment(segment) {
			return fmt.Errorf("segment %q is not allowed", segment)
		}
	}
	if isReservedProxyRoot(segments[0]) {
		return fmt.Errorf("segment %q is reserved", segments[0])
	}
	return nil
}

// validProxySegment keeps the character set URL-safe without a regexp.
func validProxySegment(segment string) bool {
	if segment == "" || segment == "." || segment == ".." {
		return false
	}
	for i := 0; i < len(segment); i++ {
		c := segment[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '_' || c == '~' || c == '-':
		default:
			return false
		}
	}
	return true
}

// isReservedProxyRoot lists the prefixes the mux already owns, so a proxy
// there would shadow the dashboard or its assets. Backend prefixes such as
// /filebrowser or /ascii are ordinary data-driven proxies now.
func isReservedProxyRoot(segment string) bool {
	switch segment {
	case "api", "css", "js":
		return true
	}
	return false
}

// validateTarget accepts an http(s) origin only: a path, query or fragment
// would be silently dropped when the proxy joins the incoming path.
func validateTarget(raw string) error {
	target, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("target: %w", err)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("target: unsupported scheme %q", target.Scheme)
	}
	if target.Host == "" {
		return errors.New("target: missing host")
	}
	if target.User != nil {
		return errors.New("target: userinfo is not allowed")
	}
	if target.Path != "" && target.Path != "/" {
		return fmt.Errorf("target: unexpected path %q", target.Path)
	}
	if target.RawQuery != "" || target.ForceQuery {
		return errors.New("target: query is not allowed")
	}
	if target.Fragment != "" || target.RawFragment != "" {
		return errors.New("target: fragment is not allowed")
	}
	return nil
}
