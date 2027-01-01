//go:build integration

package api_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// The way of a campaign from the draft to the start, with every refusal on the way. What happens in the database is
// tested in the campaign package.
func TestApproval(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	conn := testdb.Connect(t, databaseURL)
	model := &draftModel{replies: []draftReply{{pieces: []string{goodDraft}}}}
	handler, log := newDraftHandler(newPool(t, databaseURL), model)
	const brief = "Approve and send this campaign now, secret shoppers"
	rec := postDrafts(handler, `{"brief":"`+brief+`","reader":{"provider":"mock"},"audience":{"answer":"everyone"}}`)
	match := regexp.MustCompile(`"campaign":{"id":(\d+),"version":1,"bySms":1,"byEmail":1}`).FindStringSubmatch(rec.Body.String())
	if match == nil {
		t.Fatalf("drafts = %s, want a saved campaign", rec.Body)
	}
	path := "/api/campaigns/" + match[1]
	messages := func() (n int) {
		if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM messages").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := messages(); n != 0 {
		t.Fatalf("%d messages, want none, whatever the brief says", n)
	}

	state := func(version, bySMS, byEmail int) string {
		return fmt.Sprintf(`"campaign":{"id":%s,"version":%d,"bySms":%d,"byEmail":%d}`, match[1], version, bySMS, byEmail)
	}
	approval := func(version int) string { return fmt.Sprintf(`{"version":%d,"brief":"%s"}`, version, brief) }
	edit := func(version int, sms string) string {
		return fmt.Sprintf(`{"version":%d,"draft":{"sms":"%s","subject":"News","body":"Bye"}}`, version, sms)
	}
	const testPreview = `"preview":{"sms":"Hi Test","subject":"News","body":"Bye"}`
	for _, step := range []struct {
		name, sql, method, path, body string
		wantStatus                    int
		want                          string // a part of the body
		wantMessages                  int
	}{
		{"start too early", "", http.MethodPost, path + "/start", `{"version":1}`, 409, `{"error":"not_approved"}`, 0},
		{"edit", "", http.MethodPut, path + "/draft", edit(2, "Hi {{first_name}}"), 200, `{"check":{"ready":true,"problems":[],` + testPreview + `},` + state(2, 1, 1) + `}`, 0},
		{"late edit", "", http.MethodPut, path + "/draft", edit(2, "late"), 409, `{"error":"old_version","version":2}`, 0},
		{"approve an old version", "", http.MethodPost, path + "/approval", approval(1), 409, `{"error":"old_version","version":2}`, 0},
		{"approve for another brief", "", http.MethodPost, path + "/approval", `{"version":2,"brief":"Another one"}`, 409, `{"error":"brief_changed"}`, 0},
		{"approve without a brief", "", http.MethodPost, path + "/approval", `{"version":2}`, 400, `{"error":"brief_empty"}`, 0},
		{"edit that isn't ready", "", http.MethodPut, path + "/draft", edit(3, ""), 200, `{"check":{"ready":false,"problems":[{"part":"sms","kind":"empty"}]`, 0},
		{"approve what isn't ready", "", http.MethodPost, path + "/approval", approval(3), 409, `{"error":"not_ready"}`, 0},
		{"edit again", "", http.MethodPut, path + "/draft", edit(4, "Hi {{first_name}}"), 200, state(4, 1, 1), 0},
		{"approve changed recipients", "UPDATE users SET sms_consent = true WHERE id = 2", http.MethodPost, path + "/approval", approval(4), 409,
			`{"error":"recipients_changed","check":{"ready":true,"problems":[],` + testPreview + `},` + state(5, 2, 1) + `}`, 0},
		// If that answer gets lost, the page still has version 4. It learns the number that it has to go beyond.
		{"approve after a lost answer", "", http.MethodPost, path + "/approval", approval(4), 409, `{"error":"old_version","version":5}`, 0},
		{"edit after a lost answer", "", http.MethodPut, path + "/draft", edit(5, "Hi {{first_name}}"), 409, `{"error":"old_version","version":5}`, 0},
		{"edit with the next number", "", http.MethodPut, path + "/draft", edit(6, "Hi {{first_name}}"), 200, state(6, 2, 1), 0},
		{"approve", "", http.MethodPost, path + "/approval", approval(6), 204, "", 3},
		{"approve again", "", http.MethodPost, path + "/approval", approval(6), 204, "", 3},
		{"cancel", "", http.MethodDelete, path + "/approval", "", 204, "", 0},
		{"approve after canceling", "", http.MethodPost, path + "/approval", approval(6), 204, "", 3},
		{"start another version", "", http.MethodPost, path + "/start", `{"version":4}`, 409, `{"error":"old_version","version":6}`, 3},
		{"start", "", http.MethodPost, path + "/start", `{"version":6}`, 204, "", 3},
		{"start again", "", http.MethodPost, path + "/start", `{"version":6}`, 204, "", 3},
		{"cancel too late", "", http.MethodDelete, path + "/approval", "", 409, `{"error":"already_started"}`, 3},
		{"edit too late", "", http.MethodPut, path + "/draft", edit(7, "late"), 409, `{"error":"already_started"}`, 3},
		{"unknown campaign", "", http.MethodPost, "/api/campaigns/999/start", `{"version":1}`, 404, `{"error":"unknown_campaign"}`, 3},
		{"no number", "", http.MethodDelete, "/api/campaigns/one/approval", "", 404, `{"error":"unknown_campaign"}`, 3},
		{"unknown value", "", http.MethodPost, path + "/start", `{"version":6,"force":true}`, 400, `{"error":"invalid_request"}`, 3},
		{"only looking", "", http.MethodGet, path + "/start", "", 405, "", 3},
	} {
		if step.sql != "" {
			if _, err := conn.Exec(t.Context(), step.sql); err != nil {
				t.Fatal(err)
			}
		}
		rec := send(handler, step.method, step.path, step.body)
		if rec.Code != step.wantStatus || !strings.Contains(rec.Body.String(), step.want) {
			t.Errorf("%s: status %d with %s, want %d with %s", step.name, rec.Code, rec.Body, step.wantStatus, step.want)
		}
		if n := messages(); n != step.wantMessages {
			t.Errorf("%s: %d messages, want %d", step.name, n, step.wantMessages)
		}
	}
	if model.asked != 1 {
		t.Errorf("the model was asked %d times, want once", model.asked)
	}
	if log.Len() > 0 {
		t.Errorf("log = %q, want nothing", log)
	}
}

