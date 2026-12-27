package board

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mapus-ai/taskus/internal/config"
)

// now is the moment of the fixture: 2026-12-19 21:00 UTC.
var now = time.Date(2026, 12, 19, 21, 0, 0, 0, time.UTC)

func fixtureRaw(t *testing.T) Raw {
	t.Helper()
	raw, err := (&FileSource{Path: "testdata/board.json"}).Fetch(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func cards(snap Snapshot, status string) []Card {
	for _, c := range snap.Columns {
		if c.Status == status {
			return c.Cards
		}
	}
	return nil
}

func TestBuild(t *testing.T) {
	snap := Build(fixtureRaw(t), config.Default().Board, now)

	var titles, counts []string
	for _, c := range snap.Columns {
		titles = append(titles, c.Title)
		counts = append(counts, c.Status+"="+string(rune('0'+c.Count)))
	}
	if want := []string{"Бэклог", "Проработаны", "В очереди", "Выполняются", "Готово к выкладке", "Недавно закрыто"}; !reflect.DeepEqual(titles, want) {
		t.Fatalf("columns %v", titles)
	}
	// Drafts, cards without content or status, Archive and a duplicate are off.
	if want := []string{"Todo=1", "Ready=1", "Pickup=1", "In progress=1", "Ready to deploy=0", "Done=1"}; !reflect.DeepEqual(counts, want) {
		t.Fatalf("counts %v", counts)
	}

	got := cards(snap, "Todo")[0]
	want := Card{
		ID: "PVTI_1", Number: 3287, Title: "taskus: каркас", Priority: "High", Assignee: "Роман",
		Labels: []string{"bug", "has-plan"}, // white list order; service:mapus and idea are not shown
		Parent: &Ref{Number: 3286}, Sub: &Progress{Done: 2, Total: 5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("card\n got %+v\nwant %+v", got, want)
	}

	if c := cards(snap, "In progress")[0]; c.Priority != "Medium" || c.Assignee != "Тимлид Леонид" || c.Sub != nil || c.Parent != nil {
		t.Fatalf("defaults: %+v", c)
	}
	if c := cards(snap, "Pickup")[0]; c.Repo != "datus" || c.Number != 250 {
		t.Fatalf("other repository: %+v", c)
	}
	if c := cards(snap, "Done")[0]; c.Priority != "Low" || !reflect.DeepEqual(c.Labels, []string{"service:Datus"}) { // "service:datus" in the data: case does not matter
		t.Fatalf("done card: %+v", c)
	}
	if len(snap.Labels) != 5 || snap.Labels[0] != (LabelDef{Name: "bug", Title: "Баг", Color: "#c62828"}) {
		t.Fatalf("label dictionary: %+v", snap.Labels)
	}
	// Projects are written with a capital letter (the owner, 27.12.2026).
	for i, title := range []string{"Datus", "Seekus", "Taskus"} {
		if l := snap.Labels[i+1]; l.Title != title || l.Name != "service:"+title {
			t.Errorf("project label %d: %+v, want %s", i, l, title)
		}
	}
}

func TestHiddenTitleNeverLeaves(t *testing.T) {
	snap := Build(fixtureRaw(t), config.Default().Board, now)
	c := cards(snap, "Ready")[0]
	if !c.Hidden || c.Title != "" || c.Labels != nil || c.Priority != "Urgent" || c.Number != 3301 {
		t.Fatalf("hidden card: %+v", c)
	}
	var store Store
	if _, err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	body, _ := store.JSON()
	if strings.Contains(string(body), "Уязвимость") {
		t.Fatal("the title of a hidden card is in the served JSON")
	}
}

func TestCounters(t *testing.T) {
	snap := Build(fixtureRaw(t), config.Default().Board, now)
	// Closing times: 1 h, 23:59:59, 24:00:01, 6 d, 29 d, 30 d 1 h ago.
	if want := (Counters{Done: 1538, Day: 2, Week: 4, Month: 5}); snap.Counters != want {
		t.Fatalf("counters %+v, want %+v", snap.Counters, want)
	}
	// Sliding: an hour later the newest is still within the day, the
	// 23:59:59 one is not.
	later := Build(fixtureRaw(t), config.Default().Board, now.Add(time.Hour))
	if later.Counters.Day != 1 {
		t.Fatalf("day window must slide: %+v", later.Counters)
	}
}

func TestStatusFilter(t *testing.T) {
	got := StatusFilter("Status", []string{"Todo", "In progress", "Ready to deploy", "Done"})
	if want := `status:Todo,"In progress","Ready to deploy",Done`; got != want {
		t.Fatalf("got %s", got)
	}
}

// pagesQuerier answers the two queries of GitHubSource with recorded pages,
// by cursor, and keeps the variables it saw.
type pagesQuerier struct {
	visible, closed []json.RawMessage
	vars            []map[string]any
	fail            error
}

func (q *pagesQuerier) Do(_ context.Context, query string, vars map[string]any, out any) error {
	if q.fail != nil {
		return q.fail
	}
	copied := map[string]any{}
	for k, v := range vars {
		copied[k] = v
	}
	q.vars = append(q.vars, copied)
	pages := q.visible
	if strings.Contains(query, "recent:") {
		pages = q.closed
	}
	i := 0
	if c, ok := vars["cursor"].(string); ok {
		i = int(c[len(c)-1] - '0')
	}
	return json.Unmarshal(pages[i], out)
}

func newPagesQuerier(t *testing.T) *pagesQuerier {
	t.Helper()
	data, err := os.ReadFile("testdata/board.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Visible []json.RawMessage `json:"visible"`
		Closed  []json.RawMessage `json:"closed"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	return &pagesQuerier{visible: rec.Visible, closed: rec.Closed}
}

func TestGitHubSourcePaginates(t *testing.T) {
	q := newPagesQuerier(t)
	src := &GitHubSource{Q: q, Cfg: config.Default().Board}
	raw, err := src.Fetch(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.Items) != 10 || raw.DoneTotal != 1538 || len(raw.RecentClosed) != 6 {
		t.Fatalf("items %d, done %d, recent %d", len(raw.Items), raw.DoneTotal, len(raw.RecentClosed))
	}
	if raw.Cost != 2+2+1+1 || raw.Remaining != 4980 {
		t.Fatalf("cost %d remaining %d", raw.Cost, raw.Remaining)
	}
	if len(q.vars) != 4 {
		t.Fatalf("want 4 queries, got %d", len(q.vars))
	}
	first := q.vars[0]
	if first["filter"] != `status:Todo,Ready,Pickup,"In progress","Ready to deploy",Done -label:"private" -label:"finance"` ||
		first["status"] != "Status" || first["who"] != "Исполнитель" || first["org"] != "mapus-ai" || first["number"] != 2 {
		t.Fatalf("visible vars %v", first)
	}
	if _, ok := first["cursor"]; ok {
		t.Fatal("the first page must go without a cursor")
	}
	if q.vars[1]["cursor"] != "c1" || q.vars[3]["cursor"] != "k1" {
		t.Fatalf("cursors %v %v", q.vars[1], q.vars[3])
	}
	if q.vars[2]["done"] != `status:Done,Archive is:closed reason:completed -label:"private" -label:"finance"` ||
		q.vars[2]["recent"] != `status:Done,Archive is:closed reason:completed -label:"private" -label:"finance" closed:>=2026-11-18` {
		t.Fatalf("closed vars %v", q.vars[2])
	}
}

func TestGitHubSourceErrors(t *testing.T) {
	src := &GitHubSource{Q: &pagesQuerier{fail: errors.New("boom")}, Cfg: config.Default().Board}
	if _, err := src.Fetch(context.Background(), now); err == nil {
		t.Fatal("want an error")
	}
	q := &pagesQuerier{visible: []json.RawMessage{json.RawMessage(`{"organization":{"projectV2":null}}`)}}
	src = &GitHubSource{Q: q, Cfg: config.Default().Board}
	if _, err := src.Fetch(context.Background(), now); err == nil || !strings.Contains(err.Error(), "not visible") {
		t.Fatalf("a missing project must be an error, got %v", err)
	}
}

func TestStoreVersions(t *testing.T) {
	var s Store
	if body, _ := s.JSON(); body != nil {
		t.Fatal("empty store must serve nothing")
	}
	snap := Build(fixtureRaw(t), config.Default().Board, now)
	_, _ = s.Set(snap)
	_, etag1 := s.JSON()
	if s.Snapshot().Version != 1 {
		t.Fatalf("first version %d", s.Snapshot().Version)
	}

	again := Build(fixtureRaw(t), config.Default().Board, now.Add(time.Minute))
	again.Counters = snap.Counters // same content, later load
	_, _ = s.Set(again)
	_, etag2 := s.JSON()
	if s.Snapshot().Version != 1 || etag2 == etag1 {
		t.Fatalf("same content keeps the version (%d), a new load time changes the etag", s.Snapshot().Version)
	}

	moved := Build(fixtureRaw(t), config.Default().Board, now)
	moved.Columns[0].Cards[0].Priority = "Low"
	_, _ = s.Set(moved)
	if s.Snapshot().Version != 2 {
		t.Fatalf("changed content must bump the version, got %d", s.Snapshot().Version)
	}
}

func TestRoutes(t *testing.T) {
	var store Store
	e := echo.New()
	Routes(&store)(e.Group("/production"))
	get := func(header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/production/api/board", nil)
		if len(header) == 2 {
			req.Header.Set(header[0], header[1])
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	// The page is told to come back when the syncer retries.
	if rec := get(); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "10" {
		t.Fatalf("before the first load: %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	_, _ = store.Set(Build(fixtureRaw(t), config.Default().Board, now))
	rec := get()
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
		t.Fatalf("loaded: %d", rec.Code)
	}
	var snap Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil || snap.Version != 1 || len(snap.Columns) != 6 {
		t.Fatalf("body: %v %+v", err, snap)
	}
	if rec := get("If-None-Match", rec.Header().Get("ETag")); rec.Code != http.StatusNotModified {
		t.Fatalf("revalidation: %d", rec.Code)
	}
	head := httptest.NewRecorder()
	e.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/production/api/board", nil))
	if head.Code != http.StatusOK || head.Header().Get("ETag") != rec.Header().Get("ETag") {
		t.Fatalf("HEAD: %d %v", head.Code, head.Header())
	}
}

type flakySource struct {
	raw Raw
	err error
}

func (f *flakySource) Fetch(context.Context, time.Time) (Raw, error) { return f.raw, f.err }

func TestSyncerKeepsLastGoodBoard(t *testing.T) {
	src := &flakySource{raw: fixtureRaw(t)}
	store := &Store{}
	s := &Syncer{
		Source: src, Store: store, Cfg: config.Default().Board,
		Interval: time.Minute, Timeout: time.Second,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics: NewMetrics(prometheus.NewRegistry()),
		Now:     func() time.Time { return now },
	}
	if err := s.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	src.err = errors.New("github is down")
	if err := s.Once(context.Background()); err == nil {
		t.Fatal("want the error")
	}
	h := store.Health()
	if h["board_loaded"] != true || h["board_failed"] != true || h["board_cards"] != 5 {
		t.Fatalf("health %v", h)
	}
	// healthz is public: the reason stays in the log.
	if b, _ := json.Marshal(h); strings.Contains(string(b), "github is down") {
		t.Fatalf("the error text is in health: %s", b)
	}
	src.err = nil
	_ = s.Once(context.Background())
	if _, ok := store.Health()["board_failed"]; ok {
		t.Fatal("a good reload must clear the failure")
	}
}

func TestSyncerRunStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Syncer{
		Source: &flakySource{raw: fixtureRaw(t)}, Store: &Store{}, Cfg: config.Default().Board,
		Interval: time.Hour, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	deadline := time.After(2 * time.Second)
	for s.Store.Snapshot() == nil {
		select {
		case <-deadline:
			t.Fatal("no first load")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop")
	}
}

// A hidden card stays hidden whatever the case of the label, and when the
// label list is cut so that the hidden label may be past the cut.
func TestHiddenFailsClosed(t *testing.T) {
	cfg := config.Default().Board
	open := func(raw Raw) Card {
		t.Helper()
		for _, it := range raw.Items {
			if it.Content != nil && it.Content.Number == 3176 {
				return buildCard(it, cfg, map[string]string{}, func(string) int { return 0 })
			}
		}
		t.Fatal("no #3176 in the fixture")
		return Card{}
	}
	raw := fixtureRaw(t)
	if c := open(raw); c.Hidden || c.Title == "" {
		t.Fatalf("#3176 is an open card in the fixture: %+v", c)
	}
	for i := range raw.Items {
		if raw.Items[i].Content != nil && raw.Items[i].Content.Number == 3176 {
			raw.Items[i].Content.Labels.PageInfo.HasNextPage = true
		}
	}
	if c := open(raw); !c.Hidden || c.Title != "" {
		t.Fatalf("a cut label list must hide the card: %+v", c)
	}
	raw = fixtureRaw(t)
	for i := range raw.Items {
		if it := raw.Items[i].Content; it != nil && it.Number == 3176 {
			it.Labels.Nodes = append(it.Labels.Nodes, struct {
				Name string `json:"name"`
			}{Name: "TaskUs:Hidden"})
		}
	}
	if c := open(raw); !c.Hidden || c.Title != "" {
		t.Fatalf("label case must not matter: %+v", c)
	}
}

// Each window includes its edge and drops the next second.
func TestCountDoneEdges(t *testing.T) {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, tc := range []struct {
		name string
		at   time.Duration
		want Counters
	}{
		{"day edge", 24 * time.Hour, Counters{Day: 1, Week: 1, Month: 1}},
		{"past day", 24*time.Hour + time.Second, Counters{Week: 1, Month: 1}},
		{"week edge", 7 * 24 * time.Hour, Counters{Week: 1, Month: 1}},
		{"past week", 7*24*time.Hour + time.Second, Counters{Month: 1}},
		{"month edge", 30 * 24 * time.Hour, Counters{Month: 1}},
		{"past month", 30*24*time.Hour + time.Second, Counters{}},
		{"future clock skew", -time.Minute, Counters{Day: 1, Week: 1, Month: 1}},
	} {
		got := countDone(Raw{RecentClosed: []time.Time{ago(tc.at)}}, now)
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// The query text is part of hiding: without pageInfo a cut label list
// would pass as complete.
func TestVisibleQueryReadsLabelPaging(t *testing.T) {
	if !strings.Contains(visibleQuery, "labels(first: 100) { pageInfo { hasNextPage } nodes { name } }") {
		t.Fatal("visibleQuery must read labels with pageInfo.hasNextPage")
	}
}

// Run waits firstRetry after a failed first load and Interval otherwise.
func TestSyncerRunPauses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := &flakySource{raw: fixtureRaw(t), err: errors.New("down")}
	var waits []time.Duration
	s := &Syncer{
		Source: src, Store: &Store{}, Cfg: config.Default().Board,
		Interval: time.Hour, Timeout: time.Second,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics: NewMetrics(prometheus.NewRegistry()),
		Now:     func() time.Time { return now },
	}
	s.After = func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		switch len(waits) {
		case 1:
			src.err = nil // the retry succeeds
		case 3:
			src.err = errors.New("down again") // a failure after a good load
		case 4:
			cancel()
			return make(chan time.Time)
		}
		ch := make(chan time.Time, 1)
		ch <- now
		return ch
	}
	s.Run(ctx)
	want := []time.Duration{10 * time.Second, time.Hour, time.Hour, time.Hour}
	if !reflect.DeepEqual(waits, want) {
		t.Fatalf("pauses %v, want %v", waits, want)
	}
}

// The sync log names the board version board_version: version is the build.
func TestSyncLogKeys(t *testing.T) {
	var buf strings.Builder
	s := &Syncer{
		Source: &flakySource{raw: fixtureRaw(t)}, Store: &Store{}, Cfg: config.Default().Board,
		Interval: time.Minute, Timeout: time.Second,
		Logger:  slog.New(slog.NewJSONHandler(&buf, nil)).With("version", "build"),
		Metrics: NewMetrics(prometheus.NewRegistry()),
		Now:     func() time.Time { return now },
	}
	if err := s.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	line := buf.String()
	if !strings.Contains(line, `"board_version":1`) || strings.Count(line, `"version":`) != 1 {
		t.Fatalf("log line %s", line)
	}
}

// A private card leaves no trace: not in its column, not in the count. The
// label case does not matter, and a cut label list counts as private.
func TestPrivateCardsLeave(t *testing.T) {
	cfg := config.Default().Board
	base := Build(fixtureRaw(t), cfg, now)
	find := func(snap Snapshot, number int) (int, bool) {
		for i, col := range snap.Columns {
			for _, c := range col.Cards {
				if c.Number == number {
					return i, true
				}
			}
		}
		return -1, false
	}
	col, ok := find(base, 3176)
	if !ok {
		t.Fatal("no #3176 in the fixture")
	}
	label := func(name string) func(*rawIssue) {
		return func(is *rawIssue) {
			is.Labels.Nodes = append(is.Labels.Nodes, struct {
				Name string `json:"name"`
			}{Name: name})
		}
	}
	for name, change := range map[string]func(*rawIssue){
		"private":  label("private"),
		"Private":  label("Private"),
		"cut list": func(is *rawIssue) { is.Labels.PageInfo.HasNextPage = true },
	} {
		raw := fixtureRaw(t)
		for i := range raw.Items {
			if it := raw.Items[i].Content; it != nil && it.Number == 3176 {
				change(it)
			}
		}
		snap := Build(raw, cfg, now)
		if _, ok := find(snap, 3176); ok {
			t.Errorf("%s: the card is on the board", name)
		}
		if snap.Columns[col].Count != base.Columns[col].Count-1 {
			t.Errorf("%s: count %d, want %d", name, snap.Columns[col].Count, base.Columns[col].Count-1)
		}
	}

	// Another label, or no private label configured, keeps the card.
	raw := fixtureRaw(t)
	for i := range raw.Items {
		if it := raw.Items[i].Content; it != nil && it.Number == 3176 {
			label("privately")(it)
		}
	}
	if _, ok := find(Build(raw, cfg, now), 3176); !ok {
		t.Error("a label that only starts with private must not drop the card")
	}
	if ExcludeLabels(nil) != "" {
		t.Error("no labels, no filter")
	}
}

// «шаг #N» does not name a private parent; a cut label list of the parent
// counts as private too.
func TestPrivateParentIsNotNamed(t *testing.T) {
	cfg := config.Default().Board
	parentOf := func(change func(*labelPage)) *Ref {
		t.Helper()
		raw := fixtureRaw(t)
		for i := range raw.Items {
			if it := raw.Items[i].Content; it != nil && it.Number == 3287 && it.Parent != nil && change != nil {
				change(&it.Parent.Labels)
			}
		}
		for _, col := range Build(raw, cfg, now).Columns {
			for _, c := range col.Cards {
				if c.Number == 3287 {
					return c.Parent
				}
			}
		}
		t.Fatal("no #3287 on the board")
		return nil
	}
	if p := parentOf(nil); p == nil || p.Number != 3286 {
		t.Fatalf("#3287 is a step of #3286 in the fixture: %+v", p)
	}
	add := func(name string) func(*labelPage) {
		return func(l *labelPage) {
			l.Nodes = append(l.Nodes, struct {
				Name string `json:"name"`
			}{Name: name})
		}
	}
	for name, change := range map[string]func(*labelPage){
		"finance":  add("finance"),
		"Private":  add("Private"),
		"cut list": func(l *labelPage) { l.PageInfo.HasNextPage = true },
	} {
		if p := parentOf(change); p != nil {
			t.Errorf("%s: the parent is named: %+v", name, p)
		}
	}
	if p := parentOf(add("bug")); p == nil {
		t.Error("an open parent must stay")
	}
	if !strings.Contains(visibleQuery, "parent { number repository { nameWithOwner } labels(first: 100) { pageInfo { hasNextPage } nodes { name } } }") {
		t.Fatal("the query must read the labels of the parent with pageInfo")
	}
}

// The done counters are read at most every CountersEvery; between reads the
// cached closings are served (the windows still slide on now).
func TestCountersEvery(t *testing.T) {
	q := newPagesQuerier(t)
	src := &GitHubSource{Q: q, Cfg: config.Default().Board, CountersEvery: 5 * time.Minute}
	closedReads := func() int {
		n := 0
		for _, v := range q.vars {
			if _, ok := v["recent"]; ok {
				n++
			}
		}
		return n
	}
	first, err := src.Fetch(context.Background(), now)
	if err != nil || closedReads() != 2 {
		t.Fatalf("first fetch: %v, closed pages %d", err, closedReads())
	}
	for _, at := range []time.Duration{time.Minute, 5*time.Minute - time.Second} {
		raw, err := src.Fetch(context.Background(), now.Add(at))
		if err != nil || closedReads() != 2 {
			t.Fatalf("+%s: %v, closed pages %d", at, err, closedReads())
		}
		if raw.DoneTotal != first.DoneTotal || len(raw.RecentClosed) != len(first.RecentClosed) || len(raw.Items) != len(first.Items) {
			t.Fatalf("+%s: cached counters differ", at)
		}
	}
	if _, err := src.Fetch(context.Background(), now.Add(5*time.Minute)); err != nil || closedReads() != 4 {
		t.Fatalf("+5m: the counters are due: %v, closed pages %d", err, closedReads())
	}
	// A clock that went back reads them again rather than trust the cache.
	if _, err := src.Fetch(context.Background(), now); err != nil || closedReads() != 6 {
		t.Fatalf("clock back: closed pages %d", closedReads())
	}
	// Zero interval: every fetch reads them.
	src = &GitHubSource{Q: q, Cfg: config.Default().Board}
	before := closedReads()
	for range 2 {
		if _, err := src.Fetch(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if closedReads() != before+4 {
		t.Fatalf("zero interval: %d closed pages, want %d", closedReads(), before+4)
	}
}

// Every column shows the issue opened last on top («Бэклог» — the owner's
// words of 20.12.2026, all columns — 21.12.2026); a column configured without
// an order keeps the board's (POSITION).
// OrderNewest: by the creation of the issue (the default until 21.12.2026).
func TestColumnsNewestFirst(t *testing.T) {
	cfg := config.Default().Board
	cfg.Columns = slices.Clone(cfg.Columns)
	for i := range cfg.Columns {
		cfg.Columns[i].Order = config.OrderNewest
	}
	if !strings.Contains(itemFields, "stateReason createdAt closedAt") {
		t.Fatal("itemFields must read when the issue was opened")
	}
	at := func(days int) *time.Time {
		v := now.AddDate(0, 0, days)
		return &v
	}
	base := fixtureRaw(t).Items[0] // PVTI_1, #3287, Todo
	item := func(id string, number int, status string, opened, added *time.Time) RawItem {
		it := base
		content := *base.Content
		it.ID, it.Content, it.CreatedAt = id, &content, added
		it.Content.Number, it.Content.CreatedAt = number, opened
		it.Status = &selectValue{Name: status}
		return it
	}
	// Board order (POSITION) first to last.
	raw := Raw{Items: []RawItem{
		item("A", 1, "Todo", at(-30), nil),
		item("B", 2, "Todo", at(-2), nil),
		item("C", 3, "Todo", nil, at(-1)), // no issue time: added to the board
		item("D", 4, "Todo", nil, nil),    // no time at all: last
		item("E", 5, "Todo", at(-2), nil), // a tie with B keeps the board order
		item("F", 6, "Todo", at(-10), nil),
		item("R1", 7, "Ready", at(-30), nil),
		item("R2", 8, "Ready", at(-1), nil),
	}}
	numbers := func(cs []Card) []int {
		var out []int
		for _, c := range cs {
			out = append(out, c.Number)
		}
		return out
	}
	snap := Build(raw, cfg, now)
	if got, want := numbers(cards(snap, "Todo")), []int{3, 2, 5, 6, 1, 4}; !slices.Equal(got, want) {
		t.Fatalf("Бэклог %v, want %v", got, want)
	}
	if got, want := numbers(cards(snap, "Ready")), []int{8, 7}; !slices.Equal(got, want) {
		t.Fatalf("Проработаны %v, want newest first %v", got, want)
	}
	if snap.Columns[0].Count != 6 {
		t.Fatalf("count %d", snap.Columns[0].Count)
	}
	// A column configured without an order keeps the board's.
	cfg.Columns = slices.Clone(cfg.Columns)
	cfg.Columns[1].Order = ""
	if got, want := numbers(cards(Build(raw, cfg, now), "Ready")), []int{7, 8}; !slices.Equal(got, want) {
		t.Fatalf("Проработаны without an order %v, want the board order %v", got, want)
	}
}

// Every column by default: the card that entered the column last on top
// (the owner, 21.12.2026), by when its status was last set.
func TestColumnsLatestArrivalFirst(t *testing.T) {
	cfg := config.Default().Board
	for _, col := range cfg.Columns {
		if col.Order != config.OrderEntered {
			t.Fatalf("column %q is not ordered by arrival: %+v", col.Status, col)
		}
	}
	if !strings.Contains(itemFields, "ProjectV2ItemFieldSingleSelectValue { name updatedAt }") {
		t.Fatal("itemFields must read when the status was set")
	}
	at := func(days int) *time.Time {
		v := now.AddDate(0, 0, days)
		return &v
	}
	base := fixtureRaw(t).Items[0]
	item := func(id string, number int, status string, opened, added, entered *time.Time) RawItem {
		it := base
		content := *base.Content
		it.ID, it.Content, it.CreatedAt = id, &content, added
		it.Content.Number, it.Content.CreatedAt = number, opened
		it.Status = &selectValue{Name: status, UpdatedAt: entered}
		return it
	}
	raw := Raw{Items: []RawItem{
		// An old issue that moved in an hour ago is on top of a new one
		// that came a day ago.
		item("A", 1, "In progress", at(-60), at(-60), at(-1)),
		item("B", 2, "In progress", at(-3), at(-3), at(-2)),
		// Without the status time: when it was added to the board.
		item("C", 3, "In progress", at(-90), at(-5), nil),
		// Without both: when the issue was opened; without any: last.
		item("D", 4, "In progress", at(-4), nil, nil),
		item("E", 5, "In progress", nil, nil, nil),
		// A tie keeps the board order.
		item("F", 6, "In progress", at(-50), at(-50), at(-2)),
	}}
	got := []int{}
	for _, c := range cards(Build(raw, cfg, now), "In progress") {
		got = append(got, c.Number)
	}
	if want := []int{1, 2, 6, 4, 3, 5}; !slices.Equal(got, want) {
		t.Fatalf("Выполняются %v, want %v", got, want)
	}
}

// Labels on GitHub and names in the config may differ in case, either way
// round, and the old and the new spelling together give one label.
func TestLabelCaseDoesNotMatter(t *testing.T) {
	cfg := config.Default().Board
	allowed := map[string]string{"service:datus": "service:Datus"}
	raw := fixtureRaw(t)
	for _, names := range [][]string{{"service:datus"}, {"service:Datus"}, {"service:datus", "service:Datus"}} {
		item := raw.Items[0]
		content := *item.Content
		content.Labels.Nodes = nil
		for _, name := range names {
			content.Labels.Nodes = append(content.Labels.Nodes, struct {
				Name string `json:"name"`
			}{name})
		}
		item.Content = &content
		card := buildCard(item, cfg, allowed, func(string) int { return 0 })
		if !reflect.DeepEqual(card.Labels, []string{"service:Datus"}) {
			t.Errorf("labels %v gave %v", names, card.Labels)
		}
	}
}
