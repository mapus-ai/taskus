package board

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/server"
)

const testSecret = "0123456789abcdef0123456789abcdef"

type pokes struct {
	mu   sync.Mutex
	got  []Poke
	full bool
}

func (p *pokes) Poke(x Poke) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.full {
		return false
	}
	p.got = append(p.got, x)
	return true
}

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// hookApp is the real server with the hook route, as main builds it.
func hookApp(t *testing.T, secretFile string, p *pokes) *echo.Echo {
	t.Helper()
	hook, err := NewHook([]byte(secretFile), p, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return server.New(server.Options{BasePath: "/workshop", Routes: []func(*echo.Group){hook.Route}})
}

func deliver(app *echo.Echo, event, delivery, signature string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/workshop/hook/github", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-GitHub-Delivery", delivery)
	if signature != "" {
		req.Header.Set("X-Hub-Signature-256", signature)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestHook(t *testing.T) {
	p := &pokes{}
	// The file ends with a line end: it is not part of the secret.
	app := hookApp(t, "  "+testSecret+"\n", p)
	closed := []byte(`{"action":"closed","issue":{"node_id":"I_1","number":7}}`)

	for name, tc := range map[string]struct {
		event, sig string
		body       []byte
		code       int
	}{
		"no signature":       {"issues", "", closed, http.StatusUnauthorized},
		"wrong secret":       {"issues", sign("another secret, long enough", closed), closed, http.StatusUnauthorized},
		"signature of other": {"issues", sign(testSecret, []byte("{}")), closed, http.StatusUnauthorized},
		"not hex":            {"issues", "sha256=zz", closed, http.StatusUnauthorized},
		"sha1 only":          {"issues", "sha1=" + strings.Repeat("0", 40), closed, http.StatusUnauthorized},
		"workflow run":       {"workflow_run", sign(testSecret, []byte(`{"action":"completed"}`)), []byte(`{"action":"completed"}`), http.StatusNoContent},
		"ping":               {"ping", sign(testSecret, []byte(`{"zen":"x"}`)), []byte(`{"zen":"x"}`), http.StatusNoContent},
		"broken payload":     {"issues", sign(testSecret, []byte(`{"issue":`)), []byte(`{"issue":`), http.StatusBadRequest},
	} {
		if rec := deliver(app, tc.event, "d-"+name, tc.sig, tc.body); rec.Code != tc.code {
			t.Errorf("%s: %d, want %d", name, rec.Code, tc.code)
		}
	}
	if len(p.got) != 0 {
		t.Fatalf("pokes from refused or ignored deliveries: %+v", p.got)
	}

	if rec := deliver(app, "issues", "d-1", sign(testSecret, closed), closed); rec.Code != http.StatusAccepted {
		t.Fatalf("closed: %d", rec.Code)
	}
	// A redelivery of the same delivery is answered and not acted on.
	if rec := deliver(app, "issues", "d-1", sign(testSecret, closed), closed); rec.Code != http.StatusOK {
		t.Fatalf("again: %d", rec.Code)
	}
	if want := []Poke{{Targets: []Target{{ID: "I_1", Issue: true}}, Counters: true}}; !reflect.DeepEqual(p.got, want) {
		t.Fatalf("pokes %+v", p.got)
	}

	// A full queue still answers 202: the reload catches the change.
	p.full = true
	if rec := deliver(app, "issues", "d-2", sign(testSecret, closed), closed); rec.Code != http.StatusAccepted {
		t.Fatalf("full queue: %d", rec.Code)
	}
}

func TestHookBodyLimits(t *testing.T) {
	p := &pokes{}
	app := hookApp(t, testSecret, p)
	// Above the 64 KB of the pages, below the hook's 1 MB: accepted.
	big, _ := json.Marshal(map[string]any{"action": "edited", "issue": map[string]any{
		"node_id": "I_2", "body": strings.Repeat("x", 200<<10)}})
	if rec := deliver(app, "issues", "d-big", sign(testSecret, big), big); rec.Code != http.StatusAccepted {
		t.Fatalf("200 KB: %d", rec.Code)
	}
	huge := bytes.Repeat([]byte("x"), maxHookBody+1)
	if rec := deliver(app, "issues", "d-huge", sign(testSecret, huge), huge); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over 1 MB: %d", rec.Code)
	}
	// Elsewhere the page limit stays.
	req := httptest.NewRequest(http.MethodPost, "/workshop/api/board", bytes.NewReader(big))
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("page path with 200 KB: %d", rec.Code)
	}
}

