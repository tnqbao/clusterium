package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (c *console) namedAPI(w http.ResponseWriter, r *http.Request, s *accessSession) bool {
	path := r.URL.Path
	ownerTokenAccount := ""
	if rest, found := strings.CutPrefix(path, scopePath+"users/"); found {
		if target, ok := strings.CutSuffix(rest, "/tokens"); ok {
			if _, valid := hex32(target); !valid {
				problem(w, "Invalid account id", 400)
				return true
			}
			ownerTokenAccount = target
		}
	}
	switch path {
	case scopePath + "users", scopePath + "users/reset", scopePath + "account/password", scopePath + "account/tokens":
	default:
		if ownerTokenAccount == "" {
			return false
		}
	}
	if c.web == nil || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery ||
		(r.Method != http.MethodGet && (!c.requireSameOrigin(r) || r.Header.Get("Content-Type") != "application/json")) {
		problem(w, "Forbidden", 403)
		return true
	}
	switch path {
	case scopePath + "account/password":
		if s == nil || !s.password {
			problem(w, "Account password sign-in required", 403)
			return true
		}
		c.changeNamedPassword(w, r, s)
	case scopePath + "account/tokens":
		if s == nil || !s.password || s.owner {
			problem(w, "Member password sign-in required", 403)
			return true
		}
		c.namedTokens(w, r, s, "")
	default:
		if !c.hasAdmin(r) {
			problem(w, "Owner session required", 403)
			return true
		}
		if ownerTokenAccount != "" {
			c.namedTokens(w, r, nil, ownerTokenAccount)
		} else {
			c.namedUsers(w, r, path == scopePath+"users/reset")
		}
	}

	return true
}

func namedReply(w http.ResponseWriter, result any, code int) {
	switch code {
	case 200:
		reply(w, result)
	case 204:
		w.WriteHeader(code)
	default:
		problem(w, "Account request unavailable", code)
	}
}

func (c *console) namedUsers(w http.ResponseWriter, r *http.Request, reset bool) {
	var u namedUser
	var owner bool
	method := r.Method
	var fields map[string]any
	switch {
	case reset && method == http.MethodPost, !reset && method == http.MethodDelete:
		fields = map[string]any{"id": &u.ID}
	case !reset && method == http.MethodPost:
		fields = map[string]any{"username": &u.Username, "namespaces": &u.Namespaces, "permissions": &u.Permissions, "owner": &owner}
	case !reset && method == http.MethodGet:
	default:
		problem(w, "Method not allowed", 405)
		return
	}
	if fields != nil && (!actionFields(w, r, fields) || (len(fields) != 0 && !(method == http.MethodPost && !reset && len(fields) == 1 && fields["owner"] != nil))) {
		problem(w, "Invalid request", 400)
		return
	}
	g := &c.web.admin
	g.admission.Lock()
	defer g.admission.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	now := c.now()
	if r.Context().Err() != nil || g.activeLocked(r, now, false).IsZero() {
		problem(w, "Owner session expired", 401)
		return
	}
	n := g.named
	if n == nil {
		problem(w, "Named accounts disabled", 503)
		return
	}
	if method == http.MethodGet {
		items := make([]namedAccount, 0, len(n.users))
		for _, user := range n.users {
			items = append(items, user.namedAccount)
		}
		reply(w, map[string]any{"items": items, "namespaces": c.namespaces, "permissions": accessPermissions()})
		return
	}
	next := slices.Clone(n.users)
	var result any
	var status int
	if method == http.MethodPost && !reset {
		result, status = c.inviteNamed(r, now, owner, u, &next)
	} else {
		result, status = g.modifyNamed(r, now, reset, u.ID, &next)
	}
	if (status == 200 || status == 204) && g.saveNamed(next) != nil {
		status = 503
	}
	namedReply(w, result, status)
}

func issueInvite(u *namedUser, now time.Time) (string, error) {
	code, err := credential()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(code))
	u.Invite, u.InviteUntil = hex.EncodeToString(sum[:]), now.UTC().Add(enrollmentTTL)

	return code, nil
}

