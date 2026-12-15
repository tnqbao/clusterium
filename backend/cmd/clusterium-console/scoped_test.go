package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscaling "k8s.io/api/autoscaling/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	apps "k8s.io/client-go/kubernetes/typed/apps/v1"
)

const (
	scopeTestGrant        = "shop/api:scale,shop/api:restart"
	scaleAction           = `{"action":"scale","namespace":"shop","name":"api","replicas":4}`
	restartAction         = `{"action":"restart","namespace":"shop","name":"api"}`
	statefulRestartAction = `{"kind":"statefulset","action":"restart","namespace":"shop","name":"api"}`
	statefulGrant         = "shop/statefulset/api:restart"
)

type fakeScoped struct {
	target           *appsv1.Deployment
	stateful         *appsv1.StatefulSet
	getStatefulCount int
	wrote            []workloadPlan
	getCount         int
	afterGet         func()
	err              error
}

func demoDeployment() *appsv1.Deployment {
	replicas := int32(2)
	d := &appsv1.Deployment{ObjectMeta: meta.ObjectMeta{Name: "api", Namespace: "shop", UID: "a1", ResourceVersion: "72", Annotations: map[string]string{"description": "DO-NOT-LEAK"}}}
	d.Spec.Replicas = &replicas
	return d
}
func (f *fakeScoped) getDeployment(_ context.Context, _, _ string) (*appsv1.Deployment, error) {
	f.getCount++
	if f.afterGet != nil {
		f.afterGet()
	}
	return f.target, nil
}
func (f *fakeScoped) getStatefulSet(_ context.Context, _, _ string) (*appsv1.StatefulSet, error) {
	f.getStatefulCount++
	return f.stateful, f.err
}
func (f *fakeScoped) mutate(_ context.Context, p workloadPlan, _ time.Time) error {
	f.wrote = append(f.wrote, p)
	return f.err
}
func (f *fakeScoped) deployments(context.Context, string) (*appsv1.DeploymentList, error) {
	list := &appsv1.DeploymentList{}
	for i := 0; i < maxRows+3; i++ {
		list.Items = append(list.Items, *f.target)
	}
	return list, nil
}
func (f *fakeScoped) services(context.Context, string) (*core.ServiceList, error) {
	s := core.Service{ObjectMeta: meta.ObjectMeta{Name: "api", Namespace: "shop"}}
	s.Spec.ExternalName = "DO-NOT-LEAK"
	s.Spec.Ports = make([]core.ServicePort, 17)
	s.Spec.Ports[0] = core.ServicePort{Port: 443, Protocol: core.ProtocolTCP}
	return &core.ServiceList{Items: []core.Service{s}}, nil
}
func (f *fakeScoped) events(context.Context, string) (*core.EventList, error) {
	e := core.Event{ObjectMeta: meta.ObjectMeta{Name: "event", Namespace: "shop"}, InvolvedObject: core.ObjectReference{Kind: "Deployment", Name: "api", Namespace: "shop"}, Message: "DO-NOT-LEAK", Reason: "ScalingReplicaSet", Type: "Normal", Count: 1}
	other := e
	other.InvolvedObject.Kind = "Secret"
	other.InvolvedObject.Name = "DO-NOT-LEAK"
	return &core.EventList{ListMeta: meta.ListMeta{Continue: "next"}, Items: []core.Event{e, other}}, nil
}

type scopedFixture struct {
	ops     *scopedOps
	kube    *fakeScoped
	now     time.Time
	enabled bool
}

func newScopedFixture(t *testing.T, grants string) *scopedFixture {
	t.Helper()
	return newWorkloadFixture(t, grants, "")
}
func newWorkloadFixture(t *testing.T, deployments, workloads string) *scopedFixture {
	t.Helper()
	replicas := int32(2)
	d := &appsv1.StatefulSet{ObjectMeta: meta.ObjectMeta{Name: "api", Namespace: "shop", UID: "stateful-uid", ResourceVersion: "42"},
		Spec: appsv1.StatefulSetSpec{Replicas: &replicas, UpdateStrategy: appsv1.StatefulSetUpdateStrategy{Type: appsv1.RollingUpdateStatefulSetStrategyType}}}
	f := &scopedFixture{now: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), enabled: true, kube: &fakeScoped{target: demoDeployment(), stateful: d}}
	var err error
	f.ops, err = scopedWithClient(f.kube, []string{"shop", "kube-system"}, deployments, workloads, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *scopedFixture) hasAdmin(r *http.Request) bool {
	c, err := r.Cookie("admin")
	return f.enabled && err == nil && c.Value != "viewer"
}
func (f *scopedFixture) requireSameOrigin(r *http.Request) bool {
	return r.Header.Get("Origin") == "https://test.invalid"
}
func (f *scopedFixture) withAdmin(r *http.Request, fn func() error) (bool, error) {
	if !f.hasAdmin(r) {
		return false, nil
	}
	return true, fn()
}

