// Command taskus serves the Mapus task board and quality showcase at /production.
//
//	taskus -config /config/config.yml   # run the service
//	taskus -config ... -healthcheck     # probe the running service (container health check)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/mapus-ai/taskus/internal/board"
	"github.com/mapus-ai/taskus/internal/config"
	"github.com/mapus-ai/taskus/internal/face"
	"github.com/mapus-ai/taskus/internal/github"
	"github.com/mapus-ai/taskus/internal/metrics"
	"github.com/mapus-ai/taskus/internal/quality"
	"github.com/mapus-ai/taskus/internal/server"
	"github.com/mapus-ai/taskus/internal/site"
	"github.com/mapus-ai/taskus/internal/sitecss"
	"github.com/mapus-ai/taskus/web"
)

// version is set at build time: -ldflags "-X main.version=<commit>".
var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	configPath := flag.String("config", os.Getenv("TASKUS_CONFIG"), "path to the YAML config (env TASKUS_CONFIG)")
	healthcheck := flag.Bool("healthcheck", false, "probe /healthz of the local service and exit 0 or 1")
	showVersion := flag.Bool("version", false, "print the build version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return 0
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if *healthcheck {
		return probe(cfg)
	}

	logger := newLogger(cfg)
	logger.Info("starting", "listen", cfg.Listen, "metrics_listen", cfg.MetricsListen, "base_path", cfg.BasePath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	reg := metrics.NewRegistry(version, cfg.Stand)
	client, err := githubClient(cfg.GitHub)
	if err != nil {
		logger.Error("github", "error", err)
		return 2
	}

	store := &board.Store{}
	routes := []func(*echo.Group){board.Routes(store)}
	if source := boardSource(cfg, client); source == nil {
		logger.Warn("no board source: github.app_id and board.source_file are empty")
	} else {
		boardMetrics := board.NewMetrics(reg)
		syncer := &board.Syncer{
			Source: source, Store: store, Cfg: cfg.Board,
			Interval: cfg.Board.SyncInterval.Duration,
			Timeout:  2 * time.Minute,
			Logger:   logger.With("part", "board"),
			Metrics:  boardMetrics,
		}
		if hook := webhook(cfg.GitHub, syncer, boardMetrics, logger); hook != nil {
			routes = append(routes, hook.Route)
		}
		go syncer.Run(ctx)
	}

	reports := &quality.Store{}
	if source := qualitySource(cfg, client); source == nil {
		logger.Warn("no quality source: github.app_id and quality.source_dir are empty")
	} else {
		syncer := &quality.Syncer{
			Source: source, Store: reports,
			Interval: cfg.Quality.SyncInterval.Duration,
			Timeout:  2 * time.Minute,
			Logger:   logger.With("part", "quality"),
			Metrics:  quality.NewMetrics(reg),
		}
		if u := cfg.Quality.PrometheusURL; u != "" {
			// Its own client: Prometheus is on the host, not GitHub.
			syncer.Daily = &quality.Daily{URL: u, HTTP: &http.Client{Timeout: 30 * time.Second}}
		}
		go syncer.Run(ctx)
	}

	// The face of the board (mapus#3416): its state rides the board stream.
	health := &site.Store{}
	if u := cfg.Quality.PrometheusURL; u != "" {
		reader := &site.Reader{URL: u, HTTP: &http.Client{Timeout: 10 * time.Second}, Env: cfg.Face.SiteEnv}
		go health.Run(ctx, reader, cfg.Face.SiteInterval.Duration, logger.With("part", "site"))
	}
	faces := &face.Service{Board: store, Quality: reports, Site: health, Levels: cfg.Face.Levels, Done: cfg.Board.DoneStatuses, Logger: logger.With("part", "face")}
	go faces.Run(ctx, cfg.Face.Interval.Duration)

	sheet := sitecss.New(cfg.SiteCSSFile, logger)
	app := server.New(server.Options{
		BasePath: cfg.BasePath,
		NoIndex:  cfg.NoIndex,
		Static:   web.Dist(),
		Logger:   logger,
		Metrics:  metrics.NewHTTP(reg),
		Health: func() map[string]any {
			h := store.Health()
			reports.Health(h)
			h["version"], h["stand"] = version, cfg.Stand
			h["site_css"] = sheet.Href()
			return h
		},
		Routes:  append(routes, quality.Routes(reports), face.Routes(faces)),
		Pages:   []string{"/quality", "/face"},
		SiteCSS: sheet.Href,
	})

	public := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	internal := &http.Server{
		Addr:              cfg.MetricsListen,
		Handler:           metrics.Handler(reg),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	errc := make(chan error, 2)
	for _, srv := range []*http.Server{public, internal} {
		go func() {
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errc <- fmt.Errorf("listen %s: %w", srv.Addr, err)
			}
		}()
	}

	code := 0
	select {
	case <-ctx.Done():
		logger.Info("stopping")
	case err := <-errc:
		logger.Error("server failed", "error", err)
		code = 1
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, srv := range []*http.Server{public, internal} {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Warn("shutdown", "addr", srv.Addr, "error", err)
		}
	}
	return code
}

// githubClient is the HTTP client with the installation token of the app;
// nil when the config has no app (development).
func githubClient(gh config.GitHub) (*http.Client, error) {
	if gh.AppID == 0 {
		return nil, nil
	}
	pem, err := config.ReadSecretFile(gh.PrivateKeyFile)
	if err != nil {
		return nil, err
	}
	key, err := github.ParsePrivateKey(pem)
	if err != nil {
		return nil, err
	}
	plain := &http.Client{Timeout: gh.Timeout.Duration}
	app := &github.App{
		APIURL: gh.APIURL, AppID: gh.AppID, InstallationID: gh.InstallationID, Key: key,
		Repositories: gh.Repositories, Permissions: gh.Permissions, HTTP: plain,
	}
	return &http.Client{Timeout: gh.Timeout.Duration, Transport: &github.Transport{App: app}}, nil
}

// webhook is the app's webhook when the config names its secret. A secret
// that cannot be read turns the webhook off, not the service: the reload
// still brings every change, only later.
func webhook(gh config.GitHub, syncer *board.Syncer, m *board.Metrics, logger *slog.Logger) *board.Hook {
	if gh.WebhookSecretFile == "" {
		return nil
	}
	secret, err := config.ReadSecretFile(gh.WebhookSecretFile)
	if err == nil {
		var hook *board.Hook
		if hook, err = board.NewHook(secret, syncer, m, logger.With("part", "hook")); err == nil {
			logger.Info("webhook on", "path", server.HookPath)
			return hook
		}
	}
	logger.Error("webhook off: secret not usable", "error", err)
	return nil
}

// boardSource is GitHub through the app, or a recorded file in development.
func boardSource(cfg config.Config, client *http.Client) board.Source {
	if cfg.Board.SourceFile != "" {
		return &board.FileSource{Path: cfg.Board.SourceFile}
	}
	if client == nil {
		return nil
	}
	gql := &github.GraphQL{URL: strings.TrimSuffix(cfg.GitHub.APIURL, "/") + "/graphql", HTTP: client}
	return &board.GitHubSource{Q: gql, Cfg: cfg.Board, CountersEvery: cfg.Board.CountersInterval.Duration}
}

// qualitySource is the reports directory of the repository through the app,
// or a local directory in development.
func qualitySource(cfg config.Config, client *http.Client) quality.Source {
	q := cfg.Quality
	if q.SourceDir != "" {
		return &quality.DirSource{Dir: q.SourceDir, HistoryFile: q.HistoryFile}
	}
	if client == nil {
		return nil
	}
	return &quality.GitHubSource{
		API: cfg.GitHub.APIURL, HTTP: client, Repo: q.Repo, Ref: q.Ref,
		Dir: q.ReportsDir, HistoryFile: q.HistoryFile,
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.LogLevel)) // validated by config.Load
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(h).With("service", "taskus", "stand", cfg.Stand, "version", version)
}

// probe asks the running service for /healthz on the loopback: the runtime
// image has no shell and no curl.
func probe(cfg config.Config) int {
	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	url := "http://" + net.JoinHostPort("127.0.0.1", port) + cfg.BasePath + "/healthz"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthz:", resp.Status)
		return 1
	}
	return 0
}
