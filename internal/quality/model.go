package quality

import (
	"slices"
	"strings"
	"time"
)

// Snapshot is what <base>/api/quality returns.
type Snapshot struct {
	// Version grows when the content changes.
	Version  int       `json:"version"`
	LoadedAt time.Time `json:"loaded_at"`
	// Latest is the newest report with a computed index; nil if none.
	Latest *Latest `json:"latest"`
	// Reports are all parsed reports, newest first.
	Reports []Summary `json:"reports"`
	// Series is one point per window, oldest first: the history and the
	// reports, the last calculation of each window, same window length as
	// the latest report. A line joins only points of one version.
	Series []Point `json:"series"`
	// Skipped are reports whose block does not parse (contract broken).
	Skipped []string `json:"skipped,omitempty"`
}

// Latest is the newest report: its block and the change against the
// previous report of the same methodology version.
type Latest struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Block Block  `json:"block"`
	// Previous is the report before it; Delta = index - previous index.
	Previous *Summary `json:"previous,omitempty"`
	Delta    *int     `json:"delta,omitempty"`
}

// Summary is a line of the report list.
type Summary struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	From    string `json:"from"`
	To      string `json:"to"`
	Version string `json:"version"`
	Index   *int   `json:"index"`
	CILow   *int   `json:"ci_low,omitempty"`
	CIHigh  *int   `json:"ci_high,omitempty"`
}

// Page is a report rendered for its own page.
type Page struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	HTML  string `json:"html"`
}

// Build parses the reports and merges the series. Pages are keyed by name.
func Build(raw Raw, now time.Time) (Snapshot, map[string]Page, []error) {
	snap := Snapshot{LoadedAt: now}
	pages := map[string]Page{}
	var errs []error
	type parsed struct {
		sum   Summary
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
		html, title, err := Render(f.Text)
		if err != nil {
			snap.Skipped = append(snap.Skipped, f.Name)
			errs = append(errs, &ReportError{Name: f.Name, Err: err})
			continue
		}
		pages[f.Name] = Page{Name: f.Name, Title: title, HTML: html}
		ok = append(ok, parsed{
			sum: Summary{Name: f.Name, Title: title, From: b.From, To: b.To, Version: b.Version,
				Index: b.Index, CILow: b.CILow, CIHigh: b.CIHigh},
			block: b,
		})
	}
	// Newest first: by window end, then by name.
	slices.SortFunc(ok, func(a, b parsed) int {
		if c := strings.Compare(b.sum.To, a.sum.To); c != 0 {
			return c
		}
		return strings.Compare(b.sum.Name, a.sum.Name)
	})
	var points []Point
	for _, p := range ok {
		snap.Reports = append(snap.Reports, p.sum)
		if pt, has := PointOf(p.sum.Name, p.block); has {
			points = append(points, pt)
		}
	}
	for i, p := range ok {
		if p.block.Index == nil {
			continue
		}
		latest := &Latest{Name: p.sum.Name, Title: p.sum.Title, Block: p.block}
		for _, q := range ok[i+1:] {
			if q.block.Index != nil && q.block.Version == p.block.Version && q.block.Days == p.block.Days {
				prev := q.sum
				d := *p.block.Index - *q.block.Index
				latest.Previous, latest.Delta = &prev, &d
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
	days := 0
	if snap.Latest != nil {
		days = snap.Latest.Block.Days
	}
	snap.Series = Series(history, points, days)
	return snap, pages, errs
}

// ReportError names the report whose block does not parse.
type ReportError struct {
	Name string
	Err  error
}

func (e *ReportError) Error() string { return e.Name + ": " + e.Err.Error() }
func (e *ReportError) Unwrap() error { return e.Err }
