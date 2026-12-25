package face

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/mapus-ai/taskus/internal/board"
	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/quality"
	"github.com/mapus-ai/taskus/internal/server"
	"github.com/mapus-ai/taskus/internal/site"
)

// Event names in the stream of the board.
const (
	StatusEvent = "status"
	FaceEvent   = "face.event"
)

// Service counts the state again every interval from what the stores hold,
// and sends it on when it changed. Counting is cheap (the stores are in
// memory); the interval also moves the numbers that change with time alone
// (the hours since the release, a source that has gone silent).
type Service struct {
	Board   *board.Store
	Quality *quality.Store
	Site    *site.Store
	Levels  []config.Level
	// Done are the statuses of finished tasks: they are not open.
	Done   []string
	Logger *slog.Logger

	mu    sync.RWMutex
	cur   *Status
	facts facts
	body  []byte
	etag  string
}

// Run counts at once and then every interval until ctx ends.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := s.Once(time.Now()); err != nil {
			s.Logger.Error("face", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Once counts the state; a change goes to the stream of the board, with the
// events it tells. Nothing happens before the board has loaded.
func (s *Service) Once(now time.Time) error {
	b := s.Board.Snapshot()
	if b == nil {
		return nil
	}
	metrics, f := count(b, s.Quality.Snapshot(), s.Site.Health(now), now, s.Levels, s.Done)

	s.mu.Lock()
	defer s.mu.Unlock()
	var events []Event
	if s.cur != nil {
		events = told(s.facts, f, now)
	}
	s.facts = f
	if s.cur != nil && len(events) == 0 && sameMetrics(s.cur.Metrics, metrics) {
		return nil
	}
	next := Status{Version: 1, At: now.UTC(), Metrics: metrics, Events: []Event{}}
	if s.cur != nil {
		next.Version = s.cur.Version + 1
		next.Events = append(next.Events, s.cur.Events...)
	}
	next.Events = append(next.Events, events...)
	if len(next.Events) > recent {
		next.Events = next.Events[len(next.Events)-recent:]
	}
	body, err := json.Marshal(next)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	s.cur, s.body, s.etag = &next, body, `"`+hex.EncodeToString(sum[:12])+`"`
	if _, err := s.Board.SetSide(StatusEvent, next); err != nil {
		return err
	}
	for _, e := range events {
		if err := s.Board.Push(FaceEvent, e); err != nil {
			return err
		}
	}
	return nil
}

func sameMetrics(a, b []Metric) bool {
	return slices.EqualFunc(a, b, func(x, y Metric) bool {
		eq := func(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
		return eq(x.Value, y.Value) && eq(x.Warn, y.Warn) && eq(x.Crit, y.Crit) && x.LowerIsWorse == y.LowerIsWorse &&
			x.Code == y.Code && x.Level == y.Level && x.Label == y.Label && x.Source == y.Source
	})
}

// JSON is the served state and its ETag; nil before the first count.
func (s *Service) JSON() (body []byte, etag string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.body, s.etag
}

// retryAfter is how soon to ask again before the first count.
const retryAfter = 15 * time.Second

// Routes serves the state at <base>/api/status; the stream is the board's
// <base>/events (events "status" and "face.event").
func Routes(s *Service) func(g *echo.Group) {
	return func(g *echo.Group) {
		g.Match(server.ReadMethods, "/api/status", func(c echo.Context) error {
			body, etag := s.JSON()
			h := c.Response().Header()
			h.Set("Cache-Control", "no-cache")
			if body == nil {
				h.Set("Retry-After", strconv.Itoa(int(retryAfter/time.Second)))
				return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "status is loading"})
			}
			h.Set("ETag", etag)
			if c.Request().Header.Get("If-None-Match") == etag {
				return c.NoContent(http.StatusNotModified)
			}
			return c.JSONBlob(http.StatusOK, body)
		})
	}
}
