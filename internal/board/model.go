// Package board keeps the Mapus task board in memory: it reads the project
// board from GitHub (Source), builds what the page shows (Build), keeps the
// latest version (Store) and reloads it on a period (Syncer).
//
// Only what a card shows leaves this package: number, title, priority,
// assignee, white-listed labels, parent and sub-issue progress. The title of
// a card with the hidden label never leaves it.
package board

import (
	"slices"
	"strings"
	"time"

	"github.com/mapus-ai/taskus/internal/config"
)

// Snapshot is the board as the page gets it.
type Snapshot struct {
	// Version grows by one whenever the content changes.
	Version uint64 `json:"version"`
	// LoadedAt is the time of the last successful read from GitHub.
	LoadedAt time.Time  `json:"loaded_at"`
	Counters Counters   `json:"counters"`
	Columns  []Column   `json:"columns"`
	Labels   []LabelDef `json:"labels"`
}

// Counters are the done tasks: all time and over sliding windows.
type Counters struct {
	Done  int `json:"done"`
	Day   int `json:"day"`
	Week  int `json:"week"`
	Month int `json:"month"`
}

// Column is one visible status with its cards in board order.
type Column struct {
	Status string `json:"status"`
	Title  string `json:"title"`
	Count  int    `json:"count"`
	Cards  []Card `json:"cards"`
}

// Card is one task.
type Card struct {
	// ID is the project item id: stable while the card is on the board.
	ID     string `json:"id"`
	Number int    `json:"number"`
	// Repo is the repository name when it is not the main one.
	Repo     string `json:"repo,omitempty"`
	Title    string `json:"title,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"`
	Priority string `json:"priority"`
	Assignee string `json:"assignee,omitempty"`
	// Labels are names from the white list, in its order.
	Labels []string `json:"labels,omitempty"`
	// Parent is the parent issue of a plan step or a defect.
	Parent *Ref `json:"parent,omitempty"`
	// Sub is the progress of sub-issues, when there are any.
	Sub *Progress `json:"sub,omitempty"`
}

// Ref points to an issue; Repo only when it is not the main repository.
type Ref struct {
	Number int    `json:"number"`
	Repo   string `json:"repo,omitempty"`
}

// Progress is closed out of all sub-issues.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// LabelDef is a chip the page may show.
type LabelDef struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Color string `json:"color"`
}

// Build turns a raw read into the snapshot (without Version).
func Build(raw Raw, cfg config.Board, now time.Time) Snapshot {
	snap := Snapshot{LoadedAt: now.UTC()}
	index := make(map[string]int, len(cfg.Columns))
	for i, c := range cfg.Columns {
		index[c.Status] = i
		snap.Columns = append(snap.Columns, Column{Status: c.Status, Title: c.Title, Cards: []Card{}})
	}
	// GitHub label names ignore case: a card carries the name as the config
	// spells it, however the label is written there.
	allowed := make(map[string]string, len(cfg.Labels))
	for _, l := range cfg.Labels {
		allowed[strings.ToLower(l.Name)] = l.Name
		snap.Labels = append(snap.Labels, LabelDef{Name: l.Name, Title: l.Title, Color: l.Color})
	}
	order := func(name string) int {
		return slices.IndexFunc(cfg.Labels, func(l config.Label) bool { return l.Name == name })
	}

	seen := make(map[string]bool, len(raw.Items))
	// at[col][i] is the sort time of Cards[i] for an ordered column: when the
	// issue was opened (OrderNewest) or when the card entered the column
	// (OrderEntered).
	at := make([][]time.Time, len(snap.Columns))
	for _, item := range raw.Items {
		if item.Status == nil || item.Content == nil || item.Content.Typename != "Issue" {
			continue // drafts and pull requests are not tasks
		}
		col, ok := index[item.Status.Name]
		if !ok || seen[item.ID] || private(item.Content, cfg) {
			continue
		}
		seen[item.ID] = true
		snap.Columns[col].Cards = append(snap.Columns[col].Cards, buildCard(item, cfg, allowed, order))
		at[col] = append(at[col], sortTime(item, cfg.Columns[col].Order))
	}
	for i := range snap.Columns {
		if cfg.Columns[i].Order != "" {
			newestFirst(snap.Columns[i].Cards, at[i])
		}
		snap.Columns[i].Count = len(snap.Columns[i].Cards)
	}
	snap.Counters = countDone(raw, now)
	return snap
}

// sortTime is the time a column of that order sorts the card by.
func sortTime(item RawItem, order string) time.Time {
	if order == config.OrderEntered {
		return entered(item)
	}
	return issueCreated(item)
}