func (f *scopedFixture) req(method, path, body, token, origin string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, scopePath+path, strings.NewReader(body))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Clusterium-Console", "1")
	if token != "" {
		r.AddCookie(&http.Cookie{Name: "admin", Value: token})
	}
	if !f.ops.serve(w, r, f, "admin") {
		w.WriteHeader(404)
	}
	return w
}

func (f *scopedFixture) post(path, body string) *httptest.ResponseRecorder {
	return f.req("POST", "actions/"+path, body, "session", "https://test.invalid")
}

func (f *scopedFixture) preview(t *testing.T, body string) string {
	t.Helper()
	r := f.post("prepare", body)
	var result struct {
		Confirmation    string
		UID             string
		ResourceVersion string
		CurrentReplicas int
		Replicas        int
		ExpiresAt       time.Time
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || result.UID != "a1" || result.ResourceVersion != "72" || result.CurrentReplicas != 2 || len(result.Confirmation) != 64 || result.ExpiresAt.Sub(f.now) != confirmTTL || strings.Contains(r.Body.String(), "DO-NOT-LEAK") {
		t.Fatalf("bad preview %d: %s", r.Code, r.Body)
	}
	return fmt.Sprintf(`{"confirmation":"%s"}`, result.Confirmation)
}

func TestScopedAuthorizationAndStrictRequests(t *testing.T) {
	for _, grants := range []string{"*", "shop/*:restart", "other/api:scale", "kube-system/dns:scale", "shop/clusterium-private-console:restart", "shop/api:any", "shop/api:restart,shop/api:restart", "shop/api:restart,"} {
		if _, err := scopedWithClient(nil, []string{"shop", "kube-system"}, grants, "", time.Now); err == nil {
			t.Errorf("accepted %q", grants)
		}
	}
	if f := newScopedFixture(t, ""); f.post("prepare", scaleAction).Code != 403 || f.kube.getCount != 0 {
		t.Fatal("writes enabled by default")
	}
	f := newScopedFixture(t, "shop/api:scale")
	for _, in := range []string{
		restartAction, strings.Replace(scaleAction, "shop", "other", 1), strings.Replace(scaleAction, "api", "web", 1), strings.Replace(scaleAction, "api", "../api", 1),
		strings.Replace(scaleAction, "4", "0", 1), strings.Replace(scaleAction, "4", "11", 1), strings.Replace(scaleAction, "4", "null", 1),
		strings.Replace(scaleAction, "4", "-1", 1), strings.Replace(scaleAction, "4", "2.5", 1), strings.Replace(scaleAction, "4", "4,\"replicas\":5", 1),
		strings.Replace(scaleAction, "4", "4,\"Replicas\":1", 1), strings.Replace(scaleAction, "4", "4,\"patch\":{}", 1), scaleAction + " {}",
		strings.Replace(scaleAction, "scale", "restart", 1), strings.Repeat(" ", 1025) + scaleAction,
	} {
		if r := f.post("prepare", in); r.Code != 400 && r.Code != 403 {
			t.Errorf("invalid request accepted %q: %d", in, r.Code)
		}
	}
	for _, r := range []*httptest.ResponseRecorder{
		f.req("POST", "actions/prepare", scaleAction, "", "https://test.invalid"),
		f.req("POST", "actions/prepare", scaleAction, "viewer", "https://test.invalid"),
		f.req("POST", "actions/prepare", scaleAction, "session", "https://foreign.invalid"),
		f.req("POST", "actions/prepare", scaleAction, "session", ""),
		f.req("GET", "namespaces/other/deployments", "", "session", ""),
		f.req("GET", "namespaces/shop/events", "", "viewer", ""),
		f.req("GET", "namespaces/shop/services", "", "", ""),
	} {
		if r.Code != 403 {
			t.Errorf("expected 403, got %d", r.Code)
		}
	}
	if f.kube.getCount != 0 || len(f.kube.wrote) != 0 {
		t.Fatal("called adapter before validation")
	}
}

func TestScopedOneUseConfirmation(t *testing.T) {
	for _, body := range []string{restartAction, scaleAction} {
		f := newScopedFixture(t, scopeTestGrant)
		c := f.preview(t, body)
		if len(f.kube.wrote) != 0 {
			t.Fatal("preview mutated")
		}
		if f.req("POST", "actions/confirm", c, "other", "https://test.invalid").Code != 409 ||
			f.req("POST", "actions/confirm", c, "session", "https://foreign.invalid").Code != 403 ||
			f.post("confirm", strings.Replace(c, "}", ",\"replicas\":8}", 1)).Code != 400 {
			t.Fatal("incorrect invocation accepted")
		}
		if w := f.post("confirm", c); w.Code != 200 || len(f.kube.wrote) != 1 || !strings.Contains(w.Body.String(), `"accepted":true`) {
			t.Fatalf("confirm: %d %s", w.Code, w.Body)
		}
		if f.post("confirm", c).Code != 409 || len(f.kube.wrote) != 1 {
			t.Fatal("replay succeeded")
		}
	}
}

func TestScopedStaleConfirmationAndRevocation(t *testing.T) {
	for _, change := range []string{"uid", "revision", "desired", "terminating", "expired", "revoked", "elapsedDuringGet", "paused", "conflict"} {
		t.Run(change, func(t *testing.T) {
			f := newScopedFixture(t, scopeTestGrant)
			c := f.preview(t, restartAction)
			want, n := 409, 0
			switch change {
			case "uid":
				f.kube.target.UID = "b2"
			case "revision":
				f.kube.target.ResourceVersion = "73"
			case "desired":
				*f.kube.target.Spec.Replicas = 3
			case "terminating":
				f.kube.target.DeletionTimestamp = &meta.Time{Time: f.now}
			case "expired":
				f.now = f.now.Add(confirmTTL)
			case "elapsedDuringGet":
				f.kube.afterGet = func() { f.now = f.now.Add(confirmTTL) }
			case "revoked":
				want = 403
				f.kube.afterGet = func() { f.enabled = false }
			case "paused":
				f.kube.target.Spec.Paused = true
			case "conflict":
				n = 1
				f.kube.err = apierrors.NewConflict(schema.GroupResource{Group: "apps", Resource: "deployments"}, "api", errors.New("DO-NOT-LEAK"))
			}
			if w := f.post("confirm", c); w.Code != want || len(f.kube.wrote) != n || strings.Contains(w.Body.String(), "DO-NOT-LEAK") {
				t.Fatalf("got %d %s, %d writes", w.Code, w.Body, len(f.kube.wrote))
			}
		})
	}
}
func TestScopedReadsBoundedAndScrubbed(t *testing.T) {
	f := newScopedFixture(t, "shop/api:restart")
	for kind, want := range map[string]int{"deployments": maxRows, "services": 1, "events": 1} {
		r := f.req("GET", "namespaces/shop/"+kind, "", "session", "")
		var out struct {
			Items     []map[string]any
			Truncated bool
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || !out.Truncated || len(out.Items) != want || strings.Contains(r.Body.String(), "DO-NOT-LEAK") {
			t.Fatalf("%s: %d", kind, r.Code)
		}
		if kind == "deployments" && (out.Items[0]["canRestart"] != true || out.Items[0]["canScale"] != false) {
			t.Fatal("wrong grants")
		}
		if kind == "services" && len(out.Items[0]["ports"].([]any)) != 16 {
			t.Fatal("ports not bounded")
		}
	}
}
func TestScopedPreviewBoundedAndConcurrent(t *testing.T) {
	f := newScopedFixture(t, scopeTestGrant)
	for i := 0; i < maxPreviews; i++ {
		f.preview(t, scaleAction)
	}
	if f.post("prepare", scaleAction).Code != 429 {
		t.Fatal("overflow allowed")
	}
	f.now = f.now.Add(confirmTTL)
	c := f.preview(t, scaleAction)
	var wg sync.WaitGroup
	replies := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Go(func() { replies <- f.post("confirm", c).Code })
	}
	wg.Wait()
	close(replies)
	successes := 0
	for status := range replies {
		if status == 200 {
			successes++
		} else if status != 409 {
			t.Fatalf("duplicate: %d", status)
		}
	}
	if len(f.kube.wrote) != 1 || successes != 1 {
		t.Fatal("concurrent replay succeeded")
	}
}

type typedDeployments struct {
	apps.DeploymentInterface
	patch []byte
	scale *autoscaling.Scale
}
type typedApps struct {
	apps.AppsV1Interface
	d *typedDeployments
	s *typedStatefulSets
}

func (a typedApps) Deployments(ns string) apps.DeploymentInterface {
	if ns != "shop" {
		panic("wrong namespace")
	}
	return a.d
}
func (a *typedDeployments) UpdateScale(_ context.Context, name string, s *autoscaling.Scale, _ meta.UpdateOptions) (*autoscaling.Scale, error) {
	if name != "api" {
		panic("wrong resource")
	}
	a.scale = s
	return s, nil
}
func (a *typedDeployments) Patch(_ context.Context, name string, typ types.PatchType, b []byte, _ meta.PatchOptions, sub ...string) (*appsv1.Deployment, error) {
	if name != "api" || typ != types.MergePatchType || len(sub) != 0 {
		panic("unexpected patch target")
	}
	a.patch = bytes.Clone(b)
	return nil, nil
}
func TestScopedNarrowWrites(t *testing.T) {
	d := &typedDeployments{}
	k := kubeScoped{apps: typedApps{d: d}}
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	p := workloadPlan{Kind: deploymentKind, Action: "restart", Namespace: "shop", Name: "api", UID: "a1", Version: "72", Replicas: 4}
	if err := k.mutate(t.Context(), p, now); err != nil {
		t.Fatal(err)
	}
	want := []byte(`{"metadata":{"resourceVersion":"72","uid":"a1"},"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"2026-10-01T00:00:00Z"}}}}}`)
	if !bytes.Equal(d.patch, want) || d.scale != nil {
		t.Fatalf("unexpected patch %s", d.patch)
	}
	d.patch = nil
	p.Action = "scale"
	if err := k.mutate(t.Context(), p, now); err != nil {
		t.Fatal(err)
	}
	scale := &autoscaling.Scale{ObjectMeta: meta.ObjectMeta{Name: "api", Namespace: "shop", UID: "a1", ResourceVersion: "72"}, Spec: autoscaling.ScaleSpec{Replicas: 4}}
	if !reflect.DeepEqual(d.scale, scale) || d.patch != nil {
		t.Fatal("not a narrow CAS scale update")
	}
}

type typedStatefulSets struct {
	apps.StatefulSetInterface
	patch []byte
}

func (a typedApps) StatefulSets(ns string) apps.StatefulSetInterface {
	if ns != "shop" {
		panic("wrong StatefulSet namespace")
	}
	return a.s
}
func (s *typedStatefulSets) Patch(_ context.Context, name string, typ types.PatchType, b []byte, options meta.PatchOptions, sub ...string) (*appsv1.StatefulSet, error) {
	if name != "api" || typ != types.MergePatchType || options.FieldManager != "clusterium-console" || len(sub) != 0 {
		panic("unexpected StatefulSet patch target")
	}
	s.patch = bytes.Clone(b)
	return nil, nil
}

func TestStatefulSetRestartRequiresIndependentExactGrant(t *testing.T) {
	for _, grant := range []string{
		"*", "shop/api:restart", "shop/statefulset/*:restart", "shop/statefulset/api:scale",
		"shop/deployment/api:restart", "other/statefulset/api:restart", "kube-system/statefulset/api:restart",
		"shop/statefulset/clusterium-private-console:restart", statefulGrant + "," + statefulGrant,
	} {
		if _, err := scopedWithClient(nil, []string{"shop", "kube-system"}, "", grant, time.Now); err == nil {
			t.Errorf("accepted invalid workload grant %q", grant)
		}
	}
	for _, grant := range []string{"", scopeTestGrant} {
		f := newWorkloadFixture(t, grant, "")
		got := f.post("prepare", statefulRestartAction)
		if got.Code != 403 || got.Header().Get("X-Clusterium-Action-Error") != "grant-required" || f.kube.getStatefulCount != 0 {
			t.Fatal("absent StatefulSet grant must reject before Kubernetes", got.Code)
		}
	}
	f := newWorkloadFixture(t, "", statefulGrant)
	if r := f.post("prepare", restartAction); r.Code != 403 {
		t.Fatal("StatefulSet grant did not reject same-named Deployment", r.Code)
	}
	for _, body := range []string{
		strings.Replace(statefulRestartAction, "restart", "scale", 1),
		strings.Replace(statefulRestartAction, `"kind":"statefulset"`, `"kind":"statefulset","kind":"deployment"`, 1),
		strings.Replace(statefulRestartAction, `"kind":"statefulset"`, `"kind":"daemonset"`, 1),
		strings.Replace(statefulRestartAction, `"kind":"statefulset"`, `"kind":"statefulset","replicas":2`, 1),
	} {
		if r := f.post("prepare", body); r.Code != 400 {
			t.Fatal("invalid StatefulSet action accepted", r.Code)
		}
	}
	for _, r := range []*httptest.ResponseRecorder{
		f.req("POST", "actions/prepare", statefulRestartAction, "viewer", "https://test.invalid"),
		f.req("POST", "actions/prepare", statefulRestartAction, "session", "https://other.invalid"),
	} {
		if r.Code != 403 {
			t.Fatal("StatefulSet action escaped admin and origin gates", r.Code)
		}
	}
	if f.kube.getCount != 0 || f.kube.getStatefulCount != 0 {
		t.Fatal("denied request read Kubernetes")
	}
}

func statefulConfirmation(t *testing.T, r *httptest.ResponseRecorder) string {
	t.Helper()
	var result struct{ Confirmation string }
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || len(result.Confirmation) != 64 {
		t.Fatalf("bad StatefulSet preview %d: %s", r.Code, r.Body)
	}
	return fmt.Sprintf(`{"confirmation":"%s"}`, result.Confirmation)
}

func TestStatefulSetRestartConfirmsKindAndConditionalPatch(t *testing.T) {
	f := newWorkloadFixture(t, scopeTestGrant, statefulGrant)
	preview := f.post("prepare", statefulRestartAction)
	if len(f.kube.wrote) != 0 || f.kube.getStatefulCount != 1 {
		t.Fatal("preview was not a single non-mutating StatefulSet read")
	}
	var p workloadPlan
	if json.Unmarshal(preview.Body.Bytes(), &p) != nil || p.Kind != statefulSetKind || p.UID != "stateful-uid" ||
		p.Version != "42" || p.Replicas != 2 || p.Current != 2 {
		t.Fatal("invalid StatefulSet preview", preview.Body.String())
	}
	token := statefulConfirmation(t, preview)
	result := f.post("confirm", token)
	if result.Code != 200 || !strings.Contains(result.Body.String(), `"kind":"statefulset"`) || len(f.kube.wrote) != 1 ||
		f.kube.wrote[0].Kind != statefulSetKind || f.kube.getCount != 0 || f.kube.getStatefulCount != 2 {
		t.Fatal("confirmation did not reach named StatefulSet only", result.Code)
	}
	if got := f.post("confirm", token); got.Code != 409 {
		t.Fatal("StatefulSet confirmation was reused", got.Code)
	}
	d, s := &typedDeployments{}, &typedStatefulSets{}
	k := kubeScoped{apps: typedApps{d: d, s: s}}
	if err := k.mutate(t.Context(), p, f.now); err != nil {
		t.Fatal(err)
	}
	want := []byte(`{"metadata":{"resourceVersion":"42","uid":"stateful-uid"},"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"2026-10-01T00:00:00Z"}}}}}`)
	if !bytes.Equal(s.patch, want) || d.patch != nil || d.scale != nil {
		t.Fatal("unexpected StatefulSet patch", string(s.patch))
	}
	p.Action = "scale"
	if err := k.mutate(t.Context(), p, f.now); err == nil {
		t.Fatal("StatefulSet adapter unexpectedly accepted scale")
	}
}

func TestStatefulSetRestartRejectsChangedOrNonRollingTarget(t *testing.T) {
	f := newWorkloadFixture(t, "", statefulGrant)
	f.kube.stateful.Spec.UpdateStrategy.Type = appsv1.OnDeleteStatefulSetStrategyType
	r := f.post("prepare", statefulRestartAction)
	if r.Code != 409 || r.Header().Get("X-Clusterium-Action-Error") != "restart-strategy" {
		t.Fatal("OnDelete rollout was not denied", r.Code)
	}
	f.kube.stateful.Spec.UpdateStrategy.Type = appsv1.RollingUpdateStatefulSetStrategyType
	partition := int32(1)
	f.kube.stateful.Spec.UpdateStrategy.RollingUpdate = &appsv1.RollingUpdateStatefulSetStrategy{Partition: &partition}
	if r := f.post("prepare", statefulRestartAction); r.Code != 409 {
		t.Fatal("partitioned rollout was not denied", r.Code)
	}
	partition = 0
	token := statefulConfirmation(t, f.post("prepare", statefulRestartAction))
	f.kube.stateful.UID = "replacement"
	if r := f.post("confirm", token); r.Code != 409 || len(f.kube.wrote) != 0 {
		t.Fatal("changed StatefulSet was not denied", r.Code)
	}
	f.kube.err = apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "statefulsets"}, "api", errors.New("fake RBAC"))
	if r := f.post("prepare", statefulRestartAction); r.Code != 403 || r.Header().Get("X-Clusterium-Action-Error") != "rbac-denied" {
		t.Fatal("Kubernetes denial lacks typed feedback", r.Code)
	}
}

