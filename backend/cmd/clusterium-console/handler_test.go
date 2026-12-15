package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type fakePods struct {
	changed  bool
	logCalls int
	options  core.PodLogOptions
}

func (f *fakePods) get(context.Context, string, string) (*core.Pod, error) {
	p := &core.Pod{ObjectMeta: meta.ObjectMeta{Name: "app-0", Namespace: "production", UID: "id-1"}, Spec: core.PodSpec{Containers: []core.Container{{Name: "api"}}}}
	if f.changed && f.logCalls > 0 {
		p.UID = "id-2"
	}
	return p, nil
}

func (f *fakePods) list(ctx context.Context, ns string) (*core.PodList, error) {
	p, _ := f.get(ctx, ns, "app-0")
	return &core.PodList{Items: []core.Pod{*p}}, nil
}
func (f *fakePods) logs(_ context.Context, _, _ string, o core.PodLogOptions) (io.ReadCloser, error) {
	f.logCalls++
	f.options = o
	return io.NopCloser(strings.NewReader(strings.Repeat("x", maxLogs+200))), nil
}

func testConsole(f *fakePods, scheme string, now func() time.Time) *console {
	o, _ := url.Parse(scheme + "://test.tailnet.ts.net:8443")
	return &console{origin: o, login: "allowed", namespaces: []string{"production"}, src: f, ui: http.NotFoundHandler(), now: now}
}

func call(c *console, method, path, login, origin, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, c.origin.String()+path, strings.NewReader(body))
	r.Header.Set("Tailscale-User-Login", login)
	r.Header.Set("X-Clusterium-Console", "1")
	r.Header.Set("Content-Type", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	return w
}

func TestPrivateBoundaries(t *testing.T) {
	f := &fakePods{}
	c := testConsole(f, "https", time.Now)
	c.ui = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("socket routed to browser UI") })
	for _, path := range []string{"/", "/index.html", "/app.js", "/ops/app.js", "/access-roots.pem"} {
		if w := call(c, "GET", path, "allowed", "", "", nil); w.Code != 404 {
			t.Errorf("Tailscale transport served non-API %s: %d", path, w.Code)
		}
	}
	target := "/private-console/v1/namespaces/production/pods/app-0/logs?container=api&uid=id-1&previous=true"
	for _, tc := range []struct {
		method, path, login, origin string
		want                        int
	}{
		{"GET", target, "", "", 403},
		{"GET", target, "someone-else", "", 403},
		{"GET", target, "allowed", "https://other.example", 403},
		{"GET", strings.Replace(target, "production", "kube-system", 1), "allowed", "", 403},
		{"POST", target, "allowed", "", 405},
		{"GET", strings.Replace(target, "uid=id-1", "uid=id-2", 1), "allowed", "", 409},
		{"GET", strings.Replace(target, "container=api", "container=missing", 1), "allowed", "", 404},
		{"GET", target + "&follow=true", "allowed", "", 400},
	} {
		if w := call(c, tc.method, tc.path, tc.login, tc.origin, "", nil); w.Code != tc.want {
			t.Fatalf("%+v returned %d", tc, w.Code)
		}
	}
	if f.logCalls != 0 {
		t.Fatal("denied queries reached logs")
	}
	w := call(c, "GET", target, "allowed", "", "", nil)
	if w.Code != 200 || w.Body.Len() != maxLogs || w.Header().Get("X-Clusterium-Truncated") != "true" {
		t.Fatal("bounded log failed", w.Code, w.Body.Len())
	}
	if !f.options.Previous || f.options.Follow || *f.options.TailLines != maxLines {
		t.Fatal(f.options)
	}
	f.logCalls = 0
	f.changed = true
	w = call(c, "GET", target, "allowed", "", "", nil)
	if w.Code != 409 || strings.Contains(w.Body.String(), strings.Repeat("x", 10)) {
		t.Fatal("stale Pod logs were returned")
	}
}

func TestPasswordUnlockCannotWrite(t *testing.T) {
	now := time.Now()
	c := testConsole(&fakePods{}, "https", func() time.Time { return now })
	path := "/private-console/v1/control"
	session := "/private-console/v1/session"
	data := filepath.Join(t.TempDir(), "credentials.json")
	body := `{"username":"test-ops","password":"test-only-strong-password"}`
	if err := c.step.set(data, "test-ops", "test-only-strong-password"); err != nil {
		t.Fatal(err)
	}
	if w := call(c, "POST", path, "allowed", "", body, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := call(c, "POST", path, "allowed", c.origin.String(), body, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"actions":[]`) {
		t.Fatal(w.Code, w.Body.String())
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || !cs[0].HttpOnly || !cs[0].Secure || cs[0].SameSite != http.SameSiteStrictMode {
		t.Fatal(cs)
	}
	if w := call(c, "DELETE", "/private-console/v1/namespaces/production/pods", "allowed", c.origin.String(), "", cs[0]); w.Code != 405 {
		t.Fatal(w.Code)
	}
	if w := call(c, "GET", session, "allowed", "", "", cs[0]); !strings.Contains(w.Body.String(), "controlExpiresAt") {
		t.Fatal("missing unlock")
	}
	if w := call(c, "DELETE", path, "allowed", c.origin.String(), "", cs[0]); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w := call(c, "GET", session, "allowed", "", "", cs[0]); strings.Contains(w.Body.String(), "controlExpiresAt") {
		t.Fatal("did not relock")
	}
	c = testConsole(&fakePods{}, "http", func() time.Time { return now })
	if w := call(c, "POST", path, "allowed", c.origin.String(), body, nil); w.Code != 403 {
		t.Fatal("HTTP unlock accepted")
	}
}

func TestCredentialPersistenceAttemptLimitExpiryAndRotation(t *testing.T) {
	now := time.Now()
	s := &stepUp{}
	data := filepath.Join(t.TempDir(), "credentials.json")
	if err := s.set(data, "ops", "test-only-strong-password"); err != nil {
		t.Fatal(err)
	}
	loaded := &stepUp{}
	if err := loaded.load(data); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, _, result := loaded.exchange(now, "ops", "test-only-wrong-password"); result != 401 {
			t.Fatal(result)
		}
	}
	if _, _, result := loaded.exchange(now, "ops", "test-only-strong-password"); result != 429 {
		t.Fatal(result)
	}
	token, expiry, result := loaded.exchange(now.Add(loginWindow), "ops", "test-only-strong-password")
	if result != 200 || !loaded.active(expiry, token, false).IsZero() {
		t.Fatal("session did not expire")
	}
	if err := loaded.set(data, "ops", "test-only-new-password"); err != nil {
		t.Fatal(err)
	}
	if !loaded.active(now.Add(loginWindow), token, false).IsZero() {
		t.Fatal("rotation did not invalidate session")
	}
	if _, _, res := loaded.exchange(now.Add(loginWindow), "ops", "test-only-strong-password"); res != 401 {
		t.Fatal("old password accepted")
	}
}
