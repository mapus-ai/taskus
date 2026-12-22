package board

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

// Store holds the latest snapshot and its JSON, ready to serve.
type Store struct {
	mu      sync.RWMutex
	snap    *Snapshot
	content []byte // JSON of the snapshot without version and time
	body    []byte // JSON served to the page
	etag    string
	// failedAt is the time of the last failed reload, zero after a good one.
	failedAt time.Time
	// feed is the stream of changes to the pages (/events).
	feed *feed
	// side is the latest state of other parts of the service riding the
	// stream (the face's "status"), by event name, in the order first set.
	side      map[string][]byte
	sideNames []string
}

// Set stores a fresh build. The version grows only when the content changed;
// the load time is updated every time. The changes from the board before go
// to the feed of the pages; their number is returned (a full reload that
// finds changes is the reconciliation catching what webhooks missed).
func (s *Store) Set(snap Snapshot) (int, error) {
	content, err := json.Marshal(struct {
		Counters Counters   `json:"counters"`
		Columns  []Column   `json:"columns"`
		Labels   []LabelDef `json:"labels"`
	}{snap.Counters, snap.Columns, snap.Labels})
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap.Version = 1
	if s.snap != nil {
		snap.Version = s.snap.Version
		if !bytes.Equal(content, s.content) {
			snap.Version++
		}
	}
	body, err := json.Marshal(snap)
	if err != nil {
		return 0, err
	}
	if s.feed == nil {
		s.feed = newFeed(time.Now())
	}
	old := s.snap
	sum := sha256.Sum256(body)
	s.snap, s.content, s.body = &snap, content, body
	s.etag = `"` + hex.EncodeToString(sum[:12]) + `"`
	s.failedAt = time.Time{}
	return s.publish(old, s.snap)
}

// Fail records a failed reload; the last good snapshot stays. The reason
// is logged by the caller and not kept here.
func (s *Store) Fail(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failedAt = at
}

// JSON is the served body and its ETag; nil before the first load.
func (s *Store) JSON() (body []byte, etag string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.body, s.etag
}

// Snapshot is the latest snapshot; nil before the first load.
func (s *Store) Snapshot() *Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap
}

// Health is the part of /healthz about the board.
func (s *Store) Health() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h := map[string]any{"board_loaded": s.snap != nil}
	if s.snap != nil {
		cards := 0
		for _, c := range s.snap.Columns {
			cards += c.Count
		}
		h["board_version"] = s.snap.Version
		h["board_loaded_at"] = s.snap.LoadedAt
		h["board_cards"] = cards
	}
	// healthz is public: the reason of a failure (GitHub's words, names of
	// the organisation and permissions) goes to the log, not here.
	if !s.failedAt.IsZero() {
		h["board_failed"] = true
		h["board_failed_at"] = s.failedAt
	}
	return h
}
