package main

import (
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// env returns a getenv function that only knows API_ADDR.
func env(addr string) func(string) string {
	return func(key string) string {
		if key == "API_ADDR" {
			return addr
		}
		return ""
	}
}

func TestListenAndServe(t *testing.T) {
	t.Parallel()

	// Port 0 lets the system pick a free port.
	ln, err := listen(env("127.0.0.1:0"))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go serve(ln)

	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestListenErrors(t *testing.T) {
	t.Parallel()

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy an address: %v", err)
	}
	t.Cleanup(func() { occupied.Close() })
	occupiedAddr := occupied.Addr().String()

	tests := []struct {
		name    string
		addr    string
		wantErr string
	}{
		{name: "address already in use", addr: occupiedAddr, wantErr: occupiedAddr},
		{name: "address not set", addr: "", wantErr: "API_ADDR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ln, err := listen(env(tt.addr))
			if err == nil {
				ln.Close()
				t.Fatalf("listen succeeded on %s, want an error", ln.Addr())
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
