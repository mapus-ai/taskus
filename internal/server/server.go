// Package server is the public HTTP side of taskus: the page, its assets and
// the JSON it reads, all under one base path (/production) behind nginx.
package server

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"golang.org/x/time/rate"

	"github.com/mapus-ai/taskus/internal/metrics"
	"github.com/mapus-ai/taskus/internal/sitecss"
)

// metrikaHosts are the mirrors of the Yandex Metrika counter (web/src/lib/metrika.ts,
// mapus-ai/mapus#3350). The counter picks the mirror by the visitor's country,
// so one host is not enough: the list is the one of Mapus
// (lib/security_headers.py there, measured on its production 22.09.2026).
const metrikaHosts = "https://mc.yandex.ru https://mc.yandex.com https://mc.yandex.by " +
	"https://mc.yandex.kz https://mc.yandex.md https://mc.yandex.uz"

// ContentSecurityPolicy allows the service's own files and the Metrika
// counter: its script, its pixel, its requests and its frame (the counter
// syncs its cookie in a hidden iframe of mc.yandex.*; without frame-src the
// browser falls back to default-src and logs a violation on every page —
// seen on t 20.12.2026). frame-src is the one of Mapus, word for word. No
// inline scripts or styles, no forms, no other foreign hosts.
const ContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' " + metrikaHosts + "; " +
	"img-src 'self' " + metrikaHosts + "; " +
	"connect-src 'self' " + metrikaHosts + "; " +
	"frame-src 'self' " + metrikaHosts + "; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'"

// HookPath is the webhook of the GitHub App under the base path (prod only).
const HookPath = "/hook/github"

// ReadMethods are the methods of every route: the service only reads.
// Monitors and link checkers ask with HEAD; net/http drops the body of a
// HEAD answer itself.
var ReadMethods = []string{http.MethodGet, http.MethodHead}

// Options configure the server.
type Options struct {
	BasePath string
	NoIndex  bool
	// Static is the built page: index.html and assets/.
	Static  fs.FS
	Logger  *slog.Logger
	Metrics *metrics.HTTP
	// Health reports the state shown at /healthz; nil means just "ok".
	Health func() map[string]any
	// Routes adds routes of later parts (board, quality) to the base group.
	Routes []func(g *echo.Group)
	// Pages are the page paths under BasePath the frontend draws itself
	// (for example /quality/:name): they answer with index.html.
	Pages []string
	// SiteCSS is the address of the shared style sheet of mapus
	// (internal/sitecss); index.html names it sitecss.Plain, and the page
	// answers with this address instead. Nil keeps the plain one.
	SiteCSS func() string
}

// New builds the Echo application.
func New(opts Options) *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	// nginx sets X-Real-IP; it is trusted only from loopback and private
	// networks (Echo default), which is where nginx and docker talk.
	e.IPExtractor = echo.ExtractIPFromRealIPHeader()
	e.HTTPErrorHandler = errorHandler(opts.Logger)

	e.Use(middleware.Recover())
	e.Use(requestLog(opts.Logger, opts.BasePath))
	if opts.Metrics != nil {
		e.Use(opts.Metrics.Middleware())
	}
	e.Use(middleware.SecureWithConfig(middleware.SecureConfig{
		XSSProtection:         "",
		ContentTypeNosniff:    "nosniff",
		XFrameOptions:         "DENY",
		ContentSecurityPolicy: ContentSecurityPolicy,
		ReferrerPolicy:        "strict-origin-when-cross-origin",
	}))
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Response().Header()
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			if opts.NoIndex {
				h.Set("X-Robots-Tag", "noindex, nofollow")
			}
			return next(c)
		}
	})
	// The webhook has its own limit (1 MB) and its own guard (the
	// signature), and GitHub sends bursts of deliveries from few addresses:
	// the page limits below are not for it.
	hook := func(c echo.Context) bool { return c.Request().URL.Path == opts.BasePath+HookPath }
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{Limit: "64K", Skipper: hook}))
	e.Use(middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Skipper: hook,
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate: rate.Limit(20), Burst: 60, ExpiresIn: 3 * time.Minute,
		}),
	}))

	base := opts.BasePath
	page := newPage(opts.Static, opts.Logger)
	page.siteCSS = opts.SiteCSS
	e.Match(ReadMethods, base, page.index)
	// The query goes along: a shared link of the board carries its search
	// (?q=, mapus#3286). Only the path is fixed here, so no other host.
	e.Match(ReadMethods, base+"/", func(c echo.Context) error {
		to := base
		if q := c.Request().URL.RawQuery; q != "" {
			to += "?" + q
		}
		return c.Redirect(http.StatusMovedPermanently, to)
	})
	g := e.Group(base)
	g.Match(ReadMethods, "/healthz", func(c echo.Context) error {
		body := map[string]any{"status": "ok"}
		if opts.Health != nil {
			for k, v := range opts.Health() {
				body[k] = v
			}
		}
		c.Response().Header().Set("Cache-Control", "no-store")
		return c.JSON(http.StatusOK, body)
	})
	g.Match(ReadMethods, "/assets/*", page.asset)
	for _, path := range opts.Pages {
		g.Match(ReadMethods, path, page.route)
	}
	for _, add := range opts.Routes {
		add(g)
	}
	return e
}

