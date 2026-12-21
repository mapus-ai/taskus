package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/github"
)

// Source fetches the raw board: visible cards and the closing times needed by
// the counters.
type Source interface {
	Fetch(ctx context.Context, now time.Time) (Raw, error)
}

// Raw is one full read of the board.
type Raw struct {
	// Items are the cards of the visible columns in board order (POSITION).
	Items []RawItem
	// DoneTotal counts cards in done statuses closed as completed.
	DoneTotal int
	// RecentClosed are the closing times of those cards over the last
	// counterWindowDays days (the counters slide, so times, not dates).
	RecentClosed []time.Time
	// Cost is the GraphQL budget spent; Remaining what is left this hour.
	Cost      int
	Remaining int
}

// RawItem is a project item as GraphQL returns it.
type RawItem struct {
	ID string `json:"id"`
	// CreatedAt is when the item was added to the board.
	CreatedAt *time.Time   `json:"createdAt"`
	Status    *selectValue `json:"status"`
	Who       *selectValue `json:"who"`
	Content   *rawIssue    `json:"content"`
}

type selectValue struct {
	Name string `json:"name"`
	// UpdatedAt is when the value was last set: for the status, when the
	// card entered its column (read for the status only).
	UpdatedAt *time.Time `json:"updatedAt"`
}

