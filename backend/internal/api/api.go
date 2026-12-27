// Package api defines the HTTP routes of the API.
package api

import (
	"io"
	"net/http"
)

// NewHandler returns the handler for all API routes.
func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	return mux
}

// handleHealthz reports that the process is running. It must not check the database: that is what
// /readyz is for.
func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"ok"}`)
}
