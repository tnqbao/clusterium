package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	webPrefix        = "/ops"
	settingsPagePath = "/settings"
	viewCookie       = "__Secure-clusterium-view"
	webControlCookie = "__Secure-clusterium-control"
	viewHashPath     = "/console/view-credentials.json"
)

type browserGate struct {
	admin    adminGate
	view     stepUp
	mu       sync.Mutex
	digest   [32]byte
	expires  time.Time
	attempts int
}

func (g *browserGate) authorized(r *http.Request, now time.Time) bool {
	if !g.admin.active(r, now, false).IsZero() || g.admin.accessSession(r, now) != nil || g.admin.namedSession(r, now) != nil {
		return true
	}
	v, err := r.Cookie(viewCookie)
	return err == nil && !g.view.active(now, v.Value, false).IsZero()
}

func (g *browserGate) issue(now time.Time) (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(secret[:])
	g.mu.Lock()
	defer g.mu.Unlock()
	g.digest = sha256.Sum256([]byte(token))
	g.expires = now.Add(15 * time.Minute)
	g.attempts = 0
	return token, nil
}

func (g *browserGate) enroll(token string, input loginInput, now time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.attempts >= 5 {
		return 429
	}
	if !now.Before(g.expires) {
		return 403
	}
	sum := sha256.Sum256([]byte(token))
	if len(token) != 64 || subtle.ConstantTimeCompare(sum[:], g.digest[:]) != 1 {
		g.attempts++
		return 403
	}
	if input.Username != "viewer" || len(input.Password) < 15 || len(input.Password) > 128 {
		return 400
	}
	if err := g.view.set(viewHashPath, input.Username, input.Password); err != nil {
		return 503
	}
	g.digest, g.expires = [32]byte{}, time.Time{}
	return 204
}

// serveBrowserPage routes exact public shell URLs. All data and control
// requests continue through the credential checks in browserHandler.
func (c *console) serveBrowserPage(w http.ResponseWriter, r *http.Request) bool {
	var file string
	switch r.URL.Path {
	case webPrefix + settingsPagePath:
		target := settingsPagePath
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
		return true
	case "/":
		query := r.URL.Query()
		mode := query.Get("mode")
		// Session cookies are scoped to /ops/. Sign-in can resume an existing session.
		if mode != "guest" && mode != "private" && query.Get("share") != "view" {
			http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
			return true
		}
		file = "/"
	case settingsPagePath, settingsPagePath + "/access":
		file = "/"
	case "/sign-in":
		file = "/sign-in.html"
	default:
		return false
	}

	shell := r.Clone(r.Context())
	shell.URL.Path, shell.URL.RawPath = file, ""
	c.ui.ServeHTTP(w, shell)
	return true
}

func (c *console) browserHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && c.serveBrowserPage(w, r) {
		return
	}
	if r.URL.Path == webPrefix && r.Method == http.MethodGet {
		http.Redirect(w, r, webPrefix+"/", http.StatusPermanentRedirect)
		return
	}
	if r.URL.Path == webPrefix+"/" && r.Method == http.MethodGet {
		if !c.web.authorized(r, c.now()) {
			http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/?mode=private", http.StatusSeeOther)
		return
	}
	if !strings.HasPrefix(r.URL.Path, webPrefix+"/") {
		problem(w, "Not found", 404)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, webPrefix)
	if r.Method == http.MethodGet && (path == "/sign-in.html" || path == "/sign-in.js" || path == "/style.css" || path == "/app.js") {
		// Login assets never contain Pod data, credentials or tokens.
		http.StripPrefix(webPrefix, c.ui).ServeHTTP(w, r)
		return
	}
	if path == "/auth/account" {
		c.accountAuth(w, r)
		return
	}
	if path == "/auth/key" {
		c.keyAuth(w, r)
		return
	}
	if path == "/auth/view" || path == "/auth/enroll" {
		c.webAuth(w, r, path)
		return
	}
	if !c.web.authorized(r, c.now()) {
		problem(w, "Sign in to Clusterium", 401)
		return
	}
	http.StripPrefix(webPrefix, http.HandlerFunc(c.servePrivate)).ServeHTTP(w, r)
}

func (c *console) webAuth(w http.ResponseWriter, r *http.Request, path string) {
	if r.Header.Get("Origin") != c.origin.String() || r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("X-Clusterium-Console") != "1" {
		problem(w, "Forbidden", 403)
		return
	}
	switch r.Method {
	case http.MethodPost:
		if r.Header.Get("Content-Type") != "application/json" {
			problem(w, "Expected JSON", 415)
			return
		}
		input, ok := readLogin(w, r)
		if !ok {
			return
		}
		if path == "/auth/enroll" {
			status := c.web.enroll(r.Header.Get("X-Clusterium-Invite"), input, c.now())
			if status == 204 {
				w.WriteHeader(status)
			} else {
				problem(w, "Enrollment unavailable", status)
			}
			return
		}
		token, until, status := c.web.view.exchange(c.now(), input.Username, input.Password)
		if status != 200 {
			problem(w, "Sign-in unavailable", status)
			return
		}
		c.clearAdmin(w, r)
		http.SetCookie(w, &http.Cookie{Name: viewCookie, Value: token, Path: webPrefix + "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: until, MaxAge: int(controlTTL.Seconds())})
		w.WriteHeader(204)
	case http.MethodDelete:
		if path != "/auth/view" {
			problem(w, "Method not allowed", 405)
			return
		}
		c.clearAdmin(w, r)
		c.clearViewer(w, r)
		w.WriteHeader(204)
	default:
		problem(w, "Method not allowed", 405)
	}
}

func (c *console) controlCookie() (string, string) {
	if c.web != nil {
		return webControlCookie, webPrefix + "/"
	}
	return cookieName, "/"
}
