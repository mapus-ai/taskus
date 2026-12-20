package main

import (
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mapus-ai/taskus/internal/board"
	"github.com/mapus-ai/taskus/internal/config"
)

// The interval of the done counters reaches the board source: without it every
// reload reads them again and the GraphQL budget of both stands is off.
func TestBoardSourceTakesCountersInterval(t *testing.T) {
	sourceOf := func(t *testing.T, cfg config.Config) *board.GitHubSource {
		t.Helper()
		got := boardSource(cfg, &http.Client{})
		src, ok := got.(*board.GitHubSource)
		if !ok {
			t.Fatalf("not a GitHub source: %T", got)
		}
		return src
	}

	cfg := config.Default()
	cfg.Board.CountersInterval = config.Duration{Duration: 7 * time.Minute}
	if got := sourceOf(t, cfg).CountersEvery; got != 7*time.Minute {
		t.Errorf("CountersEvery = %s, want the configured 7m", got)
	}

	for _, stand := range []string{"t", "prod"} {
		t.Run(stand, func(t *testing.T) {
			cfg, err := config.Load("../../deploy/config." + stand + ".yml")
			if err != nil {
				t.Fatal(err)
			}
			if got := sourceOf(t, cfg).CountersEvery; got != 5*time.Minute {
				t.Errorf("CountersEvery = %s, want 5m as in the budget", got)
			}
		})
	}
}

// The webhook is on only with a usable secret; a bad one turns it off, not
// the service.
func TestWebhookNeedsAUsableSecret(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	syncer := &board.Syncer{}
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, tc := range map[string]struct {
		file string
		on   bool
	}{
		"none":          {"", false},
		"missing":       {filepath.Join(dir, "nope"), false},
		"readable":      {write("open", strings.Repeat("a", 64)+"\n", 0o644), false},
		"short":         {write("short", "abc\n", 0o600), false},
		"good, newline": {write("good", strings.Repeat("a", 64)+"\n", 0o600), true},
	} {
		hook := webhook(config.GitHub{WebhookSecretFile: tc.file}, syncer, nil, logger)
		if (hook != nil) != tc.on {
			t.Errorf("%s: on=%v, want %v", name, hook != nil, tc.on)
		}
	}
}
