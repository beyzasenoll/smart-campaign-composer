// Command api serves the HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/api"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
)

func main() {
	if err := run(os.Getenv); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

// run serves the API until it fails. It also starts while the database is down, because the pool
// connects only when it's used.
func run(getenv func(string) string) error {
	config, err := database.ParseURL(getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	db, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return database.SafeError(err)
	}
	defer db.Close()

	ln, err := listen(getenv)
	if err != nil {
		return err
	}
	slog.Info("API started", "addr", ln.Addr().String())
	return http.Serve(ln, api.NewHandler(db, llm.Mock{}, slog.Default()))
}

// listen opens the address in API_ADDR. An empty address is an error, because Go would otherwise
// pick a random port.
func listen(getenv func(string) string) (net.Listener, error) {
	addr := getenv("API_ADDR")
	if addr == "" {
		return nil, errors.New("API_ADDR is not set")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("open API address: %w", err)
	}
	return ln, nil
}
