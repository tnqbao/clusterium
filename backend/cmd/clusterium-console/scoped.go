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
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	apps "k8s.io/client-go/kubernetes/typed/apps/v1"
	client "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

const (
	confirmTTL      = 30 * time.Second
	maxPreviews     = 32
	maxReplicas     = 10
	scopePath       = "/private-console/v1/"
	deploymentKind  = "deployment"
	statefulSetKind = "statefulset"
)

type scopedKube interface {
	deployments(context.Context, string) (*appsv1.DeploymentList, error)
	services(context.Context, string) (*core.ServiceList, error)
	events(context.Context, string) (*core.EventList, error)
	getDeployment(context.Context, string, string) (*appsv1.Deployment, error)
	getStatefulSet(context.Context, string, string) (*appsv1.StatefulSet, error)
	mutate(context.Context, workloadPlan, time.Time) error
}

type scopedOps struct {
	src        scopedKube
	now        func() time.Time
	namespaces []string
	grants     map[workloadGrant]bool
	mu         sync.Mutex
	pending    map[[32]byte]workloadPlan
}

type workloadGrant struct {
	kind, namespace, name, action string
}

type workloadPlan struct {
	Kind      string    `json:"kind"`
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

func newScopedOps(cfg *rest.Config, k client.CoreV1Interface, namespaces []string, deployments, workloads string, now func() time.Time) (*scopedOps, error) {
	a, err := apps.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return scopedWithClient(kubeScoped{k, a}, namespaces, deployments, workloads, now)
}

func scopedWithClient(src scopedKube, ns []string, deployments, workloads string, now func() time.Time) (*scopedOps, error) {
	g := &scopedOps{src: src, now: now, namespaces: slices.Clone(ns), grants: make(map[workloadGrant]bool), pending: make(map[[32]byte]workloadPlan)}
	if len(deployments)+len(workloads) > 8192 {
		return nil, errors.New("too many console grants")
	}
	for _, row := range grantRows(deployments) {
		space, target, _ := strings.Cut(row, "/")
		name, action, _ := strings.Cut(target, ":")
		if !g.addGrant(workloadGrant{deploymentKind, space, name, action}) {
			return nil, errors.New("expected distinct configured namespace/deployment:action grants in CONSOLE_WRITE_DEPLOYMENTS")
		}
	}
	for _, row := range grantRows(workloads) {
		space, target, _ := strings.Cut(row, "/")
		kind, operation, _ := strings.Cut(target, "/")
		name, action, _ := strings.Cut(operation, ":")
		if kind != statefulSetKind || !g.addGrant(workloadGrant{kind, space, name, action}) {
			return nil, errors.New("expected distinct configured namespace/statefulset/name:restart grants in CONSOLE_WRITE_WORKLOADS")
		}
	}
	return g, nil
}

func grantRows(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

func (g *scopedOps) addGrant(grant workloadGrant) bool {
	if len(g.grants) >= 64 || g.grants[grant] ||
		!slices.Contains(g.namespaces, grant.namespace) || strings.HasPrefix(grant.namespace, "kube-") ||
		grant.name == "clusterium-private-console" || len(validation.IsDNS1123Subdomain(grant.name)) != 0 ||
		!supportedWorkloadAction(grant.kind, grant.action) {
		return false
	}
	g.grants[grant] = true
	return true
}

func supportedWorkloadAction(kind, action string) bool {
	return (kind == deploymentKind && (action == "restart" || action == "scale")) || (kind == statefulSetKind && action == "restart")
}

func (g *scopedOps) allowed(kind, ns, name, action string) bool {
	return g.grants[workloadGrant{kind, ns, name, action}]
}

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
	p := workloadPlan{session: session, Kind: deploymentKind}
	fields := map[string]any{"kind": &p.Kind, "action": &p.Action, "name": &p.Name, "namespace": &p.Namespace, "replicas": &p.Replicas}
	if !actionFields(w, r, fields) || len(validation.IsDNS1123Label(p.Namespace)) != 0 || len(validation.IsDNS1123Subdomain(p.Name)) != 0 ||
		!supportedWorkloadAction(p.Kind, p.Action) || (p.Action == "restart" && fields["replicas"] == nil) ||
		(p.Action == "scale" && (p.Replicas < 1 || p.Replicas > maxReplicas)) {
		problem(w, "Invalid workload action", 400)
		return
	}
	if !g.allowed(p.Kind, p.Namespace, p.Name, p.Action) {
		actionProblem(w, "grant-required", "Action not enabled for this workload", 403)
		return
	}
	revision, err := g.getRevision(r.Context(), p)
	if err != nil {
		actionFailure(w, err)
		return
	}
	p.UID, p.Version, p.Current = revision.uid, revision.version, revision.replicas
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
		workloadPlan
		Confirmation string `json:"confirmation"`
	}{p, raw})
}

