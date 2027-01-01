package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
)

const (
	progressInterval = time.Second
	progressTimeout  = 5 * time.Second // for sending one event
)

// handleProgress sends all campaigns with their numbers, again and again until the page is closed. Every event is
// complete, so the page needs nothing else after a reload or a lost connection.
//
// If the database fails, the stream ends. The page then says so and connects again.
func handleProgress(db Database, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		connection := http.NewResponseController(w)
		defer connection.SetWriteDeadline(time.Time{}) // the browser can use the connection again
		events := &eventStream{w: w, connection: connection}
		for {
			list, err := campaign.Latest(r.Context(), db)
			switch {
			case errors.Is(r.Context().Err(), context.Canceled):
				return
			case err != nil:
				problem := logFailure(logger, "no progress", err)
				if !events.started {
					writeError(w, problem)
				}
				return
			}
			connection.SetWriteDeadline(time.Now().Add(progressTimeout))
			events.send("campaigns", list)
			select {
			case <-time.After(progressInterval):
			case <-r.Context().Done():
				return
			}
		}
	}
}

// Everything that can be in the metrics. A value that hasn't happened yet is 0 and not missing.
var (
	metricChannels = []string{"sms", "email"}
	metricStatuses = []string{"waiting", "sent", "skipped", "failed", "unknown"}
	metricResults  = []string{"accepted", "rejected", "throttled", "error", "unreachable", "no_answer"}
)

// handleMetrics writes the totals of all started campaigns in the text format of Prometheus.
func handleMetrics(db Database, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		totals, err := campaign.ReadTotals(r.Context(), db)
		if err != nil {
			if !errors.Is(r.Context().Err(), context.Canceled) {
				writeError(w, logFailure(logger, "no metrics", err))
			}
			return
		}
		var text bytes.Buffer
		head := func(name, kind, help string) {
			fmt.Fprintf(&text, "# HELP %s %s\n# TYPE %[1]s %[3]s\n", name, help, kind)
		}

		head("campaign_messages", "gauge", "Messages of all started campaigns.")
		for _, channel := range metricChannels {
			for _, status := range metricStatuses {
				fmt.Fprintf(&text, "campaign_messages{channel=%q,status=%q} %d\n", channel, status, totals.Messages[[2]string{channel, status}])
			}
		}
		head("campaign_requests_total", "counter", "Finished requests to the provider, including repeats.")
		for _, channel := range metricChannels {
			for _, result := range metricResults {
				fmt.Fprintf(&text, "campaign_requests_total{channel=%q,result=%q} %d\n", channel, result, totals.Requests[[2]string{channel, result}])
			}
		}
		head("campaign_response_seconds", "summary", "Time until the provider answered. Requests without an answer don't count.")
		for _, channel := range metricChannels {
			responses := totals.Responses[channel]
			fmt.Fprintf(&text, "campaign_response_seconds_sum{channel=%q} %g\n", channel, responses.Time.Seconds())
			fmt.Fprintf(&text, "campaign_response_seconds_count{channel=%q} %d\n", channel, responses.Count)
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Write(text.Bytes())
	}
}
