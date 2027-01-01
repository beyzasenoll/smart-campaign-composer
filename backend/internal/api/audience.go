package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

const (
	maxBriefCharacters = 2000
	// JSON may use up to 12 bytes for one character, as in "\ud83d\ude42". The rest is for the JSON around it.
	maxAudienceBody = maxBriefCharacters*12 + 1000
)

// errorCode tells the page what went wrong. The page has the words for it.
type errorCode string

const (
	invalidRequest      errorCode = "invalid_request"
	briefEmpty          errorCode = "brief_empty"
	briefTooLong        errorCode = "brief_too_long"
	briefRefused        errorCode = "brief_refused"
	modelFailed         errorCode = "model_failed"
	invalidAnswer       errorCode = "invalid_answer"
	databaseUnavailable errorCode = "database_unavailable"
)

type audienceResponse struct {
	Answer      segment.AnswerType `json:"answer"`
	Conditions  []string           `json:"conditions,omitzero"`  // in plain words
	OtherCities []string           `json:"otherCities,omitzero"` // in the brief, but not used to choose people
	Audience    *audienceNumbers   `json:"audience,omitzero"`
	Parts       []string           `json:"parts,omitzero"`  // what we can't filter by
	Cities      []string           `json:"cities,omitzero"` // what would be possible instead
}

type audienceNumbers struct {
	Matching  int `json:"matching"`
	Reachable int `json:"reachable"`
	BySMS     int `json:"bySms"`
	ByEmail   int `json:"byEmail"`
}

// handleAudience answers who a brief is for. The brief must never be logged.
func handleAudience(db *pgxpool.Pool, model segment.Model, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		brief, problem := readBrief(w, r)
		if problem != "" {
			writeError(w, http.StatusBadRequest, problem)
			return
		}

		proposal, err := segment.Propose(r.Context(), db, model, brief, time.Now())
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, newAudienceResponse(proposal))
		case errors.Is(r.Context().Err(), context.Canceled):
			// The marketer is gone, so nobody needs an answer and nothing is broken.
		case errors.Is(err, segment.ErrModelFailed), errors.Is(err, segment.ErrModelTimeout):
			logger.Error("no audience", "reason", err)
			writeError(w, http.StatusBadGateway, modelFailed)
		case errors.Is(err, segment.ErrInvalidAnswer):
			logger.Error("no audience", "reason", err)
			writeError(w, http.StatusBadGateway, invalidAnswer)
		case errors.Is(err, segment.ErrRefused):
			logger.Warn("no audience", "reason", err)
			writeError(w, http.StatusUnprocessableEntity, briefRefused)
		default:
			logger.Error("no audience: database is not available", "reason", database.Reason(err))
			writeError(w, http.StatusServiceUnavailable, databaseUnavailable)
		}
	}
}

// readBrief returns the brief without invisible characters, or what is wrong with the request.
func readBrief(w http.ResponseWriter, r *http.Request) (string, errorCode) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAudienceBody))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		return "", briefTooLong
	}
	var request struct {
		Brief string `json:"brief"`
	}
	if err != nil || json.Unmarshal(body, &request, json.RejectUnknownMembers(true)) != nil {
		return "", invalidRequest
	}
	brief := segment.CleanBrief(request.Brief)
	switch {
	case strings.TrimSpace(brief) == "":
		return "", briefEmpty
	case utf8.RuneCountInString(brief) > maxBriefCharacters:
		return "", briefTooLong
	}
	return brief, ""
}

func newAudienceResponse(p segment.Proposal) audienceResponse {
	response := audienceResponse{Answer: p.Type}
	switch p.Type {
	case segment.AnswerRule, segment.AnswerEveryone:
		response.Conditions = p.Rule.Describe()
		response.OtherCities = p.OtherCities
		numbers := audienceNumbers(p.Audience)
		response.Audience = &numbers
	case segment.AnswerUnsupported:
		response.Parts = p.Unsupported
		response.Cities = p.Cities
	}
	return response
}

func writeError(w http.ResponseWriter, status int, code errorCode) {
	writeJSON(w, status, struct {
		Error errorCode `json:"error"`
	}{code})
}
