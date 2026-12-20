package quality

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

var now = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func testdataRaw(t *testing.T) Raw {
	t.Helper()
	raw, err := (&DirSource{Dir: "testdata/reports", HistoryFile: "testdata/index.csv"}).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// fakeGitHub answers the four calls of GitHubSource and counts them.
type fakeGitHub struct {
	mu      sync.Mutex
	list    []entry
	blobs   map[string]string
	history string // index.csv at the parent of the deleting commit
	onMain  bool   // index.csv is still on main
	calls   map[string]int
	accepts map[string]string
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls, f.accepts = map[string]int{}, map[string]string{}
	}
	key := r.URL.Path
	if ref := r.URL.Query().Get("ref"); ref != "" {
		key += "@" + ref
	}
	f.calls[key]++
	f.accepts[key] = r.Header.Get("Accept")
	const repo = "/repos/mapus-ai/mapus"
	switch {
	case key == repo+"/contents/man/quality/reports@main":
		_ = json.NewEncoder(w).Encode(f.list)
	case strings.HasPrefix(key, repo+"/git/blobs/"):
		text, ok := f.blobs[strings.TrimPrefix(key, repo+"/git/blobs/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, text)
	case key == repo+"/contents/man/quality/index.csv@main":
		if !f.onMain {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, f.history)
	case key == repo+"/commits":
		q := r.URL.Query()
		if q.Get("path") != "man/quality/index.csv" || q.Get("sha") != "main" {
			http.Error(w, "bad query", http.StatusBadRequest)
			return
		}
		if f.history == "" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		_, _ = io.WriteString(w, `[{"sha":"del","parents":[{"sha":"before"}]}]`)
	case key == repo+"/contents/man/quality/index.csv@before":
		_, _ = io.WriteString(w, f.history)
	default:
		http.NotFound(w, r)
	}
}

func newFake(t *testing.T) (*fakeGitHub, *GitHubSource) {
	t.Helper()
	raw := testdataRaw(t)
	f := &fakeGitHub{blobs: map[string]string{}, history: string(raw.History)}
	for i, r := range raw.Reports {
		sha := "sha" + string(rune('a'+i))
		f.list = append(f.list, entry{Name: r.Name + ".md", Path: "man/quality/reports/" + r.Name + ".md", SHA: sha, Type: "file"})
		f.blobs[sha] = r.Text
	}
	// Not reports: a readme and a directory.
	f.list = append(f.list,
		entry{Name: "README.md", SHA: "readme", Type: "file"},
		entry{Name: "2026-12-01_14d.md", SHA: "dir", Type: "dir"})
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, &GitHubSource{
		API: srv.URL, HTTP: srv.Client(), Repo: "mapus-ai/mapus", Ref: "main",
		Dir: "man/quality/reports", HistoryFile: "man/quality/index.csv",
	}
}

func TestGitHubSourceReadsReportsAndOldHistory(t *testing.T) {
	f, src := newFake(t)
	raw, err := src.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.Reports) != 4 || raw.Reports[3].Name != "2026-12-18_14d" {
		t.Fatalf("reports %+v", raw.Reports)
	}
	if string(raw.History) != f.history || len(raw.History) == 0 {
		t.Fatal("history must come from the parent of the commit that deleted it")
	}
	if f.calls["/repos/mapus-ai/mapus/git/blobs/readme"] != 0 || f.calls["/repos/mapus-ai/mapus/git/blobs/dir"] != 0 {
		t.Fatal("only report files are read")
	}
	if a := f.accepts["/repos/mapus-ai/mapus/git/blobs/shaa"]; a != "application/vnd.github.raw" {
		t.Fatalf("blob Accept %q", a)
	}
	if a := f.accepts["/repos/mapus-ai/mapus/contents/man/quality/reports@main"]; a != "application/vnd.github+json" {
		t.Fatalf("list Accept %q", a)
	}

	// The second read lists again but downloads nothing it has.
	if _, err := src.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.calls["/repos/mapus-ai/mapus/contents/man/quality/reports@main"] != 2 {
		t.Fatal("the list is read every time")
	}
	if f.calls["/repos/mapus-ai/mapus/git/blobs/shaa"] != 1 || f.calls["/repos/mapus-ai/mapus/commits"] != 1 {
		t.Fatalf("unchanged files are read again: %v", f.calls)
	}

	// A changed report is read by its new sha; a removed one is gone.
	f.mu.Lock()
	f.list[0].SHA = "shaz"
	f.blobs["shaz"] = f.blobs["shaa"]
	f.list = f.list[:3]
	f.mu.Unlock()
	raw, err = src.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.Reports) != 3 || f.calls["/repos/mapus-ai/mapus/git/blobs/shaz"] != 1 {
		t.Fatalf("after the change: %d reports, calls %v", len(raw.Reports), f.calls)
	}
	if _, kept := src.blobs["shaa"]; kept {
		t.Fatal("the cache keeps a blob no longer listed")
	}
}

