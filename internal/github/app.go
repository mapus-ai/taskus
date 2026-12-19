// Package github talks to GitHub as the GitHub App of taskus: an app JWT
// signed with the app key buys an installation token (one hour, narrowed to
// the repositories and read permissions in the config), and the token signs
// GraphQL and REST requests.
//
// The key and the tokens stay in memory: they are never logged, and errors
// carry GitHub's message, not the request.
package github

import (
	"bytes"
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
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ParsePrivateKey reads the PEM key GitHub issues for an app (PKCS#1) or a
// PKCS#8 RSA key.
func ParsePrivateKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("app key: no PEM block")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("app key: neither PKCS#1 nor PKCS#8")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("app key: not an RSA key")
	}
	return key, nil
}

// AppJWT is the short token that authenticates the app itself. GitHub allows
// at most ten minutes; iat is set a minute back against clock skew.
func AppJWT(key *rsa.PrivateKey, appID int64, now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	head := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": strconv.FormatInt(appID, 10),
	})
	if err != nil {
		return "", err
	}
	signed := head + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signed + "." + enc.EncodeToString(sig), nil
}

// App issues and caches installation tokens.
type App struct {
	APIURL         string
	AppID          int64
	InstallationID int64
	Key            *rsa.PrivateKey
	Repositories   []string
	Permissions    map[string]string
	// HTTP sends the token request; its Transport must not be this App.
	HTTP *http.Client
	Now  func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

// refreshBefore renews the token this long before GitHub expires it.
const refreshBefore = 5 * time.Minute

// Token returns a valid installation token, asking GitHub for a new one when
// the cached one is about to expire.
func (a *App) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if a.token != "" && now.Add(refreshBefore).Before(a.expires) {
		return a.token, nil
	}
	jwt, err := AppJWT(a.Key, a.AppID, now)
	if err != nil {
		return "", fmt.Errorf("app jwt: %w", err)
	}
	body, err := json.Marshal(map[string]any{
		"repositories": a.Repositories,
		"permissions":  a.Permissions,
	})
	if err != nil {
		return "", err
	}
	url := strings.TrimSuffix(a.APIURL, "/") + "/app/installations/" +
		strconv.FormatInt(a.InstallationID, 10) + "/access_tokens"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	setHeaders(req, jwt)
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("installation token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("installation token: %w", err)
	}
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("installation token: %s: %s", resp.Status, githubMessage(data))
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Token == "" {
		return "", errors.New("installation token: unexpected answer")
	}
	a.token, a.expires = out.Token, out.ExpiresAt
	return a.token, nil
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Transport signs every request with the installation token.
type Transport struct {
	App  *App
	Base http.RoundTripper
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.App.Token(req.Context())
	if err != nil {
		return nil, err
	}
	req = req.Clone(req.Context())
	setHeaders(req, token)
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// setHeaders signs the request. A caller's Accept stays: the raw media type
// (application/vnd.github.raw) is how a file comes as itself, not as JSON.
func setHeaders(req *http.Request, token string) {
	req.Header.Set("Authorization", "Bearer "+token)
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "taskus")
	if req.Body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
}

// githubMessage extracts "message" of a GitHub error answer, bounded.
func githubMessage(data []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &e) == nil && e.Message != "" {
		return truncate(e.Message, 200)
	}
	return truncate(strings.TrimSpace(string(data)), 200)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
