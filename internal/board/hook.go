package board

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/labstack/echo/v4"

	"github.com/mapus-ai/taskus/internal/server"
)

// maxHookBody bounds a delivery; GitHub caps payloads at 25 MB, but the
// events read here are far below 1 MB.
const maxHookBody = 1 << 20

// rememberDeliveries is how many delivery ids are kept to drop redeliveries.
const rememberDeliveries = 4096

// Hook receives the webhooks of the app. The order is fixed:
//  1. the signature (HMAC SHA-256 of the body with the secret), compared in
//     constant time: anything unsigned is 401 and costs nothing more;
//  2. a delivery seen before is 200 and nothing else;
//  3. an event that does not touch the board (workflow runs, comments,
//     pushes) is 204, with no API call;
//  4. otherwise the item or issue it names is handed to the syncer (202):
//     the payload is only a reason to reread, the data comes from the API.
type Hook struct {
	Secret  []byte
	Syncer  interface{ Poke(Poke) bool }
	Metrics *Metrics
	Logger  *slog.Logger

	mu   sync.Mutex
	seen map[string]bool
	ring []string
}

// NewHook makes a hook; the secret is trimmed of spaces and line ends (a
// file written by hand often ends with one).
func NewHook(secret []byte, syncer interface{ Poke(Poke) bool }, m *Metrics, logger *slog.Logger) (*Hook, error) {
	s := []byte(strings.TrimSpace(string(secret)))
	if len(s) < 20 {
		return nil, errors.New("webhook secret is shorter than 20 characters")
	}
	return &Hook{Secret: s, Syncer: syncer, Metrics: m, Logger: logger}, nil
}

// Route adds POST <base>/hook/github.
func (h *Hook) Route(g *echo.Group) {
	g.POST(server.HookPath, h.handle)
}

func (h *Hook) handle(c echo.Context) error {
	req := c.Request()
	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), req.Body, maxHookBody))
	if err != nil {
		h.Metrics.hook("too_large")
		return echo.NewHTTPError(http.StatusRequestEntityTooLarge, "body too large")
	}
	if !h.signed(body, req.Header.Get("X-Hub-Signature-256")) {
		h.Metrics.hook("bad_signature")
		return echo.NewHTTPError(http.StatusUnauthorized, "bad signature")
	}
	if h.again(req.Header.Get("X-GitHub-Delivery")) {
		h.Metrics.hook("duplicate")
		return c.NoContent(http.StatusOK)
	}
	event := req.Header.Get("X-GitHub-Event")
	p, ok, err := targets(event, body)
	if err != nil {
		h.Metrics.hook("bad_payload")
		return echo.NewHTTPError(http.StatusBadRequest, "bad payload")
	}
	if !ok {
		h.Metrics.hook("ignored")
		return c.NoContent(http.StatusNoContent)
	}
	if !h.Syncer.Poke(p) {
		// The reload catches it; GitHub need not redeliver.
		h.Metrics.hook("queue_full")
		h.Logger.Warn("webhook dropped: queue full", "event", event)
		return c.NoContent(http.StatusAccepted)
	}
	h.Metrics.hook("accepted")
	return c.NoContent(http.StatusAccepted)
}

func (h *Hook) signed(body []byte, header string) bool {
	hexSum, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(hexSum)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, h.Secret)
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// again remembers the delivery id and tells whether it was seen.
func (h *Hook) again(id string) bool {
	if id == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.seen == nil {
		h.seen = make(map[string]bool, rememberDeliveries)
	}
	if h.seen[id] {
		return true
	}
	h.seen[id] = true
	h.ring = append(h.ring, id)
	if len(h.ring) > rememberDeliveries {
		delete(h.seen, h.ring[0])
		h.ring = h.ring[1:]
	}
	return false
}

// targets is what an event asks to reread; ok is false for events that do
// not touch the board.
func targets(event string, body []byte) (Poke, bool, error) {
	type node struct {
		NodeID string `json:"node_id"`
	}
	switch event {
	case "projects_v2_item":
		var p struct {
			Item *struct {
				NodeID        string `json:"node_id"`
				ContentNodeID string `json:"content_node_id"`
				ContentType   string `json:"content_type"`
			} `json:"projects_v2_item"`
		}
		if err := json.Unmarshal(body, &p); err != nil || p.Item == nil || p.Item.NodeID == "" {
			return Poke{}, false, errors.New("no projects_v2_item")
		}
		if p.Item.ContentType != "" && p.Item.ContentType != "Issue" {
			return Poke{}, false, nil // drafts and pull requests are not cards
		}
		return Poke{Targets: []Target{{ID: p.Item.NodeID}}}, true, nil
	case "issues":
		var p struct {
			Action string `json:"action"`
			Issue  *node  `json:"issue"`
		}
		if err := json.Unmarshal(body, &p); err != nil || p.Issue == nil || p.Issue.NodeID == "" {
			return Poke{}, false, errors.New("no issue")
		}
		closing := p.Action == "closed" || p.Action == "reopened" || p.Action == "deleted"
		return Poke{Targets: []Target{{ID: p.Issue.NodeID, Issue: true}}, Counters: closing}, true, nil
	case "sub_issues":
		var p struct {
			Parent *node `json:"parent_issue"`
			Sub    *node `json:"sub_issue"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			return Poke{}, false, err
		}
		var out Poke
		for _, n := range []*node{p.Parent, p.Sub} {
			if n != nil && n.NodeID != "" {
				out.Targets = append(out.Targets, Target{ID: n.NodeID, Issue: true})
			}
		}
		if len(out.Targets) == 0 {
			return Poke{}, false, errors.New("no issues")
		}
		return out, true, nil
	}
	return Poke{}, false, nil
}
