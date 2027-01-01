package evals_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/evals"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// A problem with the database says nothing about Claude, so it ends the run instead of counting as "wrong".
// Its own error can contain connection details.
func TestRunStopsWithoutDatabase(t *testing.T) {
	t.Parallel()

	broken := testdb.Fake{Err: errors.New("planted-user@planted-host")}
	for name, run := range map[string]func(*bytes.Buffer) (evals.Report, error){
		"audience": func(out *bytes.Buffer) (evals.Report, error) {
			return evals.RunAudience(t.Context(), out, broken, &evals.Recorder{}, "claude-sonnet-5-6", time.Now())
		},
		"drafts": func(out *bytes.Buffer) (evals.Report, error) {
			return evals.RunDrafts(t.Context(), out, broken, &evals.Recorder{}, "claude-sonnet-5-6", time.Now())
		},
	} {
		var out bytes.Buffer
		report, err := run(&out)
		if err == nil || strings.Contains(err.Error(), "planted") || !strings.Contains(err.Error(), "database") {
			t.Errorf("%s: error = %v, want that the database failed, without the original error", name, err)
		}
		if len(report.Results) > 0 || strings.Contains(out.String(), "planted") {
			t.Errorf("%s: results = %+v and output %q, want nothing", name, report.Results, &out)
		}
	}
}
