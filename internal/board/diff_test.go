package board

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

func snap(cols map[string][]string) *Snapshot {
	s := &Snapshot{}
	for _, status := range []string{"Todo", "Ready", "Done"} {
		col := Column{Status: status, Title: status, Cards: []Card{}}
		for _, id := range cols[status] {
			col.Cards = append(col.Cards, Card{ID: id, Number: int(id[0]), Title: id, Priority: "Medium"})
		}
		col.Count = len(col.Cards)
		s.Columns = append(s.Columns, col)
	}
	return s
}

func types(changes []Change) []string {
	out := make([]string, len(changes))
	for i, c := range changes {
		id := c.ID
		if c.Card != nil {
			id = c.Card.ID
		}
		out[i] = c.Type + " " + id
	}
	return out
}

func TestDiffSmallCases(t *testing.T) {
	old := snap(map[string][]string{"Todo": {"a", "b", "c", "d"}, "Ready": {"x"}})
	for name, tc := range map[string]struct {
		next *Snapshot
		want []string
	}{
		"nothing":       {snap(map[string][]string{"Todo": {"a", "b", "c", "d"}, "Ready": {"x"}}), nil},
		"one moves":     {snap(map[string][]string{"Todo": {"a", "c", "d"}, "Ready": {"b", "x"}}), []string{"card.moved b"}},
		"bottom to top": {snap(map[string][]string{"Todo": {"d", "a", "b", "c"}, "Ready": {"x"}}), []string{"card.moved d"}},
		"top to bottom": {snap(map[string][]string{"Todo": {"b", "c", "d", "a"}, "Ready": {"x"}}), []string{"card.moved a"}},
		"gone and new":  {snap(map[string][]string{"Todo": {"a", "b", "c", "d"}, "Done": {"n"}}), []string{"card.removed x", "card.added n"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := Diff(old, tc.next)
			if !reflect.DeepEqual(types(got), tc.want) && !(len(got) == 0 && tc.want == nil) {
				t.Fatalf("changes %v, want %v", types(got), tc.want)
			}
			if cols := Apply(old.Columns, got); !reflect.DeepEqual(cols, tc.next.Columns) {
				t.Fatalf("applied %+v\nwant %+v", cols, tc.next.Columns)
			}
		})
	}
}

func TestDiffUpdatesInPlace(t *testing.T) {
	old := snap(map[string][]string{"Todo": {"a", "b"}})
	next := snap(map[string][]string{"Todo": {"a", "b"}})
	next.Columns[0].Cards[1].Priority = "High"
	got := Diff(old, next)
	if want := []string{"card.updated b"}; !reflect.DeepEqual(types(got), want) {
		t.Fatalf("changes %v, want %v", types(got), want)
	}
	// A moved card carries its new details; no second event for them.
	next2 := snap(map[string][]string{"Ready": {"b"}, "Todo": {"a"}})
	next2.Columns[1].Cards[0].Title = "B2"
	got = Diff(old, next2)
	if want := []string{"card.moved b"}; !reflect.DeepEqual(types(got), want) || got[0].Card.Title != "B2" {
		t.Fatalf("changes %v", types(got))
	}
}

// Any two boards: the changes applied to the old one give the new one.
func TestDiffAppliesToTheNextBoard(t *testing.T) {
	r := rand.New(rand.NewPCG(3291, 3289))
	ids := make([]string, 40)
	for i := range ids {
		ids[i] = fmt.Sprintf("c%02d", i)
	}
	random := func() *Snapshot {
		cols := map[string][]string{}
		for _, i := range r.Perm(len(ids))[:r.IntN(len(ids))] {
			status := []string{"Todo", "Ready", "Done"}[r.IntN(3)]
			cols[status] = append(cols[status], ids[i])
		}
		s := snap(cols)
		for ci := range s.Columns {
			for k := range s.Columns[ci].Cards {
				if r.IntN(5) == 0 {
					s.Columns[ci].Cards[k].Priority = "High"
				}
			}
		}
		return s
	}
	for n := range 500 {
		old, next := random(), random()
		changes := Diff(old, next)
		if cols := Apply(old.Columns, changes); !reflect.DeepEqual(cols, next.Columns) {
			t.Fatalf("pair %d: applied\n%+v\nwant\n%+v\nchanges %v", n, cols, next.Columns, types(changes))
		}
	}
}

func TestLongestIncreasing(t *testing.T) {
	for _, tc := range []struct{ in, want []int }{
		{nil, []int{}},
		{[]int{0, 1, 2}, []int{0, 1, 2}},
		{[]int{3, 0, 1, 2}, []int{1, 2, 3}},
		{[]int{1, 2, 3, 0}, []int{0, 1, 2}},
		{[]int{2, 0, 3, 1, 4}, []int{1, 3, 4}},
	} {
		if got := longestIncreasing(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.in, got, tc.want)
		}
	}
}
