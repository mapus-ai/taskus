package board

import (
	"reflect"
	"time"
)

// Change is one step from a board to the next, as the page applies it. The
// steps of one Diff applied in order to the old columns give exactly the new
// ones: cards are placed after a neighbour (After), not at an index, so a
// card still waiting to leave a column does not shift the places of others.
type Change struct {
	// Type is card.removed, card.added, card.moved or card.updated.
	Type string `json:"-"`
	// ID names the card for card.removed; the others carry the card.
	ID   string `json:"id,omitempty"`
	Card *Card  `json:"card,omitempty"`
	// From and To are statuses (columns).
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// After is the card the moved or added one stands right under; empty
	// puts it at the top of the column. Only for card.added and card.moved.
	After *string `json:"after,omitempty"`
}

// Head is what closes every batch of changes: the parts of the board that
// are not cards. It goes out after every reload, changed or not, so the
// page always knows the time of the last good read.
type Head struct {
	Version  uint64    `json:"version"`
	LoadedAt time.Time `json:"loaded_at"`
	Counters Counters  `json:"counters"`
	Latest   string    `json:"latest,omitempty"`
}

// HeadOf is the head of a snapshot.
func HeadOf(s *Snapshot) Head {
	return Head{Version: s.Version, LoadedAt: s.LoadedAt, Counters: s.Counters, Latest: s.Latest}
}

// Diff is the changes from old to next:
//  1. cards no longer on the board are removed;
//  2. column by column, top to bottom, every card of next that is new, or
//     came from another column, or left the longest run of cards that kept
//     their order in its column, is placed after the card above it;
//  3. cards that stayed in place but changed (title, priority, labels,
//     progress) are updated.
//
// The run of cards that kept their order is the longest increasing
// subsequence of their old places: a card moved from the bottom of a column
// to the top is one move, not a shift of everything it passed.
func Diff(old, next *Snapshot) []Change {
	where := make(map[string]string)
	was := make(map[string]Card)
	place := make(map[string]int)
	for _, col := range old.Columns {
		for i, c := range col.Cards {
			where[c.ID], was[c.ID], place[c.ID] = col.Status, c, i
		}
	}
	keep := make(map[string]bool)
	for _, col := range next.Columns {
		for _, c := range col.Cards {
			keep[c.ID] = true
		}
	}

	var out []Change
	for _, col := range old.Columns {
		for _, c := range col.Cards {
			if !keep[c.ID] {
				out = append(out, Change{Type: "card.removed", ID: c.ID, From: col.Status})
			}
		}
	}

	var updates []Change
	for _, col := range next.Columns {
		// Cards that were in this column before, in their new order, by
		// their old places: the longest increasing run stays put.
		var stayed []Card
		var places []int
		for _, c := range col.Cards {
			if where[c.ID] == col.Status {
				stayed = append(stayed, c)
				places = append(places, place[c.ID])
			}
		}
		still := make(map[string]bool, len(stayed))
		for _, i := range longestIncreasing(places) {
			still[stayed[i].ID] = true
		}
		var above *string
		for i := range col.Cards {
			c := col.Cards[i]
			card := c
			switch from, ok := where[c.ID]; {
			case !ok:
				out = append(out, Change{Type: "card.added", Card: &card, To: col.Status, After: above})
			case !still[c.ID]:
				out = append(out, Change{Type: "card.moved", Card: &card, From: from, To: col.Status, After: above})
			case !reflect.DeepEqual(was[c.ID], c):
				updates = append(updates, Change{Type: "card.updated", Card: &card})
			}
			id := c.ID
			above = &id
		}
	}
	return append(out, updates...)
}

// longestIncreasing returns the positions (into xs) of one longest strictly
// increasing subsequence, in order. O(n log n).
func longestIncreasing(xs []int) []int {
	tails := []int{} // tails[k]: position of the smallest tail of a run of length k+1
	prev := make([]int, len(xs))
	for i, x := range xs {
		lo, hi := 0, len(tails)
		for lo < hi {
			mid := (lo + hi) / 2
			if xs[tails[mid]] < x {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		prev[i] = -1
		if lo > 0 {
			prev[i] = tails[lo-1]
		}
		if lo == len(tails) {
			tails = append(tails, i)
		} else {
			tails[lo] = i
		}
	}
	out := make([]int, len(tails))
	for k, i := len(tails)-1, -1; k >= 0; k-- {
		if k == len(tails)-1 {
			i = tails[k]
		}
		out[k] = i
		i = prev[i]
	}
	return out
}

// Apply plays changes on columns, as the page does; for tests and for the
// check that a diff is complete.
func Apply(columns []Column, changes []Change) []Column {
	lists := make(map[string][]Card, len(columns))
	for _, col := range columns {
		lists[col.Status] = append(make([]Card, 0, len(col.Cards)), col.Cards...)
	}
	drop := func(id string) {
		for s, cards := range lists {
			for i, c := range cards {
				if c.ID == id {
					lists[s] = append(cards[:i:i], cards[i+1:]...)
					return
				}
			}
		}
	}
	put := func(status string, after *string, card Card) {
		cards := lists[status]
		at := 0
		if after != nil {
			for i, c := range cards {
				if c.ID == *after {
					at = i + 1
					break
				}
			}
		}
		lists[status] = append(cards[:at:at], append([]Card{card}, cards[at:]...)...)
	}
	for _, ch := range changes {
		switch ch.Type {
		case "card.removed":
			drop(ch.ID)
		case "card.added":
			put(ch.To, ch.After, *ch.Card)
		case "card.moved":
			drop(ch.Card.ID)
			put(ch.To, ch.After, *ch.Card)
		case "card.updated":
			for s, cards := range lists {
				for i, c := range cards {
					if c.ID == ch.Card.ID {
						lists[s][i] = *ch.Card
					}
				}
			}
		}
	}
	out := make([]Column, len(columns))
	for i, col := range columns {
		out[i] = Column{Status: col.Status, Title: col.Title, Cards: lists[col.Status], Count: len(lists[col.Status])}
	}
	return out
}
