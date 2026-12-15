package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testIssuer      = "https://example.cloudflareaccess.com"
	testAccessLogin = "owner@example.org"
	testAUD         = "1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"
)

func TestNoAccessFallbackToForwardedLogin(t *testing.T) {
	c := testConsole(&fakePods{}, "https", time.Now)
	for _, name := range []string{"Cf-Ray", "Cf-Connecting-IP", "Cf-Access-Jwt-Assertion"} {
		r := httptest.NewRequest("GET", c.origin.String()+"/private-console/v1/session", nil)
		r.Header.Set("Tailscale-User-Login", c.login)
		r.Header.Set(name, "forwarded")
		if c.authorized(r) {
			t.Error("forwarded login accepted in Tailscale mode")
		}
	}
}

func TestAccessConfig(t *testing.T) {
	origin, _ := url.Parse("https://console.example.org")
	for _, mode := range []string{"", "tailscale"} {
		if a, err := newAccess(mode, origin, "owner", "", "", time.Now); err != nil || a != nil {
			t.Fatal("Tailscale default unavailable")
		}
	}
	for _, tc := range []struct{ mode, issuer, aud, login string }{
		{"", testIssuer, testAUD, testAccessLogin},
		{"tailscale", testIssuer, "", testAccessLogin},
		{"alternate", testIssuer, testAUD, testAccessLogin},
		{"cloudflare", testIssuer, "", testAccessLogin},
		{"cloudflare", testIssuer, strings.Repeat("z", 64), testAccessLogin},
		{"cloudflare", testIssuer, testAUD, "not_an_email"},
		{"cloudflare", "http://example.cloudflareaccess.com", testAUD, testAccessLogin},
		{"cloudflare", "https://example@wrong.cloudflareaccess.com", testAUD, testAccessLogin},
		{"cloudflare", "https://one.two.cloudflareaccess.com", testAUD, testAccessLogin},
		{"cloudflare", testIssuer + ".evil.org", testAUD, testAccessLogin},
		{"cloudflare", testIssuer + ":443", testAUD, testAccessLogin},
		{"cloudflare", testIssuer + "/elsewhere", testAUD, testAccessLogin},
		{"cloudflare", testIssuer + "?url=other", testAUD, testAccessLogin},
	} {
		if _, err := newAccess(tc.mode, origin, tc.login, tc.issuer, tc.aud, time.Now); err == nil {
			t.Errorf("accepted invalid config %+v", tc)
		}
	}
	origin.Scheme = "http"
	if _, err := newAccess("cloudflare", origin, testAccessLogin, testIssuer, testAUD, time.Now); err == nil {
		t.Fatal("HTTP origin accepted")
	}
}

type accessTransport func(*http.Request) (*http.Response, error)

func (f accessTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testAccess(t *testing.T, now *time.Time, fetch func() (int, string)) *console {
	t.Helper()
	clock := func() time.Time { return *now }
	c := testConsole(&fakePods{}, "https", clock)
	c.origin, _ = url.Parse("https://console.example.org")
	c.login = testAccessLogin
	v, err := newAccess("cloudflare", c.origin, c.login, testIssuer, testAUD, clock)
	if err != nil {
		t.Fatal(err)
	}
	if v.client.Timeout <= 0 || v.client.Timeout > 3*time.Second {
		t.Fatal("missing JWKS timeout")
	}
	v.client.Transport = accessTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.String() != testIssuer+"/cdn-cgi/access/certs" || len(r.Header) > 0 {
			t.Error("unexpected JWKS request")
		}
		status, body := fetch()
		return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://other.example.org/"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	c.access = v
	c.ui = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "private UI") })
	return c
}

func testAccessKey(t *testing.T, kid string) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{"kid": kid, "alg": "RS256", "kty": "RSA", "use": "sig", "e": "AQAB", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes())}
	doc, err := json.Marshal(map[string]any{"keys": []any{m}})
	if err != nil {
		t.Fatal(err)
	}
	return key, string(doc)
}

