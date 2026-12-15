package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func adminSample(t *testing.T) (secret, digest string) {
	t.Helper()
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	secret = hex.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(secret))
	return secret, hex.EncodeToString(hash[:])
}

func TestAdminKeyLifecycleAndRoleIsolation(t *testing.T) {
	now := time.Now()
	c := testConsole(&fakePods{}, "https", func() time.Time { return now })
	c.web = &browserGate{}
	k, d := adminSample(t)
	other, otherDigest := adminSample(t)
	verifier := filepath.Join(t.TempDir(), "key.sha256")
	request := func(key string) *httptest.ResponseRecorder {
		return call(c, "POST", "/ops/auth/key", "", c.origin.String(), `{"key":"`+key+`"}`, nil)
	}
	session := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		return call(c, "GET", "/ops/private-console/v1/session", "", "", "", cookie)
	}
	unix := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "http://localhost/admin-key", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		c.web.admin.localHandler(verifier)(w, r)
		if strings.Contains(w.Body.String(), k) || strings.Contains(w.Body.String(), d) {
			t.Fatal("admin socket exposed key material")
		}
		return w
	}
	if w := request(k); w.Code != 503 {
		t.Fatal("must not accept unprovisioned login", w.Code)
	}
	if w := unix("PUT", `{"digest":"`+d+`","version":""}`); w.Code != 204 {
		t.Fatal(w.Code)
	}
	data, err := os.ReadFile(verifier)
	if err != nil || string(data) != d {
		t.Fatal("only the verifier must be persisted")
	}
	st, err := os.Stat(verifier)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("incorrect verifier permissions")
	}
	if w := unix("PUT", `{"digest":"`+otherDigest+`","version":""}`); w.Code != 409 {
		t.Fatal("reinitialization changed verifier")
	}
	if w := request(d); w.Code != 401 {
		t.Fatal("verifier used as login credential")
	}
	signIn := func(key string) *http.Cookie {
		w := request(key)
		if w.Code != 204 || w.Body.Len() != 0 {
			t.Fatal("key sign-in", w.Code)
		}
		cs := w.Result().Cookies()
		if len(cs) != 1 || cs[0].Name != adminCookie || cs[0].Path != "/ops/" || !cs[0].Secure || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode || cs[0].MaxAge != 600 || cs[0].Value == k || cs[0].Value == d {
			t.Fatal("invalid cookie")
		}
		return cs[0]
	}
	first := signIn(k)
	good := session(first)
	if good.Code != 200 || !strings.Contains(good.Body.String(), `"admin":true`) || !strings.Contains(good.Body.String(), `"login":"admin"`) || strings.Contains(good.Body.String(), k) || strings.Contains(good.Body.String(), first.Value) {
		t.Fatal("admin capability response invalid")
	}
	if w := call(c, "GET", "/ops/private-console/v1/namespaces/production/pods", "", "", "", first); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := call(c, "GET", "/ops/private-console/v1/namespaces/other/pods", "", "", "", first); w.Code != 403 {
		t.Fatal("cross-namespace disclosure", w.Code)
	}
	if w := call(c, "GET", "/ops/admin-key", "", "", "", first); w.Code != 404 {
		t.Fatal("admin socket route visible on HTTP", w.Code)
	}
	second := signIn(k)
	if session(first).Code != 401 {
		t.Fatal("new login did not invalidate old cookie")
	}
	if w := call(c, "DELETE", "/ops/auth/key", "", c.origin.String(), "", second); w.Code != 204 || session(second).Code != 401 {
		t.Fatal("logout")
	}
	third := signIn(k)
	now = now.Add(controlTTL)
	if session(third).Code != 401 {
		t.Fatal("expiry did not revoke access")
	}
	fourth := signIn(k)
	var result struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(unix("GET", "").Body.Bytes(), &result); err != nil || result.Version == "" {
		t.Fatal("CAS version unavailable")
	}
	if w := unix("PUT", `{"version":"`+result.Version+`","digest":"`+otherDigest+`"}`); w.Code != 204 {
		t.Fatal("rotate", w.Code)
	}
	if session(fourth).Code != 401 || request(k).Code != 401 {
		t.Fatal("old admin credentials accepted")
	}
	if w := unix("PUT", `{"version":"`+result.Version+`","digest":"`+d+`"}`); w.Code != 409 {
		t.Fatal("stale update accepted")
	}
	current := signIn(other)
	if w := call(c, "DELETE", "/ops/auth/view", "", c.origin.String(), "", current); w.Code != 204 || session(current).Code != 401 {
		t.Fatal("viewer logout did not revoke admin session")
	}
	current = signIn(other)
	c.web = &browserGate{}
	if err := c.web.admin.load(verifier); err != nil {
		t.Fatal(err)
	}
	if session(current).Code != 401 || request(other).Code != 204 {
		t.Fatal("restart session semantics")
	}
}

