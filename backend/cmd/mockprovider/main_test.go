package main

import (
	"strings"
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/provider"
)

func env(changes map[string]string) func(string) string {
	all := map[string]string{
		"DATABASE_URL":               "postgres://planted@127.0.0.1:1/planted",
		"PROVIDER_ADDR":              "127.0.0.1:0",
		"PROVIDER_ERROR_PERCENT":     "3",
		"PROVIDER_THROTTLED_PERCENT": "0.2",
		"PROVIDER_REJECTED_PERCENT":  "1",
		"PROVIDER_LOST_PERCENT":      "2",
		"PROVIDER_SILENT_PERCENT":    "0",
		"PROVIDER_SLOW_PERCENT":      "4",
	}
	for name, value := range changes {
		all[name] = value
	}
	return func(name string) string { return all[name] }
}

func TestReadShares(t *testing.T) {
	t.Parallel()

	got, err := readShares(env(nil))
	if want := (provider.Shares{Error: 3, Throttled: 0.2, Rejected: 1, Lost: 2, Slow: 4}); err != nil || got != want {
		t.Errorf("shares = %+v, %v, want %+v", got, err, want)
	}
}

func TestRunRefusesWrongSettings(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		setting, value, want string
	}{
		"no database":   {"DATABASE_URL", "", "DATABASE_URL is not set"},
		"no address":    {"PROVIDER_ADDR", "", "PROVIDER_ADDR is not set"},
		"no share":      {"PROVIDER_LOST_PERCENT", "", "PROVIDER_LOST_PERCENT is not a number"},
		"not a number":  {"PROVIDER_ERROR_PERCENT", "3%", "PROVIDER_ERROR_PERCENT is not a number"},
		"less than 0":   {"PROVIDER_SILENT_PERCENT", "-1", "less than 0"},
		"more than 100": {"PROVIDER_REJECTED_PERCENT", "99", "more than 100%"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := run(env(map[string]string{tt.setting: tt.value})); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