// page serves index.html and the hashed assets of the built frontend.
type page struct {
	static    fs.FS
	indexHTML []byte
	siteCSS   func() string
}

// placeholder answers when the binary was built without the frontend
// (go test, go run before npm run build).
const placeholder = `<!doctype html><html lang="ru"><meta charset="utf-8">` +
	`<title>taskus</title><p>Страница не собрана: npm run build в web/.</p></html>`

func newPage(static fs.FS, logger *slog.Logger) *page {
	p := &page{static: static, indexHTML: []byte(placeholder)}
	if static == nil {
		return p
	}
	if data, err := fs.ReadFile(static, "index.html"); err == nil {
		p.indexHTML = data
	} else if logger != nil {
		logger.Warn("frontend not built, serving a placeholder page", "error", err)
	}
	return p
}

func (p *page) index(c echo.Context) error {
	// The page itself is tiny and names hashed assets: always revalidate it,
	// so a new release shows up at once.
	c.Response().Header().Set("Cache-Control", "no-cache")
	body := p.indexHTML
	if p.siteCSS != nil {
		if href := p.siteCSS(); href != sitecss.Plain {
			body = bytes.Replace(body, []byte(`href="`+sitecss.Plain+`"`), []byte(`href="`+href+`"`), 1)
		}
	}
	return c.HTMLBlob(http.StatusOK, body)
}

// route is index.html for a page path. Echo lets a last :param take the
// rest of the path ("a/b"); a page parameter is one segment.
func (p *page) route(c echo.Context) error {
	for _, v := range c.ParamValues() {
		if strings.Contains(v, "/") {
			return echo.ErrNotFound
		}
	}
	return p.index(c)
}

func (p *page) asset(c echo.Context) error {
	if p.static == nil {
		return echo.ErrNotFound
	}
	name := path.Clean("assets/" + c.Param("*"))
	if !strings.HasPrefix(name, "assets/") {
		return echo.ErrNotFound
	}
	st, err := fs.Stat(p.static, name)
	if err != nil || st.IsDir() {
		return echo.ErrNotFound
	}
	// Vite puts a content hash into every asset name.
	c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFileFS(c.Response(), c.Request(), p.static, name)
	return nil
}

// errorHandler answers errors as short JSON and logs the unexpected ones.
func errorHandler(logger *slog.Logger) echo.HTTPErrorHandler {
	return func(err error, c echo.Context) {
		if c.Response().Committed {
			return
		}
		code := http.StatusInternalServerError
		msg := http.StatusText(code)
		var he *echo.HTTPError
		if errors.As(err, &he) {
			code = he.Code
			if s, ok := he.Message.(string); ok {
				msg = s
			} else {
				msg = http.StatusText(code)
			}
		} else if logger != nil {
			logger.Error("request failed", "path", c.Request().URL.Path, "error", err)
		}
		if c.Request().Method == http.MethodHead {
			_ = c.NoContent(code)
			return
		}
		_ = c.JSON(code, map[string]string{"error": msg})
	}
}

// requestLog writes one JSON line per request; health checks are skipped,
// the container probes them every 30 s.
func requestLog(logger *slog.Logger, base string) echo.MiddlewareFunc {
	health := base + "/healthz"
	return middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		Skipper:      func(c echo.Context) bool { return logger == nil || c.Request().URL.Path == health },
		LogStatus:    true,
		LogURIPath:   true,
		LogMethod:    true,
		LogLatency:   true,
		LogRemoteIP:  true,
		LogUserAgent: true,
		LogError:     true,
		LogValuesFunc: func(_ echo.Context, v middleware.RequestLoggerValues) error {
			attrs := []any{
				"method", v.Method, "path", v.URIPath, "status", v.Status,
				"latency_ms", v.Latency.Milliseconds(), "ip", v.RemoteIP, "user_agent", v.UserAgent,
			}
			if v.Error != nil {
				attrs = append(attrs, "error", v.Error.Error())
			}
			logger.Info("request", attrs...)
			return nil
		},
	})
}
