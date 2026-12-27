// Package config reads the taskus configuration.
//
// Order: built-in defaults, then the YAML file, then environment overrides
// TASKUS_<SECTION>__<KEY> (for example TASKUS_GITHUB__APP_ID). Lists are set
// only in the file. Secrets are never values here: the config names files, and
// ReadSecretFile refuses a file that anyone but its owner can read.
package config

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// EnvPrefix starts every environment override.
const EnvPrefix = "TASKUS_"

// Config is the whole service configuration.
type Config struct {
	// Stand names the environment in logs: dev, t or prod.
	Stand string `yaml:"stand"`
	// Listen is the address of the public HTTP server (behind nginx).
	Listen string `yaml:"listen"`
	// MetricsListen is the address of the Prometheus endpoint. The container
	// publishes it on 127.0.0.1 of the host only.
	MetricsListen string `yaml:"metrics_listen"`
	// BasePath is the site section the service answers under, without a
	// trailing slash.
	BasePath string `yaml:"base_path"`
	// NoIndex adds X-Robots-Tag: noindex to every answer (test stand).
	NoIndex bool `yaml:"noindex"`
	// LogLevel is debug, info, warn or error.
	LogLevel string `yaml:"log_level"`

	// SiteCSSFile is the shared style sheet of mapus as the container sees
	// it (static/css of the stand's mapus, mounted read only): the page links
	// it under a number taken from its contents (internal/sitecss). Empty
	// links it without a number (dev).
	SiteCSSFile string `yaml:"site_css_file"`

	GitHub  GitHub  `yaml:"github"`
	Board   Board   `yaml:"board"`
	Quality Quality `yaml:"quality"`
	Face    Face    `yaml:"face"`
}

// GitHub is the access of the GitHub App (read only).
type GitHub struct {
	APIURL string `yaml:"api_url"`
	// AppID and InstallationID are not secrets. Zero AppID means no GitHub:
	// the board is read from Board.SourceFile (development) or not at all.
	AppID          int64 `yaml:"app_id"`
	InstallationID int64 `yaml:"installation_id"`
	// PrivateKeyFile is the app key, a file with mode 0600.
	PrivateKeyFile string `yaml:"private_key_file"`
	// Repositories narrow the installation token to these repositories of
	// the organization; Permissions narrow its rights (all "read").
	Repositories []string          `yaml:"repositories"`
	Permissions  map[string]string `yaml:"permissions"`
	// WebhookSecretFile is the secret of the app's webhook, a file with mode
	// 0600; empty means no webhook (t and dev: the app has one address,
	// prod's). Spaces and line ends around the secret are ignored.
	WebhookSecretFile string `yaml:"webhook_secret_file"`
	// Timeout bounds one API request.
	Timeout Duration `yaml:"timeout"`
}

// Board is what to read from the project board and how to show it.
type Board struct {
	Org     string `yaml:"org"`
	Project int    `yaml:"project"`
	// Repo is the main repository: its issues show as #N, others as name#N.
	Repo string `yaml:"repo"`
	// SyncInterval is the period of the full reload (reconciliation).
	SyncInterval Duration `yaml:"sync_interval"`
	// CountersInterval bounds how often the done counters are read again
	// (they cost as much as the cards); zero reads them on every sync.
	CountersInterval Duration `yaml:"counters_interval"`
	// StatusField and AssigneeField are single select fields of the board;
	// PriorityField is an issue field of the organization.
	StatusField     string `yaml:"status_field"`
	AssigneeField   string `yaml:"assignee_field"`
	PriorityField   string `yaml:"priority_field"`
	DefaultPriority string `yaml:"default_priority"`
	// HiddenLabel hides the title (and labels) of a card; number and
	// priority stay.
	HiddenLabel string `yaml:"hidden_label"`
	// PrivateLabels keep a card off the production section altogether: not on the
	// board, not in the column counts, not in the done counters.
	PrivateLabels []string `yaml:"private_labels"`
	// DoneStatuses count as done when the issue is closed as completed.
	DoneStatuses []string `yaml:"done_statuses"`
	// Columns are the visible statuses in order; any other status is off
	// the page (Archive, Suspended).
	Columns []Column `yaml:"columns"`
	// Labels is the white list of labels shown on cards, in this order.
	Labels []Label `yaml:"labels"`
	// SourceFile replaces GitHub with recorded GraphQL answers
	// (development and visual checks only).
	SourceFile string `yaml:"source_file"`
}