func TestHookTargets(t *testing.T) {
	for name, tc := range map[string]struct {
		event, body string
		want        Poke
		ok          bool
	}{
		"item": {"projects_v2_item", `{"action":"edited","projects_v2_item":{"node_id":"PVTI_1","content_node_id":"I_1","content_type":"Issue"}}`,
			Poke{Targets: []Target{{ID: "PVTI_1"}}}, true},
		"draft":    {"projects_v2_item", `{"action":"created","projects_v2_item":{"node_id":"PVTI_2","content_type":"DraftIssue"}}`, Poke{}, false},
		"labeled":  {"issues", `{"action":"labeled","issue":{"node_id":"I_3"}}`, Poke{Targets: []Target{{ID: "I_3", Issue: true}}}, true},
		"reopened": {"issues", `{"action":"reopened","issue":{"node_id":"I_3"}}`, Poke{Targets: []Target{{ID: "I_3", Issue: true}}, Counters: true}, true},
		"sub": {"sub_issues", `{"action":"sub_issue_added","parent_issue":{"node_id":"I_P"},"sub_issue":{"node_id":"I_S"}}`,
			Poke{Targets: []Target{{ID: "I_P", Issue: true}, {ID: "I_S", Issue: true}}}, true},
		"comment": {"issue_comment", `{"action":"created","issue":{"node_id":"I_3"}}`, Poke{}, false},
	} {
		got, ok, err := targets(tc.event, []byte(tc.body))
		if err != nil || ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v %v %v", name, got, ok, err)
		}
	}
	if _, err := NewHook([]byte("short\n"), &pokes{}, nil, nil); err == nil {
		t.Error("a short secret must be refused")
	}
}

func item(id, issue, status string) RawItem {
	return RawItem{ID: id, Status: &selectValue{Name: status}, Content: &rawIssue{Typename: "Issue", NodeID: issue, Number: len(id), Title: id}}
}

func TestPatch(t *testing.T) {
	raw := Raw{Items: []RawItem{item("A", "IA", "Todo"), item("B", "IB", "Todo"), item("C", "IC", "Ready")}, DoneTotal: 9}
	got := Patch(raw, Reread{
		Items:      []RawItem{item("B", "IB", "Done"), item("N", "IN", "Todo")},
		GoneItems:  []string{"A"},
		GoneIssues: []string{"IC"},
	})
	var ids []string
	for _, it := range got.Items {
		ids = append(ids, it.ID+":"+it.Status.Name)
	}
	if want := []string{"B:Done", "N:Todo"}; !reflect.DeepEqual(ids, want) || got.DoneTotal != 9 {
		t.Fatalf("patched %v, done %d", ids, got.DoneTotal)
	}
	if raw.Items[1].Status.Name != "Todo" {
		t.Fatal("the board read before must not change")
	}
}

// fakeNodes answers nodesQuery with a recorded "data".
type fakeNodes struct{ data string }

func (f fakeNodes) Do(_ context.Context, query string, vars map[string]any, out any) error {
	if !strings.Contains(query, "nodes(ids: $ids)") {
		return io.ErrUnexpectedEOF
	}
	return json.Unmarshal([]byte(f.data), out)
}

