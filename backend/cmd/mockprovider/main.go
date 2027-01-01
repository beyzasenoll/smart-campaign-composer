// Command mockprovider is a fake SMS and email provider. It sends nothing.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/provider"
)

func main() {
	if err := run(os.Getenv); err != nil {
		slog.Error("mock provider stopped", "error", err)
		os.Exit(1)
	}
}

func run(getenv func(string) string) error {
	config, err := database.ParseURL(getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	shares, err := readShares(getenv)
	if err != nil {
		return err
	}
	behavior, err := shares.Behavior()
	if err != nil {
		return err
	}
	addr := getenv("PROVIDER_ADDR")
	if addr == "" {
		return errors.New("PROVIDER_ADDR is not set")
	}
	db, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return database.SafeError(err)
	}
	defer db.Close()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("open provider address: %w", err)
	}
	slog.Info("mock provider started", "addr", ln.Addr().String(), "shares", shares)
	return http.Serve(ln, provider.New(db, behavior, slog.Default()))
}

func readShares(getenv func(string) string) (provider.Shares, error) {
	var shares provider.Shares
	for _, s := range []struct {
		name, value string
		share       *float64
	}{
		{"PROVIDER_ERROR_PERCENT", getenv("PROVIDER_ERROR_PERCENT"), &shares.Error},
		{"PROVIDER_THROTTLED_PERCENT", getenv("PROVIDER_THROTTLED_PERCENT"), &shares.Throttled},
		{"PROVIDER_REJECTED_PERCENT", getenv("PROVIDER_REJECTED_PERCENT"), &shares.Rejected},
		{"PROVIDER_LOST_PERCENT", getenv("PROVIDER_LOST_PERCENT"), &shares.Lost},
		{"PROVIDER_SILENT_PERCENT", getenv("PROVIDER_SILENT_PERCENT"), &shares.Silent},
		{"PROVIDER_SLOW_PERCENT", getenv("PROVIDER_SLOW_PERCENT"), &shares.Slow},
	} {
		share, err := strconv.ParseFloat(s.value, 64)
		if err != nil {
			return shares, errors.New(s.name + " is not a number")
		}
		*s.share = share
	}
	return shares, nil
}