// Quality is where the quality reports of mapus are read from.
type Quality struct {
	// Repo, Ref and ReportsDir locate the reports (contents: read of the app).
	Repo       string `yaml:"repo"`
	Ref        string `yaml:"ref"`
	ReportsDir string `yaml:"reports_dir"`
	// HistoryFile is the old index.csv: read once, from the last commit
	// that has it (it leaves main with mapus#3261).
	HistoryFile string `yaml:"history_file"`
	// SyncInterval is the period of the reload; reports come once a day.
	SyncInterval Duration `yaml:"sync_interval"`
	// SourceDir replaces GitHub with a local checkout of ReportsDir
	// (development); HistoryFile is then a local path too.
	SourceDir string `yaml:"source_dir"`
	// PrometheusURL is the narrow nginx server in front of Prometheus of
	// buddy (mapus#3303): only GET of query and query_range with a bare
	// mapus_quality_* or mapus_web_* name, the password added by nginx. Empty —
	// no daily series, the chart lives on the reports, and the face knows
	// nothing of the site (internal/site).
	PrometheusURL string `yaml:"prometheus_url"`
}

// Face is the Chernoff face of the board (mapus#3416, step Ш7): its state
// is counted from the board and the quality reports and rides the stream of
// the board.
type Face struct {
	// Interval is how often the state is counted again from the stores.
	Interval Duration `yaml:"interval"`
	// SiteEnv is the stand of mapus whose health the face shows (the label env
	// of mapus_web_* in Prometheus, quality.prometheus_url): prod on every
	// stand of taskus, as the board is one too. SiteInterval is how often it
	// is read.
	SiteEnv      string   `yaml:"site_env"`
	SiteInterval Duration `yaml:"site_interval"`
	// Levels are the thresholds of the metrics, by code.
	Levels []Level `yaml:"levels"`
}

// Level gives a metric its level: warn from Warn on, crit from Crit on; with
// LowerIsWorse the other way round. A metric without a Level has none.
type Level struct {
	Code         string  `yaml:"code"`
	Warn         float64 `yaml:"warn"`
	Crit         float64 `yaml:"crit"`
	LowerIsWorse bool    `yaml:"lower_is_worse"`
}

// Column maps a board status to its title on the page.
type Column struct {
	Status string `yaml:"status"`
	Title  string `yaml:"title"`
	// Order of the cards: "" keeps the board's (POSITION); OrderNewest puts
	// the issue created last on top; OrderEntered the card that entered the
	// column last.
	Order string `yaml:"order"`
}

// OrderNewest sorts a column by the creation of the issue, newest first.
const OrderNewest = "newest"

// OrderEntered sorts a column by when the card entered it (the status was
// last set), the latest arrival first.
const OrderEntered = "entered"

// Label maps an issue label to a chip on the card.
type Label struct {
	Name  string `yaml:"name"`
	Title string `yaml:"title"`
	Color string `yaml:"color"`
}

