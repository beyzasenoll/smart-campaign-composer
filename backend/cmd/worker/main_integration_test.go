//go:build integration

package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/testdb"
)

// TestMain lets a test start this test program again as the real worker, because a signal goes to a whole process.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_WORKER") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// Docker stops a container with SIGTERM.
func TestProgramFinishesItsRequestsWhenStopped(t *testing.T) {
	t.Parallel()

	db := testdb.ConnectWithTables(t)
	if _, err := db.Exec(t.Context(), `
		INSERT INTO users (id, first_name, last_name, city, signup_date, sms_consent, phone, email_consent)
		VALUES (1, 'Ada', 'A', 'Istanbul', '2025-01-01', true, '+900000000001', false);
		INSERT INTO campaigns (brief, audience, audience_at, sms, subject, body, recipients, approved_at, started_at)
		VALUES ('brief', '{}', now(), 'sms', 'subject', 'body', '', now(), now());
		INSERT INTO messages (campaign_id, user_id, channel, address, body, next_attempt_at)
		VALUES (1, 1, 'sms', '+900000000001', 'Hi Ada', 'infinity')`); err != nil {
		t.Fatal(err)
	}
	arrived, stopping := make(chan struct{}, 10), make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-stopping
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, `{"id":"1"}`)
	}))
	t.Cleanup(provider.Close)

	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program)
	cmd.Env = append(os.Environ(), "RUN_AS_WORKER=1", "WORKER_ADDR=127.0.0.1:0", "PROVIDER_URL="+provider.URL, "DATABASE_URL="+db.Config().ConnString())
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	log := bufio.NewReader(stderr)
	first, _ := log.ReadString('\n')
	_, addr, found := strings.Cut(strings.TrimSpace(first), "addr=")
	if !found {
		close(stopping)
		t.Fatalf("first log line = %q, want the address", first)
	}
	ask := func(path string) int {
		response, err := http.Get("http://" + addr + path)
		if err != nil {
			close(stopping)
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	if got := ask("/healthz"); got != http.StatusOK {
		t.Errorf("/healthz: status = %d, want 200", got)
	}
	// It waits only a second for the database, and the first connection can take longer. The program ends after a
	// minute, and then this fails.
	for ask("/readyz") != http.StatusOK {
		time.Sleep(50 * time.Millisecond)
	}

	if _, err := db.Exec(t.Context(), "UPDATE messages SET next_attempt_at = now()"); err != nil {
		close(stopping)
		t.Fatal(err)
	}
	<-arrived
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	close(stopping)
	rest, _ := io.ReadAll(log)
	if err := cmd.Wait(); err != nil {
		t.Errorf("the worker ended with %v, want success. Log:\n%s", err, rest)
	}
	var status string
	if err := db.QueryRow(t.Context(), "SELECT status FROM messages").Scan(&status); err != nil || status != "sent" {
		t.Errorf("status = %q, %v, want sent", status, err)
	}
	if strings.Contains(first+string(rest), provider.URL) {
		t.Errorf("the log contains the address of the provider:\n%s%s", first, rest)
	}
}

func TestRunNeedsSettings(t *testing.T) {
	t.Parallel()

	all := map[string]string{"WORKER_ADDR": "127.0.0.1:0", "PROVIDER_URL": "http://127.0.0.1:1", "DATABASE_URL": "postgres://planted@127.0.0.1:1/planted"}
	for missing := range all {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := run(ctx, func(name string) string {
			if name == missing {
				return ""
			}
			return all[name]
		})
		cancel()
		if want := missing + " is not set"; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %s", err, want)
		}
	}
}
