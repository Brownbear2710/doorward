package server

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/Brownbear2710/doorward/internal/health"
)

// getHealth probes the live list on every request instead of caching, so a
// backend that comes back or dies shows up on the next dashboard refresh.
func (s *Server) getHealth(w http.ResponseWriter, r *http.Request) {
	statuses := health.Check(r.Context(), s.healthClient, s.store.List())

	// Marshal before any header so a failure can still become a 500 rather
	// than a truncated 200 with a JSON content type.
	data, err := json.Marshal(statuses)
	if err != nil {
		log.Printf("encode health: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
