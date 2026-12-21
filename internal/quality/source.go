package quality

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// File is one report: its name without .md and its markdown.
type File struct {
	Name string
	Text string
}

// Raw is one read of the sources.
type Raw struct {
	Reports []File
	// History is index.csv at the last commit that has it; nil when there
	// never was one.
	History []byte
	// Daily is the daily series from Prometheus (mapus#3303); empty when it
	// is not configured or not reachable: the section then lives on the
	// reports alone.
	Daily []Point
}

// Source reads the reports and the history.
type Source interface {
	Fetch(ctx context.Context) (Raw, error)
}

// reportName is the name the index command gives a report: <to>_<days>d.md.
var reportName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}_\d+d\.md$`)

// maxReports bounds the list: a report a week is fifty a year.
const maxReports = 500

// maxFile bounds one file from GitHub.
const maxFile = 2 << 20

// GitHubSource reads the reports through the Contents API of the repository
// (the app token needs contents: read). Files are fetched as blobs by their
// sha, so an unchanged report is not downloaded again. The history file is
// read once: it is gone from main after mapus#3261, and its past does not
// change.
type GitHubSource struct {
	API         string // https://api.github.com
	HTTP        *http.Client
	Repo        string // mapus-ai/mapus
	Ref         string // main
	Dir         string // man/quality/reports
	HistoryFile string // man/quality/index.csv

	mu          sync.Mutex
	blobs       map[string]string // sha -> text
	history     []byte
	historyRead bool
}

type entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	SHA  string `json:"sha"`
	Type string `json:"type"`
}

// Fetch lists the reports directory and reads what changed.
func (s *GitHubSource) Fetch(ctx context.Context) (Raw, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []entry
	if err := s.getJSON(ctx, s.contentsURL(s.Dir, s.Ref), &list); err != nil {
		return Raw{}, fmt.Errorf("list %s: %w", s.Dir, err)
	}
	if s.blobs == nil {
		s.blobs = map[string]string{}
	}
	var raw Raw
	seen := map[string]bool{}
	for _, e := range list {
		if e.Type != "file" || !reportName.MatchString(e.Name) {
			continue
		}
		if len(raw.Reports) == maxReports {
			return Raw{}, fmt.Errorf("more than %d reports", maxReports)
		}
		text, ok := s.blobs[e.SHA]
		if !ok {
			body, _, err := s.get(ctx, s.apiURL("repos", s.Repo, "git", "blobs", e.SHA), "application/vnd.github.raw")
			if err != nil {
				return Raw{}, fmt.Errorf("read %s: %w", e.Name, err)
			}
			text = string(body)
			s.blobs[e.SHA] = text
		}
		seen[e.SHA] = true
		raw.Reports = append(raw.Reports, File{Name: strings.TrimSuffix(e.Name, ".md"), Text: text})
	}
	for sha := range s.blobs {
		if !seen[sha] {
			delete(s.blobs, sha)
		}
	}
	if !s.historyRead && s.HistoryFile != "" {
		h, err := s.readHistory(ctx)
		if err != nil {
			return Raw{}, fmt.Errorf("history: %w", err)
		}
		s.history, s.historyRead = h, true
	}
	raw.History = s.history
	return raw, nil
}

// readHistory is the file on Ref, or, when it was deleted, the file at the
// parent of the commit that deleted it.
func (s *GitHubSource) readHistory(ctx context.Context) ([]byte, error) {
	body, status, err := s.get(ctx, s.contentsURL(s.HistoryFile, s.Ref), "application/vnd.github.raw")
	if err == nil {
		return body, nil
	}
	if status != http.StatusNotFound {
		return nil, err
	}
	q := url.Values{"path": {s.HistoryFile}, "sha": {s.Ref}, "per_page": {"1"}}
	var commits []struct {
		Parents []struct {
			SHA string `json:"sha"`
		} `json:"parents"`
	}
	if err := s.getJSON(ctx, s.apiURL("repos", s.Repo, "commits")+"?"+q.Encode(), &commits); err != nil {
		return nil, err
	}
	if len(commits) == 0 || len(commits[0].Parents) == 0 {
		return nil, nil // never existed
	}
	body, _, err = s.get(ctx, s.contentsURL(s.HistoryFile, commits[0].Parents[0].SHA), "application/vnd.github.raw")
	return body, err
}

func (s *GitHubSource) apiURL(parts ...string) string {
	u := strings.TrimSuffix(s.API, "/")
	for _, p := range parts {
		for _, seg := range strings.Split(p, "/") {
			u += "/" + url.PathEscape(seg)
		}
	}
	return u
}

func (s *GitHubSource) contentsURL(path, ref string) string {
	return s.apiURL("repos", s.Repo, "contents", path) + "?ref=" + url.QueryEscape(ref)
}

func (s *GitHubSource) getJSON(ctx context.Context, u string, out any) error {
	body, _, err := s.get(ctx, u, "application/vnd.github+json")
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

func (s *GitHubSource) get(ctx context.Context, u, accept string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFile+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(body) > maxFile {
		return nil, resp.StatusCode, fmt.Errorf("answer above %d bytes", maxFile)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("github: %s", resp.Status)
	}
	return body, resp.StatusCode, nil
}

// DirSource reads a local checkout (development).
type DirSource struct {
	Dir         string
	HistoryFile string
}

// Fetch reads the directory and the history file.
func (s *DirSource) Fetch(context.Context) (Raw, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return Raw{}, err
	}
	var raw Raw
	for _, e := range entries {
		if e.IsDir() || !reportName.MatchString(e.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.Dir, e.Name()))
		if err != nil {
			return Raw{}, err
		}
		raw.Reports = append(raw.Reports, File{Name: strings.TrimSuffix(e.Name(), ".md"), Text: string(data)})
	}
	slices.SortFunc(raw.Reports, func(a, b File) int { return strings.Compare(a.Name, b.Name) })
	if s.HistoryFile != "" {
		data, err := os.ReadFile(s.HistoryFile)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return Raw{}, err
		}
		raw.History = data
	}
	return raw, nil
}
