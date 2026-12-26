// Package face counts the state of the Chernoff face of the board
// (mapus#3416, step Ш7): numbers from the board, the quality reports and the
// health of the site, each with a level from the thresholds of the config. The page draws the
// face with the chernoff-faces module; the state has its format
// (schema/state.schema.json of juks/chernoff-faces).
//
// Only what the board already shows is counted: private cards never reach
// the board, and hidden cards are skipped here, so the face tells nothing
// about them, not even their number.
package face

import (
	"math"
	"slices"
	"time"

	"github.com/mapus-ai/taskus/internal/board"
	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/quality"
	"github.com/mapus-ai/taskus/internal/site"
)

// Levels of a metric.
const (
	LevelOK   = "ok"
	LevelWarn = "warn"
	LevelCrit = "crit"
)

// Metric is one number of the state.
type Metric struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	// Value is null while its source has not loaded or does not answer: the
	// page says «нет данных» then, and never takes it for a calm face.
	Value  *float64 `json:"value"`
	Level  string   `json:"level,omitempty"`
	Source string   `json:"source"`
	// Warn and Crit are the thresholds of the level from the config, so the
	// page can say where «норма» ends; none for a metric without a level.
	Warn *float64 `json:"warn,omitempty"`
	Crit *float64 `json:"crit,omitempty"`
	// LowerIsWorse: the level turns at or below the thresholds.
	LowerIsWorse bool `json:"lower_is_worse,omitempty"`
}

// Event is something that just happened: the face may react to it briefly.
// Valence is -1 bad … 1 good.
type Event struct {
	Kind    string    `json:"kind"`
	Valence float64   `json:"valence"`
	At      time.Time `json:"at"`
	Label   string    `json:"label"`
}

// Status is the state served at <base>/api/status and as the "status" event
// of <base>/events. Version grows with every change of the metrics; At is
// the time of that change.
type Status struct {
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	Metrics []Metric  `json:"metrics"`
	Events  []Event   `json:"events"`
}

// recent is how many events the status keeps, newest last.
const recent = 10

// facts are the numbers events are told from.
type facts struct {
	done    int
	bugs    int
	urgent  int
	quality *int
}

// round keeps d decimals: finer changes are not worth a new state on every page.
func round(v *float64, d int) *float64 {
	if v == nil {
		return nil
	}
	k := math.Pow10(d)
	r := math.Round(*v*k) / k
	return &r
}

// count is the state now: the metrics and the facts.
func count(b *board.Snapshot, q *quality.Snapshot, h site.Health, now time.Time, levels []config.Level, done []string) ([]Metric, facts) {
	var open, bugs, urgent, high, pickup, waiting int
	for _, col := range b.Columns {
		if slices.Contains(done, col.Status) {
			continue
		}
		for _, c := range col.Cards {
			if c.Hidden {
				continue
			}
			open++
			if slices.Contains(c.Labels, "bug") {
				bugs++
			}
			if c.Priority == "Urgent" {
				urgent++
			}
			switch col.Status {
			case "In progress":
				if c.Priority == "High" || c.Priority == "Urgent" {
					high++
				}
			case "Pickup":
				pickup++
			case "Ready to deploy":
				waiting++
			}
		}
	}
	var index *int
	if q != nil && q.Latest != nil {
		index = q.Latest.Block.Index
	}
	num := func(n int) *float64 { v := float64(n); return &v }
	var indexValue *float64
	if index != nil {
		indexValue = num(*index)
	}
	// Whole hours since the release; a clock a little ahead is no release in
	// the future.
	var sinceDeploy *float64
	if h.Deployed != nil {
		sinceDeploy = num(max(0, int(now.Sub(*h.Deployed).Hours())))
	}
	metrics := []Metric{
		{Code: "quality_index", Label: "Индекс качества", Value: indexValue, Source: "quality"},
		{Code: "open_tasks", Label: "Открытые задачи", Value: num(open), Source: "board"},
		{Code: "open_bugs", Label: "Открытые баги", Value: num(bugs), Source: "board"},
		{Code: "urgent", Label: "Срочные задачи", Value: num(urgent), Source: "board"},
		{Code: "high_in_progress", Label: "Важные в работе", Value: num(high), Source: "board"},
		{Code: "pickup", Label: "В очереди", Value: num(pickup), Source: "board"},
		{Code: "ready_to_deploy", Label: "Ждут выкладки", Value: num(waiting), Source: "board"},
		{Code: "errors_percent", Label: "Ошибки сайта, %", Value: round(h.ErrorsPercent, 1), Source: "site"},
		{Code: "page_p99", Label: "Задержка страниц (P99), с", Value: round(h.PageP99, 1), Source: "site"},
		{Code: "deploy_hours", Label: "Часов с последнего выката", Value: sinceDeploy, Source: "site"},
		{Code: "done_day", Label: "Сделано за сутки", Value: num(b.Counters.Day), Source: "board"},
		{Code: "done_week", Label: "Сделано за неделю", Value: num(b.Counters.Week), Source: "board"},
	}
	for i := range metrics {
		metrics[i].Level = level(metrics[i], levels)
		if j := slices.IndexFunc(levels, func(l config.Level) bool { return l.Code == metrics[i].Code }); j >= 0 {
			l := levels[j]
			metrics[i].Warn, metrics[i].Crit, metrics[i].LowerIsWorse = &l.Warn, &l.Crit, l.LowerIsWorse
		}
	}
	return metrics, facts{done: b.Counters.Done, bugs: bugs, urgent: urgent, quality: index}
}

// level is the level of a metric by its thresholds; none without them.
func level(m Metric, levels []config.Level) string {
	i := slices.IndexFunc(levels, func(l config.Level) bool { return l.Code == m.Code })
	if i < 0 || m.Value == nil {
		return ""
	}
	l, v := levels[i], *m.Value
	if l.LowerIsWorse {
		v, l.Warn, l.Crit = -v, -l.Warn, -l.Crit
	}
	switch {
	case v >= l.Crit:
		return LevelCrit
	case v >= l.Warn:
		return LevelWarn
	}
	return LevelOK
}

// told are the events between two counts.
func told(was, now facts, at time.Time) []Event {
	var out []Event
	// A done counter that comes up from zero is a first read (a restart, a
	// counter not loaded yet), not a task closed.
	if was.done > 0 && now.done > was.done {
		out = append(out, Event{Kind: "task.done", Valence: 0.6, At: at, Label: "Задача закрыта"})
	}
	if now.bugs > was.bugs {
		out = append(out, Event{Kind: "bug.opened", Valence: -0.4, At: at, Label: "Новый баг"})
	}
	if now.urgent > was.urgent {
		out = append(out, Event{Kind: "urgent.opened", Valence: -0.9, At: at, Label: "Срочная задача"})
	}
	if was.quality != nil && now.quality != nil && *now.quality != *was.quality {
		e := Event{Kind: "quality.up", Valence: 0.7, At: at, Label: "Индекс качества вырос"}
		if *now.quality < *was.quality {
			e = Event{Kind: "quality.down", Valence: -0.7, At: at, Label: "Индекс качества упал"}
		}
		out = append(out, e)
	}
	return out
}
