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

// Store holds the latest snapshot and the report pages, ready to serve.
type Store struct {
	mu       sync.RWMutex
	snap     *Snapshot
	content  []byte
	body     []byte
	etag     string
	pages    map[string][]byte // name -> JSON of the page
	failedAt time.Time
}

// Set stores a fresh build; the version grows only when the content changed.
func (s *Store) Set(snap Snapshot, pages map[string]Page) error {
	content, err := json.Marshal(struct {
		Latest  *Latest   `json:"latest"`
		Reports []Summary `json:"reports"`
		Series  []Point   `json:"series"`
		Skipped []string  `json:"skipped"`
		Pages   map[string]Page
	}{snap.Latest, snap.Reports, snap.Series, snap.Skipped, pages})
	if err != nil {
		return err
	}
	rendered := make(map[string][]byte, len(pages))
	for name, p := range pages {
		if rendered[name], err = json.Marshal(p); err != nil {
			return err
		}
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
	s.snap, s.content, s.body, s.pages = &snap, content, body, rendered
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

// Page is the JSON of a report page; false when there is no such report.
func (s *Store) Page(name string) ([]byte, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pages[name]
	return p, ok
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
		h["quality_reports"] = len(s.snap.Reports)
		h["quality_skipped"] = len(s.snap.Skipped)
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
	Source   Source
	Store    *Store
	Interval time.Duration
	Timeout  time.Duration
	Logger   *slog.Logger
	Metrics  *Metrics
	Now      func() time.Time
	After    func(time.Duration) <-chan time.Time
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
	snap, pages, errs := Build(raw, now)
	for _, e := range errs {
		s.Logger.Warn("quality report skipped", "error", e)
	}
	if err := s.Store.Set(snap, pages); err != nil {
		s.Store.Fail(now)
		s.Metrics.result("error")
		return err
	}
	s.Metrics.synced(snap, now)
	s.Logger.Info("quality synced", "reports", len(snap.Reports), "skipped", len(snap.Skipped),
		"points", len(snap.Series), "quality_version", s.Store.Snapshot().Version)
	return nil
}

// Metrics of the quality reload.
type Metrics struct {
	syncs   *prometheus.CounterVec
	lastOK  prometheus.Gauge
	reports prometheus.Gauge
	skipped prometheus.Gauge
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
	}
	reg.MustRegister(m.syncs, m.lastOK, m.reports, m.skipped)
	return m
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
	m.reports.Set(float64(len(snap.Reports)))
	m.skipped.Set(float64(len(snap.Skipped)))
	m.lastOK.Set(float64(now.Unix()))
}

// Routes serves <base>/api/quality and <base>/api/quality/reports/:name.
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
		g.Match(server.ReadMethods, "/api/quality/reports/:name", func(c echo.Context) error {
			page, ok := store.Page(c.Param("name"))
			if !ok {
				return echo.NewHTTPError(http.StatusNotFound)
			}
			c.Response().Header().Set("Cache-Control", "no-cache")
			return c.JSONBlob(http.StatusOK, page)
		})
	}
}
