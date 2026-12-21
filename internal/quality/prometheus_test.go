package quality

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// nginxArgs is the filter of the nginx server in front of Prometheus
// (mapus deploy/ansible/roles/nginx_buddy, mapus#3303): exactly one query, a
// bare mapus_quality_* name, and only time, start, end, step. The client must
// ask nothing else, or nginx answers 403.
var nginxArgs = regexp.MustCompile(`^(?:(?:time|start|end|step)=[0-9a-z.]{1,20}&)*query=mapus_quality_[a-z0-9_]{1,64}(?:&(?:time|start|end|step)=[0-9a-z.]{1,20})*$`)

// fakeProm answers query_range from a table metric → series, after the
// checks of nginx.
type fakeProm struct {
	mu      sync.Mutex
	series  map[string][]map[string]any
	status  int
	queries []string
}

func (f *fakeProm) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != http.MethodGet || r.URL.Path != "/api/v1/query_range" || !nginxArgs.MatchString(r.URL.RawQuery) {
		http.Error(w, "forbidden by the nginx filter: "+r.Method+" "+r.URL.String(), http.StatusForbidden)
		return
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	q := r.URL.Query()
	f.queries = append(f.queries, q.Get("query"))
	result := f.series[q.Get("query")]
	if result == nil {
		result = []map[string]any{}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": "success",
		"data":   map[string]any{"resultType": "matrix", "result": result},
	})
}

// noon is the sample of a day: 12:00 UTC.
func noon(day string) int64 {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return t.Add(12 * time.Hour).Unix()
}

// runAt is the timer of a day: 06:40 МСК.
func runAt(day string) float64 {
	t, _ := time.Parse(time.DateOnly, day)
	return float64(t.Add(3*time.Hour + 40*time.Minute).Unix())
}

func matrix(labels map[string]string, values map[string]float64) map[string]any {
	var vs [][2]any
	for day, v := range values {
		vs = append(vs, [2]any{noon(day), fmt.Sprintf("%g", v)})
	}
	return map[string]any{"metric": labels, "values": vs}
}

// dailyFixture: runs on 16, 17 and 18.12 (v3, 14 days); the 19th did not
// run, its sample still shows the run of the 18th.
func dailyFixture() *fakeProm {
	v3 := map[string]string{"version": "v3"}
	days := []string{"2026-12-16", "2026-12-17", "2026-12-18", "2026-12-19"}
	by := func(vals ...float64) map[string]float64 {
		m := map[string]float64{}
		for i, d := range days {
			m[d] = vals[i]
		}
		return m
	}
	comp := func(k string, vals ...float64) map[string]any {
		return matrix(map[string]string{"version": "v3", "component": k, "title": "…"}, by(vals...))
	}
	return &fakeProm{series: map[string][]map[string]any{
		metricIndex:   {matrix(v3, by(68, 69.4, 70, 70))},
		metricCILow:   {matrix(v3, by(66, 67, 68, 68))},
		metricCIHigh:  {matrix(v3, by(71, 72, 73, 73))},
		metricWindow:  {matrix(v3, by(14, 14, 14, 14))},
		metricLastRun: {matrix(v3, by(runAt("2026-12-16"), runAt("2026-12-17"), runAt("2026-12-18"), runAt("2026-12-18")))},
		metricScore:   {comp("k1", 0.5, 0.6, 0.7, 0.7), comp("k7", 1, 1, 1, 1), comp("k9", 1, 1, 1, 1)},
	}}
}

func TestDailyPoints(t *testing.T) {
	f := dailyFixture()
	srv := httptest.NewServer(f)
	defer srv.Close()
	d := &Daily{URL: srv.URL + "/", HTTP: srv.Client(), Days: 30}
	points, err := d.Fetch(context.Background(), time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range points {
		got = append(got, fmt.Sprintf("%s..%s %s %d [%v,%v] daily=%v", p.From, p.To, p.Version, p.Index, *p.CILow, *p.CIHigh, p.Daily))
	}
	want := []string{
		"2026-12-02..2026-12-16 v3 68 [66,71] daily=true",
		"2026-12-03..2026-12-17 v3 69 [67,72] daily=true",
		// The 19th did not run: its sample is the run of the 18th, one window.
		"2026-12-04..2026-12-18 v3 70 [68,73] daily=true",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("points\n got %q\nwant %q", got, want)
	}
	last := points[2]
	if last.Scores[0] == nil || *last.Scores[0] != 0.7 || last.Scores[6] == nil || *last.Scores[6] != 1 || last.Scores[3] != nil {
		t.Fatalf("scores %v", last.Scores)
	}
	if len(f.queries) != 6 {
		t.Fatalf("queries %v", f.queries)
	}
}

// The client asks only what nginx lets through; the range ends at the noon
// already past.
func TestDailyRequestsPassTheNginxFilter(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RawQuery)
		if !nginxArgs.MatchString(r.URL.RawQuery) {
			t.Errorf("nginx would refuse %q", r.URL.RawQuery)
		}
		q := r.URL.Query()
		if q.Get("end") != fmt.Sprint(noon("2026-12-19")) || q.Get("step") != "86400" {
			t.Errorf("range %v", q)
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
	}))
	defer srv.Close()
	d := &Daily{URL: srv.URL, HTTP: srv.Client()}
	points, err := d.Fetch(context.Background(), time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	if err != nil || len(points) != 0 || len(seen) != 6 {
		t.Fatalf("points %v err %v seen %v", points, err, seen)
	}
	for _, bad := range []string{
		"query=up", "query=mapus_billing_balance", `query=mapus_quality_index{version="v3"}`,
		"query=sum(mapus_quality_index)", "query=mapus_quality_index&query=up",
		"query=mapus_quality_index&match[]=up", "start=1&end=2", "",
	} {
		if nginxArgs.MatchString(bad) {
			t.Errorf("the filter lets %q through", bad)
		}
	}
}

