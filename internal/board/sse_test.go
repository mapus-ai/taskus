package board

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

type sseEvent struct{ id, name, data string }

// sseReader reads events from a stream answer, one at a time.
// sseReader is one open stream; the body is closed at the end of the test.
type sseReader struct {
	status int
	header http.Header
	sc     *bufio.Scanner
}

func (r *sseReader) next(t *testing.T) sseEvent {
	t.Helper()
	var e sseEvent
	for r.sc.Scan() {
		line := r.sc.Text()
		switch {
		case line == "":
			if e.name != "" {
				return e
			}
		case strings.HasPrefix(line, "id: "):
			e.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			e.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			e.data = strings.TrimPrefix(line, "data: ")
		}
	}
	t.Fatalf("stream ended: %v", r.sc.Err())
	return e
}

func streamServer(t *testing.T, store *Store, g *gate, pulseEvery time.Duration) *httptest.Server {
	t.Helper()
	e := echo.New()
	e.IPExtractor = echo.ExtractIPDirect()
	e.GET("/events", events(store, g, pulseEvery))
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	return srv
}

func open(t *testing.T, ctx context.Context, url, last string) *sseReader {
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url+"/events", nil)
	if last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return &sseReader{status: resp.StatusCode, header: resp.Header, sc: bufio.NewScanner(resp.Body)}
}

func TestStream(t *testing.T) {
	store := &Store{}
	srv := streamServer(t, store, &gate{}, time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Before the first load: 503, the page falls back to /api/board.
	if r := open(t, ctx, srv.URL, ""); r.status != http.StatusServiceUnavailable {
		t.Fatalf("before load: %d", r.status)
	}

	first := snap(map[string][]string{"Todo": {"a", "b"}, "Ready": {"x"}})
	if _, err := store.Set(*first); err != nil {
		t.Fatal(err)
	}
	r := open(t, ctx, srv.URL, "")
	if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") || r.header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("headers %v", r.header)
	}
	s := r.next(t)
	var got Snapshot
	if s.name != "snapshot" || json.Unmarshal([]byte(s.data), &got) != nil || len(got.Columns[0].Cards) != 2 {
		t.Fatalf("first event %+v", s)
	}

	// A card moves: the stream gets the move, then the head.
	second := snap(map[string][]string{"Todo": {"a"}, "Ready": {"b", "x"}})
	if n, err := store.Set(*second); err != nil || n != 1 {
		t.Fatalf("set: %d %v", n, err)
	}
	moved := r.next(t)
	head := r.next(t)
	var ch Change
	if moved.name != "card.moved" || json.Unmarshal([]byte(moved.data), &ch) != nil ||
		ch.Card.ID != "b" || ch.From != "Todo" || ch.To != "Ready" || ch.After != nil {
		t.Fatalf("move %+v", moved)
	}
	var h Head
	if head.name != "board" || json.Unmarshal([]byte(head.data), &h) != nil || h.Version != 2 {
		t.Fatalf("head %+v", head)
	}

	// Back after a drop at the move: only the head after it.
	r2 := open(t, ctx, srv.URL, moved.id)
	if e := r2.next(t); e.name != "board" || e.id != head.id {
		t.Fatalf("resume %+v", e)
	}
	// An id of another run of the service (or garbage): a snapshot.
	for _, last := range []string{"zz.1", "nonsense", s.id + "9"} {
		r3 := open(t, ctx, srv.URL, last)
		if e := r3.next(t); e.name != "snapshot" {
			t.Fatalf("last %q: %+v", last, e)
		}
	}
}

func TestStreamFallsBehindTheRing(t *testing.T) {
	store := &Store{}
	if _, err := store.Set(*snap(map[string][]string{"Todo": {"a"}})); err != nil {
		t.Fatal(err)
	}
	stream, first := store.Open("")
	defer stream.Close()
	if len(first) != 1 || first[0].Name != "snapshot" {
		t.Fatalf("first %+v", first)
	}
	// More heads than the ring keeps: the page gets a snapshot, not a gap.
	for range feedSize + 5 {
		if _, err := store.Set(*snap(map[string][]string{"Todo": {"a"}})); err != nil {
			t.Fatal(err)
		}
	}
	if next := stream.Next(); len(next) != 1 || next[0].Name != "snapshot" {
		t.Fatalf("behind the ring: %d events, first %q", len(next), next[0].Name)
	}
	if next := stream.Next(); len(next) != 0 {
		t.Fatalf("nothing new: %d", len(next))
	}
}

func TestStreamPulseAndLimits(t *testing.T) {
	store := &Store{}
	if _, err := store.Set(*snap(map[string][]string{"Todo": {"a"}})); err != nil {
		t.Fatal(err)
	}
	g := &gate{}
	srv := streamServer(t, store, g, 50*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	r := open(t, ctx, srv.URL, "")
	r.next(t) // snapshot
	if e := r.next(t); e.name != "ping" || e.id != "" {
		t.Fatalf("pulse %+v", e)
	}
	for range maxStreamsPerIP - 1 {
		if r := open(t, ctx, srv.URL, ""); r.status != http.StatusOK {
			t.Fatalf("stream refused early: %d", r.status)
		}
	}
	if r := open(t, ctx, srv.URL, ""); r.status != http.StatusTooManyRequests || r.header.Get("Retry-After") == "" {
		t.Fatalf("over the limit: %d", r.status)
	}
	if g.enter("10.0.0.2") == false {
		t.Fatal("another address must get in")
	}
	g.leave("10.0.0.2")
}
