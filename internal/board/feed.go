package board

import (
	"bytes"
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
	f.pushRaw(name, data)
	return nil
}

func (f *feed) pushRaw(name string, data []byte) {
	f.seq++
	f.ring = append(f.ring, Event{ID: f.id(f.seq), Name: name, Data: data})
	if len(f.ring) > feedSize {
		f.ring = append(f.ring[:0:0], f.ring[len(f.ring)-feedSize:]...)
	}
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
	return st, s.snapshot(st.last)
}

// snapshot is what a page starts from: the board, then the latest state of
// every part riding the stream. Called under the lock.
func (s *Store) snapshot(id string) []Event {
	events := []Event{{ID: id, Name: "snapshot", Data: s.body}}
	for _, name := range s.sideNames {
		events = append(events, Event{ID: id, Name: name, Data: s.side[name]})
	}
	return events
}

// SetSide keeps the latest state of another part of the service (the face)
// that rides this stream, so a page keeps one connection: a page gets it
// right after the snapshot, and every change as an event of that name. An
// unchanged state sends nothing and returns false.
func (s *Store) SetSide(name string, v any) (bool, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, had := s.side[name]
	if had && bytes.Equal(old, data) {
		return false, nil
	}
	if s.side == nil {
		s.side = map[string][]byte{}
	}
	if !had {
		s.sideNames = append(s.sideNames, name)
	}
	s.side[name] = data
	// Before the first board there are no streams: the state waits for the
	// first snapshot.
	if s.feed != nil {
		s.feed.pushRaw(name, data)
		s.feed.wake()
	}
	return true, nil
}

// Push sends a one-off event (the face's "face.event") to the open streams.
// It is not repeated after a snapshot; before the first board it is dropped.
func (s *Store) Push(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.feed == nil {
		return nil
	}
	s.feed.pushRaw(name, data)
	s.feed.wake()
	return nil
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
		return s.snapshot(st.last)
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
