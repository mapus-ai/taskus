package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestParsePrivateKey(t *testing.T) {
	key := testKey(t)
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8 := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	for name, data := range map[string][]byte{"pkcs1": pkcs1, "pkcs8": pkcs8} {
		got, err := ParsePrivateKey(data)
		if err != nil || !got.Equal(key) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParsePrivateKey([]byte("not a key")); err == nil {
		t.Error("garbage must fail")
	}
}

func TestAppJWT(t *testing.T) {
	key := testKey(t)
	now := time.Unix(1_800_000_000, 0)
	jwt, err := AppJWT(key, 6302938, now)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt has %d parts", len(parts))
	}
	claimsJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
		Iss string `json:"iss"`
	}
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Iss != "6302938" || claims.Iat != now.Unix()-60 || claims.Exp-claims.Iat > 600 {
		t.Fatalf("claims %+v", claims)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("signature: %v", err)
	}
}

// fakeGitHub issues installation tokens and answers GraphQL.
type fakeGitHub struct {
	issued  atomic.Int32
	expires time.Time
	lastReq map[string]any
	graphql func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeGitHub) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /app/installations/7/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey") {
			t.Errorf("token request without the app jwt")
		}
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &f.lastReq)
		n := f.issued.Add(1)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_" + string('a'+n), "expires_at": f.expires})
	})
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		if f.graphql != nil {
			f.graphql(w, r)
		}
	})
	return mux
}

func newTestApp(t *testing.T, srv *httptest.Server, now *time.Time) *App {
	t.Helper()
	return &App{
		APIURL: srv.URL, AppID: 1, InstallationID: 7, Key: testKey(t),
		Repositories: []string{"mapus"},
		Permissions:  map[string]string{"issues": "read"},
		HTTP:         srv.Client(),
		Now:          func() time.Time { return *now },
	}
}

func TestTokenIsCachedAndRenewed(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	fake := &fakeGitHub{expires: now.Add(time.Hour)}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	app := newTestApp(t, srv, &now)

	first, err := app.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second, _ := app.Token(context.Background()); second != first || fake.issued.Load() != 1 {
		t.Fatalf("token must be cached: %q %q, issued %d", first, second, fake.issued.Load())
	}
	if fake.lastReq["repositories"].([]any)[0] != "mapus" ||
		fake.lastReq["permissions"].(map[string]any)["issues"] != "read" {
		t.Fatalf("token must be narrowed: %v", fake.lastReq)
	}
	now = now.Add(56 * time.Minute) // within five minutes of the expiry
	fake.expires = now.Add(time.Hour)
	if third, _ := app.Token(context.Background()); third == first || fake.issued.Load() != 2 {
		t.Fatalf("token must be renewed before it expires: %q, issued %d", third, fake.issued.Load())
	}
}

func TestTokenError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"A JSON web token could not be decoded"}`))
	}))
	defer srv.Close()
	now := time.Now()
	app := newTestApp(t, srv, &now)
	_, err := app.Token(context.Background())
	if err == nil || !strings.Contains(err.Error(), "could not be decoded") {
		t.Fatalf("got %v", err)
	}
}

func TestGraphQLThroughTransport(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	fake := &fakeGitHub{expires: now.Add(time.Hour)}
	var auth string
	fake.graphql = func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Variables["org"] != "mapus-ai" {
			_, _ = w.Write([]byte(`{"errors":[{"message":"bad org"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"rateLimit":{"cost":2,"remaining":4990,"limit":5000}}}`))
	}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	app := newTestApp(t, srv, &now)
	gql := &GraphQL{URL: srv.URL + "/graphql", HTTP: &http.Client{Transport: &Transport{App: app, Base: srv.Client().Transport}}}

	var out struct {
		RateLimit RateLimit `json:"rateLimit"`
	}
	if err := gql.Do(context.Background(), "query", map[string]any{"org": "mapus-ai"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.RateLimit.Cost != 2 || out.RateLimit.Remaining != 4990 {
		t.Fatalf("got %+v", out)
	}
	if !strings.HasPrefix(auth, "Bearer ghs_") {
		t.Fatalf("graphql must carry the installation token, got %q", auth)
	}

	err := gql.Do(context.Background(), "query", map[string]any{"org": "x"}, &out)
	var gerr *Error
	if !errors.As(err, &gerr) || gerr.Messages[0] != "bad org" {
		t.Fatalf("want a GraphQL error, got %v", err)
	}
}

func TestGraphQLHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream"))
	}))
	defer srv.Close()
	gql := &GraphQL{URL: srv.URL, HTTP: srv.Client()}
	var out any
	if err := gql.Do(context.Background(), "q", nil, &out); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("got %v", err)
	}
}

func TestGraphQLAnswerTooLarge(t *testing.T) {
	const limit = 16 << 20 // the bound is 16 MB, not whatever maxAnswer says
	for _, tc := range []struct {
		size int
		ok   bool
	}{{limit, true}, {limit + 1, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			// Valid JSON padded with spaces to exactly tc.size bytes.
			head := `{"data":{}}`
			_, _ = w.Write([]byte(head + strings.Repeat(" ", tc.size-len(head))))
		}))
		gql := &GraphQL{URL: srv.URL, HTTP: srv.Client()}
		var out any
		err := gql.Do(context.Background(), "q", nil, &out)
		srv.Close()
		if (err == nil) != tc.ok {
			t.Fatalf("answer of %d bytes: err %v", tc.size, err)
		}
	}
}

// The transport keeps the caller's Accept (a file as raw) and sets JSON
// only when the caller has none. t on 19.12.2026 read every report as JSON
// because the transport overwrote it.
func TestTransportKeepsAccept(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	fake := &fakeGitHub{expires: now.Add(time.Hour)}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	var got []string
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Accept"))
	}))
	defer echo.Close()
	client := &http.Client{Transport: &Transport{App: newTestApp(t, srv, &now), Base: echo.Client().Transport}}
	for _, accept := range []string{"application/vnd.github.raw", ""} {
		req, _ := http.NewRequest(http.MethodGet, echo.URL+"/repos/a/b/git/blobs/x", nil)
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if len(got) != 2 || got[0] != "application/vnd.github.raw" || got[1] != "application/vnd.github+json" {
		t.Fatalf("Accept sent: %q", got)
	}
}

// A deleted node is null with NOT_FOUND: DoTolerant reads the rest of the
// answer, Do and other error types still fail.
func TestGraphQLTolerated(t *testing.T) {
	answer := `{"data":{"nodes":[{"id":"A"},null]},"errors":[{"type":"NOT_FOUND","message":"Could not resolve"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("other") != "" {
			_, _ = w.Write([]byte(`{"data":{"nodes":[null]},"errors":[{"type":"NOT_FOUND"},{"type":"FORBIDDEN","message":"no"}]}`))
			return
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	gql := &GraphQL{URL: srv.URL, HTTP: srv.Client()}
	var out struct {
		Nodes []*struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	if err := gql.DoTolerant(context.Background(), "q", nil, &out, "NOT_FOUND"); err != nil || len(out.Nodes) != 2 || out.Nodes[0].ID != "A" || out.Nodes[1] != nil {
		t.Fatalf("tolerated: %v %+v", err, out)
	}
	if err := gql.Do(context.Background(), "q", nil, &out); err == nil {
		t.Fatal("Do must fail on any error")
	}
	other := &GraphQL{URL: srv.URL + "?other=1", HTTP: srv.Client()}
	if err := other.DoTolerant(context.Background(), "q", nil, &out, "NOT_FOUND"); err == nil {
		t.Fatal("a FORBIDDEN error must fail")
	}
}
