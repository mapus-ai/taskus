package quality

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Daily reads the daily series of the quality index from Prometheus of
// buddy (mapus#3303). The mapus timer computes the index over the rolling
// window once a day (06:40 МСК) and exports it as mapus_quality_* gauges;
// Prometheus keeps them 730 days. The service reaches Prometheus only
// through a narrow nginx server on the host: GET of /api/v1/query_range
// with a bare metric name mapus_quality_*, the password added by nginx. So
// the requests here are exactly that shape — no selectors, no functions.
type Daily struct {
	// URL is the nginx server, e.g. http://host.docker.internal:9391.
	URL  string
	HTTP *http.Client
	// Days is how far back the series is read (the retention of Prometheus).
	Days int
}

// dailyMetrics are the gauges a point is made of.
const (
	metricIndex   = "mapus_quality_index"
	metricCILow   = "mapus_quality_index_ci_low"
	metricCIHigh  = "mapus_quality_index_ci_high"
	metricScore   = "mapus_quality_component_score"
	metricWindow  = "mapus_quality_window_days"
	metricLastRun = "mapus_quality_last_run_timestamp_seconds"
)

// dailyStep is one sample a day. The samples stand at noon UTC (15:00
// МСК), hours after the timer, so each one sees the calculation of its day.
const dailyStep = 24 * time.Hour

// maxDailyBody bounds one answer: 730 days of seven components is ~0.5 MB.
const maxDailyBody = 8 << 20

// msk is the zone of the timer; a fixed offset, as the image has no tzdata.
var msk = time.FixedZone("MSK", 3*3600)

// Fetch reads the daily points, oldest first. A point is the window
// [run date − window days, run date) of one calculation; a run that did not
// happen leaves the previous value in place, and the samples of those days
// collapse into the one window of that run.
func (d *Daily) Fetch(ctx context.Context, now time.Time) ([]Point, error) {
	end := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.UTC)
	if end.After(now) {
		end = end.Add(-dailyStep)
	}
	days := d.Days
	if days <= 0 {
		days = 730
	}
	start := end.Add(-time.Duration(days-1) * dailyStep)
	read := func(metric string) ([]series, error) { return d.queryRange(ctx, metric, start, end) }

	index, err := read(metricIndex)
	if err != nil {
		return nil, err
	}
	lastRun, err := read(metricLastRun)
	if err != nil {
		return nil, err
	}
	window, err := read(metricWindow)
	if err != nil {
		return nil, err
	}
	// The interval and the scores are optional parts of a point.
	ciLow, err := read(metricCILow)
	if err != nil {
		return nil, err
	}
	ciHigh, err := read(metricCIHigh)
	if err != nil {
		return nil, err
	}
	scores, err := read(metricScore)
	if err != nil {
		return nil, err
	}

	type key struct {
		version string
		at      int64
	}
	value := func(list []series) map[key]float64 {
		m := map[key]float64{}
		for _, s := range list {
			for at, v := range s.values {
				m[key{s.labels["version"], at}] = v
			}
		}
		return m
	}
	runs, windows, lows, highs := value(lastRun), value(window), value(ciLow), value(ciHigh)
	score := map[key][Components]*float64{}
	for _, s := range scores {
		i, ok := componentIndex(s.labels["component"])
		if !ok {
			continue
		}
		for at, v := range s.values {
			k := key{s.labels["version"], at}
			c := score[k]
			c[i] = &v
			score[k] = c
		}
	}

	byWindow := map[[2]string]Point{}
	for _, s := range index {
		version := s.labels["version"]
		for at, v := range s.values {
			k := key{version, at}
			run, ok1 := runs[k]
			w, ok2 := windows[k]
			if !ok1 || !ok2 || w < 1 || w > 366 || math.IsNaN(v) {
				continue
			}
			to := time.Unix(int64(run), 0).In(msk)
			toDay := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
			p := Point{
				From:    toDay.AddDate(0, 0, -int(w)).Format(time.DateOnly),
				To:      toDay.Format(time.DateOnly),
				Version: version,
				Index:   int(math.Round(v)),
				CILow:   roundOpt(lows, k),
				CIHigh:  roundOpt(highs, k),
				Scores:  score[k],
				Daily:   true,
			}
			byWindow[[2]string{p.From, p.To}] = p
		}
	}
	return sortPoints(byWindow), nil
}

func roundOpt[K comparable](m map[K]float64, k K) *int {
	v, ok := m[k]
	if !ok || math.IsNaN(v) {
		return nil
	}
	n := int(math.Round(v))
	return &n
}

// componentIndex maps the label k1…k7 to 0…6.
func componentIndex(label string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(label, "k"))
	if err != nil || !strings.HasPrefix(label, "k") || n < 1 || n > Components {
		return 0, false
	}
	return n - 1, true
}

// series is one series of a matrix: its labels and value by unix second.
type series struct {
	labels map[string]string
	values map[int64]float64
}

// queryRange asks for one bare metric over [start, end], a sample a day.
func (d *Daily) queryRange(ctx context.Context, metric string, start, end time.Time) ([]series, error) {
	q := url.Values{}
	q.Set("query", metric)
	q.Set("start", strconv.FormatInt(start.Unix(), 10))
	q.Set("end", strconv.FormatInt(end.Unix(), 10))
	q.Set("step", strconv.FormatInt(int64(dailyStep/time.Second), 10))
	u := strings.TrimRight(d.URL, "/") + "/api/v1/query_range?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := d.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", metric, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDailyBody+1))
	if err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", metric, err)
	}
	if len(body) > maxDailyBody {
		return nil, fmt.Errorf("prometheus %s: answer over %d bytes", metric, maxDailyBody)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus %s: status %d", metric, resp.StatusCode)
	}
	var ans struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string    `json:"metric"`
				Values [][2]json.RawMessage `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ans); err != nil {
		return nil, fmt.Errorf("prometheus %s: %w", metric, err)
	}
	if ans.Status != "success" {
		return nil, fmt.Errorf("prometheus %s: %s", metric, ans.Error)
	}
	if ans.Data.ResultType != "matrix" {
		return nil, fmt.Errorf("prometheus %s: result %q, not a matrix", metric, ans.Data.ResultType)
	}
	out := make([]series, 0, len(ans.Data.Result))
	for _, r := range ans.Data.Result {
		s := series{labels: r.Metric, values: make(map[int64]float64, len(r.Values))}
		for _, pair := range r.Values {
			at, v, err := sample(pair)
			if err != nil {
				return nil, fmt.Errorf("prometheus %s: %w", metric, err)
			}
			s.values[at] = v
		}
		out = append(out, s)
	}
	return out, nil
}

// sample is one [unix time, "value"] pair of a matrix.
func sample(pair [2]json.RawMessage) (int64, float64, error) {
	var at float64
	if err := json.Unmarshal(pair[0], &at); err != nil {
		return 0, 0, fmt.Errorf("sample time %s", pair[0])
	}
	var text string
	if err := json.Unmarshal(pair[1], &text); err != nil {
		return 0, 0, fmt.Errorf("sample value %s", pair[1])
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, 0, errors.New("sample value " + text)
	}
	return int64(math.Round(at)), v, nil
}