func TestGitHubSourceHistory(t *testing.T) {
	f, src := newFake(t)
	f.onMain = true
	raw, err := src.Fetch(context.Background())
	if err != nil || string(raw.History) != f.history {
		t.Fatalf("history on main: %v", err)
	}
	if f.calls["/repos/mapus-ai/mapus/commits"] != 0 {
		t.Fatal("no commit search while the file is on main")
	}

	f, src = newFake(t)
	f.history = ""
	raw, err = src.Fetch(context.Background())
	if err != nil || raw.History != nil {
		t.Fatalf("a history that never existed is no history: %v %q", err, raw.History)
	}
}

func TestGitHubSourceErrors(t *testing.T) {
	f, src := newFake(t)
	delete(f.blobs, "shab")
	if _, err := src.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "2026-12-04_14d") {
		t.Fatalf("a missing blob must fail the read and name the report: %v", err)
	}

	f, src = newFake(t)
	f.blobs["shaa"] = strings.Repeat("x", 2<<20+1)
	if _, err := src.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "above") {
		t.Fatalf("an answer above 2 MB must fail: %v", err)
	}

	f, src = newFake(t)
	more := entry{Name: "2026-01-01_14d.md", SHA: "shaa", Type: "file"}
	for range 500 - 4 { // 4 reports are there
		f.list = append(f.list, more)
	}
	if raw, err := src.Fetch(context.Background()); err != nil || len(raw.Reports) != 500 {
		t.Fatalf("500 reports are allowed: %v", err)
	}
	f.list = append(f.list, more)
	if _, err := src.Fetch(context.Background()); err == nil {
		t.Fatal("more than 500 reports must fail")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer srv.Close()
	src = &GitHubSource{API: srv.URL, HTTP: srv.Client(), Repo: "mapus-ai/mapus", Ref: "main", Dir: "man/quality/reports"}
	if _, err := src.Fetch(context.Background()); err == nil {
		t.Fatal("a failed list must fail")
	}
}

type flakySource struct {
	raw Raw
	err error
}

func (s *flakySource) Fetch(context.Context) (Raw, error) { return s.raw, s.err }

func TestSyncerKeepsLastGood(t *testing.T) {
	src := &flakySource{raw: testdataRaw(t)}
	store := &Store{}
	reg := prometheus.NewRegistry()
	s := &Syncer{Source: src, Store: store, Interval: time.Hour, Timeout: time.Second,
		Logger: quiet(), Metrics: NewMetrics(reg), Now: func() time.Time { return now }}
	if err := s.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	snap := store.Snapshot()
	if snap.Version != 1 || snap.Latest == nil || snap.Latest.Block.To != "2026-12-18" || snap.Reports != 4 {
		t.Fatalf("snapshot %+v", snap)
	}
	if got := testutil.ToFloat64(s.Metrics.reports); got != 4 {
		t.Fatalf("reports metric %v", got)
	}
	if got := testutil.ToFloat64(s.Metrics.lastOK); got != float64(now.Unix()) {
		t.Fatalf("last success %v", got)
	}

	// The same content keeps the version; a failure keeps the data.
	if err := s.Once(context.Background()); err != nil || store.Snapshot().Version != 1 {
		t.Fatal("unchanged content must keep the version")
	}
	src.err = errors.New("secret detail")
	if err := s.Once(context.Background()); err == nil {
		t.Fatal("expected the failure")
	}
	if store.Snapshot() == nil {
		t.Fatal("a failure must keep the last good data")
	}
	h := map[string]any{}
	store.Health(h)
	if h["quality_failed"] != true || h["quality_reports"] != 4 || h["quality_failed_at"] != now {
		t.Fatalf("health %v", h)
	}
	if body, _ := json.Marshal(h); strings.Contains(string(body), "secret") {
		t.Fatal("health must not carry the error text")
	}
	if got := testutil.ToFloat64(s.Metrics.syncs.WithLabelValues("error")); got != 1 {
		t.Fatalf("error syncs %v", got)
	}

	// A changed report raises the version and clears the failure.
	src.err = nil
	src.raw.Reports = src.raw.Reports[:3]
	if err := s.Once(context.Background()); err != nil || store.Snapshot().Version != 2 {
		t.Fatalf("changed content must raise the version: %v", err)
	}
	h = map[string]any{}
	store.Health(h)
	if _, failed := h["quality_failed"]; failed {
		t.Fatal("a good load clears the failure")
	}
}

