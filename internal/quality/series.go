package quality

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"time"
)

// Point is one window of the series: the index, its interval and the
// scores К1–К7. The chart puts it at To, the end of the window.
type Point struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Version string `json:"version"`
	Index   int    `json:"index"`
	CILow   *int   `json:"ci_low,omitempty"`
	CIHigh  *int   `json:"ci_high,omitempty"`
	// Scores are К1–К7 in order; nil where unknown.
	Scores [Components]*float64 `json:"scores"`
	// Daily marks a point of the daily series from Prometheus (mapus#3303);
	// the others are the reports and the old index.csv.
	Daily bool `json:"daily,omitempty"`
}

// historyColumns are the columns of index.csv the series needs.
var historyColumns = []string{"from", "to", "version", "index", "ci_low", "ci_high",
	"s1", "s2", "s3", "s4", "s5", "s6", "s7"}

// ParseHistory reads index.csv. A window may be computed several times
// (methodology versions v1…v3): the last row of a window wins. Rows
// without an index (not computed) are skipped.
func ParseHistory(data []byte) ([]Point, error) {
	r := csv.NewReader(bytes.NewReader(data))
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("history head: %w", err)
	}
	col := map[string]int{}
	for i, name := range head {
		col[name] = i
	}
	for _, name := range historyColumns {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("history has no column %q", name)
		}
	}
	byWindow := map[[2]string]Point{}
	for line := 2; ; line++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("history line %d: %w", line, err)
		}
		get := func(name string) string { return rec[col[name]] }
		if get("index") == "" {
			continue
		}
		p := Point{From: get("from"), To: get("to"), Version: get("version")}
		if p.Index, err = strconv.Atoi(get("index")); err != nil {
			return nil, fmt.Errorf("history line %d: index %q", line, get("index"))
		}
		if p.CILow, err = optInt(get("ci_low")); err != nil {
			return nil, fmt.Errorf("history line %d: %w", line, err)
		}
		if p.CIHigh, err = optInt(get("ci_high")); err != nil {
			return nil, fmt.Errorf("history line %d: %w", line, err)
		}
		for i := range Components {
			s := get(fmt.Sprintf("s%d", i+1))
			if s == "" {
				continue
			}
			f, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return nil, fmt.Errorf("history line %d: s%d %q", line, i+1, s)
			}
			p.Scores[i] = &f
		}
		byWindow[[2]string{p.From, p.To}] = p // the last calculation wins
	}
	return sortPoints(byWindow), nil
}

// PointOf is the series point of a report block; false when the block has
// no index.
func PointOf(b Block) (Point, bool) {
	if b.Index == nil {
		return Point{}, false
	}
	p := Point{From: b.From, To: b.To, Version: b.Version, Index: *b.Index,
		CILow: b.CILow, CIHigh: b.CIHigh}
	for i, c := range b.Components {
		if i < Components {
			p.Scores[i] = c.Score
		}
	}
	return p, true
}

// Series merges the history with the report points. A report is the last
// calculation of its window, so it replaces the history row (or the daily
// point) of that window.
// Only windows of the given length (days) go in: a chart of mixed lengths
// would compare unlike things.
func Series(history, reports []Point, days int) []Point {
	byWindow := map[[2]string]Point{}
	for _, list := range [][]Point{history, reports} {
		for _, p := range list {
			if days > 0 && windowDays(p) != days {
				continue
			}
			byWindow[[2]string{p.From, p.To}] = p
		}
	}
	return sortPoints(byWindow)
}

func sortPoints(m map[[2]string]Point) []Point {
	out := make([]Point, 0, len(m))
	for _, p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Point) int {
		if a.To != b.To {
			return compareStrings(a.To, b.To)
		}
		return compareStrings(a.From, b.From)
	})
	return out
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func optInt(s string) (*int, error) {
	if s == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil, fmt.Errorf("number %q", s)
	}
	return &n, nil
}

// windowDays is the length of [From, To) in days; 0 when a date is broken.
func windowDays(p Point) int {
	from, err1 := time.Parse(time.DateOnly, p.From)
	to, err2 := time.Parse(time.DateOnly, p.To)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(to.Sub(from).Hours() / 24)
}