func TestDailyErrors(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"status": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"error":  func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{"status":"error","error":"bad"}`) },
		"vector": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
		},
		"json": func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{`) },
		"value": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1,"x"]]}]}}`)
		},
	} {
		srv := httptest.NewServer(h)
		_, err := (&Daily{URL: srv.URL, HTTP: srv.Client()}).Fetch(context.Background(), now)
		srv.Close()
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// The daily points fill the days between the reports; a report replaces the
// daily point of its window; a failed read keeps the last daily series.
func TestSyncerMergesDaily(t *testing.T) {
	f := dailyFixture()
	srv := httptest.NewServer(f)
	defer srv.Close()
	store := &Store{}
	reg := prometheus.NewRegistry()
	s := &Syncer{Source: &flakySource{raw: testdataRaw(t)}, Store: store, Interval: time.Hour, Timeout: time.Second,
		Daily:  &Daily{URL: srv.URL, HTTP: srv.Client(), Days: 30},
		Logger: quiet(), Metrics: NewMetrics(reg), Now: func() time.Time { return now }}
	if err := s.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	series := func() map[string]Point {
		m := map[string]Point{}
		for _, p := range store.Snapshot().Series {
			m[p.From+".."+p.To] = p
		}
		return m
	}
	got := series()
	if p, ok := got["2026-12-02..2026-12-16"]; !ok || !p.Daily || p.Index != 68 {
		t.Fatalf("daily point between the reports: %+v", got)
	}
	if p, ok := got["2026-12-04..2026-12-18"]; !ok || p.Daily {
		t.Fatalf("the report must replace the daily point of its window: %+v", p)
	}
	if store.Snapshot().Daily != 3 || testutil.ToFloat64(s.Metrics.dailyPoints) != 3 {
		t.Fatalf("daily count %d", store.Snapshot().Daily)
	}
	f.status = http.StatusBadGateway
	if err := s.Once(context.Background()); err != nil {
		t.Fatal("a failed daily read must not fail the reload")
	}
	if _, ok := series()["2026-12-02..2026-12-16"]; !ok {
		t.Fatal("a failed daily read must keep the last daily series")
	}
	if testutil.ToFloat64(s.Metrics.dailyReads.WithLabelValues("error")) != 1 ||
		testutil.ToFloat64(s.Metrics.dailyReads.WithLabelValues("ok")) != 1 {
		t.Fatal("daily read metrics")
	}
}

func TestComponentIndex(t *testing.T) {
	for label, want := range map[string]int{"k1": 0, "k7": 6} {
		if i, ok := componentIndex(label); !ok || i != want {
			t.Errorf("%s: %d %v", label, i, ok)
		}
	}
	for _, bad := range []string{"k0", "k8", "1", "kx", ""} {
		if _, ok := componentIndex(bad); ok {
			t.Errorf("%q must not map", bad)
		}
	}
}

// A window of no days, of more than a year, or not a number is not a
// window: the sample is skipped, the rest of the series stays.
func TestDailySkipsBrokenWindows(t *testing.T) {
	f := dailyFixture()
	v3 := map[string]string{"version": "v3"}
	f.series[metricWindow] = []map[string]any{matrix(v3, map[string]float64{
		"2026-12-16": 0, "2026-12-17": 367, "2026-12-18": 14, "2026-12-19": 366,
	})}
	srv := httptest.NewServer(f)
	defer srv.Close()
	points, err := (&Daily{URL: srv.URL, HTTP: srv.Client(), Days: 30}).Fetch(context.Background(),
		time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range points {
		got = append(got, p.From+".."+p.To)
	}
	// 16th: 0 days, 17th: 367 — skipped; 18th: 14; 19th (the run of the
	// 18th) with 366 — the longest window still taken.
	want := []string{"2025-12-17..2026-12-18", "2026-12-04..2026-12-18"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("windows %q, want %q", got, want)
	}
}
