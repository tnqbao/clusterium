package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"time"
)

type namedLogin struct {
	username, password, code string
}

func passLength(s string) bool { return len(s) >= 15 && len(s) <= 128 }

func (c *console) accountAuth(w http.ResponseWriter, r *http.Request) {
	if !c.requireSameOrigin(r) || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" || len(r.CookiesNamed(adminCookie)) > 1 {
		problem(w, "Forbidden", 403)
		return
	}
	g := &c.web.admin
	g.mu.Lock()
	configured := g.enabled && g.named != nil
	g.mu.Unlock()
	if !configured {
		problem(w, "Named accounts disabled", 503)
		return
	}
	if r.Method == http.MethodDelete {
		c.clearAdmin(w, r)
		c.clearViewer(w, r)
		w.WriteHeader(204)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		problem(w, "Method not allowed", 405)
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		problem(w, "Expected JSON", 415)
		return
	}
	var in namedLogin
	fields := map[string]any{"username": &in.username, "password": &in.password}
	enroll := r.Method == http.MethodPut
	if enroll {
		fields["code"] = &in.code
	}
	if !actionFields(w, r, fields) || len(fields) != 0 || !passLength(in.password) || len(in.username) > 48 || len(in.code) > 64 {
		problem(w, "Invalid request", 400)
		return
	}
	now := c.now()
	token, until, code := c.web.admin.exchangeNamed(r, in, now, enroll)
	if code != 204 {
		problem(w, "Account sign-in unavailable", code)
		return
	}
	c.web.admin.active(r, now, true)
	c.clearViewer(w, r)
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: token, Path: webPrefix + "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: until, MaxAge: int(controlTTL.Seconds())})
	w.WriteHeader(204)
}

func (g *adminGate) beginNamed(now time.Time, username string) (*namedRegistry, namedUser, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.named
	if !g.enabled || n == nil {
		return nil, namedUser{}, 503
	}
	if !now.Before(n.retryAt) {
		n.attempts, n.retryAt = 0, now.Add(loginWindow)
	}
	if n.attempts >= 12 {
		return nil, namedUser{}, 429
	}
	select {
	case n.kdf <- struct{}{}:
	default:
		return nil, namedUser{}, 429
	}
	n.attempts++
	for _, u := range n.users {
		if u.Username == username {
			return n, u, 204
		}
	}

	return n, namedUser{}, 204
}

func (g *adminGate) exchangeNamed(r *http.Request, in namedLogin, now time.Time, enroll bool) (string, time.Time, int) {
	n, old, status := g.beginNamed(now, in.username)
	if status != 204 {
		return "", time.Time{}, status
	}
	defer func() { <-n.kdf }()
	salt := make([]byte, 16)
	copy(salt, old.Salt)
	if enroll {
		if _, err := rand.Read(salt); err != nil {
			return "", time.Time{}, 503
		}
	}
	hash, err := key(in.password, salt)
	if err != nil {
		return "", time.Time{}, 503
	}
	valid := old.Active && subtle.ConstantTimeCompare(hash, old.Password) == 1
	if enroll {
		digest := sha256.Sum256([]byte(in.code))
		valid = !old.Active && old.ID != "" && now.Before(old.InviteUntil) &&
			subtle.ConstantTimeCompare([]byte(old.Invite), []byte(hex.EncodeToString(digest[:]))) == 1
	}
	if !valid {
		return "", time.Time{}, 401
	}
	token, err := credential()
	if err != nil {
		return "", time.Time{}, 503
	}

	g.admission.Lock()
	defer g.admission.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.named != n || r.Context().Err() != nil {
		return "", time.Time{}, 401
	}
	for i, u := range n.users {
		if u.ID != old.ID || u.Active != old.Active || !bytes.Equal(u.Password, old.Password) || u.Invite != old.Invite {
			continue
		}
		if u.session != nil {
			u.session.cancel()
		}
		if enroll {
			next := append([]namedUser(nil), n.users...)
			u.Salt, u.Password, u.Active = salt, hash, true
			u.Invite, u.InviteUntil = "", time.Time{}
			next[i] = u
			if err := g.saveNamed(next); err != nil {
				return "", time.Time{}, 503
			}
		}
		grant := accessGrant{Namespaces: u.Namespaces, Permissions: u.Permissions}
		s := newNamedAccess(n, &u, grant, token, now, true)
		n.users[i].session = s
		n.attempts = max(0, n.attempts-1)

		return token, s.until, 204
	}

	return "", time.Time{}, 401
}
