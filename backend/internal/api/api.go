// Package api defines the HTTP routes of the API.
package api

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// readyTimeout is how long /readyz waits for the database.
const readyTimeout = time.Second

// NewHandler returns the handler for all API routes.
func NewHandler(db *pgxpool.Pool, model segment.Model, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	mux.HandleFunc("GET /readyz", handleReadyz(db, logger))
	mux.HandleFunc("POST /api/audience", handleAudience(db, model, logger))
	return mux
}

// handleHealthz reports that the process is running. It must not check the database: that is what
// /readyz is for.
func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeStatus(w, http.StatusOK, "ok")
}

// handleReadyz reports whether the API can query the database. The reason for a failure is only in
// the log.
func handleReadyz(db *pgxpool.Pool, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
	}
}

func writeStatus(w http.ResponseWriter, code int, status string) {
	writeJSON(w, code, struct {
		Status string `json:"status"`
	}{status})
}

// writeJSON ignores errors, because they only mean that the client is gone.
func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.MarshalWrite(w, body)
}
