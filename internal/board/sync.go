package board

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/metrics"
	"github.com/mapus-ai/taskus/internal/server"
)

// Syncer reloads the whole board on a period. It is the reconciliation of
// the plan: until webhooks arrive (step 3) it is the only way changes come in.
type Syncer struct {
	Source   Source
	Store    *Store
	Cfg      config.Board
	Interval time.Duration
	Timeout  time.Duration
	Logger   *slog.Logger
	Metrics  *Metrics
	Now      func() time.Time
	// After is the pause between loads; time.After when nil (tests).
	After func(time.Duration) <-chan time.Time
}

// firstRetry is the pause after a failed first load: the page has nothing
// to show yet, so it should not wait a whole interval.
const firstRetry = 10 * time.Second

// Run loads at once and then every Interval until ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	for {
		wait := s.Interval
		if err := s.Once(ctx); err != nil && s.Store.Snapshot() == nil {
			wait = firstRetry
		}
		after := s.After
		if after == nil {
			after = time.After
		}
		select {
		case <-ctx.Done():
			return
		case <-after(wait):
		}
	}
}

// Once reloads the board one time.
func (s *Syncer) Once(ctx context.Context) error {
	now := s.now()
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	start := time.Now()
	raw, err := s.Source.Fetch(ctx, now)
	elapsed := time.Since(start)
	if err != nil {
		s.Store.Fail(now)
		s.Metrics.observe("error", elapsed, raw, nil)
		s.Logger.Warn("board sync failed", "error", err, "duration_ms", elapsed.Milliseconds())
		return err
	}
	snap := Build(raw, s.Cfg, now)
	before := s.Store.Snapshot()
	if err := s.Store.Set(snap); err != nil {
		s.Store.Fail(now)
		s.Metrics.observe("error", elapsed, raw, nil)
		return err
	}
	after := s.Store.Snapshot()
	s.Metrics.observe("ok", elapsed, raw, after)
	changed := before == nil || before.Version != after.Version
	s.Logger.Info("board synced",
		"board_version", after.Version, "changed", changed, "cards", len(raw.Items),
		"graphql_cost", raw.Cost, "graphql_remaining", raw.Remaining,
		"duration_ms", elapsed.Milliseconds())
	return nil
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Routes serves the snapshot at <base>/api/board.
func Routes(store *Store) func(g *echo.Group) {
	return func(g *echo.Group) {
		g.Match(server.ReadMethods, "/api/board", func(c echo.Context) error {
			body, etag := store.JSON()
			h := c.Response().Header()
			h.Set("Cache-Control", "no-cache")
			if body == nil {
				h.Set("Retry-After", strconv.Itoa(int(firstRetry/time.Second)))
				return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "board is loading"})
			}
			h.Set("ETag", etag)
			if c.Request().Header.Get("If-None-Match") == etag {
				return c.NoContent(http.StatusNotModified)
			}
			return c.JSONBlob(http.StatusOK, body)
		})
	}
}

// Metrics of the board reload.
type Metrics struct {
	syncs     *prometheus.CounterVec
	duration  prometheus.Histogram
	lastOK    prometheus.Gauge
	cards     *prometheus.GaugeVec
	cost      prometheus.Counter
	remaining prometheus.Gauge
	version   prometheus.Gauge
}

// NewMetrics registers the board metrics.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	ns := metrics.Namespace
	m := &Metrics{
		syncs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: ns, Name: "board_syncs_total", Help: "Full reloads of the board by result.",
		}, []string{"result"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: ns, Name: "board_sync_duration_seconds", Help: "Time of a full reload.",
			Buckets: []float64{.5, 1, 2, 4, 8, 15, 30, 60},
		}),
		lastOK: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "board_last_success_timestamp_seconds", Help: "Unix time of the last good reload.",
		}),
		cards: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: ns, Name: "board_cards", Help: "Cards per visible column.",
		}, []string{"status"}),
		cost: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: ns, Name: "github_graphql_cost_total", Help: "GraphQL points spent.",
		}),
		remaining: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "github_graphql_remaining", Help: "GraphQL points left in the current hour.",
		}),
		version: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "board_version", Help: "Version of the board content.",
		}),
	}
	reg.MustRegister(m.syncs, m.duration, m.lastOK, m.cards, m.cost, m.remaining, m.version)
	return m
}

func (m *Metrics) observe(result string, d time.Duration, raw Raw, snap *Snapshot) {
	if m == nil {
		return
	}
	m.syncs.WithLabelValues(result).Inc()
	m.duration.Observe(d.Seconds())
	m.cost.Add(float64(raw.Cost))
	if raw.Remaining > 0 {
		m.remaining.Set(float64(raw.Remaining))
	}
	if snap == nil {
		return
	}
	m.lastOK.Set(float64(snap.LoadedAt.Unix()))
	m.version.Set(float64(snap.Version))
	for _, c := range snap.Columns {
		m.cards.WithLabelValues(c.Status).Set(float64(c.Count))
	}
}
