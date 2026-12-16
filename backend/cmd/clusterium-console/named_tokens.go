package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"time"
)

func (c *console) namedTokens(w http.ResponseWriter, r *http.Request, s *accessSession, ownerTarget string) {
	var in accessGrant
	var hours int
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		fields := map[string]any{"name": &in.Name, "ttlHours": &hours}
		if !actionFields(w, r, fields) || len(fields) != 0 || !usernamePattern.MatchString(in.Name) || len(in.Name) > 48 || hours < 1 || hours > maxAccessHours {
			problem(w, "Invalid token policy", 400)
			return
		}
	case http.MethodDelete:
		fields := map[string]any{"id": &in.ID}
		if !actionFields(w, r, fields) || len(fields) != 0 || len(in.ID) != 32 {
			problem(w, "Invalid token id", 400)
			return
		}
	default:
		problem(w, "Method not allowed", 405)
		return
	}
	g := &c.web.admin
	g.mu.Lock()
	defer g.mu.Unlock()
	now := c.now()
	if r.Context().Err() != nil || g.named == nil {
		namedReply(w, nil, 401)
		return
	}
	target := ownerTarget
	if target != "" {
		if g.activeLocked(r, now, false).IsZero() {
			namedReply(w, nil, 403)
			return
		}
	} else {
		if s == nil || g.namedSessionLocked(r, now) != s || !s.password || s.owner {
			namedReply(w, nil, 401)
			return
		}
		target = s.accountID
	}
	next := slices.Clone(g.named.users)
	for i, u := range next {
		if u.ID != target {
			continue
		}
		if !u.Active || u.Role != "member" {
			namedReply(w, nil, 403)
			return
		}
		result, status := g.tokenOperation(&u, r.Method, in, hours, now)
		if r.Method != http.MethodGet && (status == 200 || status == 204) {
			next[i] = u
			if g.saveNamed(next) != nil {
				status = 503
			}
		}
		namedReply(w, result, status)
		return
	}
	namedReply(w, nil, 404)
}

func (g *adminGate) tokenOperation(u *namedUser, method string, in accessGrant, hours int, now time.Time) (any, int) {
	next := make([]accessKey, 0, len(u.Tokens))
	var removed bool
	for _, token := range u.Tokens {
		if !now.Before(token.ExpiresAt) {
			continue
		}
		if method == http.MethodPost && in.Name == token.Name {
			return nil, 409
		}
		if method == http.MethodDelete && in.ID == token.ID {
			if token.session != nil {
				token.session.cancel()
			}
			removed = true
			continue
		}
		next = append(next, token)
	}
	switch method {
	case http.MethodGet:
		items := make([]accessGrant, 0, len(next))
		for _, token := range next {
			items = append(items, token.accessGrant)
		}

		return map[string]any{"items": items}, 200
	case http.MethodDelete:
		if !removed {
			return nil, 404
		}
		u.Tokens = next

		return nil, 204
	}
	if len(next) >= maxNamedTokens {
		return nil, 409
	}
	raw, err := credential()
	if err != nil {
		return nil, 503
	}
	id, err := credential()
	if err != nil {
		return nil, 503
	}
	hash := sha256.Sum256([]byte(raw))
	in.ID = id[:32]
	in.Permissions, in.Namespaces = u.Permissions, u.Namespaces
	in.ExpiresAt = now.UTC().Add(time.Duration(hours) * time.Hour)
	u.Tokens = append(next, accessKey{accessGrant: in, Digest: hex.EncodeToString(hash[:])})

	return map[string]any{"item": in, "key": raw}, 200
}
