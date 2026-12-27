package main

import (
	"strings"
	"testing"
)

// env returns a getenv function that only knows DATABASE_URL.
func env(databaseURL string) func(string) string {
	return func(key string) string {
		if key == "DATABASE_URL" {
			return databaseURL
		}
		return ""
	}
}

func TestRunErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		databaseURL string
		wantErr     string
	}{
		{name: "URL not set", databaseURL: "", wantErr: "DATABASE_URL is not set"},
		{name: "URL not valid", databaseURL: "postgres://planted-user:planted-password@planted-host:port/planted-db", wantErr: "DATABASE_URL is not a valid PostgreSQL URL"},
		// Nothing listens on port 1.
		{name: "database unreachable", databaseURL: "postgres://planted-user:planted-password@127.0.0.1:1/planted-db", wantErr: "connection refused"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := run(t.Context(), env(tt.databaseURL))
			if err == nil {
				t.Fatal("run succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantErr)
			}
			for _, secret := range []string{"planted", "127.0.0.1"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error contains connection details (%s): %q", secret, err)
				}
			}
		})
	}
}