func TestAdminKeyLimitsAndOrigins(t *testing.T) {
	now := time.Now()
	c := testConsole(&fakePods{}, "https", func() time.Time { return now })
	c.web = &browserGate{}
	k, d := adminSample(t)
	if c.web.admin.install(filepath.Join(t.TempDir(), "digest"), "", d) != 204 {
		t.Fatal("setup")
	}
	for _, tc := range []struct {
		change func(*http.Request)
		code   int
	}{
		{func(r *http.Request) { r.Header.Del("Origin") }, 403},
		{func(r *http.Request) { r.Header.Set("Origin", "https://sibling.example") }, 403},
		{func(r *http.Request) { r.Header.Add("Origin", "https://sibling.example") }, 403},
		{func(r *http.Request) { r.Header.Del("X-Clusterium-Console") }, 403},
		{func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, 403},
		{func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{func(r *http.Request) { r.Method = "GET" }, 405},
		{func(r *http.Request) { r.URL.RawQuery = "test=1" }, 403},
	} {
		r := httptest.NewRequest("POST", c.origin.String()+"/ops/auth/key", strings.NewReader(`{"key":"`+k+`"}`))
		r.Header.Set("Origin", c.origin.String())
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Clusterium-Console", "1")
		tc.change(r)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != tc.code || len(w.Result().Cookies()) > 0 {
			t.Fatalf("incorrect gate, got %d want %d", w.Code, tc.code)
		}
	}
	req := func(body string) int { return call(c, "POST", "/ops/auth/key", "", c.origin.String(), body, nil).Code }
	for _, body := range []string{`{"other":"value"}`, `{"key":"x"} {}`, strings.Repeat(" ", 512) + `{"key":"x"}`} {
		if req(body) != 400 {
			t.Fatal("malformed body accepted")
		}
	}
	for i := 0; i < 5; i++ {
		if req(`{"key":"invalid"}`) != 401 {
			t.Fatal(i)
		}
	}
	valid := `{"key":"` + k + `"}`
	if req(valid) != 429 {
		t.Fatal("throttling not applied")
	}
	now = now.Add(loginWindow)
	if req(valid) != 204 {
		t.Fatal("throttling did not expire")
	}
	c.origin.Scheme = "http"
	if req(valid) != 403 {
		t.Fatal("http accepted")
	}
}

func TestAdminKeyConcurrentRotation(t *testing.T) {
	g := &adminGate{}
	now := time.Now()
	old, oldDigest := adminSample(t)
	_, next := adminSample(t)
	p := filepath.Join(t.TempDir(), "digest")
	if g.install(p, "", oldDigest) != 204 {
		t.Fatal("fixture")
	}
	version := g.versionLocked()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); g.exchange(now, old) }()
	}
	if g.install(p, version, next) != 204 {
		t.Error("rotate")
	}
	wg.Wait()
	if !g.until.IsZero() {
		t.Fatal("old session survived concurrent rotation")
	}
	if err := os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	if err := new(adminGate).load(p); err == nil {
		t.Fatal("unsafe file accepted")
	}
}

func TestAdminRevocationBoundaries(t *testing.T) {
	for _, action := range []string{"logout", "rotate", "replace", "expire"} {
		t.Run(action, func(t *testing.T) {
			now := time.Now()
			c := testConsole(&fakePods{}, "https", func() time.Time { return now })
			c.web = &browserGate{}
			g := &c.web.admin
			path := filepath.Join(t.TempDir(), "key")
			key, digest := adminSample(t)
			if g.install(path, "", digest) != 204 {
				t.Fatal("setup")
			}
			token, _, code := g.exchange(now, key)
			if code != 204 {
				t.Fatal(code)
			}
			r := httptest.NewRequest("POST", c.origin.String()+"/ops/action", nil)
			r.Header.Set("Origin", c.origin.String())
			r.Header.Set("X-Clusterium-Console", "1")
			r.AddCookie(&http.Cookie{Name: adminCookie, Value: token})
			bound, release, ok := g.bind(r, now)
			if !ok {
				t.Fatal("session binding")
			}
			defer release()
			if _, hasDeadline := bound.Context().Deadline(); !hasDeadline {
				t.Fatal("missing deadline")
			}
			if ok, err := c.withAdmin(bound, func() error { return nil }); !ok || err != nil {
				t.Fatal("expected admission")
			}
			switch action {
			case "logout":
				g.active(r, now, true)
			case "rotate":
				_, newDigest := adminSample(t)
				if g.install(path, g.versionLocked(), newDigest) != 204 {
					t.Fatal("rotate")
				}
			case "replace":
				if _, _, status := g.exchange(now, key); status != 204 {
					t.Fatal(status)
				}
			case "expire":
				now = now.Add(controlTTL)
			}
			if action != "expire" {
				select {
				case <-bound.Context().Done():
				case <-time.After(time.Second):
					t.Fatal("stale request retained")
				}
			}
			for _, req := range []*http.Request{bound, r} {
				if admitted, _ := c.withAdmin(req, func() error { t.Fatal("stale session mutated"); return nil }); admitted {
					t.Fatal("stale session admitted")
				}
			}
		})
	}
}

func TestAdminRotationWaitsForAlreadyAdmittedChanges(t *testing.T) {
	c := testConsole(&fakePods{}, "https", time.Now)
	c.web = &browserGate{}
	g := &c.web.admin
	path := filepath.Join(t.TempDir(), "key")
	key, digest := adminSample(t)
	_, next := adminSample(t)
	if g.install(path, "", digest) != 204 {
		t.Fatal("setup")
	}
	version := g.versionLocked()
	token, _, status := g.exchange(time.Now(), key)
	if status != 204 {
		t.Fatal(status)
	}
	r := httptest.NewRequest("POST", c.origin.String()+"/ops/action", nil)
	r.AddCookie(&http.Cookie{Name: adminCookie, Value: token})
	r.Header.Set("Origin", c.origin.String())
	r.Header.Set("X-Clusterium-Console", "1")
	rotate := make(chan int, 1)
	started := make(chan struct{})
	if ok, err := c.withAdmin(r, func() error {
		go func() { close(started); rotate <- g.install(path, version, next) }()
		<-started
		// Reading a live session cannot deadlock behind a queued writer.
		if !c.hasAdmin(r) || g.admission.TryLock() {
			t.Fatal("write admitted concurrently")
		}
		return nil
	}); !ok || err != nil {
		t.Fatal("operation failed")
	}
	if code := <-rotate; code != 204 || c.hasAdmin(r) {
		t.Fatal("rotation failed to revoke")
	}
}
