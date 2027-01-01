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
	wrongOrigin         errorCode = "wrong_origin"
	wrongAddress        errorCode = "wrong_address"
	modelChanged        errorCode = "model_changed"
	briefEmpty          errorCode = "brief_empty"
	briefTooLong        errorCode = "brief_too_long"
	draftTooLong        errorCode = "draft_too_long"
	briefRefused        errorCode = "brief_refused"
	modelFailed         errorCode = "model_failed"
	invalidAnswer       errorCode = "invalid_answer"
	nobodyReachable     errorCode = "nobody_reachable"
	unknownCampaign     errorCode = "unknown_campaign"
	oldVersion          errorCode = "old_version"
	briefChanged        errorCode = "brief_changed"
	notReady            errorCode = "not_ready"
	recipientsChanged   errorCode = "recipients_changed"
	notApproved         errorCode = "not_approved"
	alreadyStarted      errorCode = "already_started"
	databaseUnavailable errorCode = "database_unavailable"
)

// statusCodes has the HTTP status for every error.
var statusCodes = map[errorCode]int{
	invalidRequest:      http.StatusBadRequest,
	wrongOrigin:         http.StatusForbidden,
	wrongAddress:        http.StatusMisdirectedRequest,
	modelChanged:        http.StatusConflict,
	briefEmpty:          http.StatusBadRequest,
	briefTooLong:        http.StatusBadRequest,
	draftTooLong:        http.StatusBadRequest,
	briefRefused:        http.StatusUnprocessableEntity,
	modelFailed:         http.StatusBadGateway,
	invalidAnswer:       http.StatusBadGateway,
	nobodyReachable:     http.StatusConflict,
	unknownCampaign:     http.StatusNotFound,
	oldVersion:          http.StatusConflict,
	briefChanged:        http.StatusConflict,
	notReady:            http.StatusConflict,
	recipientsChanged:   http.StatusConflict,
	notApproved:         http.StatusConflict,
	alreadyStarted:      http.StatusConflict,
	databaseUnavailable: http.StatusServiceUnavailable,
}

type audienceResponse struct {
	Answer      segment.AnswerType `json:"answer"`
	Conditions  []string           `json:"conditions,omitzero"`  // in plain words
	OtherCities []string           `json:"otherCities,omitzero"` // in the brief, but not used to choose people
	Audience    *audienceNumbers   `json:"audience,omitzero"`
	Parts       []string           `json:"parts,omitzero"`  // what we can't filter by
	Cities      []string           `json:"cities,omitzero"` // what would be possible instead

	// The page sends this back to get the texts, without reading it.
	Selection *segment.Answer `json:"selection,omitzero"`
}

type audienceNumbers struct {
	Matching  int `json:"matching"`
	Reachable int `json:"reachable"`
	BySMS     int `json:"bySms"`
	ByEmail   int `json:"byEmail"`
}

// handleAudience answers who a brief is for. The brief must never be logged.
func handleAudience(db Database, model segment.Model, reader reader, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request briefRequest
		problem := readRequest(w, r, maxAudienceBody, briefTooLong, &request)
		if problem == "" {
			problem = request.check(reader)
		}
		if problem != "" {
			writeError(w, problem)
			return
		}

		proposal, err := segment.Propose(r.Context(), db, model, request.Brief, time.Now())
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, newAudienceResponse(proposal))
		case errors.Is(r.Context().Err(), context.Canceled):
			// The marketer is gone, so nobody needs an answer and nothing is broken.
		default:
			writeError(w, logFailure(logger, "no audience", err))
		}
	}
}

// logFailure logs why the marketer gets no result, and returns what the page needs to know.
func logFailure(logger *slog.Logger, result string, err error) errorCode {
	switch {
	case errors.Is(err, segment.ErrModelFailed), errors.Is(err, segment.ErrModelTimeout):
		logger.Error(result, "reason", err)
		return modelFailed
	case errors.Is(err, segment.ErrInvalidAnswer):
		logger.Error(result, "reason", err)
		return invalidAnswer
	case errors.Is(err, segment.ErrRefused):
		logger.Warn(result, "reason", err)
		return briefRefused
	}
	logger.Error(result+": database is not available", "reason", database.Reason(err))
	return databaseUnavailable
}

// briefRequest is the part that all requests with a brief have in common.
type briefRequest struct {
	Brief  string `json:"brief"`
	Reader reader `json:"reader"`
}

// check removes invisible characters from the brief, and returns what is wrong with the request. The marketer
// must always know who reads a brief, so it refuses one if the page showed somebody else. That happens when
// the API restarts with other settings while the page is open.
func (r *briefRequest) check(actual reader) errorCode {
	if r.Reader != actual {
		return modelChanged
	}
	return cleanBrief(&r.Brief)
}

// cleanBrief removes invisible characters from the brief, and returns what is wrong with it.
func cleanBrief(brief *string) errorCode {
	*brief = segment.CleanBrief(*brief)
	switch {
	case strings.TrimSpace(*brief) == "":
		return briefEmpty
	case utf8.RuneCountInString(*brief) > maxBriefCharacters:
		return briefTooLong
	}
	return ""
}

// readRequest reads the JSON of a request, and returns what is wrong with it. If it has more bytes than the
// limit, that is the given error.
func readRequest(w http.ResponseWriter, r *http.Request, limit int64, tooLong errorCode, request any) errorCode {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		return tooLong
	}
	if err != nil || json.Unmarshal(body, request, json.RejectUnknownMembers(true)) != nil {
		return invalidRequest
	}
	return ""
}

func newAudienceResponse(p segment.Proposal) audienceResponse {
	response := audienceResponse{Answer: p.Type}
	switch p.Type {
	case segment.AnswerRule, segment.AnswerEveryone:
		response.Conditions = p.Rule.Describe()
		response.OtherCities = p.OtherCities
		numbers := audienceNumbers(p.Audience)
		response.Audience = &numbers
		response.Selection = &p.Answer
	case segment.AnswerUnsupported:
		response.Parts = p.Unsupported
		response.Cities = p.Cities
	}
	return response
}

// errorResponse is the answer to a request that failed.
type errorResponse struct {
	Error errorCode `json:"error"`
}

func writeError(w http.ResponseWriter, code errorCode) {
	writeJSON(w, statusCodes[code], errorResponse{code})
}
