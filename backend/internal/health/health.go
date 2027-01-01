// Package health has the health checks that all servers share.
package health

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
)

// readyTimeout is how long /readyz waits for the database.
const readyTimeout = time.Second

// Database is what the checks need of a connection pool.
type Database interface {
	Ping(ctx context.Context) error
}

// Handle adds /healthz and /readyz.
//
// /healthz reports that the process is running. It must not check the database: that is what /readyz is for. The
// reason for a failure is only in the log.
func Handle(mux *http.ServeMux, db Database, logger *slog.Logger) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		err := db.Ping(ctx)
		if r.Context().Err() != nil {
			return // The client is gone, so the result says nothing about the database.
		}
		if err != nil {
			logger.Error("database is not available", "reason", database.Reason(err))
			writeStatus(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
		writeStatus(w, http.StatusOK, "ok")
	})
}

// writeStatus ignores errors, because they only mean that the client is gone.
func writeStatus(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.MarshalWrite(w, struct {
		Status string `json:"status"`
	}{status})
}
