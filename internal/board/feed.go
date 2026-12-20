package board

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Event is one message of the stream /events: an SSE id, a name and JSON.
type Event struct {
	ID   string
	Name string
	Data []byte
}

// feedSize is how many events the ring keeps for a page that reconnects.
const feedSize = 1000

// feed is the ring of the latest events and the pages waiting for new ones.
// It lives inside Store: a board and its events change under one lock, so a
// page that takes a snapshot at event N gets exactly the events after N.
//
// Ids are "<epoch>.<seq>": a restart begins a new epoch, and a page coming
// back with an id of another epoch gets a snapshot instead of a wrong resume.
type feed struct {
	epoch  string
	seq    uint64
	ring   []Event // oldest first, at most feedSize
	waking map[chan struct{}]struct{}
}

func newFeed(now time.Time) *feed {
	return &feed{epoch: strconv.FormatInt(now.UnixNano(), 36), waking: map[chan struct{}]struct{}{}}
}

func (f *feed) id(seq uint64) string {
	return f.epoch + "." + strconv.FormatUint(seq, 10)
}

func (f *feed) push(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f.seq++
	f.ring = append(f.ring, Event{ID: f.id(f.seq), Name: name, Data: data})
	if len(f.ring) > feedSize {
		f.ring = append(f.ring[:0:0], f.ring[len(f.ring)-feedSize:]...)
	}
	return nil
}

// after is the events following the id; ok is false when the id is not
// of this epoch or already left the ring (the page needs a snapshot).
func (f *feed) after(id string) (events []Event, ok bool) {
	epoch, num, found := strings.Cut(id, ".")
	if !found || epoch != f.epoch {
		return nil, false
	}
	seq, err := strconv.ParseUint(num, 10, 64)
	if err != nil || seq > f.seq {
		return nil, false
	}
	if seq == f.seq {
		return nil, true
	}
	oldest := f.seq - uint64(len(f.ring)) + 1
	if seq+1 < oldest {
		return nil, false
	}
	return append([]Event(nil), f.ring[seq+1-oldest:]...), true
}

func (f *feed) wake() {
	for ch := range f.waking {
		select {
		case ch <- struct{}{}:
		default: // already woken
		}
	}
}

// Stream is a page's view of the store for /events.
type Stream struct {
	store *Store
	wake  chan struct{}
	last  string
}

// Open starts a stream: the events after lastID when the ring still has
// them, otherwise a snapshot event. Nil before the first load.
func (s *Store) Open(lastID string) (*Stream, []Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap == nil {
		return nil, nil
	}
	st := &Stream{store: s, wake: make(chan struct{}, 1)}
	s.feed.waking[st.wake] = struct{}{}
	if events, ok := s.feed.after(lastID); ok && lastID != "" {
		st.last = s.feed.id(s.feed.seq)
		return st, events
	}
	st.last = s.feed.id(s.feed.seq)
	return st, []Event{{ID: st.last, Name: "snapshot", Data: s.body}}
}

// Wake fires when new events may be there.
func (st *Stream) Wake() <-chan struct{} { return st.wake }

// Next is the events since the last call (or a snapshot when the page fell
// behind the ring).
func (st *Stream) Next() []Event {
	s := st.store
	s.mu.Lock()
	defer s.mu.Unlock()
	events, ok := s.feed.after(st.last)
	st.last = s.feed.id(s.feed.seq)
	if !ok {
		return []Event{{ID: st.last, Name: "snapshot", Data: s.body}}
	}
	return events
}

// Close stops waking the stream.
func (st *Stream) Close() {
	st.store.mu.Lock()
	defer st.store.mu.Unlock()
	delete(st.store.feed.waking, st.wake)
}

// publish puts the changes from old to the new snapshot and the new head
// into the feed. Called by Set under the lock.
func (s *Store) publish(old *Snapshot, next *Snapshot) (int, error) {
	n := 0
	if old != nil && old.Version != next.Version {
		for _, ch := range Diff(old, next) {
			if err := s.feed.push(ch.Type, ch); err != nil {
				return n, fmt.Errorf("feed: %w", err)
			}
			n++
		}
	}
	if err := s.feed.push("board", HeadOf(next)); err != nil {
		return n, fmt.Errorf("feed: %w", err)
	}
	s.feed.wake()
	return n, nil
}