type rawIssue struct {
	Typename string `json:"__typename"`
	// NodeID is the issue's GraphQL id: a webhook about the issue names it.
	NodeID      string `json:"id"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	State       string `json:"state"`
	StateReason string `json:"stateReason"`
	// CreatedAt is when the issue was opened (a column may sort by it).
	CreatedAt  *time.Time `json:"createdAt"`
	ClosedAt   *time.Time `json:"closedAt"`
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
	SubIssuesSummary struct {
		Total     int `json:"total"`
		Completed int `json:"completed"`
	} `json:"subIssuesSummary"`
	Parent *struct {
		Number     int `json:"number"`
		Repository struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
		Labels labelPage `json:"labels"`
	} `json:"parent"`
	Labels           labelPage `json:"labels"`
	IssueFieldValues struct {
		Nodes []struct {
			Name  string `json:"name"`
			Field struct {
				Name string `json:"name"`
			} `json:"field"`
		} `json:"nodes"`
	} `json:"issueFieldValues"`
}

// counterWindowDays covers the longest counter (30 days) plus a day of margin:
// the GitHub filter `closed:>=` takes a date, the counters need instants.
const counterWindowDays = 31

// maxPages stops a runaway pagination: 50 pages are 5000 cards.
const maxPages = 50

// itemFields are what is read of a project item, in the full reload and
// in the reread of single items after a webhook.
const itemFields = `        id createdAt
        status: fieldValueByName(name: $status) { ... on ProjectV2ItemFieldSingleSelectValue { name updatedAt } }
        who: fieldValueByName(name: $who) { ... on ProjectV2ItemFieldSingleSelectValue { name } }
        content {
          __typename
          ... on Issue {
            id number title state stateReason createdAt closedAt
            repository { nameWithOwner }
            subIssuesSummary { total completed }
            parent { number repository { nameWithOwner } labels(first: 100) { pageInfo { hasNextPage } nodes { name } } }
            labels(first: 100) { pageInfo { hasNextPage } nodes { name } }
            issueFieldValues(first: 10) { nodes {
              ... on IssueFieldSingleSelectValue { name field { ... on IssueFieldSingleSelect { name } } }
            } }
          }
        }`

// visibleQuery reads the cards of the visible columns. Only these fields:
// no bodies, comments or assignees. Cost: 2 points per page of 100.
const visibleQuery = `query($org: String!, $number: Int!, $filter: String!, $cursor: String,
  $status: String!, $who: String!) {
  rateLimit { cost remaining limit resetAt }
  organization(login: $org) { projectV2(number: $number) {
    items(first: 100, after: $cursor, query: $filter, orderBy: {field: POSITION, direction: ASC}) {
      pageInfo { hasNextPage endCursor }
      nodes {
` + itemFields + `
      }
    }
  } }
}`

// closedQuery counts done cards and reads closing times of the recent ones.
// Cost: 1 point per page of 100.
const closedQuery = `query($org: String!, $number: Int!, $done: String!, $recent: String!, $cursor: String) {
  rateLimit { cost remaining limit resetAt }
  organization(login: $org) { projectV2(number: $number) {
    done: items(first: 1, query: $done) { totalCount }
    recent: items(first: 100, after: $cursor, query: $recent) {
      pageInfo { hasNextPage endCursor }
      nodes { content { ... on Issue { closedAt } } }
    }
  } }
}`

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type visibleAnswer struct {
	RateLimit    github.RateLimit `json:"rateLimit"`
	Organization *struct {
		ProjectV2 *struct {
			Items struct {
				PageInfo pageInfo  `json:"pageInfo"`
				Nodes    []RawItem `json:"nodes"`
			} `json:"items"`
		} `json:"projectV2"`
	} `json:"organization"`
}

type closedAnswer struct {
	RateLimit    github.RateLimit `json:"rateLimit"`
	Organization *struct {
		ProjectV2 *struct {
			Done struct {
				TotalCount int `json:"totalCount"`
			} `json:"done"`
			Recent struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []struct {
					Content *struct {
						ClosedAt *time.Time `json:"closedAt"`
					} `json:"content"`
				} `json:"nodes"`
			} `json:"recent"`
		} `json:"projectV2"`
	} `json:"organization"`
}

// labelPage is the first page of the labels of an issue.
type labelPage struct {
	PageInfo struct {
		HasNextPage bool `json:"hasNextPage"`
	} `json:"pageInfo"`
	Nodes []struct {
		Name string `json:"name"`
	} `json:"nodes"`
}

// Querier runs one GraphQL query; github.GraphQL is the real one.
type Querier interface {
	Do(ctx context.Context, query string, vars map[string]any, out any) error
}

// tolerantQuerier also decodes answers whose errors are all of the given
// types (github.GraphQL).
type tolerantQuerier interface {
	DoTolerant(ctx context.Context, query string, vars map[string]any, out any, tolerate ...string) error
}

// GitHubSource reads the board through GraphQL.
type GitHubSource struct {
	Q   Querier
	Cfg config.Board
	// CountersEvery bounds how often the done counters are read again: they
	// cost as much as the cards (pages of recent closings) and change
	// slowly. The windows still slide on every sync; a new closing shows
	// within CountersEvery. Zero reads them every time.
	CountersEvery time.Duration

	mu       sync.Mutex
	counters *closedRead
}

// closedRead is the last read of the done counters.
type closedRead struct {
	at        time.Time
	doneTotal int
	recent    []time.Time
}

// Fetch reads all visible cards, then the counters when they are due.
func (s *GitHubSource) Fetch(ctx context.Context, now time.Time) (Raw, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var raw Raw
	statuses := make([]string, 0, len(s.Cfg.Columns))
	for _, c := range s.Cfg.Columns {
		statuses = append(statuses, c.Status)
	}
	vars := map[string]any{
		"org": s.Cfg.Org, "number": s.Cfg.Project,
		"filter": StatusFilter(s.Cfg.StatusField, statuses) + ExcludeLabels(s.Cfg.PrivateLabels),
		"status": s.Cfg.StatusField, "who": s.Cfg.AssigneeField,
	}
	for page := 0; ; page++ {
		if page == maxPages {
			return raw, errors.New("board: too many pages of cards")
		}
		var ans visibleAnswer
		if err := s.Q.Do(ctx, visibleQuery, vars, &ans); err != nil {
			return raw, err
		}
		if ans.Organization == nil || ans.Organization.ProjectV2 == nil {
			return raw, fmt.Errorf("board: project %s/%d is not visible", s.Cfg.Org, s.Cfg.Project)
		}
		items := ans.Organization.ProjectV2.Items
		raw.Items = append(raw.Items, items.Nodes...)
		raw.Cost += ans.RateLimit.Cost
		raw.Remaining = ans.RateLimit.Remaining
		if !items.PageInfo.HasNextPage {
			break
		}
		vars["cursor"] = items.PageInfo.EndCursor
	}

	if c := s.counters; c != nil && s.CountersEvery > 0 && now.Sub(c.at) >= 0 && now.Sub(c.at) < s.CountersEvery {
		raw.DoneTotal, raw.RecentClosed = c.doneTotal, c.recent
		return raw, nil
	}
	return raw, s.readClosed(ctx, now, &raw)
}

// Counters reads the done counters now (a webhook says an issue closed or
// reopened) and returns them with the cost.
func (s *GitHubSource) Counters(ctx context.Context, now time.Time) (Raw, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var raw Raw
	return raw, s.readClosed(ctx, now, &raw)
}

// readClosed reads the done counters into raw; s.mu is held.
func (s *GitHubSource) readClosed(ctx context.Context, now time.Time, raw *Raw) error {
	raw.DoneTotal, raw.RecentClosed = 0, nil
	done := StatusFilter(s.Cfg.StatusField, s.Cfg.DoneStatuses) + " is:closed reason:completed" +
		ExcludeLabels(s.Cfg.PrivateLabels)
	since := now.UTC().AddDate(0, 0, -counterWindowDays).Format(time.DateOnly)
	vars := map[string]any{
		"org": s.Cfg.Org, "number": s.Cfg.Project,
		"done": done, "recent": done + " closed:>=" + since,
	}
	for page := 0; ; page++ {
		if page == maxPages {
			return errors.New("board: too many pages of closed cards")
		}
		var ans closedAnswer
		if err := s.Q.Do(ctx, closedQuery, vars, &ans); err != nil {
			return err
		}
		if ans.Organization == nil || ans.Organization.ProjectV2 == nil {
			return fmt.Errorf("board: project %s/%d is not visible", s.Cfg.Org, s.Cfg.Project)
		}
		p := ans.Organization.ProjectV2
		raw.DoneTotal = p.Done.TotalCount
		for _, n := range p.Recent.Nodes {
			if n.Content != nil && n.Content.ClosedAt != nil {
				raw.RecentClosed = append(raw.RecentClosed, *n.Content.ClosedAt)
			}
		}
		raw.Cost += ans.RateLimit.Cost
		raw.Remaining = ans.RateLimit.Remaining
		if !p.Recent.PageInfo.HasNextPage {
			break
		}
		vars["cursor"] = p.Recent.PageInfo.EndCursor
	}
	s.counters = &closedRead{at: now, doneTotal: raw.DoneTotal, recent: raw.RecentClosed}
	return nil
}

// StatusFilter is the board filter `status:Todo,"In progress"` for the field
// and its values.
func StatusFilter(field string, values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		if strings.ContainsAny(v, " ,:\"") {
			v = `"` + strings.ReplaceAll(v, `"`, ``) + `"`
		}
		quoted[i] = v
	}
	return strings.ToLower(strings.ReplaceAll(field, " ", "-")) + ":" + strings.Join(quoted, ",")
}

