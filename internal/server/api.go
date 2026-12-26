package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/Brownbear2710/doorward/internal/services"
)

// maxServiceBody bounds a PUT so a stray upload cannot exhaust memory; cover
// images are base64 data URLs embedded in the list, so it allows 8 MiB.
const maxServiceBody = 8 << 20

// getServices returns the live list; the store already guarantees [].
func (s *Server) getServices(w http.ResponseWriter, _ *http.Request) {
	writeServiceList(w, s.store.List())
}

// putServices validates the complete list, then persists and hot-swaps it.
func (s *Server) putServices(w http.ResponseWriter, r *http.Request) {
	list, err := decodeServices(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := services.Validate(list); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.apply(list); err != nil {
		// Log the detail once; the client gets a generic message.
		log.Printf("save services: %v", err)
		http.Error(w, "could not save services", http.StatusInternalServerError)
		return
	}
	writeServiceList(w, s.store.List())
}

// decodeServices enforces the body limit, unknown-field rejection and exactly
// one JSON array. A JSON null is not an empty list.
func decodeServices(w http.ResponseWriter, r *http.Request) ([]services.Service, error) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxServiceBody))
	dec.DisallowUnknownFields()

	var list []services.Service
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if list == nil {
		return nil, errors.New("body is not a service list")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("body must contain exactly one JSON array")
	}
	return list, nil
}

// writeServiceList marshals before any header is sent so encoding failures can
// still become a 500 instead of a truncated 200.
func writeServiceList(w http.ResponseWriter, list []services.Service) {
	data, err := json.Marshal(list)
	if err != nil {
		log.Printf("encode services: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}
