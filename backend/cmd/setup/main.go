// Command setup prepares the database and exits.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/seed"
	"github.com/beyzasenoll/smart-campaign-composer/backend/migrations"
)

// setupLock is the PostgreSQL advisory lock that a running setup holds. The number is arbitrary, but
// nothing else in this database may use it.
const setupLock = 1

func main() {
	if err := run(context.Background(), os.Getenv); err != nil {
		slog.Error("setup failed", "error", err)
		os.Exit(1)
	}
	slog.Info("database is ready")
}

// run creates the tables in DATABASE_URL and fills them with fake customers. If another setup is
// running, it waits for that one and then finds nothing left to do.
func run(ctx context.Context, getenv func(string) string) error {
	poolConfig, err := database.ParseURL(getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	return database.SafeError(prepare(ctx, poolConfig.ConnConfig))
}

func prepare(ctx context.Context, config *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)

	// PostgreSQL releases the lock when the connection closes, even after a crash.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", setupLock); err != nil {
		return fmt.Errorf("wait for other setups: %w", err)
	}
	if err := createTables(ctx, config); err != nil {
		return err
	}
	return addFakeCustomers(ctx, conn)
}

func createTables(ctx context.Context, config *pgx.ConnConfig) error {
	db := stdlib.OpenDB(*config)
	defer db.Close()
	return migrations.Up(ctx, db)
}

func addFakeCustomers(ctx context.Context, conn *pgx.Conn) error {
	created, err := seed.Fill(ctx, conn, time.Now())
	if err != nil {
		return fmt.Errorf("add fake customers: %w", err)
	}
	if created {
		slog.Info("added fake customers")
	} else {
		slog.Info("customers already exist, nothing added")
	}
	return nil
}
