package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const adminCookie = "__Secure-clusterium-admin"
const adminHashPath = "/console/admin-key.sha256"

// Owner and delegated credentials use the same exchange, never the same
// privilege check. Only the operator-generated verifier can create an owner session.
type adminGate struct {
	access *accessRegistry
	named  *namedRegistry
	// New sessions and rotation take the write side. An already-admitted,
	// bounded Kubernetes mutation completes before revocation is acknowledged.
	admission sync.RWMutex
	lifetime  context.Context
	revoke    context.CancelFunc
	mu        sync.Mutex
	digest    [32]byte
	enabled   bool
	failures  int
	retryAt   time.Time
	session   [32]byte
	until     time.Time
}

func hex32(value string) (out [32]byte, ok bool) {
	if len(value) != 64 || value != strings.ToLower(value) {
		return out, false
	}
	_, err := hex.Decode(out[:], []byte(value))
	return out, err == nil
}

func (g *adminGate) load(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != 64 {
		return errors.New("invalid admin verifier file")
	}
	value, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	digest, ok := hex32(string(value))
	if !ok {
		return errors.New("invalid admin verifier")
	}
	g.digest, g.enabled = digest, true
	return nil
}

// This value is a compare-and-swap token, not a login verifier. Exposed only
// over the existing owner-only local socket, never via a browser route.
func (g *adminGate) versionLocked() string {
	if !g.enabled {
		return ""
	}
	version := sha256.Sum256(g.digest[:])
	return hex.EncodeToString(version[:])
}

func (g *adminGate) install(path, expected, digest string) int {
	next, ok := hex32(digest)
	if !ok {
		return 400
	}
	g.admission.Lock()
	defer g.admission.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	if expected != g.versionLocked() || next == g.digest {
		return 409
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".admin-key-*")
	if err != nil {
		return 503
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(digest); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return 503
	}
	if g.enabled {
		err = os.Rename(f.Name(), path)
	} else {
		// Never overwrite a verifier created since this process started.
		err = os.Link(f.Name(), path)
	}
	if err != nil {
		return 503
	}
	g.enabled, g.digest, g.failures, g.retryAt = true, next, 0, time.Time{}
	g.revokeLocked()
	g.access.reset()
	g.named.cancel()
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return 503
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return 503
	}
	return 204
}

func decodeKeyBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Header.Get("Content-Type") != "application/json" {
		problem(w, "Expected JSON", 415)
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		problem(w, "Invalid request", 400)
		return false
	}
	return true
}

// Registered only on the admin Unix socket. There is no network bootstrap,
// key export, or web credential reset endpoint.
func (g *adminGate) localHandler(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodGet:
			g.mu.Lock()
			version := g.versionLocked()
			g.mu.Unlock()
			reply(w, map[string]string{"version": version})
		case http.MethodPut:
			var input struct {
				Version string `json:"version"`
				Digest  string `json:"digest"`
			}
			if !decodeKeyBody(w, r, &input) {
				return
			}
			if r.Context().Err() != nil {
				return
			}
			w.WriteHeader(g.install(path, input.Version, input.Digest))
		default:
			problem(w, "Method not allowed", 405)
		}
	}
}

func (g *adminGate) exchange(now time.Time, key string) (string, time.Time, int) {
	g.admission.Lock()
	defer g.admission.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.enabled {
		return "", time.Time{}, 503
	}
	if !now.Before(g.retryAt) {
		g.failures, g.retryAt = 0, now.Add(loginWindow)
	}
	if g.failures >= 5 {
		return "", time.Time{}, 429
	}
	sum := sha256.Sum256([]byte(key))
	access := g.access.match(now, sum)
	user, app := g.namedKey(now, sum)
	if _, ok := hex32(key); !ok || (subtle.ConstantTimeCompare(g.digest[:], sum[:]) != 1 && access == nil && app == nil) {
		g.failures++
		return "", time.Time{}, 401
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, 503
	}
	token := hex.EncodeToString(raw[:])
	if access != nil {
		return token, g.access.login(access, now, token), 204
	}
	if app != nil {
		if app.session != nil {
			app.session.cancel()
		}
		app.session = newNamedAccess(g.named, user, app.accessGrant, token, now, false)
		return token, app.session.until, 204
	}
	g.revokeLocked()
	// Session outlives the login request. Its lifetime is bounded even if
	// the browser disappears without sending logout.
	g.lifetime, g.revoke = context.WithTimeout(context.Background(), controlTTL)
	g.session, g.until = sha256.Sum256([]byte(token)), now.Add(controlTTL)
	g.failures, g.retryAt = 0, time.Time{}
	return token, g.until, 204
}

func (g *adminGate) revokeLocked() {
	if g.revoke != nil {
		g.revoke()
	}
	g.lifetime, g.revoke = nil, nil
	g.session, g.until = [32]byte{}, time.Time{}
}

