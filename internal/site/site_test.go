package site

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// nginxArgs is the filter of the nginx server in front of Prometheus (mapus
// deploy/ansible/roles/nginx_buddy, taskus-prometheus.conf.j2): anything but a
// bare name gets 403.
var nginxArgs = regexp.MustCompile(`^(?:(?:time|start|end|step)=[0-9a-z.]{1,20}&)*query=mapus_(?:quality|web)_[a-z0-9_]{1,64}(?:&(?:time|start|end|step)=[0-9a-z.]{1,20})*$`)

// prom answers instant queries from metric → env → value.
func prom(t *testing.T, series map[string]map[string]string) *Reader {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/query" || !nginxArgs.MatchString(r.URL.RawQuery) {
			http.Error(w, "forbidden by the nginx filter", http.StatusForbidden)
			return
		}
		var rows []string
		for env, v := range series[r.URL.Query().Get("query")] {
			rows = append(rows, fmt.Sprintf(`{"metric":{"env":%q},"value":[1798179000.1,%q]}`, env, v))
		}
		_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[%s]}}`, strings.Join(rows, ","))
	}))
	t.Cleanup(srv.Close)
	return &Reader{URL: srv.URL + "/", HTTP: srv.Client(), Env: "prod"}
}

func one(v string) map[string]string { return map[string]string{"prod": v, "test": "77"} }

func TestReadsTheStandAsked(t *testing.T) {
	h, err := prom(t, map[string]map[string]string{
		metricRequests: one("400"), metricErrors: one("1.5"), metricP99: one("0.25"), metricDeploy: one("1798166876"),
	}).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *h.ErrorsPercent != 1.5 || *h.PageP99 != 0.25 || h.Deployed.Unix() != 1798166876 {
		t.Fatalf("got %v %v %v", *h.ErrorsPercent, *h.PageP99, h.Deployed)
	}
}

func TestSmallWindowsDoNotShout(t *testing.T) {
	for _, tc := range []struct {
		requests, percent string
		want              float64 // -1: not known
	}{
		{"40", "2.5", 0.5},    // one failure in a quiet window
		{"100", "100", 50},    // all fail in a quiet hour: still loud
		{"200", "3", 3},       // enough to be believed as it is
		{"2000", "0.05", .05}, // a busy hour
		{"19", "0", -1},       // too few even for «no errors»
		{"0", "0", -1},
	} {
		h, err := prom(t, map[string]map[string]string{metricRequests: one(tc.requests), metricErrors: one(tc.percent)}).Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if tc.want < 0 {
			if h.ErrorsPercent != nil {
				t.Errorf("%s requests: %v, want nothing", tc.requests, *h.ErrorsPercent)
			}
			continue
		}
		if h.ErrorsPercent == nil || math.Abs(*h.ErrorsPercent-tc.want) > 0.001 {
			t.Errorf("%s requests, %s%%: %v, want %v", tc.requests, tc.percent, h.ErrorsPercent, tc.want)
		}
	}
}

func TestNoSeriesIsNotZero(t *testing.T) {
	other := map[string]string{"test": "5"}
	for name, series := range map[string]map[string]map[string]string{
		"nothing at all": {},
		"another stand":  {metricRequests: other, metricErrors: other, metricP99: other, metricDeploy: other},
		"not a number":   {metricRequests: one("300"), metricErrors: one("NaN"), metricP99: one("NaN"), metricDeploy: one("NaN")},
		"no requests":    {metricErrors: one("0")},
		"only p95":       {"mapus_web_page_p95_seconds": one("0.2")},
	} {
		h, err := prom(t, series).Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if h != (Health{}) {
			t.Errorf("%s: got %+v", name, h)
		}
	}
}

func TestBadAnswersAreErrors(t *testing.T) {
	for name, body := range map[string]string{
		"not json":  "<html>",
		"an error":  `{"status":"error","error":"boom"}`,
		"a matrix":  `{"status":"success","data":{"resultType":"matrix","result":[]}}`,
		"no number": `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"env":"prod"},"value":[1,"x"]}]}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
		if _, err := (&Reader{URL: srv.URL, HTTP: srv.Client(), Env: "prod"}).Read(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
		srv.Close()
	}
}

func TestOldNumbersAreForgotten(t *testing.T) {
	var s Store
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	if s.Health(at) != (Health{}) {
		t.Fatal("an empty store knows something")
	}
	v := 0.2
	s.Set(Health{PageP99: &v}, at)
	if s.Health(at.Add(keep)).PageP99 == nil {
		t.Fatal("forgotten too early")
	}
	if s.Health(at.Add(keep+time.Second)) != (Health{}) {
		t.Fatal("an old number still counts")
	}
}

func TestRunKeepsTheLastAnswerOverAFailure(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 4 {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"env":"prod"},"value":[1,"300"]}]}}`)
	}))
	defer srv.Close()
	ctx, stop := context.WithCancel(context.Background())
	var log strings.Builder
	var s Store
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx, &Reader{URL: srv.URL, HTTP: srv.Client(), Env: "prod"}, 5*time.Millisecond, slog.New(slog.NewTextHandler(&log, nil)))
	}()
	for deadline := time.Now().Add(5 * time.Second); calls.Load() < 8 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	stop()
	<-done
	if s.Health(time.Now()).PageP99 == nil {
		t.Fatal("one failed read wiped the numbers")
	}
	if n := strings.Count(log.String(), "not read"); n != 1 {
		t.Fatalf("%d lines about one failure:\n%s", n, log.String())
	}
}
