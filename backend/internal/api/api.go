// Package api defines the HTTP routes of the API.
package api

import (
	"encoding/json/v2"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/health"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

// Database is what the API needs of a connection pool.
type Database interface {
	campaign.Database
	health.Database
}

// Model reads the briefs: it chooses the audience and writes the texts.
type Model interface {
	segment.Model
	content.Model
}

// NewHandler returns the handler for all API routes. The name is the one of the Claude model, or empty for
// the mock.
//
// Browsers let any website send requests to this computer. Those are refused, because a brief costs money.
func NewHandler(db Database, model Model, modelName string, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	health.Handle(mux, db, logger)
	reader := newReader(modelName)
	mux.HandleFunc("GET /api/model", handleModel(reader))
	mux.HandleFunc("POST /api/audience", handleAudience(db, model, reader, logger))
	mux.HandleFunc("POST /api/drafts", handleDrafts(db, model, reader, logger))
	mux.HandleFunc("PUT /api/campaigns/{id}/draft", handleSaveDraft(db, logger))
	mux.HandleFunc("POST /api/campaigns/{id}/approval", handleApprove(db, logger))
	mux.HandleFunc("DELETE /api/campaigns/{id}/approval", handleCancel(db, logger))
	mux.HandleFunc("POST /api/campaigns/{id}/start", handleStart(db, logger))
	mux.HandleFunc("GET /api/campaigns/events", handleProgress(db, logger))
	mux.HandleFunc("GET /metrics", handleMetrics(db, logger))

	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeError(w, wrongOrigin) }))
	return onlyLocal(protection.Handler(mux))
}

// onlyLocal refuses requests to any other address than this computer's. A website can point its own domain here,
// and the browser then takes this API for a part of that website.
func onlyLocal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, port, err := net.SplitHostPort(host); err == nil && isNumber(port) {
			host = name
		}
		if !strings.EqualFold(host, "localhost") && host != "127.0.0.1" {
			writeError(w, wrongAddress)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isNumber(text string) bool {
	_, err := strconv.ParseUint(text, 10, 16)
	return err == nil
}

// handleModel says who reads the briefs, so that the marketer knows it before sending one.
func handleModel(reader reader) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, reader) }
}

// reader says who reads the briefs. The page sends it back with each brief, see briefRequest.
type reader struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitzero"` // empty for the mock
}

func newReader(modelName string) reader {
	if modelName == "" {
		return reader{Provider: "mock"}
	}
	return reader{"claude", modelName}
}

// writeJSON ignores errors, because they only mean that the client is gone.
func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.MarshalWrite(w, body)
}
