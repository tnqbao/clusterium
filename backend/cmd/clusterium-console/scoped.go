package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/validation"
	apps "k8s.io/client-go/kubernetes/typed/apps/v1"
	client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

const (
	confirmTTL  = 30 * time.Second
	maxPreviews = 32
	maxReplicas = 10
	scopePath   = "/private-console/v1/"
)

type scopedKube interface {
	deployments(context.Context, string) (*appsv1.DeploymentList, error)
	services(context.Context, string) (*core.ServiceList, error)
	events(context.Context, string) (*core.EventList, error)
	getDeployment(context.Context, string, string) (*appsv1.Deployment, error)
	mutate(context.Context, deployPlan, time.Time) error
}

type scopedOps struct {
	src        scopedKube
	now        func() time.Time
	namespaces []string
	grants     map[string]bool
	mu         sync.Mutex
	pending    map[[32]byte]deployPlan
}

type deployPlan struct {
	Action    string    `json:"action"`
	Namespace string    `json:"namespace"`
	Name      string    `json:"name"`
	UID       string    `json:"uid"`
	Version   string    `json:"resourceVersion"`
	Current   int32     `json:"currentReplicas"`
	Replicas  int32     `json:"replicas"`
	Expires   time.Time `json:"expiresAt"`
	session   [32]byte
}

func newScopedOps(cfg *rest.Config, k client.CoreV1Interface, namespaces []string, allow string, now func() time.Time) (*scopedOps, error) {
	a, err := apps.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return scopedWithClient(kubeScoped{k, a}, namespaces, allow, now)
}

func scopedWithClient(src scopedKube, ns []string, allow string, now func() time.Time) (*scopedOps, error) {
	g := &scopedOps{src: src, now: now, namespaces: slices.Clone(ns), grants: make(map[string]bool), pending: make(map[[32]byte]deployPlan)}
	if allow == "" {
		return g, nil
	}
	if len(allow) > 8192 || strings.Count(allow, ",") >= 64 {
		return nil, errors.New("too many console grants")
	}
	for _, row := range strings.Split(allow, ",") {
		space, rest, _ := strings.Cut(row, "/")
		name, action, _ := strings.Cut(rest, ":")
		if !slices.Contains(ns, space) || strings.HasPrefix(space, "kube-") || name == "clusterium-private-console" || len(validation.IsDNS1123Subdomain(name)) != 0 || (action != "restart" && action != "scale") || g.grants[row] {
			return nil, errors.New("expected distinct configured namespace/deployment:action grants")
		}
		g.grants[row] = true
	}
	return g, nil
}

func (g *scopedOps) allowed(ns, name, action string) bool { return g.grants[ns+"/"+name+":"+action] }

type actionGate interface {
	hasAdmin(*http.Request) bool
	requireSameOrigin(*http.Request) bool
	withAdmin(*http.Request, func() error) (bool, error)
}

func (g *scopedOps) serve(w http.ResponseWriter, r *http.Request, gate actionGate, sessionCookie string) bool {
	path, ok := strings.CutPrefix(r.URL.Path, scopePath)
	if !ok {
		return false
	}
	p := strings.Split(path, "/")
	list := len(p) == 3 && p[0] == "namespaces" && (p[2] == "deployments" || p[2] == "services" || p[2] == "events")
	if !list && path != "actions/prepare" && path != "actions/confirm" {
		return false
	}
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery {
		problem(w, "Invalid request", 400)
		return true
	}
	token, err := r.Cookie(sessionCookie)
	if err != nil || token.Value == "" || !gate.hasAdmin(r) || r.Header.Get("X-Clusterium-Console") != "1" {
		problem(w, "Admin session required", 403)
		return true
	}
	if list {
		if r.Method != http.MethodGet {
			problem(w, "Method not allowed", 405)
			return true
		}
		if !slices.Contains(g.namespaces, p[1]) {
			problem(w, "Namespace not allowed", 403)
			return true
		}
		g.read(w, r, p[1], p[2])
		return true
	}
	if r.Method != http.MethodPost {
		problem(w, "Method not allowed", 405)
		return true
	}
	if !gate.requireSameOrigin(r) {
		problem(w, "Forbidden", 403)
		return true
	}
	if r.Header.Get("Content-Type") != "application/json" {
		problem(w, "Expected JSON", 415)
		return true
	}
	session := sha256.Sum256([]byte(token.Value))
	if path == "actions/prepare" {
		g.prepare(w, r, session)
	} else {
		g.confirm(w, r, session, gate)
	}
	return true
}

// Reject duplicate fields (including escaped names), trailing input, nulls,
// case-insensitive aliases, and properties not on the endpoint's exact schema.
func actionFields(w http.ResponseWriter, r *http.Request, fields map[string]any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil {
			return false
		}
		var val json.RawMessage
		if d.Decode(&val) != nil || string(val) == "null" || json.Unmarshal(val, fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return false
	}
	return d.Decode(new(any)) == io.EOF
}

