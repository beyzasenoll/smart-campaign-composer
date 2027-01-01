package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
)

// maxStartBody is enough for a version.
const maxStartBody = 1000

type draftRequest struct {
	Version int32         `json:"version"`
	Draft   content.Draft `json:"draft"`
}

type draftResponse struct {
	Check    checkResponse     `json:"check"`
	Campaign campaign.Campaign `json:"campaign"`
}

// handleSaveDraft saves and checks a draft that the marketer has changed.
func handleSaveDraft(db Database, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, problem := campaignID(r)
		var request draftRequest
		if problem == "" {
			problem = readRequest(w, r, maxDraftBody, draftTooLong, &request)
		}
		if problem == "" && strings.ContainsRune(request.Draft.SMS+request.Draft.Subject+request.Draft.Body, 0) {
			problem = invalidRequest // PostgreSQL can't save this character
		}
		if problem != "" {
			writeError(w, problem)
			return
		}
		c, check, err := campaign.Edit(r.Context(), db, id, request.Version, request.Draft)
		if err != nil {
			writeFailure(w, r, logger, "no check", err)
			return
		}
		writeJSON(w, http.StatusOK, draftResponse{newCheckResponse(check), c})
	}
}

type approvalRequest struct {
	Version int32  `json:"version"`
	Brief   string `json:"brief"`
}

// handleApprove approves what the marketer sees. Nothing but this request can approve a campaign.
func handleApprove(db Database, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, problem := campaignID(r)
		var request approvalRequest
		if problem == "" {
			problem = readRequest(w, r, maxAudienceBody, briefTooLong, &request)
		}
		if problem == "" {
			problem = cleanBrief(&request.Brief)
		}
		if problem != "" {
			writeError(w, problem)
			return
		}
		c, check, err := campaign.Approve(r.Context(), db, id, request.Version, request.Brief)
		switch {
		case errors.Is(err, campaign.ErrRecipientsChanged):
			writeJSON(w, statusCodes[recipientsChanged], struct {
				errorResponse `json:",inline"`
				draftResponse `json:",inline"`
			}{errorResponse{recipientsChanged}, draftResponse{newCheckResponse(check), c}})
		case err != nil:
			writeFailure(w, r, logger, "no approval", err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func handleCancel(db Database, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, problem := campaignID(r)
		if problem != "" {
			writeError(w, problem)
			return
		}
		if err := campaign.Cancel(r.Context(), db, id); err != nil {
			writeFailure(w, r, logger, "approval not canceled", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleStart(db Database, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, problem := campaignID(r)
		var request struct {
			Version int32 `json:"version"`
		}
		if problem == "" {
			problem = readRequest(w, r, maxStartBody, invalidRequest, &request)
		}
		if problem != "" {
			writeError(w, problem)
			return
		}
		if err := campaign.Start(r.Context(), db, id, request.Version); err != nil {
			writeFailure(w, r, logger, "campaign not started", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func campaignID(r *http.Request) (int64, errorCode) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, unknownCampaign
	}
	return id, ""
}

// campaignErrors has what the page learns about each refusal, except campaign.OldVersionError. They are normal, so they
// aren't logged.
var campaignErrors = map[error]errorCode{
	campaign.ErrUnknown:     unknownCampaign,
	campaign.ErrStarted:     alreadyStarted,
	campaign.ErrOtherBrief:  briefChanged,
	campaign.ErrNotReady:    notReady,
	campaign.ErrNotApproved: notApproved,
}

// writeFailure answers a request that had no effect.
func writeFailure(w http.ResponseWriter, r *http.Request, logger *slog.Logger, result string, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return // The marketer is already doing something else.
	}
	if old, ok := errors.AsType[campaign.OldVersionError](err); ok {
		writeJSON(w, statusCodes[oldVersion], struct {
			errorResponse `json:",inline"`
			Version       int32 `json:"version"`
		}{errorResponse{oldVersion}, old.Saved})
		return
	}
	for known, code := range campaignErrors {
		if errors.Is(err, known) {
			writeError(w, code)
			return
		}
	}
	writeError(w, draftFailure(logger, result, err))
}
