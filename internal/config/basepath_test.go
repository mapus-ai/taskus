package config

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The base path is baked into the page by Vite (`base` of web/vite.config.ts)
// and served by the binary under base_path of the stand's config: when they
// differ, the page asks for its scripts and JSON at an address nobody serves.
func TestStandBasePathMatchesTheBuild(t *testing.T) {
	root := filepath.Join("..", "..")
	vite, err := os.ReadFile(filepath.Join(root, "web", "vite.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const base = "([^"]+)";$`).FindSubmatch(vite)
	if m == nil {
		t.Fatal(`web/vite.config.ts has no line const base = "…";`)
	}
	build := string(m[1])
	if build != Default().BasePath {
		t.Errorf("default base_path %q, the build %q", Default().BasePath, build)
	}
	stands, err := filepath.Glob(filepath.Join(root, "deploy", "config.*.yml"))
	if err != nil || len(stands) == 0 {
		t.Fatalf("no stand configs: %v", err)
	}
	for _, path := range stands {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			BasePath string `yaml:"base_path"`
		}
		if err := yaml.Unmarshal(body, &cfg); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if cfg.BasePath != build {
			t.Errorf("%s: base_path %q, the build %q", filepath.Base(path), cfg.BasePath, build)
		}
	}
}
