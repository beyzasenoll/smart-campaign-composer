//go:build integration

package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// modelFunc is a model that does something before it answers.
type modelFunc func() string

func (f modelFunc) ProposeAudience(context.Context, segment.Request) ([]byte, error) {
	return []byte(f()), nil
}

// slowModel never answers.
type slowModel struct{}

func (slowModel) ProposeAudience(ctx context.Context, _ segment.Request) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

const cartAnswer = `{"answer":"rule","rule":{"conditions":[{"field":"last_cart_add","operator":"within_days","days":30}]}}`

func TestAudienceAnswers(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	tests := []struct {
		name  string
		brief string
		want  string
	}{
		{"rule", "Remind people in Istanbul who abandoned their cart.",
			`{"answer":"rule","conditions":["live in Istanbul","haven't bought anything since they last added something to their cart"],` +
				`"audience":{"matching":2,"reachable":1,"bySms":1,"byEmail":0},"selection":{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Istanbul"]},{"field":"last_purchase","operator":"not_since_last_cart_add"}]}}}`},
		{"nobody matches", "Remind people who never bought anything and live in Ankara.",
			`{"answer":"rule","conditions":["live in Ankara","have never bought anything"],` +
				`"audience":{"matching":0,"reachable":0,"bySms":0,"byEmail":0},"selection":{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Ankara"]},{"field":"last_purchase","operator":"never"}]}}}`},
		{"everyone", "Remind everyone.",
			`{"answer":"everyone","audience":{"matching":3,"reachable":2,"bySms":1,"byEmail":1},"selection":{"answer":"everyone"}}`},
		{"unsupported", "Remind women in Istanbul.", `{"answer":"unsupported","parts":["women"],"cities":["Ankara","Istanbul"]}`},
		{"invisible character in the city", `Remind every\u200bone in Anka\u200bra.`,
			`{"answer":"rule","conditions":["live in Ankara"],"audience":{"matching":1,"reachable":1,"bySms":0,"byEmail":1},"selection":{"answer":"rule","rule":{"conditions":[{"field":"city","operator":"in","cities":["Ankara"]}]}}}`},
		{"no audience", "Offer 30% off.", `{"answer":"no_audience"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler, log := newHandlerWithModel(t, databaseURL, llm.Mock{})
			checkResponse(t, postAudience(handler, `{"reader":{"provider":"mock"},"brief":"`+tt.brief+`"}`), http.StatusOK, tt.want)
			if log.Len() > 0 {
				t.Errorf("log = %q, want nothing", log)
			}
		})
	}
}

// The marketer must see that a city from the brief wasn't used.
func TestAudienceNamesOtherCities(t *testing.T) {
	t.Parallel()

	model := &fakeModel{answer: `{"answer":"everyone","other_cities":["Istanbul"]}`}
	handler, _ := newHandlerWithModel(t, newShop(t), model)
	checkResponse(t, postAudience(handler, `{"reader":{"provider":"mock"},"brief":"Tell everyone about our new shop in Istanbul."}`), http.StatusOK,
		`{"answer":"everyone","otherCities":["Istanbul"],"audience":{"matching":3,"reachable":2,"bySms":1,"byEmail":1},"selection":{"answer":"everyone","other_cities":["Istanbul"]}}`)
}

func TestAudienceWithoutUsableAnswer(t *testing.T) {
	t.Parallel()

	databaseURL := newShop(t)
	tests := []struct {
		name       string
		model      *fakeModel
		wantStatus int
		want       string
		wantLog    string
	}{
		{"failure", &fakeModel{err: errors.New("secret key, secret shoppers")}, http.StatusBadGateway, "model_failed", "the model failed"},
		{"invalid", &fakeModel{answer: `{"answer":"secret"}`}, http.StatusBadGateway, "invalid_answer", "invalid answer twice"},
		{"ignores the city", &fakeModel{answer: `{"answer":"everyone"}`}, http.StatusBadGateway, "invalid_answer", "invalid answer twice"},
		{"refused", &fakeModel{err: segment.ErrRefused}, http.StatusUnprocessableEntity, "brief_refused", "the model refused the brief"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler, log := newHandlerWithModel(t, databaseURL, tt.model)
			checkResponse(t, postAudience(handler, `{"reader":{"provider":"mock"},"brief":"secret shoppers in Istanbul"}`), tt.wantStatus, `{"error":"`+tt.want+`"}`)
			checkLog(t, log, tt.wantLog)
			if strings.Contains(log.String(), "secret") {
				t.Errorf("log = %q, which contains the brief or what the model said", log)
			}
		})
	}
}

// Both the model and the database can be too slow. The marketer and the log must learn which one it was.
// The test doesn't wait for the full 30 seconds.
func TestAudienceWhenModelIsTooSlow(t *testing.T) {
	t.Parallel()

	handler, log := newHandlerWithModel(t, newShop(t), slowModel{})
	waitUntilReady(t, handler) // otherwise a slow database could use up the time before the model is asked
	log.Reset()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/api/audience", strings.NewReader(`{"reader":{"provider":"mock"},"brief":"secret shoppers"}`)))

	checkResponse(t, rec, http.StatusBadGateway, `{"error":"model_failed"}`)
	checkLog(t, log, "the model gave no answer in time")
	if strings.Contains(log.String(), "secret") {
		t.Errorf("log = %q, which contains the brief", log)
	}
}

// The database can also fail after the model has answered. The test doesn't wait for the full 30 seconds.
func TestAudienceWhenDatabaseFails(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		breakIt func(*testdb.Proxy)
		wantLog string
	}{
		{"stops", (*testdb.Proxy).Refuse, "database is not available"},
		{"hangs", (*testdb.Proxy).Freeze, "no answer in time"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			proxy, databaseURL := testdb.NewProxy(t, newShop(t))
			model := modelFunc(func() string { tt.breakIt(proxy); return cartAnswer })
			handler, log := newHandlerWithModel(t, databaseURL, model)
			t.Cleanup(proxy.Thaw)      // before the pool closes, which waits for its connections
			waitUntilReady(t, handler) // otherwise a slow start could use up the time before the model is asked
			log.Reset()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/api/audience", strings.NewReader(`{"reader":{"provider":"mock"},"brief":"secret shoppers"}`)))

			checkResponse(t, rec, http.StatusServiceUnavailable, `{"error":"database_unavailable"}`)
			checkLog(t, log, tt.wantLog)
			if strings.Contains(log.String(), "secret") {
				t.Errorf("log = %q, which contains the brief", log)
			}
		})
	}
}

// newShop creates a database with two people in Istanbul who left a cart and one in Ankara who bought
// something. One in each city is reachable.
func newShop(t *testing.T) string {
	t.Helper()
	conn := testdb.ConnectWithTables(t)
	if _, err := conn.Exec(t.Context(), `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, phone, email_consent, email) VALUES
			(1, 'Test', 'One', 'Istanbul', '2025-01-01', true, '+900000000001', false, NULL),
			(2, 'Test', 'Two', 'Istanbul', '2025-01-01', false, '+900000000002', true, NULL),
			(3, 'Test', 'Three', 'Ankara', '2025-01-01', false, NULL, true, 'test@example.com');
		INSERT INTO shopping_events (user_id, kind, occurred_at, amount) VALUES
			(1, 'cart_add', now() - interval '1 day', 100),
			(2, 'cart_add', now() - interval '1 day', 100),
			(3, 'purchase', now() - interval '1 day', 100)`); err != nil {
		t.Fatalf("add people: %v", err)
	}
	return conn.Config().ConnString()
}