// ExcludeLabels is the filter ` -label:"a" -label:"b"` that drops cards with
// any of the labels; empty for none. Checked on project 2 (20.12.2026):
// Todo 210 = 125 without bug + 85 with it, and both negations together
// leave 124 = 210 - 85 bug - 1 has-plan (none has both).
func ExcludeLabels(names []string) string {
	var b strings.Builder
	for _, name := range names {
		b.WriteString(` -label:"` + name + `"`)
	}
	return b.String()
}

// FileSource replays recorded GraphQL answers: `{"visible": [answer...],
// "closed": [answer...]}`, each answer the "data" object of a page. For
// development and visual checks without the app key.
type FileSource struct {
	Path string
}

// Fetch reads the file anew every time, so a re-recorded file shows up.
func (s *FileSource) Fetch(_ context.Context, _ time.Time) (Raw, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return Raw{}, err
	}
	var rec struct {
		Visible []visibleAnswer `json:"visible"`
		Closed  []closedAnswer  `json:"closed"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return Raw{}, fmt.Errorf("%s: %w", s.Path, err)
	}
	var raw Raw
	for _, ans := range rec.Visible {
		if ans.Organization != nil && ans.Organization.ProjectV2 != nil {
			raw.Items = append(raw.Items, ans.Organization.ProjectV2.Items.Nodes...)
		}
	}
	for _, ans := range rec.Closed {
		if ans.Organization == nil || ans.Organization.ProjectV2 == nil {
			continue
		}
		raw.DoneTotal = ans.Organization.ProjectV2.Done.TotalCount
		for _, n := range ans.Organization.ProjectV2.Recent.Nodes {
			if n.Content != nil && n.Content.ClosedAt != nil {
				raw.RecentClosed = append(raw.RecentClosed, *n.Content.ClosedAt)
			}
		}
	}
	return raw, nil
}

// Target is what a webhook names: a project item or an issue (by GraphQL id).
type Target struct {
	ID string
	// Issue is true for an issue (its items on the board are reread), false
	// for a project item.
	Issue bool
}

// nodeItems reads an issue's items on all boards.
const nodeItems = `projectItems(first: 20) { nodes {
` + itemFields + `
        isArchived
        project { number owner { ... on Organization { login } } }
      } }`

// nodesQuery rereads items and the items of issues after webhooks: one
// query for a batch of ids. The items of each issue's parent come along: a
// step closed or moved changes the parent's «k из n», and no webhook names
// the parent then. Cost: 2 points (1 without parents).
const nodesQuery = `query($ids: [ID!]!, $status: String!, $who: String!) {
  rateLimit { cost remaining limit resetAt }
  nodes(ids: $ids) {
    __typename
    ... on ProjectV2Item {
` + itemFields + `
      isArchived
      project { number owner { ... on Organization { login } } }
      up: content { ... on Issue { parent { ` + nodeItems + ` } } }
    }
    ... on Issue {
      id
      ` + nodeItems + `
      parent { ` + nodeItems + ` }
    }
  }
}`

// projectRef names the project an item belongs to.
type projectRef struct {
	Number int `json:"number"`
	Owner  struct {
		Login string `json:"login"`
	} `json:"owner"`
}

// nodeItem is a project item as nodesQuery reads it.
type nodeItem struct {
	RawItem
	IsArchived bool        `json:"isArchived"`
	Project    *projectRef `json:"project"`
}

// itemsOf are an issue's items on all boards.
type itemsOf struct {
	ProjectItems *struct {
		Nodes []nodeItem `json:"nodes"`
	} `json:"projectItems"`
}

// node is one answer of nodesQuery: a project item, or an issue with its
// items on all boards; either with the items of the issue's parent.
type node struct {
	Typename string `json:"__typename"`
	nodeItem
	itemsOf
	Parent *itemsOf `json:"parent"`
	Up     *struct {
		Parent *itemsOf `json:"parent"`
	} `json:"up"`
}

// parentItems are the items of the parent of the node's issue.
func (n *node) parentItems() []nodeItem {
	p := n.Parent
	if n.Up != nil {
		p = n.Up.Parent
	}
	if p == nil || p.ProjectItems == nil {
		return nil
	}
	return p.ProjectItems.Nodes
}

type nodesAnswer struct {
	RateLimit github.RateLimit `json:"rateLimit"`
	Nodes     []*node          `json:"nodes"`
}

// Reread is the state of named items after webhooks.
type Reread struct {
	// Items are the items of this board as they are now, by item id.
	Items []RawItem
	// GoneItems are item ids no longer on this board (deleted, archived,
	// moved to another project); GoneIssues are issues read whole, none of
	// whose items is on this board any more.
	GoneItems  []string
	GoneIssues []string
	Cost       int
	Remaining  int
}

// Reread reads the named items and issues again.
func (s *GitHubSource) Reread(ctx context.Context, refs []Target) (Reread, error) {
	var out Reread
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.ID
	}
	var ans nodesAnswer
	vars := map[string]any{"ids": ids, "status": s.Cfg.StatusField, "who": s.Cfg.AssigneeField}
	var err error
	if tq, ok := s.Q.(tolerantQuerier); ok {
		// A node deleted since the webhook is null with NOT_FOUND: gone.
		err = tq.DoTolerant(ctx, nodesQuery, vars, &ans, "NOT_FOUND")
	} else {
		err = s.Q.Do(ctx, nodesQuery, vars, &ans)
	}
	if err != nil {
		return out, err
	}
	out.Cost, out.Remaining = ans.RateLimit.Cost, ans.RateLimit.Remaining
	mine := func(it nodeItem) bool {
		return it.Project != nil && it.Project.Number == s.Cfg.Project &&
			strings.EqualFold(it.Project.Owner.Login, s.Cfg.Org) && !it.IsArchived
	}
	for i, r := range refs {
		var n *node
		if i < len(ans.Nodes) {
			n = ans.Nodes[i]
		}
		switch {
		case !r.Issue && (n == nil || n.Typename != "ProjectV2Item" || !mine(n.nodeItem)):
			out.GoneItems = append(out.GoneItems, r.ID)
		case !r.Issue:
			out.Items = append(out.Items, n.RawItem)
		case n == nil || n.Typename != "Issue" || n.ProjectItems == nil:
			// Not readable is not gone: the token is narrowed to one
			// repository, and an issue of another one (datus, taskus) is
			// on the board all the same. The reload settles it.
		default:
			found := false
			for _, it := range n.ProjectItems.Nodes {
				if mine(it) {
					out.Items = append(out.Items, it.RawItem)
					found = true
				}
			}
			if !found {
				out.GoneIssues = append(out.GoneIssues, r.ID)
			}
		}
		// The parent is read, not named: not on this board is not gone.
		if n != nil {
			for _, it := range n.parentItems() {
				if mine(it) {
					out.Items = append(out.Items, it.RawItem)
				}
			}
		}
	}
	return out, nil
}

// Patch is the board after a reread: changed items replaced where they
// stand (the order of a column is the board's order of all items, which a
// change of status or fields keeps), new ones at the end (where the board
// adds them), gone ones dropped.
func Patch(raw Raw, rr Reread) Raw {
	goneItem := make(map[string]bool, len(rr.GoneItems))
	for _, id := range rr.GoneItems {
		goneItem[id] = true
	}
	goneIssue := make(map[string]bool, len(rr.GoneIssues))
	for _, id := range rr.GoneIssues {
		goneIssue[id] = true
	}
	fresh := make(map[string]RawItem, len(rr.Items))
	var order []string
	for _, it := range rr.Items {
		if _, seen := fresh[it.ID]; !seen {
			order = append(order, it.ID)
		}
		fresh[it.ID] = it
	}
	out := raw
	out.Items = make([]RawItem, 0, len(raw.Items)+len(rr.Items))
	placed := make(map[string]bool, len(fresh))
	for _, it := range raw.Items {
		if goneItem[it.ID] || (it.Content != nil && goneIssue[it.Content.NodeID]) {
			continue
		}
		if f, ok := fresh[it.ID]; ok {
			it = f
			placed[it.ID] = true
		}
		out.Items = append(out.Items, it)
	}
	for _, id := range order {
		if !placed[id] {
			out.Items = append(out.Items, fresh[id])
		}
	}
	out.Cost, out.Remaining = rr.Cost, rr.Remaining
	return out
}
