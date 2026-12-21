package quality

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mapus-ai/taskus/internal/metrics"
	"github.com/mapus-ai/taskus/internal/server"
)

// Store holds the latest snapshot, ready to serve.
type Store struct {
	mu       sync.RWMutex
	snap     *Snapshot
	content  []byte
	body     []byte
	etag     string
	failedAt time.Time
}

// Set stores a fresh build; the version grows only when the content changed.
func (s *Store) Set(snap Snapshot) error {
	content, err := json.Marshal(struct {
		Latest *Latest `json:"latest"`
		Series []Point `json:"series"`
	}{snap.Latest, snap.Series})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap.Version = 1
	if s.snap != nil {
		snap.Version = s.snap.Version
		if !bytes.Equal(content, s.content) {
			snap.Version++
		}
	}
	body, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	s.snap, s.content, s.body = &snap, content, body
	s.etag = `"` + hex.EncodeToString(sum[:12]) + `"`
	s.failedAt = time.Time{}
	return nil
}

// Fail records a failed reload; the last good data stays.
func (s *Store) Fail(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failedAt = at
}

// JSON is the served snapshot and its ETag; nil before the first load.
func (s *Store) JSON() ([]byte, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.body, s.etag
}

// Snapshot is the latest snapshot; nil before the first load.
func (s *Store) Snapshot() *Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap
}

// Health adds the quality state to /healthz. Public: no error text.
func (s *Store) Health(h map[string]any) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h["quality_loaded"] = s.snap != nil
	if s.snap != nil {
		h["quality_reports"] = s.snap.Reports
		h["quality_skipped"] = len(s.snap.Skipped)
		h["quality_daily"] = s.snap.Daily
	}
	if !s.failedAt.IsZero() {
		h["quality_failed"] = true
		h["quality_failed_at"] = s.failedAt
	}
}

// firstRetry is the pause after a failed first load.
const firstRetry = time.Minute

// Syncer reloads the reports every Interval.
type Syncer struct {
	Source Source
	// Daily is the daily series from Prometheus; nil when not configured.
	Daily    *Daily
	Store    *Store
	Interval time.Duration
	Timeout  time.Duration
	Logger   *slog.Logger
	Metrics  *Metrics
	Now      func() time.Time
	After    func(time.Duration) <-chan time.Time

	// daily is the last good read of Daily: a failed read keeps it, so the
	// chart does not lose its days while Prometheus restarts.
	daily []Point
}

// Run loads at once and then every Interval until ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	after := s.After
	if after == nil {
		after = time.After
	}
	for {
		wait := s.Interval
		if err := s.Once(ctx); err != nil && s.Store.Snapshot() == nil {
			wait = firstRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-after(wait):
		}
	}
}

// Once reloads one time. A report that does not parse is skipped and
// logged; the others are served.
func (s *Syncer) Once(ctx context.Context) error {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	raw, err := s.Source.Fetch(ctx)
	if err != nil {
		s.Store.Fail(now)
		s.Metrics.result("error")
		s.Logger.Warn("quality sync failed", "error", err)
		return err
	}
	raw.Daily = s.readDaily(ctx, now)
	snap, errs := Build(raw, now)
	for _, e := range errs {
		s.Logger.Warn("quality report skipped", "error", e)
	}
	if err := s.Store.Set(snap); err != nil {
		s.Store.Fail(now)
		s.Metrics.result("error")
		return err
	}
	s.Metrics.synced(snap, now)
	s.Logger.Info("quality synced", "reports", snap.Reports, "skipped", len(snap.Skipped),
		"daily", snap.Daily, "points", len(snap.Series), "quality_version", s.Store.Snapshot().Version)
	return nil
}

// readDaily reads the daily series; on failure the last good one stays.
func (s *Syncer) readDaily(ctx context.Context, now time.Time) []Point {
	if s.Daily == nil {
		return nil
	}
	points, err := s.Daily.Fetch(ctx, now)
	if err != nil {
		s.Metrics.daily("error", len(s.daily))
		s.Logger.Warn("quality daily series failed, keeping the last one", "error", err, "kept", len(s.daily))
		return s.daily
	}
	s.daily = points
	s.Metrics.daily("ok", len(points))
	return points
}

// Metrics of the quality reload.
type Metrics struct {
	syncs   *prometheus.CounterVec
	lastOK  prometheus.Gauge
	reports prometheus.Gauge
	skipped prometheus.Gauge
	// The daily series from Prometheus (mapus#3303).
	dailyReads  *prometheus.CounterVec
	dailyPoints prometheus.Gauge
}

// NewMetrics registers the quality metrics.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	ns := metrics.Namespace
	m := &Metrics{
		syncs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: ns, Name: "quality_syncs_total", Help: "Reloads of the quality reports by result.",
		}, []string{"result"}),
		lastOK: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "quality_last_success_timestamp_seconds", Help: "Unix time of the last good reload.",
		}),
		reports: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "quality_reports", Help: "Reports served.",
		}),
		skipped: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "quality_reports_skipped", Help: "Reports whose index block does not parse.",
		}),
		dailyReads: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: ns, Name: "quality_daily_reads_total", Help: "Reads of the daily quality series from Prometheus by result.",
		}, []string{"result"}),
		dailyPoints: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "quality_daily_points", Help: "Daily points served (the last good read).",
		}),
	}
	reg.MustRegister(m.syncs, m.lastOK, m.reports, m.skipped, m.dailyReads, m.dailyPoints)
	return m
}

func (m *Metrics) daily(r string, points int) {
	if m != nil {
		m.dailyReads.WithLabelValues(r).Inc()
		m.dailyPoints.Set(float64(points))
	}
}

func (m *Metrics) result(r string) {
	if m != nil {
		m.syncs.WithLabelValues(r).Inc()
	}
}

func (m *Metrics) synced(snap Snapshot, now time.Time) {
	if m == nil {
		return
	}
	m.syncs.WithLabelValues("ok").Inc()
	m.reports.Set(float64(snap.Reports))
	m.skipped.Set(float64(len(snap.Skipped)))
	m.lastOK.Set(float64(now.Unix()))
}

// Routes serves <base>/api/quality.
func Routes(store *Store) func(g *echo.Group) {
	return func(g *echo.Group) {
		g.Match(server.ReadMethods, "/api/quality", func(c echo.Context) error {
			body, etag := store.JSON()
			h := c.Response().Header()
			h.Set("Cache-Control", "no-cache")
			if body == nil {
				h.Set("Retry-After", strconv.Itoa(int(firstRetry/time.Second)))
				return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": "quality is loading"})
			}
			h.Set("ETag", etag)
			if c.Request().Header.Get("If-None-Match") == etag {
				return c.NoContent(http.StatusNotModified)
			}
			return c.JSONBlob(http.StatusOK, body)
		})
	}
}