var (
	errWorkloadChanged = errors.New("workload unavailable or changed")
	errRestartStrategy = errors.New("StatefulSet restart requires nonpartitioned RollingUpdate")
)

type workloadRevision struct {
	uid, version string
	replicas     int32
}

func revisionOf(d meta.Object, p workloadPlan, replicas *int32) (workloadRevision, error) {
	if d.GetNamespace() != p.Namespace || d.GetName() != p.Name || d.GetDeletionTimestamp() != nil ||
		d.GetUID() == "" || d.GetResourceVersion() == "" || replicas == nil || *replicas < 0 {
		return workloadRevision{}, errWorkloadChanged
	}
	return workloadRevision{string(d.GetUID()), d.GetResourceVersion(), *replicas}, nil
}

func (g *scopedOps) getRevision(ctx context.Context, p workloadPlan) (workloadRevision, error) {
	switch p.Kind {
	case deploymentKind:
		d, err := g.src.getDeployment(ctx, p.Namespace, p.Name)
		if err != nil {
			return workloadRevision{}, err
		}
		if d == nil || (p.Action == "restart" && d.Spec.Paused) {
			return workloadRevision{}, errWorkloadChanged
		}
		return revisionOf(d, p, d.Spec.Replicas)
	case statefulSetKind:
		d, err := g.src.getStatefulSet(ctx, p.Namespace, p.Name)
		if err != nil {
			return workloadRevision{}, err
		}
		if d == nil {
			return workloadRevision{}, errWorkloadChanged
		}
		revision, err := revisionOf(d, p, d.Spec.Replicas)
		if err != nil {
			return workloadRevision{}, err
		}
		strategy := d.Spec.UpdateStrategy
		if strategy.Type != appsv1.RollingUpdateStatefulSetStrategyType ||
			(strategy.RollingUpdate != nil && strategy.RollingUpdate.Partition != nil && *strategy.RollingUpdate.Partition != 0) {
			return workloadRevision{}, errRestartStrategy
		}
		return revision, nil
	default:
		return workloadRevision{}, errWorkloadChanged
	}
}

func (g *scopedOps) remember(key [32]byte, p workloadPlan) bool {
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

func (g *scopedOps) take(key, session [32]byte) (workloadPlan, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.pending[key]
	if !ok || p.session != session {
		return workloadPlan{}, false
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
	if !ok || !g.allowed(p.Kind, p.Namespace, p.Name, p.Action) {
		problem(w, "Confirmation stale or unavailable", 409)
		return
	}
	revision, err := g.getRevision(r.Context(), p)
	if err != nil {
		actionFailure(w, err)
		return
	}
	if revision.uid != p.UID || revision.version != p.Version || revision.replicas != p.Current || !g.now().Before(p.Expires) {
		problem(w, "Workload changed; review again", 409)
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

	slog.InfoContext(r.Context(), "console workload request", "kind", p.Kind, "action", p.Action, "namespace", p.Namespace, "name", p.Name, "requestedReplicas", p.Replicas, "accepted", err == nil)
	if err != nil {
		actionFailure(w, err)
		return
	}
	reply(w, map[string]any{"accepted": true, "kind": p.Kind, "action": p.Action, "namespace": p.Namespace, "name": p.Name, "replicas": p.Replicas})
}

func actionProblem(w http.ResponseWriter, code, message string, status int) {
	w.Header().Set("X-Clusterium-Action-Error", code)
	problem(w, message, status)
}

func actionFailure(w http.ResponseWriter, err error) {
	switch {
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		actionProblem(w, "rbac-denied", "Kubernetes denied the console operation", 403)
	case errors.Is(err, errRestartStrategy):
		actionProblem(w, "restart-strategy", "StatefulSet restart requires nonpartitioned RollingUpdate", 409)
	case errors.Is(err, errWorkloadChanged) || apierrors.IsNotFound(err) || apierrors.IsConflict(err) || apierrors.IsInvalid(err):
		problem(w, "Workload changed; review again", 409)
	default:
		problem(w, "Operation not confirmed; check the workload before retrying", 502)
	}
}
