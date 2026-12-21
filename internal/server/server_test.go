package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mapus-ai/taskus/internal/metrics"
)

func newTestServer(t *testing.T, static fstest.MapFS, noIndex bool) *echo.Echo {
	t.Helper()
	var fsys = static
	opts := Options{
		BasePath: "/production",
		NoIndex:  noIndex,
		Metrics:  metrics.NewHTTP(prometheus.NewRegistry()),
		Health:   func() map[string]any { return map[string]any{"version": "test"} },
	}
	if fsys != nil {
		opts.Static = fsys
	}
	return New(opts)
}

func get(t *testing.T, e http.Handler, path string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

var built = fstest.MapFS{
	"index.html":           {Data: []byte("<!doctype html><title>t</title>")},
	"assets/index-abc.js":  {Data: []byte("console.log(1)")},
	"assets/index-abc.css": {Data: []byte("body{}")},
	"assets/fonts/x.woff2": {Data: []byte("woff")},
}

func TestIndex(t *testing.T) {
	rec := get(t, newTestServer(t, built, false), "/production")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>t</title>") {
		t.Fatalf("index: %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("index must revalidate, Cache-Control %q", got)
	}
}

func TestPlaceholderWithoutFrontend(t *testing.T) {
	rec := get(t, newTestServer(t, nil, false), "/production")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "npm run build") {
		t.Fatalf("placeholder: %d %q", rec.Code, rec.Body.String())
	}
}

func TestTrailingSlashRedirects(t *testing.T) {
	rec := get(t, newTestServer(t, built, false), "/production/")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/production" {
		t.Fatalf("got %d to %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestTrailingSlashKeepsQuery(t *testing.T) {
	rec := get(t, newTestServer(t, built, false), "/production/?q=%233237+datus")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/production?q=%233237+datus" {
		t.Fatalf("got %d to %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestSecurityHeaders(t *testing.T) {
	for _, path := range []string{"/production", "/production/healthz", "/production/nope"} {
		rec := get(t, newTestServer(t, built, false), path)
		h := rec.Header()
		if h.Get("Content-Security-Policy") != ContentSecurityPolicy {
			t.Errorf("%s: CSP %q", path, h.Get("Content-Security-Policy"))
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: headers %v", path, h)
		}
		if h.Get("X-Robots-Tag") != "" {
			t.Errorf("%s: X-Robots-Tag must be off by default", path)
		}
	}
	if got := get(t, newTestServer(t, built, true), "/production").Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
		t.Errorf("noindex stand: X-Robots-Tag %q", got)
	}
}

func TestHealthz(t *testing.T) {
	rec := get(t, newTestServer(t, built, false), "/production/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"status":"ok"`) || !strings.Contains(body, `"version":"test"`) {
		t.Fatalf("healthz body %q", body)
	}
}

func TestAssets(t *testing.T) {
	e := newTestServer(t, built, false)
	rec := get(t, e, "/production/assets/index-abc.js")
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log(1)" {
		t.Fatalf("asset: %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("content type %q", rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("hashed asset must be immutable, got %q", rec.Header().Get("Cache-Control"))
	}
	if rec := get(t, e, "/production/assets/fonts/x.woff2"); rec.Code != http.StatusOK {
		t.Errorf("nested asset: %d", rec.Code)
	}
	for _, path := range []string{
		"/production/assets/",
		"/production/assets/fonts",
		"/production/assets/missing.js",
		"/production/assets/../index.html",
		"/production/assets/%2e%2e/index.html",
	} {
		if rec := get(t, e, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s: want 404, got %d %q", path, rec.Code, rec.Body.String())
		}
	}
}

func TestNotFoundIsJSON(t *testing.T) {
	rec := get(t, newTestServer(t, built, false), "/production/nope")
	if rec.Code != http.StatusNotFound || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestOnlyGet(t *testing.T) {
	e := newTestServer(t, built, false)
	req := httptest.NewRequest(http.MethodPost, "/production", strings.NewReader("x"))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rec.Code)
	}
}

func TestBodyLimit(t *testing.T) {
	e := newTestServer(t, built, false)
	e.POST("/production/echo", func(c echo.Context) error {
		_, err := io.ReadAll(c.Request().Body)
		return err
	})
	req := httptest.NewRequest(http.MethodPost, "/production/echo", strings.NewReader(strings.Repeat("x", 65<<10)))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: %d", rec.Code)
	}
}

