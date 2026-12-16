//go:build consoleui

package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedBrowserWorkspace(t *testing.T) {
	c := testConsole(&fakePods{}, "https", time.Now)
	c.web = &browserGate{}
	ui, err := consoleUI()
	if err != nil {
		t.Fatal(err)
	}
	c.ui = ui
	// Exercise the actual browser routes, not just the underlying file server.
	for path, want := range map[string]string{
		"/?mode=guest":        `src="/ops/app.js"`,
		"/settings":           `id="settings-title"`,
		"/ops/style.css":      ".topbar",
		"/ops/app.js":         "/ops/private-console/v1",
		"/sign-in":            `href="/?mode=guest"`,
		"/sign-in?method=key": `src="/ops/sign-in.js"`,
		"/ops/sign-in.html":   `src="/ops/sign-in.js"`,
		"/ops/sign-in.js":     "auth/view",
	} {
		r := httptest.NewRequest("GET", c.origin.String()+path, nil)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("browser resource %s: status %d, expected %q with no-store", path, w.Code, want)
		}
	}
	for _, path := range []string{"/access-roots.pem", "/ops/access-roots.pem", "/ops/private-console/v1/session", "/private-console/v1/session"} {
		r := httptest.NewRequest("GET", c.origin.String()+path, nil)
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != 401 && w.Code != 404 {
			t.Errorf("unexpected public route %s: %d", path, w.Code)
		}
	}
}