func (g *adminGate) active(r *http.Request, now time.Time, clear bool) time.Time {
	if clear {
		g.admission.Lock()
		defer g.admission.Unlock()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if clear {
		if s := g.accessSessionLocked(r, now); s != nil {
			s.cancel()
		}
	}

	return g.activeLocked(r, now, clear)
}

func (g *adminGate) activeLocked(r *http.Request, now time.Time, clear bool) time.Time {
	if s := g.namedSessionLocked(r, now); s != nil {
		if clear {
			s.cancel()
		}
		if s.owner {
			return s.until
		}
		return time.Time{}
	}

	return g.activeDeviceLocked(r, now, clear)
}

func (g *adminGate) activeDeviceLocked(r *http.Request, now time.Time, clear bool) time.Time {
	cookies := r.CookiesNamed(adminCookie)
	if len(cookies) != 1 || len(cookies[0].Value) != 64 {
		return time.Time{}
	}
	sum := sha256.Sum256([]byte(cookies[0].Value))
	if !g.enabled || g.lifetime == nil || g.lifetime.Err() != nil || !now.Before(g.until) || subtle.ConstantTimeCompare(g.session[:], sum[:]) != 1 {
		return time.Time{}
	}
	end := g.until
	if clear {
		g.revokeLocked()
	}
	return end
}

func (c *console) hasAdmin(r *http.Request) bool {
	return c.web != nil && c.origin.Scheme == "https" && r.Host == c.origin.Host && !c.web.admin.active(r, c.now(), false).IsZero()
}

func (c *console) requireSameOrigin(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return c.web != nil && c.origin.Scheme == "https" && r.Host == c.origin.Host &&
		len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == c.origin.String() &&
		r.Header.Get("X-Clusterium-Console") == "1" && (site == "" || site == "same-origin")
}

func expireCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: webPrefix + "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}

func (c *console) clearAdmin(w http.ResponseWriter, r *http.Request) {
	if len(r.CookiesNamed(adminCookie)) == 0 {
		return
	}
	c.web.admin.active(r, c.now(), true)
	expireCookie(w, adminCookie)
}

func (c *console) clearViewer(w http.ResponseWriter, r *http.Request) {
	if v, err := r.Cookie(viewCookie); err == nil {
		c.web.view.active(c.now(), v.Value, true)
		expireCookie(w, viewCookie)
	}
	if t, err := r.Cookie(webControlCookie); err == nil {
		c.step.active(c.now(), t.Value, true)
		expireCookie(w, webControlCookie)
	}
}

func (c *console) keyAuth(w http.ResponseWriter, r *http.Request) {
	if !c.requireSameOrigin(r) || r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery || len(r.CookiesNamed(adminCookie)) > 1 {
		problem(w, "Forbidden", 403)
		return
	}
	switch r.Method {
	case http.MethodPost:
		var input struct {
			Key string `json:"key"`
		}
		if !decodeKeyBody(w, r, &input) {
			return
		}
		now := c.now()
		token, until, status := c.web.admin.exchange(now, input.Key)
		if status != 204 {
			problem(w, "Sign-in unavailable", status)
			return
		}
		c.web.admin.active(r, now, true)
		c.clearViewer(w, r)
		http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: token, Path: webPrefix + "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: until, MaxAge: max(1, int(until.Sub(now).Seconds()))})
		w.WriteHeader(204)
	case http.MethodDelete:
		c.clearAdmin(w, r)
		c.clearViewer(w, r)
		w.WriteHeader(204)
	default:
		problem(w, "Method not allowed", 405)
	}
}

// Bind read requests to the specific session, not to any later login. Keep
// cancellation inherited from the browser or server timeout as well.
func (g *adminGate) bind(r *http.Request, now time.Time) (*http.Request, func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.activeLocked(r, now, false).IsZero() {
		return nil, nil, false
	}
	until, life := g.until, g.lifetime
	if s := g.namedSessionLocked(r, now); s != nil && s.owner {
		until, life = s.until, s.lifetime
	}
	ctx, cancel := context.WithTimeout(r.Context(), until.Sub(now))
	stop := context.AfterFunc(life, cancel)
	return r.WithContext(ctx), func() { stop(); cancel() }, true
}

// The operation must pass r.Context() to Kubernetes and set a short timeout.
// The credential mutex is never held while Kubernetes is doing network I/O.
func (c *console) withAdmin(r *http.Request, fn func() error) (bool, error) {
	if !c.requireSameOrigin(r) {
		return false, nil
	}
	gate := &c.web.admin
	gate.admission.RLock()
	defer gate.admission.RUnlock()
	if r.Context().Err() != nil || !c.hasAdmin(r) {
		return false, nil
	}
	return true, fn()
}