func (c *console) inviteNamed(r *http.Request, now time.Time, owner bool, u namedUser, next *[]namedUser) (any, int) {
	if !accountName(u.Username) {
		return nil, 400
	}
	if len(*next) >= maxNamedUsers {
		return nil, 409
	}
	u.Role = "member"
	if owner {
		if c.web.admin.activeDeviceLocked(r, now, false).IsZero() {
			return nil, 403
		}
		if len(u.Namespaces) != 0 || len(u.Permissions) != 0 {
			return nil, 400
		}
		u.Role = "owner"
	} else if !(accessGrant{Name: u.Username, Namespaces: u.Namespaces, Permissions: u.Permissions}).valid(c.namespaces) {
		return nil, 400
	}
	for _, other := range *next {
		if other.Username == u.Username || (owner && other.Role == "owner") {
			return nil, 409
		}
	}
	id, err := credential()
	if err != nil {
		return nil, 503
	}
	u.ID = id
	code, err := issueInvite(&u, now)
	if err != nil {
		return nil, 503
	}
	*next = append(*next, u)

	return map[string]any{"item": u.namedAccount, "code": code}, 200
}

func (g *adminGate) modifyNamed(r *http.Request, now time.Time, reset bool, id string, next *[]namedUser) (any, int) {
	if _, valid := hex32(id); !valid {
		return nil, 400
	}
	for i, u := range *next {
		if u.ID != id {
			continue
		}
		if u.Role == "owner" && (!reset || g.activeDeviceLocked(r, now, false).IsZero()) {
			return nil, 403
		}
		if reset {
			code, err := issueInvite(&u, now)
			if err != nil {
				return nil, 503
			}
			(*next)[i].cancel()
			u.Active = false
			u.Password, u.Salt, u.Tokens, u.session = nil, nil, nil, nil
			(*next)[i] = u

			return map[string]any{"code": code}, 200
		}
		u.cancel()
		*next = slices.Delete(*next, i, i+1)

		return nil, 204
	}

	return nil, 404
}

func (c *console) changeNamedPassword(w http.ResponseWriter, r *http.Request, s *accessSession) {
	if r.Method != http.MethodPut {
		problem(w, "Method not allowed", 405)
		return
	}
	var current, password string
	fields := map[string]any{"currentPassword": &current, "password": &password}
	if !actionFields(w, r, fields) || len(fields) != 0 || !passLength(current) || !passLength(password) || current == password {
		problem(w, "Invalid request", 400)
		return
	}
	now, g := c.now(), &c.web.admin
	n, old, status := g.beginNamed(now, s.username)
	if status != 204 {
		namedReply(w, nil, status)
		return
	}
	defer func() { <-n.kdf }()
	verified, err := key(current, old.Salt)
	if err != nil || subtle.ConstantTimeCompare(verified, old.Password) != 1 || old.ID != s.accountID {
		problem(w, "Account password unavailable", 401)
		return
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		namedReply(w, nil, 503)
		return
	}
	hash, err := key(password, salt)
	if err != nil {
		namedReply(w, nil, 503)
		return
	}
	if status = g.replaceNamedPassword(r, c.now(), s, n, old, hash, salt); status == 204 {
		expireCookie(w, adminCookie)
	}
	namedReply(w, nil, status)
}

func (g *adminGate) replaceNamedPassword(r *http.Request, now time.Time, session *accessSession, n *namedRegistry, old namedUser, hash, salt []byte) int {
	g.admission.Lock()
	defer g.admission.Unlock()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.named != n || r.Context().Err() != nil || g.namedSessionLocked(r, now) != session {
		return 401
	}
	next := slices.Clone(n.users)
	for i, u := range next {
		if u.ID != old.ID || !u.Active || !bytes.Equal(u.Password, old.Password) {
			continue
		}
		u.cancel()
		u.Password, u.Salt, u.session, u.Tokens = hash, salt, nil, nil
		next[i] = u
		if g.saveNamed(next) != nil {
			return 503
		}
		n.attempts = max(0, n.attempts-1)

		return 204
	}

	return 401
}