// Default returns the configuration used when the file says nothing.
func Default() Config {
	return Config{
		Stand:         "dev",
		Listen:        ":8080",
		MetricsListen: ":9090",
		BasePath:      "/production",
		LogLevel:      "info",
		GitHub: GitHub{
			APIURL:       "https://api.github.com",
			Repositories: []string{"mapus"},
			Permissions: map[string]string{
				"contents":              "read",
				"issues":                "read",
				"organization_projects": "read",
			},
			Timeout: Duration{30 * time.Second},
		},
		Board: Board{
			Org:              "mapus-ai",
			Project:          2,
			Repo:             "mapus-ai/mapus",
			SyncInterval:     Duration{5 * time.Minute},
			CountersInterval: Duration{5 * time.Minute},
			StatusField:      "Status",
			AssigneeField:    "Исполнитель",
			PriorityField:    "Priority",
			DefaultPriority:  "Medium",
			HiddenLabel:      "taskus:hidden",
			// The owner's words of 20.12.2026.
			PrivateLabels: []string{"private", "finance"},
			DoneStatuses:  []string{"Done", "Archive"},
			// The owner's words of 19.12.2026 (plan 3286, "Требования").
			Columns: []Column{
				// Every column the latest arrival first, by when the card entered
				// it (the owner, 21.12.2026; before that, by the creation of the
				// issue — OrderNewest).
				{Status: "Todo", Title: "Бэклог", Order: OrderEntered},
				{Status: "Ready", Title: "Проработаны", Order: OrderEntered},
				{Status: "Pickup", Title: "В очереди", Order: OrderEntered},
				{Status: "In progress", Title: "Выполняются", Order: OrderEntered},
				{Status: "Ready to deploy", Title: "Готово к выкладке", Order: OrderEntered},
				{Status: "Done", Title: "Недавно закрыто", Order: OrderEntered}, // the owner, 20.12.2026
			},
			Labels: []Label{
				{Name: "bug", Title: "Баг", Color: "#c62828"},
				// Projects are written with a capital letter (the owner, 27.12.2026).
				{Name: "service:Datus", Title: "Datus", Color: "#1f7a5c"},
				{Name: "service:Seekus", Title: "Seekus", Color: "#6a4bc4"},
				{Name: "service:Taskus", Title: "Taskus", Color: "#8a5a14"},
				{Name: "has-plan", Title: "План", Color: "#2b5f92"},
			},
		},
		Quality: Quality{
			Repo:         "mapus-ai/mapus",
			Ref:          "main",
			ReportsDir:   "man/quality/reports",
			HistoryFile:  "man/quality/index.csv",
			SyncInterval: Duration{24 * time.Hour},
		},
		Face: Face{
			Interval:     Duration{5 * time.Second},
			SiteEnv:      "prod",
			SiteInterval: Duration{time.Minute},
			// Set against the board and the index of 22.12.2026 (open 376,
			// bugs 142, Pickup 17, waiting for release 6,
			// index 71): such a day is ok.
			Levels: []Level{
				{Code: "quality_index", Warn: 65, Crit: 55, LowerIsWorse: true},
				{Code: "open_tasks", Warn: 450, Crit: 600},
				{Code: "open_bugs", Warn: 180, Crit: 250},
				{Code: "urgent", Warn: 1, Crit: 3},
				// All the tasks in progress (the owner, 26.12.2026): over
				// 20–26.12.2026 about 50 in the middle, 40 at least, 88 at most.
				{Code: "in_progress", Warn: 80, Crit: 120},
				{Code: "pickup", Warn: 30, Crit: 60},
				{Code: "ready_to_deploy", Warn: 15, Crit: 40}, // the owner, 26.12.2026
				// Against the access log of prod over 11–25.12.2026, 4033
				// samples five minutes apart, the errors damped for quiet
				// hours (internal/site): at 1 % and over 2.4 % of the time,
				// at 3 % 0.3 %. A release was 12 hours old in the middle, 53
				// at most. The latency levels were set for p95; the owner kept
				// them for p99 (mapus#3737), which is 0.4 s in the middle, at
				// 1 s and over 12 % of the time, at 2 s 5 %.
				{Code: "errors_percent", Warn: 1, Crit: 3},
				{Code: "page_p99", Warn: 1, Crit: 2},
				{Code: "deploy_hours", Warn: 48, Crit: 96},
			},
		},
	}
}

