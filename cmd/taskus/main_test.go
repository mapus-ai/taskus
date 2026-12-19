package main

import (
	"net/http"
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