func TestScopedBrowserGate(t *testing.T) {
	f := newScopedFixture(t, scopeTestGrant)
	c := testConsole(&fakePods{}, "https", time.Now)
	c.web, c.scoped, c.namespaces = &browserGate{}, f.ops, []string{"shop"}
	key, digest := adminSample(t)
	if c.web.admin.install(filepath.Join(t.TempDir(), "digest"), "", digest) != 204 {
		t.Fatal("could not install test verifier")
	}
	origin := c.origin.String()
	const prefix = "/ops" + scopePath
	const prepare = prefix + "actions/prepare"
	const confirm = prefix + "actions/confirm"
	if w := call(c, "POST", prepare, "", origin, scaleAction, nil); w.Code != 401 {
		t.Fatal("anonymous action", w.Code)
	}
	login := call(c, "POST", "/ops/auth/key", "", origin, `{"key":"`+key+`"}`, nil)
	if login.Code != 204 || len(login.Result().Cookies()) != 1 {
		t.Fatal("admin sign-in", login.Code)
	}
	cookie := login.Result().Cookies()[0]
	for _, kind := range []string{"deployments", "events", "services"} {
		if w := call(c, "GET", prefix+"namespaces/shop/"+kind, "", "", "", cookie); w.Code != 200 {
			t.Fatal(kind, w.Code)
		}
	}
	if w := call(c, "POST", prepare, "", "https://other.invalid", scaleAction, cookie); w.Code != 403 || f.kube.getCount != 0 {
		t.Fatal("cross-origin action", w.Code)
	}
	plan := func() string {
		t.Helper()
		w := call(c, "POST", prepare, "", origin, scaleAction, cookie)
		var p struct{ Confirmation string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Confirmation) != 64 {
			t.Fatal("prepare", w.Code)
		}
		return fmt.Sprintf(`{"confirmation":"%s"}`, p.Confirmation)
	}
	first := plan()
	if w := call(c, "POST", confirm, "", origin, first, cookie); w.Code != 200 || len(f.kube.wrote) != 1 {
		t.Fatal("expected exactly one approved fake mutation", w.Code)
	}
	second := plan()
	// Model a logout while the Kubernetes precondition re-read is in flight.
	f.kube.afterGet = func() {
		if w := call(c, "DELETE", "/ops/auth/key", "", origin, "", cookie); w.Code != 204 {
			t.Fatal("logout", w.Code)
		}
	}
	if w := call(c, "POST", confirm, "", origin, second, cookie); w.Code != 403 || len(f.kube.wrote) != 1 {
		t.Fatal("revocation during re-read did not prevent mutation", w.Code)
	}
	if w := call(c, "POST", prepare, "", origin, scaleAction, cookie); w.Code != 401 {
		t.Fatal("revoked session reused", w.Code)
	}
}
