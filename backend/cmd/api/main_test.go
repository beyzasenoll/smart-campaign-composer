package main

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
)

// Nothing listens on port 1, so this database is always down.
const downURL = "postgres://planted-user:planted-password@127.0.0.1:1/planted-db"

// TestMain lets a test start this test program again as the real API.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_API") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// env returns a getenv function that only knows API_ADDR.
func env(addr string) func(string) string {
	return func(key string) string {
		if key == "API_ADDR" {
			return addr
		}
		return ""
	}
}

func TestProgramStartsWhileDatabaseIsDown(t *testing.T) {
	t.Parallel()

	program, err := os.Executable()
	if err != nil {
		t.Fatalf("find the test program: %v", err)
	}
	// Stopping the program also ends the reads from its log below.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program)
	// Port 0 lets the system pick a free port, which the program logs.
	cmd.Env = append(os.Environ(), "RUN_AS_API=1", "API_ADDR=127.0.0.1:0", "DATABASE_URL="+downURL)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the API: %v", err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})

	log := bufio.NewScanner(stderr)
	log.Scan()
	_, addr, found := strings.Cut(log.Text(), "addr=")
	if !found {
		t.Fatalf("first log line = %q, want the address of the API", log.Text())
	}

	client := http.Client{Timeout: 2 * time.Second}
	for path, want := range map[string]int{
		"/healthz": http.StatusOK,
		"/readyz":  http.StatusServiceUnavailable,
	} {
		resp, err := client.Get("http://" + addr + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s: status = %d, want %d", path, resp.StatusCode, want)
		}
	}

	log.Scan()
	if !strings.Contains(log.Text(), "connection refused") {
		t.Errorf("second log line = %q, want the reason", log.Text())
	}
	if strings.Contains(log.Text(), "planted") {
		t.Errorf("log contains connection details: %q", log.Text())
	}
}

func TestChooseModel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		key, model string
		want       string // empty for the mock
	}{
		{"no key", "", "", ""},
		{"no key, but a model", "", "claude-opus-5-6", ""},
		{"blank key", " \n", "", ""},
		{"key", "planted-key", "", "claude-sonnet-5-6"},
		{"key and model", "planted-key", "claude-opus-5-6", "claude-opus-5-6"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			model, name := chooseModel(func(key string) string {
				return map[string]string{"ANTHROPIC_API_KEY": tt.key, "CLAUDE_MODEL": tt.model}[key]
			}, slog.New(slog.DiscardHandler))
			if name != tt.want {
				t.Errorf("name = %q, want %q", name, tt.want)
			}
			if _, isMock := model.(llm.Mock); isMock != (tt.want == "") {
				t.Errorf("model = %T for the name %q", model, name)
			}
			if _, isClaude := model.(*llm.Claude); isClaude != (tt.want != "") {
				t.Errorf("model = %T for the name %q", model, name)
			}
		})
	}
}

func TestRunNeedsDatabaseURL(t *testing.T) {
	t.Parallel()

	err := run(env("127.0.0.1:0"))
	if err == nil || err.Error() != "DATABASE_URL is not set" {
		t.Errorf("error = %v, want DATABASE_URL is not set", err)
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
