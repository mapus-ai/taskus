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
}

// Default returns the configuration used when the file says nothing.
func Default() Config {
	return Config{
		Stand:         "dev",
		Listen:        ":8080",
		MetricsListen: ":9090",
		BasePath:      "/workshop",
		LogLevel:      "info",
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
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("log_level %q is not one of debug, info, warn, error", c.LogLevel))
	}
	if len(errs) > 0 {
		return fmt.Errorf("config: %w", errors.Join(errs...))
	}
	return nil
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