func (g *scopedOps) prepare(w http.ResponseWriter, r *http.Request, session [32]byte) {
	p := deployPlan{session: session}
	fields := map[string]any{"action": &p.Action, "name": &p.Name, "namespace": &p.Namespace, "replicas": &p.Replicas}
	if !actionFields(w, r, fields) || len(validation.IsDNS1123Label(p.Namespace)) != 0 || len(validation.IsDNS1123Subdomain(p.Name)) != 0 ||
		(p.Action != "scale" && p.Action != "restart") || (p.Action == "restart" && fields["replicas"] == nil) ||
		(p.Action == "scale" && (p.Replicas < 1 || p.Replicas > maxReplicas)) {
		problem(w, "Invalid Deployment action", 400)
		return
	}
	if !g.allowed(p.Namespace, p.Name, p.Action) {
		problem(w, "Action not permitted", 403)
		return
	}
	dep, err := g.src.getDeployment(r.Context(), p.Namespace, p.Name)
	if err != nil {
		actionFailure(w, err)
		return
	}
	if !targetUsable(dep, p) {
		problem(w, "Deployment unavailable", 409)
		return
	}
	p.UID, p.Version, p.Current = string(dep.UID), dep.ResourceVersion, *dep.Spec.Replicas
	if p.Action == "restart" {
		p.Replicas = p.Current
	}
	p.Expires = g.now().UTC().Add(confirmTTL)
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		problem(w, "Cannot prepare action", 503)
		return
	}
	raw := hex.EncodeToString(nonce[:])
	if !g.remember(sha256.Sum256([]byte(raw)), p) {
		problem(w, "Too many pending confirmations", 429)
		return
	}
	reply(w, struct {
		deployPlan
		Confirmation string `json:"confirmation"`
	}{p, raw})
}

func targetUsable(d *appsv1.Deployment, p deployPlan) bool {
	return d != nil && d.Namespace == p.Namespace && d.Name == p.Name && d.DeletionTimestamp == nil && d.UID != "" && d.ResourceVersion != "" && d.Spec.Replicas != nil && (p.Action != "restart" || !d.Spec.Paused)
}

func (g *scopedOps) remember(key [32]byte, p deployPlan) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for k, q := range g.pending {
		if !now.Before(q.Expires) {
			delete(g.pending, k)
		}
	}
	if len(g.pending) >= maxPreviews {
		return false
	}
	g.pending[key] = p
	return true
}

func (g *scopedOps) take(key, session [32]byte) (deployPlan, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.pending[key]
	if !ok || p.session != session {
		return deployPlan{}, false
	}
	delete(g.pending, key)
	return p, g.now().Before(p.Expires)
}

func (g *scopedOps) confirm(w http.ResponseWriter, r *http.Request, session [32]byte, gate actionGate) {
	var nonce string
	if !actionFields(w, r, map[string]any{"confirmation": &nonce}) || len(nonce) != 64 {
		problem(w, "Invalid confirmation", 400)
		return
	}
	p, ok := g.take(sha256.Sum256([]byte(nonce)), session)
	if !ok || !g.allowed(p.Namespace, p.Name, p.Action) {
		problem(w, "Confirmation stale or unavailable", 409)
		return
	}
	dep, err := g.src.getDeployment(r.Context(), p.Namespace, p.Name)
	if err != nil {
		actionFailure(w, err)
		return
	}
	if !targetUsable(dep, p) || string(dep.UID) != p.UID || dep.ResourceVersion != p.Version || *dep.Spec.Replicas != p.Current || !g.now().Before(p.Expires) {
		problem(w, "Deployment changed; review again", 409)
		return
	}
	// Serialize final admission with logout, re-login and key rotation. No
	// preview lock is held during Kubernetes I/O. A canceled client cannot
	// subsequently use this nonce, even if the upstream result is unknown.
	stale := false
	admitted, err := gate.withAdmin(r, func() error {
		now := g.now()
		if !now.Before(p.Expires) {
			stale = true
			return nil
		}
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		ctx, cancel := context.WithTimeout(r.Context(), min(4*time.Second, p.Expires.Sub(now)))
		defer cancel()
		return g.src.mutate(ctx, p, now)
	})
	if stale {
		problem(w, "Confirmation expired", 409)
		return
	}
	if !admitted {
		problem(w, "Admin session required", 403)
		return
	}

	slog.InfoContext(r.Context(), "console deployment request", "action", p.Action, "namespace", p.Namespace, "name", p.Name, "requestedReplicas", p.Replicas, "accepted", err == nil)
	if err != nil {
		actionFailure(w, err)
		return
	}
	reply(w, map[string]any{"accepted": true, "action": p.Action, "namespace": p.Namespace, "name": p.Name, "replicas": p.Replicas})
}

func actionFailure(w http.ResponseWriter, err error) {
	switch {
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		problem(w, "Action not permitted", 403)
	case apierrors.IsNotFound(err) || apierrors.IsConflict(err) || apierrors.IsInvalid(err):
		problem(w, "Deployment changed; review again", 409)
	default:
		problem(w, "Operation not confirmed; check the Deployment before retrying", 502)
	}
}
