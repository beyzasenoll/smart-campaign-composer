// Command setup prepares the database and exits.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/beyzasenoll/smart-campaign-composer/backend/migrations"
)

func main() {
	if err := run(context.Background(), os.Getenv); err != nil {
		slog.Error("setup failed", "error", err)
		os.Exit(1)
	}
	slog.Info("database is ready")
}

// run prepares the database in DATABASE_URL.
func run(ctx context.Context, getenv func(string) string) error {
	db, err := openDatabase(getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	return migrations.Up(ctx, db)
}

func openDatabase(url string) (*sql.DB, error) {
	if url == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("read DATABASE_URL: %w", err)
	}
	return stdlib.OpenDB(*config), nil
}
