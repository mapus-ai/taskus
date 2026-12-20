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

// Syncer reloads the whole board on a period (the reconciliation of the
// plan) and, between reloads, rereads the items webhooks name (Poke). Both
// run in the one loop of Run, so the last read board needs no lock.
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
	// Gather is how long pokes are collected into one reread; hookGather
	// when zero.
	Gather time.Duration

	pokes chan Poke
	// raw is the board as last read: a full reload, patched by rereads.
	raw *Raw
}

// Poke asks to reread what a webhook named.
type Poke struct {
	Targets []Target
	// Counters: an issue closed or reopened, the done counters changed.
	Counters bool
}

// Rereader is a source that can reread single items (GitHubSource).
type Rereader interface {
	Reread(ctx context.Context, targets []Target) (Reread, error)
	Counters(ctx context.Context, now time.Time) (Raw, error)
}

const (
	// hookGather: GitHub sends several deliveries for one change (the
	// issue, its item, its parent); one reread takes them all.
	hookGather = time.Second
	// pokeQueue bounds the pokes waiting; when full, a poke is dropped and
	// the next reload catches the change.
	pokeQueue = 256
	// maxTargets bounds one reread (nodes(ids:) takes up to 100 ids).
	maxTargets = 100
)

// Poke hands a webhook's targets to the loop; false when the queue is full.
func (s *Syncer) Poke(p Poke) bool {
	select {
	case s.queue() <- p:
		return true
	default:
		return false
	}
}

func (s *Syncer) queue() chan Poke {
	if s.pokes == nil {
		s.pokes = make(chan Poke, pokeQueue)
	}
	return s.pokes
}

// firstRetry is the pause after a failed first load: the page has nothing
// to show yet, so it should not wait a whole interval.
const firstRetry = 10 * time.Second

// Run loads at once and then every Interval until ctx ends; pokes between
// reloads are reread at once and do not move the next reload.
func (s *Syncer) Run(ctx context.Context) {
	after := s.After
	if after == nil {
		after = time.After
	}
	pokes := s.queue()
	for {
		wait := s.Interval
		if err := s.Once(ctx); err != nil && s.Store.Snapshot() == nil {
			wait = firstRetry
		}
		due := after(wait)
	loop:
		for {
			select {
			case <-ctx.Done():
				return
			case <-due:
				break loop
			case p := <-pokes:
				s.reread(ctx, s.gather(ctx, p))
			}
		}
	}
}

// gather collects the pokes of the next moment into one.
func (s *Syncer) gather(ctx context.Context, first Poke) Poke {
	all := first
	window := s.Gather
	if window == 0 {
		window = hookGather
	}
	timer := time.NewTimer(window)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return all
		case <-timer.C:
			return all
		case p := <-s.pokes:
			all.Targets = append(all.Targets, p.Targets...)
			all.Counters = all.Counters || p.Counters
		}
	}
}

// reread applies a webhook's targets to the last read board. A source that
// cannot reread (a file in development) reloads in full instead.
func (s *Syncer) reread(ctx context.Context, p Poke) {
	rr, ok := s.Source.(Rereader)
	if !ok || s.raw == nil {
		_ = s.Once(ctx)
		return
	}
	targets := unique(p.Targets)
	if len(targets) > maxTargets {
		_ = s.Once(ctx)
		return
	}
	now := s.now()
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	start := time.Now()
	raw := *s.raw
	cost := 0
	if len(targets) > 0 {
		read, err := rr.Reread(ctx, targets)
		if err != nil {
			// The change must not wait for the next reload: reload now.
			s.Metrics.reread("error", 0)
			s.Logger.Warn("board reread failed, reloading", "error", err, "targets", len(targets))
			_ = s.Once(ctx)
			return
		}
		raw = Patch(raw, read)
		cost = read.Cost
	}
	if p.Counters {
		c, err := rr.Counters(ctx, now)
		if err != nil {
			s.Metrics.reread("error", cost)
			s.Logger.Warn("board counters reread failed", "error", err)
			return
		}
		raw.DoneTotal, raw.RecentClosed = c.DoneTotal, c.RecentClosed
		cost += c.Cost
		if c.Remaining > 0 {
			raw.Remaining = c.Remaining
		}
	}
	changes, err := s.Store.Set(Build(raw, s.Cfg, now))
	if err != nil {
		s.Metrics.reread("error", cost)
		return
	}
	s.raw = &raw
	s.Metrics.reread("ok", cost)
	s.Metrics.changed("hook", changes)
	s.Logger.Info("board reread", "targets", len(targets), "counters", p.Counters, "changes", changes,
		"board_version", s.Store.Snapshot().Version, "graphql_cost", cost, "graphql_remaining", raw.Remaining,
		"duration_ms", time.Since(start).Milliseconds())
}

func unique(targets []Target) []Target {
	seen := make(map[Target]bool, len(targets))
	out := make([]Target, 0, len(targets))
	for _, t := range targets {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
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
	s.raw = &raw
	before := s.Store.Snapshot()
	changes, err := s.Store.Set(snap)
	if err != nil {
		s.Store.Fail(now)
		s.Metrics.observe("error", elapsed, raw, nil)
		return err
	}
	after := s.Store.Snapshot()
	s.Metrics.observe("ok", elapsed, raw, after)
	s.Metrics.changed("sync", changes)
	changed := before == nil || before.Version != after.Version
	s.Logger.Info("board synced",
		"board_version", after.Version, "changed", changed, "changes", changes, "cards", len(raw.Items),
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

// Routes serves the snapshot at <base>/api/board and the stream of changes
// at <base>/events.
func Routes(store *Store) func(g *echo.Group) {
	return func(g *echo.Group) {
		g.GET("/events", events(store, &gate{}, pulse))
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
	changes   *prometheus.CounterVec
	hooks     *prometheus.CounterVec
	rereads   *prometheus.CounterVec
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
	m.changes = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "board_changes_total",
		Help: "Card changes sent to the pages, by what found them: hook (webhook) or sync (full reload; " +
			"with webhooks on, these are the changes the webhooks missed).",
	}, []string{"source"})
	m.hooks = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "webhook_deliveries_total", Help: "Webhook deliveries by result.",
	}, []string{"result"})
	m.rereads = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "board_rereads_total", Help: "Rereads of items named by webhooks, by result.",
	}, []string{"result"})
	reg.MustRegister(m.syncs, m.duration, m.lastOK, m.cards, m.cost, m.remaining, m.version, m.changes, m.hooks, m.rereads)
	return m
}

func (m *Metrics) reread(result string, cost int) {
	if m == nil {
		return
	}
	m.rereads.WithLabelValues(result).Inc()
	m.cost.Add(float64(cost))
}

func (m *Metrics) changed(source string, n int) {
	if m == nil {
		return
	}
	m.changes.WithLabelValues(source).Add(float64(n))
}

func (m *Metrics) hook(result string) {
	if m == nil {
		return
	}
	m.hooks.WithLabelValues(result).Inc()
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
