package api

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
)

const (
	// The selection is the only other value, and at most this long.
	maxDraftsBody = maxAudienceBody + 20_000

	// A browser that doesn't read must not keep the request open for longer. Writing the texts takes at most
	// 60 seconds.
	maxDraftsTime = 70 * time.Second
)

type draftsRequest struct {
	briefRequest
	Audience jsontext.Value `json:"audience"` // the selection from an audienceResponse
}

type finishedDraft struct {
	Draft content.Draft `json:"draft"`
	Check checkResponse `json:"check"`
}

type checkResponse struct {
	Ready    bool              `json:"ready"`
	Problems []content.Problem `json:"problems"`
	Split    *content.Split    `json:"split,omitzero"`
}

// handleDrafts writes the texts for an audience. The answer is a stream of events: each new piece as "text",
// "correcting" if the pieces so far are void, and at the end "finished" or "failed". If it fails before the first
// event, the answer is a normal error instead. Neither the brief nor a text may ever be logged.
func handleDrafts(db Database, model content.Model, reader reader, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request draftsRequest
		problem := readRequest(w, r, maxDraftsBody, &request)
		if problem == "" {
			problem = request.check(reader)
		}
		if problem != "" {
			writeError(w, problem)
			return
		}

		// Not every ResponseWriter supports this, and the draft also works without it.
		connection := http.NewResponseController(w)
		connection.SetWriteDeadline(time.Now().Add(maxDraftsTime))
		defer connection.SetWriteDeadline(time.Time{}) // the browser can use the connection again

		events := &eventStream{w: w, connection: connection}
		draft, check, err := content.Write(r.Context(), db, model, request.Brief, request.Audience, time.Now(), events)
		switch {
		case err == nil:
			events.send("finished", finishedDraft{draft, newCheckResponse(check)})
			return
		case errors.Is(r.Context().Err(), context.Canceled):
			return // The marketer is gone, so nobody needs an answer and nothing is broken.
		case errors.Is(err, content.ErrInvalidAudience):
			problem = invalidRequest
		case errors.Is(err, content.ErrNobodyReachable):
			problem = nobodyReachable
		default:
			problem = logFailure(logger, "no drafts", err)
		}
		if events.started {
			events.send("failed", errorResponse{problem})
		} else {
			writeError(w, problem)
		}
	}
}

func newCheckResponse(check content.Check) checkResponse {
	return checkResponse{len(check.Problems) == 0, check.Problems, check.Split}
}

// eventStream sends Server-Sent Events. It implements content.Watcher.
type eventStream struct {
	w          http.ResponseWriter
	connection *http.ResponseController
	started    bool
}

// Text implements content.Watcher.
func (s *eventStream) Text(part content.Part, piece string) {
	s.send("text", struct {
		Part content.Part `json:"part"`
		Text string       `json:"text"`
	}{part, piece})
}

// Correcting implements content.Watcher.
func (s *eventStream) Correcting() { s.send("correcting", struct{}{}) }

// send ignores errors, because they only mean that the client is gone. JSON has no line breaks, which would end
// the data.
func (s *eventStream) send(event string, data any) {
	if !s.started {
		s.started = true
		header := s.w.Header()
		header.Set("Content-Type", "text/event-stream")
		header.Set("Cache-Control", "no-store")
		header.Set("X-Accel-Buffering", "no") // nginx would otherwise collect the events
	}
	fmt.Fprintf(s.w, "event: %s\ndata: ", event)
	json.MarshalWrite(s.w, data)
	fmt.Fprint(s.w, "\n\n")
	s.connection.Flush()
}
