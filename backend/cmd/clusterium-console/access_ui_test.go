//go:build consoleui

package main

import (
	"net/http"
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
		"/?mode=guest":                  `src="/ops/app.js"`,
		"/settings":                     `id="settings-title"`,
		"/settings/access?mode=private": `id="settings-access-page"`,
		"/ops/style.css":                ".topbar",
		"/ops/app.js":                   "/ops/private-console/v1",
		"/sign-in":                      `href="/?mode=guest"`,
		"/sign-in?method=key":           `src="/ops/sign-in.js"`,
		"/ops/sign-in.html":             `src="/ops/sign-in.js"`,
		"/ops/sign-in.js":               "auth/view",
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

func TestEmbeddedSettingsRoutesDoNotBypassBrowserGate(t *testing.T) {
	c := testConsole(&fakePods{}, "https", time.Now)
	c.web = &browserGate{}
	ui, err := consoleUI()
	if err != nil {
		t.Fatal(err)
	}
	c.ui = ui

	for _, tc := range []struct {
		method   string
		path     string
		status   int
		location string
	}{
		{http.MethodGet, "/", http.StatusSeeOther, "/sign-in"},
		{http.MethodGet, "/ops/settings?mode=private", http.StatusTemporaryRedirect, "/settings?mode=private"},
		{http.MethodGet, "/settings/access/", http.StatusNotFound, ""},
		{http.MethodGet, "/settings/access/not-a-page", http.StatusNotFound, ""},
		{http.MethodPost, "/settings/access", http.StatusNotFound, ""},
		{http.MethodGet, "/ops/private-console/v1/session", http.StatusUnauthorized, ""},
		{http.MethodGet, "/ops/private-console/v1/users", http.StatusUnauthorized, ""},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, c.origin.String()+tc.path, nil)
			w := httptest.NewRecorder()
			c.ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Location") != tc.location {
				t.Errorf("status=%d Location=%q; want %d %q", w.Code, w.Header().Get("Location"), tc.status, tc.location)
			}
		})
	}
}
