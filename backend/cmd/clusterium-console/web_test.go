package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrowserGateDoesNotExposeInventory(t *testing.T) {
	f := &fakePods{}
	c := testConsole(f, "https", time.Now)
	c.web = &browserGate{}
	for _, path := range []string{"/ops/private-console/v1/session", "/ops/private-console/v1/namespaces/production/pods", "/ops/private-console/v1/namespaces/production/pods/app-0/logs?container=api&uid=id-1"} {
		r := httptest.NewRequest("GET", c.origin.String()+path, nil)
		r.Header.Set("Tailscale-User-Login", c.login)
		r.Header.Set("Cf-Access-Authenticated-User-Email", c.login)
		r.Header.Set("X-Clusterium-Console", "1")
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	if f.logCalls != 0 {
		t.Fatal("Unauthorized log call reached source")
	}
	req := func(method, path, origin, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, c.origin.String()+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Clusterium-Console", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		return w
	}
	if w := req("POST", "/ops/auth/view", "https://other.example", `{"username":"viewer","password":"test password only"}`, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := req("POST", "/ops/auth/enroll", c.origin.String(), `{"username":"viewer","password":"test password only"}`, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := req("GET", "/ops/", "", "", nil); w.Code != 303 || w.Header().Get("Location") != "/sign-in" {
		t.Fatal(w.Code)
	}
	c.ui = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("public workspace shell"))
	})
	if w := req("GET", "/", "", "", nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/sign-in" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("default entry: %d, %q", w.Code, w.Header().Get("Location"))
	}
	for _, route := range []string{"/?mode=guest", "/?share=view", "/?mode=private"} {
		if w := req("GET", route, "", "", nil); w.Code != http.StatusOK || w.Body.String() != "public workspace shell" {
			t.Fatalf("explicit dashboard %s: %d", route, w.Code)
		}
	}
	if w := req("GET", "/ops/settings?share=view", "", "", nil); w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/settings?share=view" {
		t.Fatalf("legacy settings redirect: %d, %q", w.Code, w.Header().Get("Location"))
	}
	if err := c.web.view.set(t.TempDir()+"/view.json", "viewer", "test password only"); err != nil {
		t.Fatal(err)
	}
	w := req("POST", "/ops/auth/view", c.origin.String(), `{"username":"viewer","password":"test password only"}`, nil)
	if w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != viewCookie || cookies[0].Path != "/ops/" || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatal(cookies)
	}
	if w := req("GET", "/ops/private-console/v1/session", "", "", cookies[0]); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"logControls":["dock","inspector","load","quick"]`) ||
		!strings.Contains(w.Body.String(), `"viewExpiresAt"`) {
		t.Fatalf("Viewer session capability: %d %s", w.Code, w.Body.String())
	}
	if w := req("GET", "/ops/", "", "", cookies[0]); w.Code != 303 || w.Header().Get("Location") != "/?mode=private" {
		t.Fatal(w.Code)
	}
	if w := req("DELETE", "/ops/auth/view", c.origin.String(), "", cookies[0]); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w := req("GET", "/ops/private-console/v1/session", "", "", cookies[0]); w.Code != 401 {
		t.Fatal(w.Code)
	}
}

func TestBrowserAdmissionIncludesAuthentication(t *testing.T) {
	c := testConsole(&fakePods{}, "https", time.Now)
	c.web = &browserGate{}
	c.requests = make(chan struct{}, 1)
	c.requests <- struct{}{}
	for _, path := range []string{"/ops/auth/view", "/ops/auth/enroll", "/ops/private-console/v1/session"} {
		if w := call(c, "POST", path, "", c.origin.String(), "", nil); w.Code != 429 {
			t.Errorf("%s not bounded: %d", path, w.Code)
		}
	}
	<-c.requests
	if w := call(c, "GET", "/ops/private-console/v1/session", "", "", "", nil); w.Code != 401 || len(c.requests) != 0 {
		t.Errorf("admission did not recover: %d", w.Code)
	}
}
