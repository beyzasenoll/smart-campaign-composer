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

	const password = "planted-password"
	tests := []struct {
		name        string
		databaseURL string
		wantErr     string
	}{
		{name: "URL not set", databaseURL: "", wantErr: "DATABASE_URL is not set"},
		{name: "URL not valid", databaseURL: "postgres://app:" + password + "@localhost:port/app", wantErr: "DATABASE_URL"},
		// Nothing listens on port 1.
		{name: "database unreachable", databaseURL: "postgres://app:" + password + "@127.0.0.1:1/app", wantErr: "connect"},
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
			if strings.Contains(err.Error(), password) {
				t.Errorf("error contains the password: %q", err)
			}
		})
	}
}