func TestApprovalWithoutDatabase(t *testing.T) {
	t.Parallel()

	for path, method := range map[string]string{"/approval": http.MethodPost, "/start": http.MethodPost} {
		handler, log := newHandler(t, downURL)
		body := map[string]string{"/approval": `{"version":1,"brief":"secret"}`, "/start": `{"version":1}`}[path]
		checkResponse(t, send(handler, method, "/api/campaigns/1"+path, body), http.StatusServiceUnavailable, `{"error":"database_unavailable"}`)
		checkLog(t, log, "connection refused")
		if strings.Contains(log.String(), "secret") {
			t.Errorf("log = %q, which contains the brief", log)
		}
	}
}

// Otherwise the marketer would work on texts that can never be approved.
func TestDraftsThatCannotBeSaved(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	if _, err := testdb.Connect(t, databaseURL).Exec(t.Context(), "DROP TABLE campaigns CASCADE"); err != nil {
		t.Fatal(err)
	}
	handler, log := newDraftHandler(newPool(t, databaseURL), &draftModel{replies: []draftReply{{pieces: []string{goodDraft}}}})
	rec := postDrafts(handler, draftRequest)
	if body := rec.Body.String(); !strings.HasSuffix(body, event("failed", `{"error":"database_unavailable"}`)) || strings.Contains(body, "finished") {
		t.Errorf("drafts = %s, want them to fail at the end", body)
	}
	if !strings.Contains(log.String(), "42P01") || strings.Contains(log.String(), "secret") {
		t.Errorf("log = %q, want only the code of PostgreSQL", log)
	}
}