// Load reads the file at path over the defaults and applies environment
// overrides. An empty path means defaults and environment only.
func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		data, err := os.ReadFile(path) // #nosec G304 -- the path comes from the operator.
		if err != nil {
			return cfg, fmt.Errorf("config: %w", err)
		}
		dec := yaml.NewDecoder(strings.NewReader(string(data)))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return cfg, fmt.Errorf("config %s: %w", path, err)
		}
	}
	if err := applyEnv(reflect.ValueOf(&cfg).Elem(), EnvPrefix, os.LookupEnv); err != nil {
		return cfg, err
	}
	return cfg, cfg.Validate()
}

// Validate checks the values that would otherwise fail late and obscurely.
func (c Config) Validate() error {
	var errs []error
	if c.Listen == "" {
		errs = append(errs, errors.New("listen is empty"))
	}
	if !strings.HasPrefix(c.BasePath, "/") || strings.HasSuffix(c.BasePath, "/") {
		errs = append(errs, fmt.Errorf("base_path %q must start with / and not end with /", c.BasePath))
	}
	// On prod an empty list would quietly show every private task.
	if c.Stand == "prod" && len(c.Board.PrivateLabels) == 0 {
		errs = append(errs, errors.New("board: private_labels must not be empty on prod"))
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("log_level %q is not one of debug, info, warn, error", c.LogLevel))
	}
	errs = append(errs, c.GitHub.validate()...)
	errs = append(errs, c.Board.validate()...)
	errs = append(errs, c.Quality.validate()...)
	errs = append(errs, c.Face.validate()...)
	if len(errs) > 0 {
		return fmt.Errorf("config: %w", errors.Join(errs...))
	}
	return nil
}

func (g GitHub) validate() []error {
	var errs []error
	if g.AppID == 0 {
		return nil
	}
	if g.InstallationID == 0 || g.PrivateKeyFile == "" {
		errs = append(errs, errors.New("github: app_id needs installation_id and private_key_file"))
	}
	if !strings.HasPrefix(g.APIURL, "https://") && !strings.HasPrefix(g.APIURL, "http://127.0.0.1") {
		errs = append(errs, fmt.Errorf("github: api_url %q must be https", g.APIURL))
	}
	for name, level := range g.Permissions {
		if level != "read" {
			errs = append(errs, fmt.Errorf("github: permission %s is %q, only read is allowed", name, level))
		}
	}
	if g.Timeout.Duration <= 0 {
		errs = append(errs, errors.New("github: timeout must be positive"))
	}
	return errs
}

func (b Board) validate() []error {
	var errs []error
	if b.Org == "" || b.Project <= 0 || b.Repo == "" {
		errs = append(errs, errors.New("board: org, project and repo are required"))
	}
	if b.CountersInterval.Duration < 0 {
		errs = append(errs, errors.New("board: counters_interval must not be negative"))
	}
	if b.SyncInterval.Duration < 30*time.Second {
		errs = append(errs, fmt.Errorf("board: sync_interval %s is below 30s", b.SyncInterval))
	}
	if b.StatusField == "" || b.PriorityField == "" {
		errs = append(errs, errors.New("board: status_field and priority_field are required"))
	}
	for _, l := range b.PrivateLabels {
		if l == "" || strings.ContainsAny(l, "\",") {
			errs = append(errs, fmt.Errorf("board: private label %q must be non-empty, without a quote or a comma", l))
		}
	}
	if len(b.Columns) == 0 {
		errs = append(errs, errors.New("board: no columns"))
	}
	seen := map[string]bool{}
	for _, col := range b.Columns {
		if col.Status == "" || col.Title == "" || seen[col.Status] {
			errs = append(errs, fmt.Errorf("board: column %+v needs a unique status and a title", col))
		}
		if col.Order != "" && col.Order != OrderNewest && col.Order != OrderEntered {
			errs = append(errs, fmt.Errorf("board: column %q: order %q is not %q, %q or empty", col.Status, col.Order, OrderNewest, OrderEntered))
		}
		seen[col.Status] = true
	}
	for _, l := range b.Labels {
		if l.Name == "" || l.Title == "" || !isColor(l.Color) {
			errs = append(errs, fmt.Errorf("board: label %+v needs a name, a title and a #rrggbb color", l))
		}
	}
	return errs
}

