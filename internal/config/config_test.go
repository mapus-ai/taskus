package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, name, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // umask may have cut bits.
		t.Fatal(err)
	}
	return path
}

func TestLoadFileOverDefaults(t *testing.T) {
	path := writeFile(t, "c.yml", "stand: t\nlisten: \":9000\"\nnoindex: true\n", 0o644)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Stand != "t" || cfg.Listen != ":9000" || !cfg.NoIndex {
		t.Fatalf("file values not applied: %+v", cfg)
	}
	if cfg.BasePath != "/production" || cfg.MetricsListen != ":9090" {
		t.Fatalf("defaults lost: %+v", cfg)
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	path := writeFile(t, "c.yml", "stand: t\nlisen: \":9000\"\n", 0o644)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "lisen") {
		t.Fatalf("a misspelt key must fail loudly, got %v", err)
	}
}

func TestLoadEmptyFile(t *testing.T) {
	cfg, err := Load(writeFile(t, "c.yml", "", 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("empty file must give defaults: %+v", cfg)
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("TASKUS_LISTEN", ":7000")
	t.Setenv("TASKUS_NOINDEX", "true")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":7000" || !cfg.NoIndex {
		t.Fatalf("environment not applied: %+v", cfg)
	}
}

func TestEnvNestedAndTyped(t *testing.T) {
	type section struct {
		AppID    int64    `yaml:"app_id"`
		Interval Duration `yaml:"interval"`
		Items    []string `yaml:"items"`
	}
	type root struct {
		Name    string  `yaml:"name"`
		Section section `yaml:"section"`
	}
	env := map[string]string{
		"X_NAME":              "n",
		"X_SECTION__APP_ID":   "42",
		"X_SECTION__INTERVAL": "90s",
	}
	var r root
	err := applyEnv(reflect.ValueOf(&r).Elem(), "X_", func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "n" || r.Section.AppID != 42 || r.Section.Interval.Duration != 90*time.Second {
		t.Fatalf("got %+v", r)
	}

	env = map[string]string{"X_SECTION__ITEMS": "a,b"}
	if err := applyEnv(reflect.ValueOf(&r).Elem(), "X_", func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}); err == nil {
		t.Fatal("a list must not be settable from the environment")
	}
}

func TestEnvBadNumber(t *testing.T) {
	type root struct {
		N int `yaml:"n"`
	}
	var r root
	err := applyEnv(reflect.ValueOf(&r).Elem(), "X_", func(string) (string, bool) { return "x", true })
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestValidate(t *testing.T) {
	for _, bad := range []func(*Config){
		func(c *Config) { c.Listen = "" },
		func(c *Config) { c.BasePath = "production" },
		func(c *Config) { c.BasePath = "/production/" },
		func(c *Config) { c.LogLevel = "loud" },
		func(c *Config) { c.GitHub.AppID = 1 },
		func(c *Config) {
			c.GitHub = GitHub{AppID: 1, InstallationID: 2, PrivateKeyFile: "k", APIURL: "https://x", Timeout: Duration{time.Second},
				Permissions: map[string]string{"issues": "write"}}
		},
		func(c *Config) { c.Board.SyncInterval = Duration{time.Second} },
		func(c *Config) { c.Board.Columns = nil },
		func(c *Config) { c.Board.CountersInterval = Duration{-time.Second} },
		func(c *Config) { c.Board.PrivateLabels = []string{`a"b`} },
		func(c *Config) { c.Board.PrivateLabels = []string{"a,b"} },
		func(c *Config) { c.Board.PrivateLabels = []string{""} },
		func(c *Config) { c.Stand, c.Board.PrivateLabels = "prod", nil },
		func(c *Config) { c.Board.Columns = append(c.Board.Columns, Column{Status: "Todo", Title: "x"}) },
		func(c *Config) { c.Board.Columns[1].Order = "oldest" },
		func(c *Config) { c.Board.Labels = []Label{{Name: "bug", Title: "Баг", Color: "red"}} },
		func(c *Config) { c.Quality.Repo = "" },
		func(c *Config) { c.Quality.ReportsDir = "" },
		func(c *Config) { c.Quality.PrometheusURL = "ftp://h:1" },
		func(c *Config) { c.Face.SiteEnv = "" },
		func(c *Config) { c.Face.SiteInterval.Duration = time.Second },
		func(c *Config) { c.Face.SiteInterval.Duration = 5 * time.Minute },
		func(c *Config) { c.Quality.PrometheusURL = "host.docker.internal:9391" },
		func(c *Config) { c.Quality.PrometheusURL = "http://u:p@h:1" },
		func(c *Config) { c.Quality.PrometheusURL = "http://h:1/?query=up" },
		func(c *Config) { c.Quality.PrometheusURL = "http://" },
		func(c *Config) { c.Quality.SyncInterval = Duration{59 * time.Second} },
	} {
		c := Default()
		bad(&c)
		if c.Validate() == nil {
			t.Errorf("expected a validation error for %+v", c)
		}
	}
	if err := Default().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestReadSecretFile(t *testing.T) {
	ok := writeFile(t, "key.pem", "secret", 0o600)
	data, err := ReadSecretFile(ok)
	if err != nil || string(data) != "secret" {
		t.Fatalf("0600 must be accepted: %q %v", data, err)
	}
	for _, mode := range []os.FileMode{0o640, 0o604, 0o644} {
		path := writeFile(t, "loose.pem", "secret", mode)
		if _, err := ReadSecretFile(path); err == nil {
			t.Errorf("mode %04o must be refused", mode)
		}
	}
	if _, err := ReadSecretFile(t.TempDir()); err == nil {
		t.Error("a directory must be refused")
	}
}

func TestFileListsReplaceDefaults(t *testing.T) {
	path := writeFile(t, "c.yml", `
board:
  sync_interval: 60s
  labels:
    - {name: bug, title: Баг, color: "#ff0000"}
github:
  app_id: 6302938
  installation_id: 194985216
  private_key_file: /run/secrets/github-app.pem
`, 0o644)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Board.Labels) != 1 || cfg.Board.Labels[0].Color != "#ff0000" {
		t.Fatalf("labels from the file must replace the defaults: %+v", cfg.Board.Labels)
	}
	if cfg.Board.SyncInterval.Duration != time.Minute || len(cfg.Board.Columns) != 6 {
		t.Fatalf("board: %+v", cfg.Board)
	}
	if cfg.GitHub.AppID != 6302938 || cfg.GitHub.Permissions["issues"] != "read" {
		t.Fatalf("github: %+v", cfg.GitHub)
	}
}

// Reports are read through the contents of the repository; the rest stays
// read only. A local directory needs no repository.
func TestQualityDefaults(t *testing.T) {
	c := Default()
	if c.GitHub.Permissions["contents"] != "read" || len(c.GitHub.Permissions) != 3 {
		t.Fatalf("permissions %v", c.GitHub.Permissions)
	}
	if c.Quality.Repo != "mapus-ai/mapus" || c.Quality.ReportsDir != "man/quality/reports" || c.Quality.SyncInterval.Duration != 24*time.Hour {
		t.Fatalf("quality %+v", c.Quality)
	}
	c.Quality = Quality{SourceDir: "/tmp/reports", SyncInterval: Duration{time.Minute}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

// Off prod an empty list is allowed (a development board without secrets).
func TestEmptyPrivateLabelsOffProd(t *testing.T) {
	c := Default()
	c.Board.PrivateLabels = nil
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Stand = "prod"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "private_labels") {
		t.Fatalf("prod with no private labels: %v", err)
	}
}

func TestPrometheusURL(t *testing.T) {
	c := Default()
	c.Quality.PrometheusURL = "http://host.docker.internal:9391"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestFaceLevelsChecked(t *testing.T) {
	for name, body := range map[string]string{
		"crit before warn": "face:\n  levels:\n    - {code: open_bugs, warn: 200, crit: 100}\n",
		"lower is worse":   "face:\n  levels:\n    - {code: quality_index, warn: 55, crit: 65, lower_is_worse: true}\n",
		"same code twice":  "face:\n  levels:\n    - {code: urgent, warn: 1, crit: 3}\n    - {code: urgent, warn: 1, crit: 3}\n",
		"too often":        "face:\n  interval: 100ms\n",
	} {
		if _, err := Load(writeFile(t, "c.yml", body, 0o644)); err == nil || !strings.Contains(err.Error(), "face:") {
			t.Errorf("%s: err %v", name, err)
		}
	}
	cfg, err := Load(writeFile(t, "c.yml", "face:\n  interval: 10s\n", 0o644))
	if err != nil || cfg.Face.Interval.Duration != 10*time.Second || len(cfg.Face.Levels) == 0 {
		t.Fatalf("face over defaults: %+v %v", cfg.Face, err)
	}
}
