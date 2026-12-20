package board

import (
	"bufio"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

// Limits of the stream /events (plan 3286, step 3).
const (
	maxStreams      = 2000
	maxStreamsPerIP = 20
	// pulse keeps the connection (and nginx) awake and lets the page see
	// the stream is alive.
	pulse = 25 * time.Second
	// writeWithin bounds one write to a slow reader; the server's own write
	// timeout would cut every stream at 30 s, so it is moved on each write.
	writeWithin = 30 * time.Second
	// retryMs tells EventSource how soon to come back after a drop.
	retryMs = 5000
)

// gate counts open streams, in all and per address.
type gate struct {
	mu    sync.Mutex
	total int
	byIP  map[string]int
}

func (g *gate) enter(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.byIP == nil {
		g.byIP = map[string]int{}
	}
	if g.total >= maxStreams || g.byIP[ip] >= maxStreamsPerIP {
		return false
	}
	g.total++
	g.byIP[ip]++
	return true
}

func (g *gate) leave(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.total--
	if g.byIP[ip]--; g.byIP[ip] <= 0 {
		delete(g.byIP, ip)
	}
}

// events serves GET <base>/events: first a snapshot (or, after a drop, the
// events since Last-Event-ID), then every change as it comes, and a pulse.
func events(store *Store, g *gate, pulseEvery time.Duration) echo.HandlerFunc {
	return func(c echo.Context) error {
		ip := c.RealIP()
		if !g.enter(ip) {
			c.Response().Header().Set("Retry-After", "30")
			return echo.NewHTTPError(http.StatusTooManyRequests, "too many streams")
		}
		defer g.leave(ip)

		last := c.Request().Header.Get("Last-Event-ID")
		stream, first := store.Open(last)
		if stream == nil {
			c.Response().Header().Set("Retry-After", strconv.Itoa(int(firstRetry/time.Second)))
			return echo.NewHTTPError(http.StatusServiceUnavailable, "board is loading")
		}
		defer stream.Close()

		h := c.Response().Header()
		h.Set("Content-Type", "text/event-stream; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		// nginx: pass every event on at once.
		h.Set("X-Accel-Buffering", "no")
		c.Response().WriteHeader(http.StatusOK)

		rc := http.NewResponseController(c.Response().Writer)
		w := bufio.NewWriter(c.Response())
		send := func(write func()) error {
			if err := rc.SetWriteDeadline(time.Now().Add(writeWithin)); err != nil {
				return err
			}
			write()
			if err := w.Flush(); err != nil {
				return err
			}
			return rc.Flush()
		}
		put := func(events []Event) func() {
			return func() {
				for _, e := range events {
					_, _ = w.WriteString("id: " + e.ID + "\nevent: " + e.Name + "\ndata: ")
					_, _ = w.Write(e.Data)
					_, _ = w.WriteString("\n\n")
				}
			}
		}
		if err := send(func() {
			_, _ = w.WriteString("retry: " + strconv.Itoa(retryMs) + "\n\n")
			put(first)()
		}); err != nil {
			return nil
		}

		tick := time.NewTicker(pulseEvery)
		defer tick.Stop()
		ctx := c.Request().Context()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
				// A named event without an id: the page sees it (a comment
				// would be invisible to EventSource) and the resume point
				// stays where it was.
				if err := send(func() { _, _ = w.WriteString("event: ping\ndata: {}\n\n") }); err != nil {
					return nil
				}
			case <-stream.Wake():
				if err := send(put(stream.Next())); err != nil {
					return nil
				}
			}
		}
	}
}