func testToken(t *testing.T, now time.Time, key *rsa.PrivateKey, kid string, overrides jwt.MapClaims) string {
	t.Helper()
	claims := jwt.MapClaims{"aud": []string{testAUD}, "iss": testIssuer, "email": testAccessLogin, "sub": "owner-id", "type": "app", "iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	for k, v := range overrides {
		claims[k] = v
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	s, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func accessCall(c *console, method, path, body string, headers []string, cookie *http.Cookie, nav bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, c.origin.String()+path, strings.NewReader(body))
	r.Header.Set("Tailscale-User-Login", c.login)
	r.Header.Set("Cf-Access-Authenticated-User-Email", c.login)
	r.Header.Set("X-Clusterium-Console", "1")
	r.Header.Set("Origin", c.origin.String())
	r.Header.Set("Content-Type", "application/json")
	if nav {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Dest", "document")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for _, head := range headers {
		r.Header.Add("Cf-Access-Jwt-Assertion", head)
	}
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	return w
}

func TestAccessBoundary(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	key, doc := testAccessKey(t, "current")
	other, _ := testAccessKey(t, "other")
	calls := 0
	c := testAccess(t, &now, func() (int, string) { calls++; return 200, doc })
	session := "/private-console/v1/session"
	control := "/private-console/v1/control"
	pods := "/private-console/v1/namespaces/production/pods"
	logs := pods + "/app-0/logs?container=api&uid=id-1"
	token := testToken(t, now, key, "current", nil)
	for _, path := range []string{"/", "/app.js", "/style.css", session, control, pods, logs} {
		if w := accessCall(c, "GET", path, "", nil, nil, false); w.Code != 403 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("unguarded %s: %d", path, w.Code)
		}
	}
	wrongAlg := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": testIssuer, "type": "app", "aud": testAUD, "email": testAccessLogin, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "sub": "owner-id"})
	wrongAlg.Header["kid"] = "current"
	hs, err := wrongAlg.SignedString([]byte("synthetic-token-test"))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range [][]string{{hs}, {""}, {token, token}, {strings.Repeat("x", accessMaxJWT+1)}, {"not-a-token"}} {
		if w := accessCall(c, "GET", session, "", h, nil, false); w.Code != 403 {
			t.Fatal("invalid assertion accepted")
		}
	}
	if calls != 0 {
		t.Fatal("unnecessary JWKS request")
	}
	for _, claims := range []jwt.MapClaims{
		{"aud": "wrong"}, {"aud": []string{testAUD, "extra"}}, {"iss": testIssuer + ".other"},
		{"email": "another@example.org"}, {"email": nil}, {"sub": nil}, {"type": "org"},
		{"exp": now.Unix()}, {"exp": nil}, {"nbf": now.Add(time.Minute).Unix()}, {"iat": nil}, {"iat": now.Add(time.Minute).Unix()},
	} {
		s := testToken(t, now, key, "current", claims)
		if w := accessCall(c, "GET", session, "", []string{s}, nil, false); w.Code != 403 {
			t.Errorf("accepted claims %v", claims)
		}
	}
	if w := accessCall(c, "GET", session, "", []string{testToken(t, now, other, "current", nil)}, nil, false); w.Code != 403 {
		t.Fatal("bad signature accepted")
	}
	auth := []string{token}
	for _, path := range []string{"/", "/app.js", "/style.css", "/ops/app.js", "/access-roots.pem"} {
		if w := accessCall(c, "GET", path, "", auth, nil, false); w.Code != 404 {
			t.Errorf("Access transport served non-API %s: %d", path, w.Code)
		}
	}
	for _, path := range []string{session, pods, logs} {
		if w := accessCall(c, "GET", path, "", auth, nil, false); w.Code != 200 {
			t.Errorf("failed authorized %s: %d", path, w.Code)
		}
	}
	if w := accessCall(c, "GET", logs, "", auth, nil, true); w.Code != 403 {
		t.Fatal("cross-site API accepted")
	}
	if w := accessCall(c, "GET", "/", "", nil, nil, true); w.Code != 403 {
		t.Fatal("cross-site navigation bypassed authentication")
	}
	if err := c.step.set(filepath.Join(t.TempDir(), "credentials.json"), "test-ops", "test-only-strong-password"); err != nil {
		t.Fatal(err)
	}
	w := accessCall(c, "GET", session, "", auth, nil, false)
	if !strings.Contains(w.Body.String(), `"controlAvailable":true`) || strings.Contains(w.Body.String(), "controlExpiresAt") {
		t.Fatal("Access alone activated Control")
	}
	body := `{"username":"test-ops","password":"test-only-strong-password"}`
	if w := accessCall(c, "POST", control, body, nil, nil, false); w.Code != 403 {
		t.Fatal("password without Access accepted")
	}
	w = accessCall(c, "POST", control, body, auth, nil, false)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 || !strings.Contains(w.Body.String(), `"actions":[]`) {
		t.Fatal("step-up failed", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if w := accessCall(c, "GET", logs, "", nil, cookie, false); w.Code != 403 {
		t.Fatal("control cookie bypassed Access")
	}
	if w := accessCall(c, "DELETE", pods, "", auth, cookie, false); w.Code != 405 {
		t.Fatal("write action accepted")
	}
	if calls != 1 {
		t.Fatal("JWKS not cached", calls)
	}
}

func TestAccessCacheAndRotation(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	current, body := testAccessKey(t, "current")
	next, nextBody := testAccessKey(t, "next")
	status := http.StatusOK
	var calls atomic.Int32
	v := testAccess(t, &now, func() (int, string) { calls.Add(1); return status, body }).access
	one, two := testToken(t, now, current, "current", nil), testToken(t, now, next, "next", nil)
	ctx := t.Context()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if !v.verify(ctx, one, testAccessLogin) {
				t.Error("valid signature rejected")
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 || v.verify(ctx, two, testAccessLogin) || calls.Load() != 1 {
		t.Fatal("coalescing or refresh limit failed")
	}
	now = now.Add(accessRefreshDelay)
	body = nextBody
	if !v.verify(ctx, two, testAccessLogin) || calls.Load() != 2 || v.verify(ctx, one, testAccessLogin) {
		t.Fatal("rotation did not replace key set")
	}
	now = now.Add(accessCacheTTL)
	status = 503
	if v.verify(ctx, two, testAccessLogin) || v.verify(ctx, two, testAccessLogin) || calls.Load() != 3 {
		t.Fatal("stale key reuse or fetch storm")
	}
	now = now.Add(accessRefreshDelay)
	status = 200
	if !v.verify(ctx, two, testAccessLogin) || calls.Load() != 4 {
		t.Fatal("no recovery after cooldown")
	}
}

func TestAccessRejectInvalidJWKS(t *testing.T) {
	now := time.Now()
	_, doc := testAccessKey(t, "current")
	for _, tc := range []struct {
		status int
		body   string
	}{
		{302, doc}, {200, doc + strings.Repeat(" ", accessMaxJWKS)}, {200, "{}"}, {200, "{"},
		{200, strings.Replace(doc, "RS256", "RS512", 1)}, {200, strings.Replace(doc, "AQAB", "Aw", 1)},
		{200, strings.Replace(doc, "sig", "enc", 1)}, {200, strings.Replace(doc, "RSA", "EC", 1)},
		{200, `{"keys":[{"kid":"current","alg":"RS256","use":"sig","kty":"RSA","e":"AQAB","n":"DQ"}]}`},
		{200, `{"keys":[` + strings.Repeat("{},", accessMaxKeys) + `{}]}`},
	} {
		calls := 0
		v := testAccess(t, &now, func() (int, string) { calls++; return tc.status, tc.body }).access
		if _, err := v.fetchKeys(t.Context()); err == nil || calls != 1 {
			t.Fatal("unsafe JWKS accepted or redirect followed", tc.status, calls)
		}
	}
}
