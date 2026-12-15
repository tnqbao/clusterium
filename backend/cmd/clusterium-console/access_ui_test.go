//go:build consoleui

package main

import (
	"strings"
	"testing"
	"time"
)

func TestEmbeddedAccessUI(t *testing.T) {
	now := time.Now()
	key, body := testAccessKey(t, "current")
	c := testAccess(t, &now, func() (int, string) { return 200, body })
	ui, err := consoleUI()
	if err != nil {
		t.Fatal(err)
	}
	c.ui = ui
	headers := []string{testToken(t, now, key, "current", nil)}
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		if w := accessCall(c, "GET", path, "", nil, nil, false); w.Code != 403 {
			t.Errorf("unguarded resource %s", path)
		}
		w := accessCall(c, "GET", path, "", headers, nil, path == "/")
		if w.Code != 200 || w.Body.Len() == 0 || (path == "/" && !strings.Contains(w.Body.String(), `id="query-form"`)) {
			t.Errorf("missing resource %s: status %d", path, w.Code)
		}
	}
	if w := accessCall(c, "GET", "/access-roots.pem", "", headers, nil, false); w.Code != 404 {
		t.Fatal("unexpected static route")
	}
}
