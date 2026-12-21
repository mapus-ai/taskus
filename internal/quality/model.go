package quality

import (
	"slices"
	"strings"
	"time"
)

// Snapshot is what <base>/api/quality returns: the index and its series.
// The text of the reports and their list stay inside (the owner's decision
// 18 of 20.12.2026: the production section shows the index, К1–К7 and the chart).
type Snapshot struct {
	// Version grows when the content changes.
	Version  int       `json:"version"`
	LoadedAt time.Time `json:"loaded_at"`
	// Latest is the newest report with a computed index; nil if none.
	Latest *Latest `json:"latest"`
	// Series is one point per window, oldest first: the history and the
	// reports, the last calculation of each window, same window length as
	// the latest report. A line joins only points of one version.
	Series []Point `json:"series"`
	// Reports counts the parsed reports; Skipped names those whose block
	// does not parse (contract broken). For health and logs only.
	Reports int      `json:"-"`
	Skipped []string `json:"-"`
	// Daily counts the daily points read from Prometheus.
	Daily int `json:"-"`
}

// Latest is the block of the newest report and the change against the
// previous report of the same methodology version and window length.
type Latest struct {
	Block Block `json:"block"`
	// Previous is the window before it; Delta = index - previous index.
	Previous *Window `json:"previous,omitempty"`
	Delta    *int    `json:"delta,omitempty"`
}

// Window is a past window and its index.
type Window struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Version string `json:"version"`
	Index   *int   `json:"index"`
}

// Build parses the reports and merges the series.
func Build(raw Raw, now time.Time) (Snapshot, []error) {
	snap := Snapshot{LoadedAt: now}
	var errs []error
	type parsed struct {
		name  string
		block Block
	}
	var ok []parsed
	for _, f := range raw.Reports {
		b, err := ParseReport(f.Text)
		if err != nil {
			snap.Skipped = append(snap.Skipped, f.Name)
			errs = append(errs, &ReportError{Name: f.Name, Err: err})
			continue
		}
		ok = append(ok, parsed{name: f.Name, block: b})
	}
	snap.Reports = len(ok)
	// Newest first: by window end, then by name.
	slices.SortFunc(ok, func(a, b parsed) int {
		if c := strings.Compare(b.block.To, a.block.To); c != 0 {
			return c
		}
		return strings.Compare(b.name, a.name)
	})
	var points []Point
	for _, p := range ok {
		if pt, has := PointOf(p.block); has {
			points = append(points, pt)
		}
	}
	for i, p := range ok {
		if p.block.Index == nil {
			continue
		}
		latest := &Latest{Block: p.block}
		for _, q := range ok[i+1:] {
			if q.block.Index != nil && q.block.Version == p.block.Version && q.block.Days == p.block.Days {
				d := *p.block.Index - *q.block.Index
				latest.Previous = &Window{From: q.block.From, To: q.block.To, Version: q.block.Version, Index: q.block.Index}
				latest.Delta = &d
				break
			}
		}
		snap.Latest = latest
		break
	}
	var history []Point
	if len(raw.History) > 0 {
		h, err := ParseHistory(raw.History)
		if err != nil {
			errs = append(errs, err)
		} else {
			history = h
		}
	}
	// The daily points go after index.csv (a newer calculation of the same
	// window) and before the reports, which replace them.
	history = append(history, raw.Daily...)
	snap.Daily = len(raw.Daily)
	days := 0
	if snap.Latest != nil {
		days = snap.Latest.Block.Days
	}
	snap.Series = Series(history, points, days)
	return snap, errs
}

// ReportError names the report whose block does not parse.
type ReportError struct {
	Name string
	Err  error
}

func (e *ReportError) Error() string { return e.Name + ": " + e.Err.Error() }
func (e *ReportError) Unwrap() error { return e.Err }
