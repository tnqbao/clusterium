package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	maxAccessKeys  = 32
	maxAccessHours = 30 * 24
)

type accessGrant struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Namespaces  []string  `json:"namespaces"`
	Permissions []string  `json:"permissions"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type accessKey struct {
	accessGrant
	Digest  string `json:"digest"`
	session *accessSession
}

type accessSession struct {
	accountID       string
	username        string
	owner, password bool
	grant           accessGrant
	token           [32]byte
	until           time.Time
	lifetime        context.Context
	cancel          context.CancelFunc
}

// The admin mutex serializes registry changes with key exchange and
// owner rotation. No Kubernetes I/O is performed with this lock held.
type accessRegistry struct {
	ctx  context.Context
	path string
	keys []accessKey
}

type accessFile struct {
	Owner string      `json:"owner"`
	Keys  []accessKey `json:"keys"`
}

func accessPermissions() []string {
	return []string{"pods", "logs", "events", "deployments", "services"}
}

func distinctSubset(requested, allowed []string) bool {
	if len(requested) == 0 || len(requested) > len(allowed) {
		return false
	}
	for i, value := range requested {
		if !slices.Contains(allowed, value) || slices.Contains(requested[:i], value) {
			return false
		}
	}

	return true
}

func (a accessGrant) valid(namespaces []string) bool {
	return len(a.Name) <= 48 && usernamePattern.MatchString(a.Name) &&
		distinctSubset(a.Namespaces, namespaces) && distinctSubset(a.Permissions, accessPermissions()) &&
		slices.Contains(a.Permissions, "pods")
}

// Bind the entire file to the current operator verifier. A crash between
// rotating the owner and rewriting this file cannot revive old access keys.
func (g *adminGate) openAccess(ctx context.Context, path string, namespaces []string, now time.Time) error {
	registry := &accessRegistry{ctx: ctx, path: path}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		g.access = registry
		return nil
	}
	bad := errors.New("invalid access key registry")
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 64<<10 {
		return bad
	}
	f, err := os.Open(path)
	if err != nil {
		return bad
	}
	defer f.Close()
	var stored accessFile
	d := json.NewDecoder(io.LimitReader(f, 64<<10))
	d.DisallowUnknownFields()
	if d.Decode(&stored) != nil || d.Decode(new(any)) != io.EOF || len(stored.Keys) > maxAccessKeys || stored.Owner == "" {
		return bad
	}
	if stored.Owner == g.versionLocked() {
		for i, key := range stored.Keys {
			if _, ok := hex32(key.Digest); !ok || len(key.ID) != 32 || key.ExpiresAt.IsZero() {
				return bad
			}
			for _, previous := range stored.Keys[:i] {
				if previous.ID == key.ID || previous.Digest == key.Digest || previous.Name == key.Name {
					return bad
				}
			}
			if now.Before(key.ExpiresAt) && key.valid(namespaces) {
				registry.keys = append(registry.keys, key)
			}
		}
	}
	g.access = registry

	return nil
}

func (a *accessRegistry) save(owner string, next []accessKey) error {
	if err := saveCredentialFile(a.path, accessFile{owner, next}); err != nil {
		return err
	}
	a.keys = next

	return nil
}

func saveCredentialFile(path string, data any) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := os.CreateTemp(dir.Name(), ".access-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	return dir.Sync()
}

func (a *accessRegistry) reset() {
	if a == nil {
		return
	}
	for _, key := range a.keys {
		if key.session != nil {
			key.session.cancel()
		}
	}
	a.keys = nil
}

func (a *accessRegistry) match(now time.Time, sum [32]byte) *accessKey {
	if a == nil {
		return nil
	}
	digest := hex.EncodeToString(sum[:])
	for i := range a.keys {
		key := &a.keys[i]
		if subtle.ConstantTimeCompare([]byte(key.Digest), []byte(digest)) == 1 && now.Before(key.ExpiresAt) {
			return key
		}
	}

	return nil
}

func (a *accessRegistry) login(key *accessKey, now time.Time, token string) time.Time {
	if key.session != nil {
		key.session.cancel()
	}
	until := now.Add(controlTTL)
	if key.ExpiresAt.Before(until) {
		until = key.ExpiresAt
	}
	ctx, cancel := context.WithTimeout(a.ctx, until.Sub(now))
	key.session = &accessSession{grant: key.accessGrant, token: sha256.Sum256([]byte(token)), until: until, lifetime: ctx, cancel: cancel}

	return until
}

func (g *adminGate) accessSession(r *http.Request, now time.Time) *accessSession {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.accessSessionLocked(r, now)
}

func (g *adminGate) accessSessionLocked(r *http.Request, now time.Time) *accessSession {
	if !g.enabled || g.access == nil {
		return nil
	}
	cookies := r.CookiesNamed(adminCookie)
	if len(cookies) != 1 || len(cookies[0].Value) != 64 {
		return nil
	}
	sum := sha256.Sum256([]byte(cookies[0].Value))
	for _, key := range g.access.keys {
		s := key.session
		if s != nil && subtle.ConstantTimeCompare(s.token[:], sum[:]) == 1 && s.lifetime.Err() == nil && now.Before(s.until) {
			return s
		}
	}

	return nil
}
