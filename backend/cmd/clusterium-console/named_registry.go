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
	"slices"
	"strings"
	"time"
)

const (
	namedAccountsPath  = "/console/named-accounts.json"
	maxNamedUsers      = 16
	maxNamedTokens     = 4
	maxNamedStoreBytes = 128 << 10
	enrollmentTTL      = 30 * time.Minute
)

type namedAccount struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	Role        string   `json:"role"`
	Namespaces  []string `json:"namespaces"`
	Permissions []string `json:"permissions"`
	Active      bool     `json:"active"`
}

type namedUser struct {
	namedAccount
	Password    []byte      `json:"passwordDigest,omitempty"`
	Salt        []byte      `json:"salt,omitempty"`
	Invite      string      `json:"inviteDigest,omitempty"`
	InviteUntil time.Time   `json:"inviteUntil,omitempty"`
	Tokens      []accessKey `json:"tokens,omitempty"`
	session     *accessSession
}

type namedRegistry struct {
	ctx      context.Context
	path     string
	users    []namedUser
	kdf      chan struct{}
	attempts int
	retryAt  time.Time
}

type namedFile struct {
	Owner string      `json:"ownerVersion"`
	Users []namedUser `json:"users"`
}

func credential() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}

	return hex.EncodeToString(raw[:]), nil
}

func accountName(s string) bool {
	return s == strings.ToLower(s) && len(s) <= 48 && usernamePattern.MatchString(s) &&
		!slices.Contains([]string{"root", "admin", "viewer", "guest", "scoped", "owner"}, s)
}

func (g *adminGate) openNamed(ctx context.Context, path string, ns []string) error {
	reg := &namedRegistry{ctx: ctx, path: path, kdf: make(chan struct{}, 1)}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		g.named = reg
		return nil
	case err != nil:
		return err
	case !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > maxNamedStoreBytes:
		return errors.New("invalid named account store")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	decoder := json.NewDecoder(io.LimitReader(f, maxNamedStoreBytes))
	decoder.DisallowUnknownFields()
	var state namedFile
	if decoder.Decode(&state) != nil || decoder.Decode(new(any)) != io.EOF || len(state.Users) > maxNamedUsers {
		return errors.New("invalid named account store")
	}
	if g.enabled && state.Owner == g.versionLocked() {
		var owner bool
		for i, u := range state.Users {
			if !u.valid(ns) || (owner && u.Role == "owner") {
				return errors.New("invalid named account record")
			}
			owner = owner || u.Role == "owner"
			for _, previous := range state.Users[:i] {
				if u.ID == previous.ID || u.Username == previous.Username {
					return errors.New("duplicate named account")
				}
			}
		}
		reg.users = state.Users
	}
	g.named = reg

	return nil
}

func (u namedUser) valid(ns []string) bool {
	if _, ok := hex32(u.ID); !ok || !accountName(u.Username) || len(u.Tokens) > maxNamedTokens {
		return false
	}
	if u.Active {
		if len(u.Password) != 32 || len(u.Salt) != 16 || u.Invite != "" {
			return false
		}
	} else if _, ok := hex32(u.Invite); !ok || u.InviteUntil.IsZero() || len(u.Password) != 0 || len(u.Salt) != 0 || len(u.Tokens) != 0 {
		return false
	}
	if u.Role == "owner" {
		return len(u.Tokens) == 0 && len(u.Namespaces) == 0 && len(u.Permissions) == 0
	}
	p := accessGrant{Name: u.Username, Namespaces: u.Namespaces, Permissions: u.Permissions}
	if u.Role != "member" || !p.valid(ns) {
		return false
	}
	for _, token := range u.Tokens {
		if _, ok := hex32(token.Digest); !ok || len(token.ID) != 32 || token.ExpiresAt.IsZero() ||
			!token.accessGrant.valid(ns) || !slices.Equal(token.Namespaces, u.Namespaces) || !slices.Equal(token.Permissions, u.Permissions) {
			return false
		}
	}

	return true
}

func (u namedUser) cancel() {
	if u.session != nil {
		u.session.cancel()
	}
	for _, token := range u.Tokens {
		if token.session != nil {
			token.session.cancel()
		}
	}
}

func (n *namedRegistry) cancel() {
	if n == nil {
		return
	}
	for _, u := range n.users {
		u.cancel()
	}
	n.users = nil
}

func (g *adminGate) saveNamed(next []namedUser) error {
	if err := saveCredentialFile(g.named.path, namedFile{g.versionLocked(), next}); err != nil {
		g.named.cancel()
		g.named = nil
		return err
	}
	g.named.users = next

	return nil
}

func (g *adminGate) namedSession(r *http.Request, now time.Time) *accessSession {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.namedSessionLocked(r, now)
}

func (g *adminGate) namedSessionLocked(r *http.Request, now time.Time) *accessSession {
	if !g.enabled || g.named == nil {
		return nil
	}
	cookies := r.CookiesNamed(adminCookie)
	if len(cookies) != 1 || len(cookies[0].Value) != 64 {
		return nil
	}
	digest := sha256.Sum256([]byte(cookies[0].Value))
	match := func(s *accessSession) bool {
		return s != nil && subtle.ConstantTimeCompare(s.token[:], digest[:]) == 1 && s.lifetime.Err() == nil && now.Before(s.until)
	}
	for _, u := range g.named.users {
		if !u.Active {
			continue
		}
		if match(u.session) {
			return u.session
		}
		for _, k := range u.Tokens {
			if match(k.session) {
				return k.session
			}
		}
	}

	return nil
}

func (g *adminGate) namedKey(now time.Time, digest [32]byte) (*namedUser, *accessKey) {
	if g.named == nil {
		return nil, nil
	}
	encoded := hex.EncodeToString(digest[:])
	for i := range g.named.users {
		u := &g.named.users[i]
		if u.Role != "member" || !u.Active {
			continue
		}
		for j := range u.Tokens {
			k := &u.Tokens[j]
			if now.Before(k.ExpiresAt) && subtle.ConstantTimeCompare([]byte(encoded), []byte(k.Digest)) == 1 {
				return u, k
			}
		}
	}

	return nil, nil
}

func newNamedAccess(n *namedRegistry, u *namedUser, grant accessGrant, token string, now time.Time, password bool) *accessSession {
	until := now.Add(controlTTL)
	if !grant.ExpiresAt.IsZero() && grant.ExpiresAt.Before(until) {
		until = grant.ExpiresAt
	}
	life, cancel := context.WithTimeout(n.ctx, until.Sub(now))

	return &accessSession{grant: grant, token: sha256.Sum256([]byte(token)), until: until, lifetime: life, cancel: cancel,
		accountID: u.ID, username: u.Username, owner: u.Role == "owner" && password, password: password}
}
