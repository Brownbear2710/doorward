package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Brownbear2710/doorward/internal/runner"
	"github.com/Brownbear2710/doorward/internal/services"
)

// maxActionBody bounds the action request; it carries only a name and an
// action, so 4 KiB is plenty for even a long service name.
const maxActionBody = 4 << 10

// actionTimeout caps a single start/stop command so a hung service cannot pin
// the handler open indefinitely.
const actionTimeout = 10 * time.Second

// actionRequest is the body of POST /api/services/action. The command itself
// is never read from the request; it always comes from the stored service.
type actionRequest struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

// actionResponse is the JSON result of one attempted service action.
type actionResponse struct {
	Name     string `json:"name"`
	Action   string `json:"action"`
	Output   string `json:"output"`
	ExitCode int    `json:"exitCode"`
	TimedOut bool   `json:"timedOut"`
}

// runServiceAction runs the stored start or stop command for the named service
// in its stored working directory and returns the captured result as JSON.
func (s *Server) runServiceAction(w http.ResponseWriter, r *http.Request) {
	req, err := decodeAction(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		http.Error(w, "service name is required", http.StatusBadRequest)
		return
	}
	if req.Action != "start" && req.Action != "stop" {
		http.Error(w, "action must be start or stop", http.StatusBadRequest)
		return
	}

	service, ok := findServiceByName(s.store.List(), req.Name)
	if !ok {
		http.Error(w, fmt.Sprintf("service %q not found", req.Name), http.StatusNotFound)
		return
	}

	command := service.StartCommand
	if req.Action == "stop" {
		command = service.StopCommand
	}
	if strings.TrimSpace(command) == "" {
		http.Error(w, fmt.Sprintf("service %q has no %s command", req.Name, req.Action), http.StatusBadRequest)
		return
	}

	result, err := runner.Run(command, service.WorkDir, actionTimeout)
	if err != nil {
		log.Printf("run service %q %s: %v", req.Name, req.Action, err)
		http.Error(w, "could not run command: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Marshal before any header so an encoding failure can still become a 500
	// instead of a truncated 200 with a JSON content type.
	data, err := json.Marshal(actionResponse{
		Name:     req.Name,
		Action:   req.Action,
		Output:   result.Output,
		ExitCode: result.ExitCode,
		TimedOut: result.TimedOut,
	})
	if err != nil {
		log.Printf("encode service action: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// decodeAction enforces the body limit, unknown-field rejection and exactly
// one JSON object. A JSON null decodes into the zero request, which then fails
// the required-name check.
func decodeAction(w http.ResponseWriter, r *http.Request) (actionRequest, error) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxActionBody))
	dec.DisallowUnknownFields()

	var req actionRequest
	if err := dec.Decode(&req); err != nil {
		return actionRequest{}, fmt.Errorf("invalid JSON: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return actionRequest{}, errors.New("body must contain exactly one JSON object")
	}
	return req, nil
}

// findServiceByName returns the first service whose name matches exactly.
func findServiceByName(list []services.Service, name string) (services.Service, bool) {
	for _, service := range list {
		if service.Name == name {
			return service, true
		}
	}
	return services.Service{}, false
}
