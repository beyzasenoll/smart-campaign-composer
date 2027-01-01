// Command eval sends the eval briefs to Claude and saves the results. This costs money. Start it with
// `make eval`, which gives it a database of its own.
package main

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/beyzasenoll/smart-campaign-composer/backend/evals"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/database"
	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/llm"
)

// errNoKey stops a run before anything is sent. The mock can't take over, because it isn't what we measure.
var errNoKey = errors.New("ANTHROPIC_API_KEY is not set, so Claude can't be asked")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout, "."); err != nil {
		fmt.Fprintln(os.Stderr, "Evals stopped:", err)
		os.Exit(1)
	}
}

// run asks Claude about the audience briefs. It saves a report in the folder, even if it is stopped halfway.
func run(ctx context.Context, getenv func(string) string, out io.Writer, folder string) error {
	key := strings.TrimSpace(getenv("ANTHROPIC_API_KEY"))
	if key == "" {
		return errNoKey
	}
	config, err := database.ParseURL(getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	db, err := pgx.ConnectConfig(ctx, config.ConnConfig)
	if err != nil {
		return database.SafeError(err)
	}
	defer db.Close(context.WithoutCancel(ctx))

	name := cmp.Or(getenv("CLAUDE_MODEL"), llm.DefaultModel)
	claude := llm.NewClaude(key, name, slog.Default())
	recorder := &evals.Recorder{Model: claude}
	claude.OnReply = recorder.Reply
	report, err := evals.RunAudience(ctx, out, db, recorder, name, time.Now())
	if len(report.Results) > 0 {
		if saveErr := save(report, out, folder); saveErr != nil {
			return saveErr
		}
	}
	return err
}

func save(report evals.Report, out io.Writer, folder string) error {
	data, err := json.Marshal(report, jsontext.WithIndent("  "))
	if err != nil {
		return fmt.Errorf("write the report: %w", err)
	}
	name := "audience-" + report.Date.UTC().Format("2006-01-02-150405") + ".json"
	if err := os.WriteFile(filepath.Join(folder, name), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("save the report: %w", err)
	}
	fmt.Fprintln(out, "Saved in backend/evals/results/"+name)
	return nil
}