// The policy text itself is the contract: a weaker constant must fail here.
func TestContentSecurityPolicyText(t *testing.T) {
	const mirrors = "https://mc.yandex.ru https://mc.yandex.com https://mc.yandex.by " +
		"https://mc.yandex.kz https://mc.yandex.md https://mc.yandex.uz"
	const want = "default-src 'self'; " +
		"script-src 'self' " + mirrors + "; " +
		"img-src 'self' " + mirrors + "; " +
		"connect-src 'self' " + mirrors + "; " +
		"frame-src 'self' " + mirrors + "; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'"
	if ContentSecurityPolicy != want {
		t.Fatalf("CSP changed:\n got %q\nwant %q", ContentSecurityPolicy, want)
	}
}

func TestRateLimit(t *testing.T) {
	e := newTestServer(t, built, false)
	hit := func(ip string) int {
		req := httptest.NewRequest(http.MethodGet, "/production/healthz", nil)
		req.RemoteAddr = ip + ":1234"
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := range 60 {
		if code := hit("192.0.2.1"); code != http.StatusOK {
			t.Fatalf("request %d within the burst of 60: %d", i+1, code)
		}
	}
	limited := 0
	for range 40 {
		if hit("192.0.2.1") == http.StatusTooManyRequests {
			limited++
		}
	}
	// 20 rps refills at most a few tokens while the loop runs.
	if limited < 30 {
		t.Fatalf("only %d of 40 requests over the burst were limited", limited)
	}
	// After 100 ms a 20 rps bucket holds about two tokens, not a burst.
	time.Sleep(100 * time.Millisecond)
	passed := 0
	for range 10 {
		if hit("192.0.2.1") == http.StatusOK {
			passed++
		}
	}
	if passed > 5 {
		t.Fatalf("%d of 10 requests passed 100 ms after the limit: refill is faster than 20 rps", passed)
	}
	if code := hit("192.0.2.2"); code != http.StatusOK {
		t.Fatalf("another client is limited too: %d", code)
	}
}

func TestHead(t *testing.T) {
	srv := httptest.NewServer(newTestServer(t, built, false))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for path, want := range map[string]int{
		"/production":                     http.StatusOK,
		"/production/":                    http.StatusMovedPermanently,
		"/production/healthz":             http.StatusOK,
		"/production/assets/index-abc.js": http.StatusOK,
		"/production/nope":                http.StatusNotFound,
	} {
		req, _ := http.NewRequest(http.MethodHead, srv.URL+path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != want || len(body) != 0 {
			t.Errorf("HEAD %s: %d with %d bytes, want %d and no body", path, resp.StatusCode, len(body), want)
		}
		if resp.Header.Get("Content-Security-Policy") != ContentSecurityPolicy {
			t.Errorf("HEAD %s: no CSP", path)
		}
	}
}

// Page paths of the frontend answer with index.html; their neighbours do not.
func TestPages(t *testing.T) {
	e := New(Options{
		BasePath: "/production", Static: built,
		Metrics: metrics.NewHTTP(prometheus.NewRegistry()),
		Pages:   []string{"/quality", "/quality/:name"},
	})
	for _, path := range []string{"/production/quality", "/production/quality/2026-12-18_14d"} {
		rec := get(t, e, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>t</title>") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	for _, path := range []string{"/production/qualityx", "/production/quality/a/b"} {
		if rec := get(t, e, path); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
}

// The page names the shared style sheet of mapus by its plain address; the
// server answers with the numbered one, on every page path.
func TestIndexLinksTheNumberedSiteCSS(t *testing.T) {
	page := fstest.MapFS{"index.html": {Data: []byte(
		`<!doctype html><link rel="stylesheet" href="/static/css/site.css" /><title>t</title>`)}}
	href := "/static/css/123/site.css"
	e := New(Options{
		BasePath: "/production", Static: page, Pages: []string{"/quality"},
		SiteCSS: func() string { return href },
	})
	for _, path := range []string{"/production", "/production/quality"} {
		body := get(t, e, path).Body.String()
		if !strings.Contains(body, `href="/static/css/123/site.css"`) || strings.Contains(body, `href="/static/css/site.css"`) {
			t.Fatalf("%s: %q", path, body)
		}
	}
	// Without a readable sheet the plain address stays.
	href = "/static/css/site.css"
	if body := get(t, e, "/production").Body.String(); !strings.Contains(body, `href="/static/css/site.css"`) {
		t.Fatalf("plain: %q", body)
	}
}