func TestReread(t *testing.T) {
	ours := `"project":{"number":2,"owner":{"login":"mapus-ai"}}`
	data := `{"rateLimit":{"cost":1,"remaining":4000},"nodes":[
	  {"__typename":"ProjectV2Item","id":"PVTI_1","status":{"name":"Done"},"content":{"__typename":"Issue","id":"I_1","number":1,"title":"one"},"isArchived":false,` + ours + `},
	  {"__typename":"ProjectV2Item","id":"PVTI_2","status":{"name":"Todo"},"isArchived":true,` + ours + `},
	  null,
	  {"__typename":"Issue","id":"I_4","projectItems":{"nodes":[
	    {"id":"PVTI_4x","status":{"name":"Todo"},"project":{"number":9,"owner":{"login":"mapus-ai"}}},
	    {"id":"PVTI_4","status":{"name":"Ready"},"content":{"__typename":"Issue","id":"I_4","number":4,"title":"four"},` + ours + `}]}},
	  {"__typename":"Issue","id":"I_5","projectItems":{"nodes":[]}},
	  null
	]}`
	src := &GitHubSource{Q: fakeNodes{data}, Cfg: config.Default().Board}
	rr, err := src.Reread(context.Background(), []Target{
		{ID: "PVTI_1"}, {ID: "PVTI_2"}, {ID: "PVTI_3"}, {ID: "I_4", Issue: true}, {ID: "I_5", Issue: true}, {ID: "I_6", Issue: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, it := range rr.Items {
		ids = append(ids, it.ID)
	}
	if !reflect.DeepEqual(ids, []string{"PVTI_1", "PVTI_4"}) ||
		!reflect.DeepEqual(rr.GoneItems, []string{"PVTI_2", "PVTI_3"}) ||
		// I_6 did not resolve: not readable is not gone.
		!reflect.DeepEqual(rr.GoneIssues, []string{"I_5"}) || rr.Cost != 1 {
		t.Fatalf("reread %+v", rr)
	}
}

// rereadSource is a board that a reread changes.
type rereadSource struct {
	mu       sync.Mutex
	raw      Raw
	reread   Reread
	counters Raw
	asked    [][]Target
	fail     error
	fetches  int
}

func (s *rereadSource) Fetch(context.Context, time.Time) (Raw, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fetches++
	return s.raw, nil
}
func (s *rereadSource) Reread(_ context.Context, t []Target) (Reread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, t)
	return s.reread, s.fail
}
func (s *rereadSource) Counters(context.Context, time.Time) (Raw, error) { return s.counters, nil }

func TestSyncerRereadsPokes(t *testing.T) {
	src := &rereadSource{
		raw:      Raw{Items: []RawItem{item("A", "IA", "Todo"), item("B", "IB", "Todo")}, DoneTotal: 5},
		reread:   Reread{Items: []RawItem{item("B", "IB", "Done")}, Cost: 1},
		counters: Raw{DoneTotal: 6, Cost: 2},
	}
	store := &Store{}
	due := make(chan time.Time)
	s := &Syncer{
		Source: src, Store: store, Cfg: config.Default().Board, Interval: time.Hour, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Gather: 20 * time.Millisecond,
		After: func(time.Duration) <-chan time.Time { return due },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	waitFor(t, func() bool { return store.Snapshot() != nil })
	stream, _ := store.Open("")
	defer stream.Close()

	// Two deliveries about one change: one reread, one move.
	s.Poke(Poke{Targets: []Target{{ID: "IB", Issue: true}}})
	s.Poke(Poke{Targets: []Target{{ID: "IB", Issue: true}}, Counters: true})
	waitFor(t, func() bool { return store.Snapshot().Counters.Done == 6 })
	if len(src.asked) != 1 || len(src.asked[0]) != 1 {
		t.Fatalf("rereads %+v", src.asked)
	}
	var names []string
	for _, e := range stream.Next() {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"card.moved", "board"}) {
		t.Fatalf("events %v", names)
	}
	if c := cards(*store.Snapshot(), "Done"); len(c) != 1 || c[0].ID != "B" {
		t.Fatalf("done %+v", c)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// A reread that fails does not leave the change to the next reload (60 s on
// prod, 5 min later): the board is reloaded at once.
func TestSyncerReloadsWhenRereadFails(t *testing.T) {
	src := &rereadSource{raw: Raw{Items: []RawItem{item("A", "IA", "Todo")}}, fail: io.ErrUnexpectedEOF}
	store := &Store{}
	due := make(chan time.Time)
	s := &Syncer{
		Source: src, Store: store, Cfg: config.Default().Board, Interval: time.Hour, Timeout: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Gather: 10 * time.Millisecond,
		After: func(time.Duration) <-chan time.Time { return due },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	waitFor(t, func() bool { return store.Snapshot() != nil })
	s.Poke(Poke{Targets: []Target{{ID: "IA", Issue: true}}})
	waitFor(t, func() bool { src.mu.Lock(); defer src.mu.Unlock(); return src.fetches == 2 })
}