// entered is when the card entered its column: when its status was last
// set. A read without that time (a recording) falls back to when the item
// was added to the board, then to when the issue was opened.
func entered(item RawItem) time.Time {
	if item.Status != nil && item.Status.UpdatedAt != nil {
		return *item.Status.UpdatedAt
	}
	if item.CreatedAt != nil {
		return *item.CreatedAt
	}
	return issueCreated(item)
}

// issueCreated is when the issue was opened; a read without that time falls
// back to when it was added to the board, and the zero time sorts last.
func issueCreated(item RawItem) time.Time {
	if item.Content.CreatedAt != nil {
		return *item.Content.CreatedAt
	}
	if item.CreatedAt != nil {
		return *item.CreatedAt
	}
	return time.Time{}
}

// newestFirst sorts cards by the times beside them, newest first; equal
// times keep the board's order.
func newestFirst(cards []Card, at []time.Time) {
	idx := make([]int, len(cards))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return at[b].Compare(at[a]) })
	sorted := make([]Card, len(cards))
	for i, j := range idx {
		sorted[i] = cards[j]
	}
	copy(cards, sorted)
}

func buildCard(item RawItem, cfg config.Board, allowed map[string]string, order func(string) int) Card {
	is := item.Content
	card := Card{
		ID:       item.ID,
		Number:   is.Number,
		Repo:     shortRepo(is.Repository.NameWithOwner, cfg.Repo),
		Title:    is.Title,
		Priority: cfg.DefaultPriority,
	}
	for _, v := range is.IssueFieldValues.Nodes {
		if v.Field.Name == cfg.PriorityField && v.Name != "" {
			card.Priority = v.Name
		}
	}
	if item.Who != nil {
		card.Assignee = item.Who.Name
	}
	// A private parent is not named either: «шаг #N» would point at it.
	if is.Parent != nil && !privateLabels(is.Parent.Labels, cfg) {
		card.Parent = &Ref{Number: is.Parent.Number, Repo: shortRepo(is.Parent.Repository.NameWithOwner, cfg.Repo)}
	}
	if s := is.SubIssuesSummary; s.Total > 0 {
		card.Sub = &Progress{Done: s.Completed, Total: s.Total}
	}
	// GitHub label names ignore case. A label list cut at the page size may
	// hide the hidden label itself, so such a card is hidden too.
	if is.Labels.PageInfo.HasNextPage {
		card.Hidden = true
	}
	for _, l := range is.Labels.Nodes {
		if cfg.HiddenLabel != "" && strings.EqualFold(l.Name, cfg.HiddenLabel) {
			card.Hidden = true
		}
		if name, ok := allowed[strings.ToLower(l.Name)]; ok && !slices.Contains(card.Labels, name) {
			card.Labels = append(card.Labels, name)
		}
	}
	slices.SortStableFunc(card.Labels, func(a, b string) int { return order(a) - order(b) })
	if card.Hidden {
		// A hidden task may be a vulnerability before its fix: nothing but
		// the number and the priority leaves the process.
		card.Title = ""
		card.Labels = nil
	}
	return card
}

// private is a card that never leaves the process. The query already drops
// the labels; this is the second check. A label list cut at the page size
// may hide such a label, so that card is private too.
func private(is *rawIssue, cfg config.Board) bool {
	return privateLabels(is.Labels, cfg)
}

func privateLabels(labels labelPage, cfg config.Board) bool {
	if len(cfg.PrivateLabels) == 0 {
		return false
	}
	if labels.PageInfo.HasNextPage {
		return true
	}
	for _, l := range labels.Nodes {
		for _, p := range cfg.PrivateLabels {
			if strings.EqualFold(l.Name, p) {
				return true
			}
		}
	}
	return false
}

// shortRepo is the repository name for display, empty for the main one.
func shortRepo(nameWithOwner, main string) string {
	if nameWithOwner == "" || nameWithOwner == main {
		return ""
	}
	if _, name, ok := strings.Cut(nameWithOwner, "/"); ok {
		return name
	}
	return nameWithOwner
}

// countDone fills the counters. Windows slide: "a day" is the last 24 hours,
// so the morning does not reset it.
func countDone(raw Raw, now time.Time) Counters {
	c := Counters{Done: raw.DoneTotal}
	for _, at := range raw.RecentClosed {
		age := now.Sub(at)
		if age < 0 {
			age = 0
		}
		if age <= 24*time.Hour {
			c.Day++
		}
		if age <= 7*24*time.Hour {
			c.Week++
		}
		if age <= 30*24*time.Hour {
			c.Month++
		}
	}
	return c
}
