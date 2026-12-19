// Package quality reads the Mapus quality index from the reports in
// man/quality/reports and from the one-time history man/quality/index.csv,
// and serves it at <base>/api/quality.
//
// The block between the markers below is a contract with the command that
// writes it (mapus commands/quality_index.py, write_report_header); its
// format is recorded in mapus man/quality_index.md. A report whose block
// does not parse is skipped and reported, never guessed.
package quality

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Markers of the index block in a report.
const (
	BlockBegin = "<!-- quality_index:begin -->"
	BlockEnd   = "<!-- quality_index:end -->"
)

// Block is the parsed index block of one report.
type Block struct {
	Stand   string `json:"stand"`
	Version string `json:"version"`
	// MarksRules is the version of the saga marks rules, "—" if unknown.
	MarksRules string `json:"marks_rules"`
	// Computed is the day the index was computed, YYYY-MM-DD.
	Computed string `json:"computed"`
	// Change is the text after «Изменение:», e.g. "+3 к 68 за [2026-11-27, 2026-12-11)".
	// Not served: the page computes the change from the previous window.
	Change string `json:"-"`
	// From and To bound the window [From, To), YYYY-MM-DD.
	From string `json:"from"`
	To   string `json:"to"`
	Days int    `json:"days"`
	// Index and its 90 % interval; nil when the index is not computed.
	Index  *int `json:"index"`
	CILow  *int `json:"ci_low,omitempty"`
	CIHigh *int `json:"ci_high,omitempty"`
	// NotComputed is the reason when Index is nil.
	NotComputed string      `json:"not_computed,omitempty"`
	Sagas       int         `json:"sagas"`
	Components  []Component `json:"components"`
}

// Component is one row К1–К7 of the block table.
type Component struct {
	Code   string `json:"code"` // К1 … К7 (Cyrillic К)
	Title  string `json:"title"`
	Weight int    `json:"weight"`
	// Raw and Score are nil where the table has «—».
	Raw     *float64 `json:"raw"`
	Counted int      `json:"counted"`
	Score   *float64 `json:"score"`
	// Failed marks a score below the failure threshold (⚠ in the table).
	Failed bool `json:"failed,omitempty"`
}

// Components is the number of rows the table must have.
const Components = 7

var (
	headRe = regexp.MustCompile(`^Стенд: (.+?)\. Методика (v\d+) \([^)]*\), правила признаков (\d+|—), ` +
		`расчёт (\d{4}-\d{2}-\d{2})\. Изменение: (.+)\.$`)
	indexRe = regexp.MustCompile(`^Индекс качества (v\d+) за \[(\d{4}-\d{2}-\d{2}), (\d{4}-\d{2}-\d{2})\) ` +
		`\((\d+) дн\.\): (.+)$`)
	valueRe   = regexp.MustCompile(`^(\d+)(?: \(90 %: (\d+)–(\d+)\))?$`)
	notRe     = regexp.MustCompile(`^не считается — (.+)$`)
	sagasRe   = regexp.MustCompile(`^Саг людей (\d+), `)
	rowRe     = regexp.MustCompile(`^\| (К\d) \| (.+?) \| (\d+) \| ([^|]+?) \| (\d+) \| ([^|]+?)( ⚠)? \|$`)
	tableHead = "| № | Компонент | Вес | Сырое | Учтено | Балл |"
	tableRule = "|---|---|---|---|---|---|"
)

// ErrNoBlock means the report has no index block.
var ErrNoBlock = errors.New("no quality_index block")

// ExtractBlock returns the text between the markers of the only block.
func ExtractBlock(report string) (string, error) {
	start := strings.Index(report, BlockBegin)
	end := strings.Index(report, BlockEnd)
	if start < 0 || end < 0 {
		return "", ErrNoBlock
	}
	if end < start || strings.Count(report, BlockBegin) != 1 || strings.Count(report, BlockEnd) != 1 {
		return "", errors.New("quality_index markers are not one ordered pair")
	}
	return report[start+len(BlockBegin) : end], nil
}

// ParseReport extracts and parses the block of a report.
func ParseReport(report string) (Block, error) {
	text, err := ExtractBlock(report)
	if err != nil {
		return Block{}, err
	}
	return ParseBlock(text)
}