// A broken report is skipped, the rest is served, metrics may be absent.
func TestSyncerSkipsBrokenReport(t *testing.T) {
	raw := testdataRaw(t)
	raw.Reports = append(raw.Reports, File{Name: "2026-12-19_14d", Text: "# no block"})
	store := &Store{}
	s := &Syncer{Source: &flakySource{raw: raw}, Store: store, Timeout: time.Second, Logger: quiet()}
	if err := s.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if snap := store.Snapshot(); !reflect.DeepEqual(snap.Skipped, []string{"2026-12-19_14d"}) || snap.Reports != 4 {
		t.Fatalf("snapshot %+v", snap)
	}
}

// Run waits firstRetry after a failed first load and Interval otherwise.
func TestSyncerRunPauses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := &flakySource{raw: testdataRaw(t), err: errors.New("down")}
	var waits []time.Duration
	s := &Syncer{Source: src, Store: &Store{}, Interval: 24 * time.Hour, Timeout: time.Second,
		Logger: quiet(), Now: func() time.Time { return now }}
	s.After = func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		switch len(waits) {
		case 1:
			src.err = nil
		case 2:
			src.err = errors.New("down again")
		case 3:
			cancel()
			return make(chan time.Time)
		}
		ch := make(chan time.Time, 1)
		ch <- now
		return ch
	}
	s.Run(ctx)
	want := []time.Duration{time.Minute, 24 * time.Hour, 24 * time.Hour}
	if !reflect.DeepEqual(waits, want) {
		t.Fatalf("pauses %v, want %v", waits, want)
	}
}

func TestRoutes(t *testing.T) {
	store := &Store{}
	e := echo.New()
	Routes(store)(e.Group("/production"))
	do := func(method, path string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	rec := do(http.MethodGet, "/production/api/quality")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("before the first load: %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}

	snap, _ := Build(testdataRaw(t), now)
	if err := store.Set(snap); err != nil {
		t.Fatal(err)
	}
	rec = do(http.MethodGet, "/production/api/quality")
	etag := rec.Header().Get("ETag")
	if rec.Code != http.StatusOK || etag == "" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("after the load: %d %q", rec.Code, etag)
	}
	var got Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Latest == nil || got.Latest.Block.Index == nil || *got.Latest.Block.Index != 71 {
		t.Fatalf("body %s: %v", rec.Body.String(), err)
	}
	if rec = do(http.MethodGet, "/production/api/quality", "If-None-Match", etag); rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", rec.Code)
	}
	if rec = do(http.MethodHead, "/production/api/quality"); rec.Code != http.StatusOK {
		t.Fatalf("HEAD: %d", rec.Code)
	}

	// No report text and no list of reports leave the service (the owner's
	// decision 18 of 20.12.2026): the answer is the index and the series.
	rec = do(http.MethodGet, "/production/api/quality")
	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatal(err)
	}
	keys := slices.Sorted(maps.Keys(top))
	if !reflect.DeepEqual(keys, []string{"latest", "loaded_at", "series", "version"}) {
		t.Fatalf("keys %v", keys)
	}
	for _, word := range []string{"Сводка", "\"name\"", "report", "skipped", "change", "Изменение"} { // component titles are index data
		if strings.Contains(rec.Body.String(), word) {
			t.Errorf("the answer carries %q", word)
		}
	}
	if rec = do(http.MethodGet, "/production/api/quality/reports/2026-12-18_14d"); rec.Code != http.StatusNotFound {
		t.Fatalf("report pages are gone: %d", rec.Code)
	}
	if rec = do(http.MethodPost, "/production/api/quality"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rec.Code)
	}
}
