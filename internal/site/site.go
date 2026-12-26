// Package site reads the health of mapus.ai from Prometheus of buddy for the
// face of the board (mapus#3416): the share of failed requests, the page
// latency and the time of the last release (mapus#3423, lib/web_metrics.py).
//
// The service reaches Prometheus only through a narrow nginx server on the
// host (internal/quality, Daily): GET of a bare metric name, no selectors and
// no functions. So the stand is picked here, by the label env.
//
// Silence is not health: a number that did not come is nil, never zero.
package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The gauges; the first three are over the last 15 minutes. The exporter has
// no series for what it cannot tell.
const (
	metricRequests = "mapus_web_requests"
	metricErrors   = "mapus_web_errors_percent"
	metricP99      = "mapus_web_page_p99_seconds"
	metricDeploy   = "mapus_web_deploy_timestamp_seconds"
)

const (
	// minRequests: with fewer requests than this in the window nothing is
	// known of the errors: even a quiet night has more, so requests do not
	// reach the application.
	minRequests = 20
	// fullRequests: the share of errors counts over at least so many
	// requests. One failure among 40 is 2.5 % and no news: here it is 0.5 %,
	// while a site that fails half of them still gives 10 %.
	fullRequests = 200
	// keep is how long a number lives when Prometheus does not answer.
	keep = 5 * time.Minute
	// maxBody bounds one answer: a gauge has a series per stand.
	maxBody = 1 << 20
)

// Health is what is known of the site; nil is «not known».
type Health struct {
	// ErrorsPercent is the share of 5xx, damped for quiet hours (fullRequests).
	ErrorsPercent *float64
	// PageP99 is the 99th percentile of the page time, seconds (mapus#3737).
	// Another percentile never stands in for it.
	PageP99 *float64
	// Deployed is when the site was last released.
	Deployed *time.Time
}

// Reader asks Prometheus for the numbers of one stand.
type Reader struct {
	// URL is the nginx server, e.g. http://host.docker.internal:9391.
	URL  string
	HTTP *http.Client
	// Env is the stand: the label env of the series.
	Env string
}

// Read asks for all the numbers; one that has no series is nil.
func (r *Reader) Read(ctx context.Context) (Health, error) {
	var values [4]*float64
	for i, metric := range []string{metricRequests, metricErrors, metricP99, metricDeploy} {
		v, err := r.gauge(ctx, metric)
		if err != nil {
			return Health{}, err
		}
		values[i] = v
	}
	requests, failed, p99, deployed := values[0], values[1], values[2], values[3]
	h := Health{PageP99: p99}
	if requests != nil && failed != nil && *requests >= minRequests {
		v := *failed * *requests / math.Max(*requests, fullRequests)
		h.ErrorsPercent = &v
	}
	if deployed != nil && *deployed > 0 {
		at := time.Unix(int64(*deployed), 0)
		h.Deployed = &at
	}
	return h, nil
}

// gauge is the value of a bare metric now for the stand; nil without a series.
func (r *Reader) gauge(ctx context.Context, metric string) (*float64, error) {
	u := strings.TrimRight(r.URL, "/") + "/api/v1/query?" + url.Values{"query": {metric}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", metric, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus %s: status %d", metric, resp.StatusCode)
	}
	var ans struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string  `json:"metric"`
				Value  [2]json.RawMessage `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&ans); err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", metric, err)
	}
	if ans.Status != "success" || ans.Data.ResultType != "vector" {
		return nil, fmt.Errorf("prometheus %s: status %q, result %q %s", metric, ans.Status, ans.Data.ResultType, ans.Error)
	}
	for _, s := range ans.Data.Result {
		if s.Metric["env"] != r.Env {
			continue
		}
		var text string
		if err := json.Unmarshal(s.Value[1], &text); err != nil {
			return nil, fmt.Errorf("prometheus %s: value %s", metric, s.Value[1])
		}
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("prometheus %s: value %q", metric, text)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, nil
		}
		return &v, nil
	}
	return nil, nil
}

// Store keeps the last answer. The zero Store knows nothing.
type Store struct {
	mu sync.RWMutex
	h  Health
	at time.Time
}

// Set keeps an answer that came at `at`.
func (s *Store) Set(h Health, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h, s.at = h, at
}

// Health is what is known now: nothing once the last answer is too old.
func (s *Store) Health(now time.Time) Health {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.at.IsZero() || now.Sub(s.at) > keep {
		return Health{}
	}
	return s.h
}

// Run reads at once and then every interval until ctx ends. A failure is
// logged when it starts and when it ends, not every time.
func (s *Store) Run(ctx context.Context, r *Reader, every time.Duration, logger *slog.Logger) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	failing := false
	for {
		h, err := r.Read(ctx)
		switch {
		case err == nil:
			s.Set(h, time.Now())
			if failing {
				logger.Info("site health is read again")
			}
		case errors.Is(ctx.Err(), context.Canceled):
			return
		case !failing:
			logger.Warn("site health is not read", "error", err)
		}
		failing = err != nil
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
