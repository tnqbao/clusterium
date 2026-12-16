package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (g *adminGate) managesKeys() bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.access != nil
}

func (c *console) accessKeys(w http.ResponseWriter, r *http.Request) {
	if !c.hasAdmin(r) || r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery {
		problem(w, "Admin session required", 403)
		return
	}
	var input accessGrant
	var hours int
	if r.Method != http.MethodGet {
		if !c.requireSameOrigin(r) || r.Header.Get("Content-Type") != "application/json" {
			problem(w, "Same-origin JSON required", 403)
			return
		}
		switch r.Method {
		case http.MethodPost:
			fields := map[string]any{"name": &input.Name, "namespaces": &input.Namespaces, "permissions": &input.Permissions, "ttlHours": &hours}
			if !actionFields(w, r, fields) || len(fields) != 0 || !input.valid(c.namespaces) || hours < 1 || hours > maxAccessHours {
				problem(w, "Invalid access policy", 400)
				return
			}
		case http.MethodDelete:
			if !actionFields(w, r, map[string]any{"id": &input.ID}) || len(input.ID) != 32 {
				problem(w, "Invalid key id", 400)
				return
			}
		default:
			problem(w, "Method not allowed", 405)
			return
		}
	}

	result, status := c.web.admin.manageKeys(r, c.now(), input, hours, c.namespaces)
	switch status {
	case 200:
		reply(w, result)
	case 204:
		w.WriteHeader(status)
	default:
		problem(w, "Access key request failed", status)
	}
}

func (g *adminGate) manageKeys(r *http.Request, now time.Time, input accessGrant, hours int, namespaces []string) (any, int) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if r.Context().Err() != nil || g.activeLocked(r, now, false).IsZero() {
		return nil, 401
	}
	if g.access == nil {
		return nil, 503
	}
	next := make([]accessKey, 0, len(g.access.keys))
	var removed bool
	for _, key := range g.access.keys {
		switch {
		case !now.Before(key.ExpiresAt):
			continue
		case r.Method == http.MethodPost && key.Name == input.Name:
			return nil, 409
		case r.Method == http.MethodDelete && key.ID == input.ID:
			if key.session != nil {
				key.session.cancel()
			}
			removed = true
		default:
			next = append(next, key)
		}
	}
	var result any
	status := 204
	switch r.Method {
	case http.MethodGet:
		items := make([]accessGrant, 0, len(next))
		for _, key := range next {
			items = append(items, key.accessGrant)
		}

		return map[string]any{"items": items, "namespaces": namespaces, "permissions": accessPermissions()}, 200
	case http.MethodPost:
		if len(next) >= maxAccessKeys {
			return nil, 409
		}
		var raw [48]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, 503
		}
		secret := hex.EncodeToString(raw[:32])
		digest := sha256.Sum256([]byte(secret))
		input.ID = hex.EncodeToString(raw[32:])
		input.ExpiresAt = now.UTC().Add(time.Duration(hours) * time.Hour)
		next = append(next, accessKey{accessGrant: input, Digest: hex.EncodeToString(digest[:])})
		result, status = map[string]any{"item": input, "key": secret}, 200
	case http.MethodDelete:
		if !removed {
			return nil, 404
		}
	}
	if err := g.access.save(g.versionLocked(), next); err != nil {
		g.access.reset()
		g.access = nil
		return nil, 503
	}

	return result, status
}

// Delegated sessions never fall through to viewer, control or owner handlers.
// Select each permitted resource explicitly; a future route is denied by default.
func (c *console) serveAccess(w http.ResponseWriter, r *http.Request, s *accessSession) {
	if r.Method != http.MethodGet || r.URL.RawPath != "" || r.URL.ForceQuery || s.lifetime.Err() != nil {
		problem(w, "Read-only access", 403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.until.Sub(c.now()))
	stop := context.AfterFunc(s.lifetime, cancel)
	defer func() { stop(); cancel() }()
	r = r.WithContext(ctx)
	grant := s.grant
	logs := slices.Contains(grant.Permissions, "logs")
	if r.URL.Path == scopePath+"session" && r.URL.RawQuery == "" {
		controls := []string{}
		if logs {
			controls = logControls()
		}
		v := map[string]any{"login": "scoped", "admin": false, "controlAvailable": false, "viewExpiresAt": s.until.UTC(),
			"namespaces": grant.Namespaces, "permissions": grant.Permissions, "logControls": controls}
		if s.accountID != "" {
			v["accountId"], v["username"], v["accountManagement"] = s.accountID, s.username, s.password
		}
		reply(w, v)
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, scopePath+"namespaces/")
	parts := strings.Split(path, "/")
	if !ok || len(parts) < 2 || !slices.Contains(grant.Namespaces, parts[0]) || !slices.Contains(c.namespaces, parts[0]) {
		problem(w, "Outside key scope", 403)
		return
	}
	ns, kind := parts[0], parts[1]
	switch {
	case kind == "pods" && len(parts) == 4 && parts[3] == "logs" && logs:
		c.inventory(w, r)
	case len(parts) != 2 || r.URL.RawQuery != "" || !slices.Contains(grant.Permissions, kind):
		problem(w, "Outside key scope", 403)
	case kind == "pods":
		c.inventory(w, r)
	case c.scoped != nil && (kind == "events" || kind == "deployments" || kind == "services"):
		// Do not advertise the owner's restart/scale grants to a read-only key.
		reads := scopedOps{src: c.scoped.src}
		reads.read(w, r, ns, kind)
	default:
		problem(w, "Outside key scope", 403)
	}
}
