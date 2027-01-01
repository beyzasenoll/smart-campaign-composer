// Command worker sends the messages of started campaigns. Any number of workers can run at the same time.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/delivery"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/health"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
	slog.Info("worker stopped")
}

// run sends messages until the context ends, and then finishes the current requests. Its server has only the health
// checks.
func run(ctx context.Context, getenv func(string) string) error {
	config, err := database.ParseURL(getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	provider := getenv("PROVIDER_URL")
	if provider == "" {
		return errors.New("PROVIDER_URL is not set")
	}
	addr := getenv("WORKER_ADDR")
	if addr == "" {
		return errors.New("WORKER_ADDR is not set")
	}
	db, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return database.SafeError(err)
	}
	defer db.Close()
	name, err := os.Hostname() // in Docker, the ID of the container
	if err != nil {
		return fmt.Errorf("read host name: %w", err)
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("open worker address: %w", err)
	}
	mux := http.NewServeMux()
	health.Handle(mux, db, slog.Default())
	server := &http.Server{Handler: mux}
	defer server.Close()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() { stop(server.Serve(ln)) }()

	slog.Info("worker started", "worker", name, "addr", ln.Addr().String())
	worker := &delivery.Worker{DB: db, Provider: provider, Name: name, Timing: delivery.DefaultTiming, Logger: slog.Default()}
	worker.Run(ctx)
	if err := context.Cause(ctx); !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return err // of the server
	}
	return nil
}
