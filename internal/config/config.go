// Package config owns the runtime settings of the portal. The environment is
// read exactly once at startup; the service list and its proxy targets live in
// services.json, so this package only resolves the port and that file's path.
package config

import (
	"os"

	"github.com/Brownbear2710/doorward/internal/services"
)

const defaultPort = "8080"

// Config holds everything the server needs; Load fills it from the environment.
type Config struct {
	// Port is the TCP port the HTTP server listens on.
	Port string
	// ServicesPath is where services.json lives. Empty means the store should
	// resolve it next to the executable.
	ServicesPath string
}

// Load reads the environment once, applying the built-in port default and
// resolving the services file location.
func Load() Config {
	return Config{
		Port:         envOr("PORT", defaultPort),
		ServicesPath: services.DefaultPath(),
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
