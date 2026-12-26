package face

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/mapus-ai/taskus/internal/board"
	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/quality"
	"github.com/mapus-ai/taskus/internal/site"
)

var now = time.Date(2026, 12, 19, 21, 0, 0, 0, time.UTC)

func fixture(t *testing.T) board.Snapshot {
	t.Helper()
	raw, err := (&board.FileSource{Path: "../board/testdata/board.json"}).Fetch(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	return board.Build(raw, config.Default().Board, now)
}

func value(t *testing.T, ms []Metric, code string) float64 {
	t.Helper()
	for _, m := range ms {
		if m.Code == code {
			if m.Value == nil {
				t.Fatalf("%s is null", code)
			}
			return *m.Value
		}
	}
	t.Fatalf("no metric %s", code)
	return 0
}

func service(t *testing.T) (*Service, *board.Store) {
	t.Helper()
	cfg := config.Default()
	store := &board.Store{}
	return &Service{Board: store, Quality: &quality.Store{}, Site: &site.Store{}, Levels: cfg.Face.Levels, Done: cfg.Board.DoneStatuses, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, store
}

// The hidden card of the fixture (#3301, Urgent, in Ready) counts nowhere,
// and nothing of any card leaves with the state.
func TestHiddenCardsCountNowhere(t *testing.T) {
	snap := fixture(t)
	var hidden, open, urgent, working int
	for _, col := range snap.Columns {
		for _, c := range col.Cards {
			if c.Hidden {
				hidden++
				continue
			}
			if col.Status != "Done" {
				open++
				if c.Priority == "Urgent" {
					urgent++
				}
			}
			if col.Status == "In progress" {
				working++
			}
		}
	}
	if hidden == 0 {
		t.Fatal("the fixture has no hidden card")
	}
	cfg := config.Default()
	ms, f := count(&snap, nil, site.Health{}, now, cfg.Face.Levels, cfg.Board.DoneStatuses)
	if got := value(t, ms, "open_tasks"); got != float64(open) {
		t.Fatalf("open_tasks = %v, want %d", got, open)
	}
	if got := value(t, ms, "in_progress"); working == 0 || got != float64(working) {
		t.Fatalf("in_progress = %v, want %d: every visible task in progress, whatever its priority", got, working)
	}
	if got := value(t, ms, "urgent"); got != float64(urgent) || f.urgent != urgent {
		t.Fatalf("urgent = %v (facts %d), want %d: the hidden Urgent card was counted", got, f.urgent, urgent)
	}

	svc, store := service(t)
	if _, err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	if err := svc.Once(now); err != nil {
		t.Fatal(err)
	}
	body, _ := svc.JSON()
	_, events := store.Open("")
	for _, e := range events {
		if e.Name != "snapshot" { // the board itself shows visible titles by design
			body = append(body, e.Data...)
		}
	}
	for _, col := range snap.Columns {
		for _, c := range col.Cards {
			if c.Title != "" && strings.Contains(string(body), c.Title) {
				t.Fatalf("a card title is in the state: %q", c.Title)
			}
		}
	}
	if strings.Contains(string(body), "Уязвимость") || strings.Contains(string(body), "3301") {
		t.Fatal("the hidden card shows in the state or the stream")
	}
}

func TestLevels(t *testing.T) {
	levels := []config.Level{
		{Code: "open_bugs", Warn: 180, Crit: 250},
		{Code: "quality_index", Warn: 65, Crit: 55, LowerIsWorse: true},
	}
	v := func(f float64) *float64 { return &f }
	for _, tc := range []struct {
		code string
		val  *float64
		want string
	}{
		{"open_bugs", v(100), LevelOK},
		{"open_bugs", v(180), LevelWarn},
		{"open_bugs", v(250), LevelCrit},
		{"quality_index", v(71), LevelOK},
		{"quality_index", v(65), LevelWarn},
		{"quality_index", v(50), LevelCrit},
		{"quality_index", nil, ""},
		{"pickup", v(1000), ""},
	} {
		if got := level(Metric{Code: tc.code, Value: tc.val}, levels); got != tc.want {
			t.Errorf("%s %v: level %q, want %q", tc.code, tc.val, got, tc.want)
		}
	}
}

func TestThresholdsTravelWithTheLevel(t *testing.T) {
	snap := fixture(t)
	levels := []config.Level{{Code: "quality_index", Warn: 65, Crit: 55, LowerIsWorse: true}, {Code: "open_bugs", Warn: 180, Crit: 250}}
	ms, _ := count(&snap, nil, site.Health{}, now, levels, config.Default().Board.DoneStatuses)
	for _, m := range ms {
		switch m.Code {
		case "open_bugs":
			if m.Warn == nil || *m.Warn != 180 || *m.Crit != 250 || m.LowerIsWorse {
				t.Fatalf("open_bugs thresholds: %+v", m)
			}
		case "quality_index":
			if m.Warn == nil || *m.Warn != 65 || !m.LowerIsWorse {
				t.Fatalf("quality_index thresholds: %+v", m)
			}
		default:
			if m.Warn != nil || m.Crit != nil {
				t.Fatalf("%s has thresholds without a level: %+v", m.Code, m)
			}
		}
	}
}

func TestToldEvents(t *testing.T) {
	q := func(n int) *int { return &n }
	was := facts{done: 10, bugs: 5, urgent: 0, quality: q(70)}
	kinds := func(es []Event) string {
		var out []string
		for _, e := range es {
			out = append(out, e.Kind)
		}
		return strings.Join(out, ",")
	}
	if got := kinds(told(was, was, now)); got != "" {
		t.Fatalf("no change, events %q", got)
	}
	got := kinds(told(was, facts{done: 12, bugs: 6, urgent: 1, quality: q(68)}, now))
	if got != "task.done,bug.opened,urgent.opened,quality.down" {
		t.Fatalf("events %q", got)
	}
	if got := kinds(told(was, facts{done: 10, bugs: 4, quality: q(73)}, now)); got != "quality.up" {
		t.Fatalf("a closed bug is no event; got %q", got)
	}
	if got := kinds(told(facts{done: 10}, facts{done: 10, quality: q(70)}, now)); got != "" {
		t.Fatalf("the first index is no change; got %q", got)
	}
	if got := kinds(told(facts{done: 0}, facts{done: 1577}, now)); got != "" {
		t.Fatalf("a done counter coming up from zero is a first read, not news; got %q", got)
	}
}

func TestOnceRidesTheBoardStream(t *testing.T) {
	svc, store := service(t)
	if err := svc.Once(now); err != nil {
		t.Fatal(err)
	}
	if body, _ := svc.JSON(); body != nil {
		t.Fatal("a state before the board has loaded")
	}
	snap := fixture(t)
	if _, err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	if err := svc.Once(now); err != nil {
		t.Fatal(err)
	}
	_, events := store.Open("")
	if len(events) != 2 || events[0].Name != "snapshot" || events[1].Name != StatusEvent {
		t.Fatalf("a page starts from %v", names(events))
	}
	var st Status
	if err := json.Unmarshal(events[1].Data, &st); err != nil || st.Version != 1 {
		t.Fatalf("status %s: %v", events[1].Data, err)
	}
	last := events[1].ID

	// An unchanged count sends nothing.
	if err := svc.Once(now.Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	stream, more := store.Open(last)
	if len(more) != 0 || stream == nil {
		t.Fatalf("unchanged state sent %v", names(more))
	}

	// One more task done: a new status and one face event.
	snap.Counters.Done++
	snap.Counters.Day++
	if _, err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	if err := svc.Once(now.Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, more = store.Open(last)
	got := names(more)
	if !strings.HasSuffix(got, StatusEvent+","+FaceEvent) {
		t.Fatalf("after a task closed: %s", got)
	}
	var e Event
	if err := json.Unmarshal(more[len(more)-1].Data, &e); err != nil || e.Kind != "task.done" || e.Valence <= 0 {
		t.Fatalf("event %s: %v", more[len(more)-1].Data, err)
	}
	body, _ := svc.JSON()
	if err := json.Unmarshal(body, &st); err != nil || st.Version != 2 || len(st.Events) != 1 {
		t.Fatalf("state %s", body)
	}
}

func names(es []board.Event) string {
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	return strings.Join(out, ",")
}

func TestStatusRoute(t *testing.T) {
	svc, store := service(t)
	e := echo.New()
	Routes(svc)(e.Group("/production"))
	get := func(etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/production/api/status", nil)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	if rec := get(""); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("before the first count: %d %v", rec.Code, rec.Header())
	}
	if _, err := store.Set(fixture(t)); err != nil {
		t.Fatal(err)
	}
	if err := svc.Once(now); err != nil {
		t.Fatal(err)
	}
	rec := get("")
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
		t.Fatalf("status: %d", rec.Code)
	}
	var st Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || len(st.Metrics) == 0 {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	if rec := get(rec.Header().Get("ETag")); rec.Code != http.StatusNotModified {
		t.Fatalf("same ETag: %d", rec.Code)
	}
}

// Counting again with nothing changed keeps the state: same version, same
// body, nothing in the stream.
func TestUnchangedCountKeepsTheState(t *testing.T) {
	svc, store := service(t)
	if _, err := store.Set(fixture(t)); err != nil {
		t.Fatal(err)
	}
	if err := svc.Once(now); err != nil {
		t.Fatal(err)
	}
	before, tag := svc.JSON()
	_, events := store.Open("")
	last := events[len(events)-1].ID
	for i := 1; i <= 3; i++ {
		if err := svc.Once(now.Add(time.Duration(i) * 5 * time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	after, tag2 := svc.JSON()
	if string(before) != string(after) || tag != tag2 {
		t.Fatalf("an unchanged count changed the state:\n%s\n%s", before, after)
	}
	if _, more := store.Open(last); len(more) != 0 {
		t.Fatalf("an unchanged count sent %s", names(more))
	}
}

// The state keeps the newest events, oldest first.
func TestStatusKeepsTheNewestEvents(t *testing.T) {
	svc, store := service(t)
	snap := fixture(t)
	if _, err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	if err := svc.Once(now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= recent+3; i++ {
		snap.Counters.Done++
		if _, err := store.Set(snap); err != nil {
			t.Fatal(err)
		}
		if err := svc.Once(now.Add(time.Duration(i) * time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	body, _ := svc.JSON()
	var st Status
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Events) != recent {
		t.Fatalf("%d events, want %d", len(st.Events), recent)
	}
	first, last := st.Events[0].At, st.Events[recent-1].At
	if !first.Equal(now.Add(4*time.Minute)) || !last.Equal(now.Add(time.Duration(recent+3)*time.Minute)) {
		t.Fatalf("events from %s to %s: not the newest ten", first, last)
	}
}

// A change of a threshold alone is a change of the state.
func TestThresholdChangeIsAChange(t *testing.T) {
	v, w1, w2, c := 1.0, 180.0, 200.0, 250.0
	a := []Metric{{Code: "open_bugs", Value: &v, Level: LevelOK, Warn: &w1, Crit: &c}}
	b := []Metric{{Code: "open_bugs", Value: &v, Level: LevelOK, Warn: &w2, Crit: &c}}
	if sameMetrics(a, b) {
		t.Fatal("a new warn threshold went unnoticed")
	}
	b[0].Warn, b[0].LowerIsWorse = &w1, true
	if sameMetrics(a, b) {
		t.Fatal("a new direction went unnoticed")
	}
	b[0].LowerIsWorse = false
	if !sameMetrics(a, b) {
		t.Fatal("equal metrics differ")
	}
}

// The health of the site: rounded, with levels, and null — not zero, not
// «норма» — once it is not known.
func TestSiteHealth(t *testing.T) {
	s, store := service(t)
	snap := fixture(t)
	if _, err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	metric := func(code string) Metric {
		t.Helper()
		for _, m := range s.cur.Metrics {
			if m.Code == code {
				return m
			}
		}
		t.Fatalf("no metric %s", code)
		return Metric{}
	}
	codes := []string{"errors_percent", "page_p99", "deploy_hours"}
	silent := func(when string) {
		t.Helper()
		for _, code := range codes {
			if m := metric(code); m.Value != nil || m.Level != "" || m.Source != "site" {
				t.Errorf("%s: %s is %+v", when, code, m)
			}
		}
	}
	once := func(at time.Time) {
		t.Helper()
		if err := s.Once(at); err != nil {
			t.Fatal(err)
		}
	}
	once(now)
	silent("before the first answer")

	failed, p99, deployed := 3.04, 0.2349, now.Add(-49*time.Hour-50*time.Minute)
	s.Site.Set(site.Health{ErrorsPercent: &failed, PageP99: &p99, Deployed: &deployed}, now)
	once(now)
	for i, want := range []struct {
		value float64
		level string
	}{{3, LevelCrit}, {0.2, LevelOK}, {49, LevelWarn}} {
		if m := metric(codes[i]); m.Value == nil || *m.Value != want.value || m.Level != want.level {
			t.Errorf("%s: %+v, want %+v", codes[i], m, want)
		}
	}
	version := s.cur.Version
	p99 = 0.2351 // below what is shown: no new state
	once(now.Add(time.Minute))
	if s.cur.Version != version {
		t.Error("a change nobody sees made a new state")
	}
	once(now.Add(6 * time.Minute))
	silent("Prometheus silent for six minutes")

	ahead := now.Add(time.Minute)
	s.Site.Set(site.Health{Deployed: &ahead}, now)
	once(now)
	if m := metric("deploy_hours"); *m.Value != 0 {
		t.Errorf("a clock ahead gave %v hours", *m.Value)
	}
}
