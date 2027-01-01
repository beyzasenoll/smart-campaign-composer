package campaign_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/campaign"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// The page waits for 12 seconds, so it gets this error and doesn't have to guess.
func TestTimeout(t *testing.T) {
	t.Parallel()

	db := testdb.Fake{Hangs: true}
	for name, request := range map[string]func(context.Context) error{
		"save": func(ctx context.Context) error {
			_, _, err := campaign.Save(ctx, db, "Hello", []byte(`{"answer":"everyone"}`), content.Draft{}, time.Now())
			return err
		},
		"edit": func(ctx context.Context) error {
			_, _, err := campaign.Edit(ctx, db, 1, 2, content.Draft{})
			return err
		},
		"approve": func(ctx context.Context) error {
			_, _, err := campaign.Approve(ctx, db, 1, 1, "Hello")
			return err
		},
		"cancel": func(ctx context.Context) error { return campaign.Cancel(ctx, db, 1) },
		"start":  func(ctx context.Context) error { return campaign.Start(ctx, db, 1, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				err := request(t.Context())
				if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took != 10*time.Second {
					t.Errorf("error = %v after %v, want a timeout after 10 seconds", err, took)
				}
			})
		})
	}
}
