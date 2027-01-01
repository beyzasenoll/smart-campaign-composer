package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/evals"
)

func TestRunNeedsKey(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"", " \n"} {
		var out bytes.Buffer
		folder := t.TempDir()
		// Without a database address, going any further would give another error.
		getenv := func(name string) string { return map[string]string{"ANTHROPIC_API_KEY": key}[name] }
		if err := run(t.Context(), []string{"drafts"}, getenv, &out, folder); !errors.Is(err, errNoKey) {
			t.Errorf("key %q: error = %v, want %v", key, err, errNoKey)
		}
		files, err := os.ReadDir(folder)
		if err != nil || len(files) > 0 || out.Len() > 0 {
			t.Errorf("key %q: %d files, %v and output %q, want nothing", key, len(files), err, &out)
		}
	}
}

func TestRunNeedsSet(t *testing.T) {
	t.Parallel()

	getenv := func(name string) string { return map[string]string{"ANTHROPIC_API_KEY": "planted-key"}[name] }
	for _, args := range [][]string{nil, {""}, {"all"}, {"drafts", "audience"}} {
		var out bytes.Buffer
		if err := run(t.Context(), args, getenv, &out, t.TempDir()); !errors.Is(err, errNoSet) || out.Len() > 0 {
			t.Errorf("arguments %q: error = %v and output %q, want %v", args, err, &out, errNoSet)
		}
	}
}

func TestSave(t *testing.T) {
	t.Parallel()

	cost := 0.005
	report := evals.Report{
		Kind: evals.Drafts, Date: time.Date(2027, 1, 1, 12, 30, 5, 0, time.UTC), Model: "claude-sonnet-5-6", Effort: "medium", PromptVersion: "12345678",
		Results: []evals.Result{{Name: "a", Brief: "b", Grade: evals.Right, Requests: []evals.Request{
			{Answer: "c", StopReason: "end_turn", InputTokens: 1, OutputTokens: 2, CostUSD: &cost, Seconds: 1.5},
		}}},
	}
	folder := t.TempDir()
	if err := save(report, &bytes.Buffer{}, folder); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(folder, "drafts-2027-01-01-123005.json"))
	if err != nil {
		t.Fatalf("read the report: %v", err)
	}
	var got struct {
		Date          time.Time `json:"date"`
		Model         string    `json:"model"`
		Effort        string    `json:"effort"`
		PromptVersion string    `json:"promptVersion"`
		Results       []struct {
			Grade    string           `json:"grade"`
			Requests []map[string]any `json:"requests"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("read the report: %v", err)
	}
	if !got.Date.Equal(report.Date) || got.Model != report.Model || got.Effort != "medium" || got.PromptVersion != "12345678" {
		t.Errorf("report = %+v, want %+v", got, report)
	}
	if len(got.Results) != 1 || got.Results[0].Grade != "right" || len(got.Results[0].Requests) != 1 {
		t.Fatalf("results = %+v, want one with its grade and one request", got.Results)
	}
	for _, name := range []string{"answer", "inputTokens", "outputTokens", "costUsd", "seconds"} {
		if got.Results[0].Requests[0][name] == nil {
			t.Errorf("the request has no %s: %s", name, data)
		}
	}
}
