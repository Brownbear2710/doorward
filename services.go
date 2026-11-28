package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Service is one dashboard tile; the JSON tags match an optional services.json.
type Service struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Icon string `json:"icon"`
}

func defaultServices() []Service {
	return []Service{
		{Name: "Router Admin", URL: "http://10.28.95.1", Icon: "fa-solid fa-wifi"},
		{Name: "File Browser", URL: "/filebrowser", Icon: "fa-solid fa-folder"},
		{Name: "ASCII Studio", URL: "/ascii/", Icon: "fa-solid fa-font"},
	}
}

// loadServices reads an optional services.json next to the executable. A broken
// file must never keep the dashboard from starting, so every read or parse
// failure falls back to the built-in tiles.
func loadServices() []Service {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("locate executable: %v; using built-in services", err)
		return defaultServices()
	}

	path := filepath.Join(filepath.Dir(exe), "services.json")
	services, err := loadServicesFrom(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultServices()
	}
	if err != nil {
		log.Printf("%v; using built-in services", err)
		return defaultServices()
	}

	log.Printf("loaded %d services from %s", len(services), path)
	return services
}

// loadServicesFrom parses one services.json. An empty list is valid.
func loadServicesFrom(path string) ([]Service, error) {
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
	for i, service := range services {
		if strings.TrimSpace(service.Name) == "" ||
			strings.TrimSpace(service.URL) == "" ||
			strings.TrimSpace(service.Icon) == "" {
			return nil, fmt.Errorf("%s: service %d is missing name, url or icon", path, i+1)
		}
	}
	return services, nil
}