// ParseBlock parses the text between the markers.
func ParseBlock(text string) (Block, error) {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if l = strings.TrimRight(l, " \t"); l != "" {
			lines = append(lines, l)
		}
	}
	var b Block
	next := 0
	line := func() (string, bool) {
		if next >= len(lines) {
			return "", false
		}
		next++
		return lines[next-1], true
	}

	l, _ := line()
	m := headRe.FindStringSubmatch(l)
	if m == nil {
		return b, fmt.Errorf("head line: %q", l)
	}
	b.Stand, b.Version, b.MarksRules, b.Computed, b.Change = m[1], m[2], m[3], m[4], m[5]

	l, _ = line()
	m = indexRe.FindStringSubmatch(l)
	if m == nil {
		return b, fmt.Errorf("index line: %q", l)
	}
	if m[1] != b.Version {
		return b, fmt.Errorf("index line version %s, head %s", m[1], b.Version)
	}
	b.From, b.To = m[2], m[3]
	b.Days, _ = strconv.Atoi(m[4])
	if b.From >= b.To {
		return b, fmt.Errorf("window [%s, %s) is empty", b.From, b.To)
	}
	switch v := valueRe.FindStringSubmatch(m[5]); {
	case v != nil:
		b.Index = atoiPtr(v[1])
		if v[2] != "" {
			b.CILow, b.CIHigh = atoiPtr(v[2]), atoiPtr(v[3])
			if *b.CILow > *b.Index || *b.Index > *b.CIHigh {
				return b, fmt.Errorf("index %d outside its interval %d–%d", *b.Index, *b.CILow, *b.CIHigh)
			}
		}
		if *b.Index > 100 {
			return b, fmt.Errorf("index %d above 100", *b.Index)
		}
	default:
		n := notRe.FindStringSubmatch(m[5])
		if n == nil {
			return b, fmt.Errorf("index value: %q", m[5])
		}
		b.NotComputed = n[1]
	}

	l, _ = line()
	m = sagasRe.FindStringSubmatch(l)
	if m == nil {
		return b, fmt.Errorf("sagas line: %q", l)
	}
	b.Sagas, _ = strconv.Atoi(m[1])

	if l, _ = line(); l != tableHead {
		return b, fmt.Errorf("table head: %q", l)
	}
	if l, _ = line(); l != tableRule {
		return b, fmt.Errorf("table rule: %q", l)
	}
	weights := 0
	for i := 1; i <= Components; i++ {
		l, _ = line()
		m = rowRe.FindStringSubmatch(l)
		if m == nil {
			return b, fmt.Errorf("table row %d: %q", i, l)
		}
		if want := fmt.Sprintf("К%d", i); m[1] != want {
			return b, fmt.Errorf("table row %d is %s", i, m[1])
		}
		c := Component{Code: m[1], Title: m[2], Failed: m[7] != ""}
		c.Weight, _ = strconv.Atoi(m[3])
		c.Counted, _ = strconv.Atoi(m[5])
		var err error
		if c.Raw, err = number(m[4]); err != nil {
			return b, fmt.Errorf("%s raw: %w", c.Code, err)
		}
		if c.Score, err = number(m[6]); err != nil {
			return b, fmt.Errorf("%s score: %w", c.Code, err)
		}
		if c.Score != nil && (*c.Score < 0 || *c.Score > 1) {
			return b, fmt.Errorf("%s score %v outside 0..1", c.Code, *c.Score)
		}
		weights += c.Weight
		b.Components = append(b.Components, c)
	}
	if weights != 100 {
		return b, fmt.Errorf("weights sum to %d, not 100", weights)
	}
	// Anything after the table (failures, the comparison) is text for the
	// report page, not part of the contract.
	return b, nil
}

// number reads "0,992" (decimal comma) or "—".
func number(s string) (*float64, error) {
	if s == "—" {
		return nil, nil
	}
	f, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	if err != nil {
		return nil, fmt.Errorf("number %q", s)
	}
	return &f, nil
}

func atoiPtr(s string) *int {
	n, _ := strconv.Atoi(s)
	return &n
}