func (q Quality) validate() []error {
	var errs []error
	if q.SourceDir == "" && (q.Repo == "" || q.Ref == "" || q.ReportsDir == "") {
		errs = append(errs, errors.New("quality: repo, ref and reports_dir are required"))
	}
	if q.SyncInterval.Duration < time.Minute {
		errs = append(errs, fmt.Errorf("quality: sync_interval %s is below 1m", q.SyncInterval))
	}
	if q.PrometheusURL != "" {
		u, err := url.Parse(q.PrometheusURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" {
			errs = append(errs, fmt.Errorf("quality: prometheus_url %q must be http(s)://host[:port] without a password or a query", q.PrometheusURL))
		}
	}
	return errs
}

func (f Face) validate() []error {
	var errs []error
	if f.Interval.Duration < time.Second {
		errs = append(errs, fmt.Errorf("face: interval %s is below 1s", f.Interval))
	}
	if f.SiteEnv == "" {
		errs = append(errs, errors.New("face: site_env is empty"))
	}
	if f.SiteInterval.Duration < 10*time.Second || f.SiteInterval.Duration > 2*time.Minute {
		errs = append(errs, fmt.Errorf("face: site_interval %s must be from 10s to 2m: a number lives five minutes", f.SiteInterval))
	}
	seen := map[string]bool{}
	for _, l := range f.Levels {
		if l.Code == "" || seen[l.Code] {
			errs = append(errs, fmt.Errorf("face: level %+v needs a unique code", l))
		}
		seen[l.Code] = true
		if (l.LowerIsWorse && l.Crit > l.Warn) || (!l.LowerIsWorse && l.Crit < l.Warn) {
			errs = append(errs, fmt.Errorf("face: level %q: crit %v must be past warn %v", l.Code, l.Crit, l.Warn))
		}
	}
	return errs
}

func isColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// Duration is a time.Duration written as "60s" in YAML and environment.
type Duration struct{ time.Duration }

// UnmarshalYAML parses a Go duration string.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

var durationType = reflect.TypeFor[Duration]()

// applyEnv walks the struct by its yaml tags: field `app_id` of section
// `github` is TASKUS_GITHUB__APP_ID. Only scalars are overridable.
func applyEnv(v reflect.Value, prefix string, lookup func(string) (string, bool)) error {
	t := v.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		tag, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if tag == "" || tag == "-" {
			continue
		}
		key := prefix + strings.ToUpper(tag)
		fv := v.Field(i)
		if field.Type == durationType {
			if s, ok := lookup(key); ok {
				d, err := time.ParseDuration(s)
				if err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
				fv.Set(reflect.ValueOf(Duration{d}))
			}
			continue
		}
		if fv.Kind() == reflect.Struct {
			if err := applyEnv(fv, key+"__", lookup); err != nil {
				return err
			}
			continue
		}
		s, ok := lookup(key)
		if !ok {
			continue
		}
		switch fv.Kind() {
		case reflect.String:
			fv.SetString(s)
		case reflect.Int, reflect.Int64:
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			fv.SetInt(n)
		case reflect.Bool:
			b, err := strconv.ParseBool(s)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			fv.SetBool(b)
		default:
			return fmt.Errorf("%s: %s cannot be set from the environment", key, fv.Kind())
		}
	}
	return nil
}

// ReadSecretFile reads a secret (a key, a webhook secret). The file must be a
// regular file that only its owner can read or write: mode 0600 or 0400.
func ReadSecretFile(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- the path comes from the operator.
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("secret %s: not a regular file", path)
	}
	if perm := st.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("secret %s: mode %04o, must be 0600: readable by the owner only", path, perm)
	}
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	return data, nil
}
