package discovery

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"

	"github.com/tnqbao/clusterium/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
)

type resourceSpec struct {
	gvr        schema.GroupVersionResource
	namespaced bool
}

var builtinResources = []resourceSpec{
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "nodes"}, namespaced: false},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}, namespaced: false},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "events"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"}, namespaced: true},
}

var optionalAllowlist = []struct {
	group      string
	versions   []string
	resource   string
	namespaced bool
}{
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1beta1"}, resource: "gateways", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1beta1"}, resource: "httproutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1beta1"}, resource: "grpcroutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1alpha2"}, resource: "tcproutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1alpha2"}, resource: "tlsroutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1alpha2"}, resource: "udproutes", namespaced: true},
	{group: "argoproj.io", versions: []string{"v1alpha1"}, resource: "rollouts", namespaced: true},
}

// Engine watches allowlisted Kubernetes resources via dynamic SharedIndexInformers.
type Engine struct {
	client    dynamic.Interface
	api       discovery.DiscoveryInterface
	namespace string
	upsert    func(model.Entity)
	remove    func(string)
	log       *slog.Logger

	mu        sync.RWMutex
	informers map[string]cache.SharedIndexInformer
	tracked   map[string]bool
	errors    atomic.Uint64
}

// New constructs a discovery Engine with injected dynamic and discovery clients.
func New(
	client dynamic.Interface,
	api discovery.DiscoveryInterface,
	namespace string,
	upsert func(model.Entity),
	remove func(string),
	log *slog.Logger,
) *Engine {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	tracked := make(map[string]bool, len(builtinResources))
	for _, r := range builtinResources {
		tracked[r.gvr.Resource] = false
	}
	return &Engine{
		client:    client,
		api:       api,
		namespace: namespace,
		upsert:    upsert,
		remove:    remove,
		log:       log,
		informers: make(map[string]cache.SharedIndexInformer),
		tracked:   tracked,
	}
}

// Run starts informers for all available allowlisted resources and blocks until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) error {
	if ctx == nil {
		return errors.New("discovery: context is required")
	}
	if e.client == nil {
		return errors.New("discovery: dynamic client is required")
	}

	specs := e.resolveResources()
	active := make(map[string]cache.SharedIndexInformer, len(specs))

	for _, spec := range specs {
		inf := e.newInformer(ctx, spec)
		active[spec.gvr.Resource] = inf
	}

	e.mu.Lock()
	for name, inf := range active {
		e.tracked[name] = false
		e.informers[name] = inf
	}
	e.mu.Unlock()

	var wg sync.WaitGroup
	for name, inf := range active {
		wg.Add(1)
		go func(resource string, informer cache.SharedIndexInformer) {
			defer wg.Done()
			e.log.Debug("starting informer", "resource", resource, "namespace", e.namespace)
			informer.Run(ctx.Done())
		}(name, inf)
	}

	wg.Wait()
	return nil
}

// Status returns a snapshot of cache sync readiness per tracked resource.
func (e *Engine) Status() map[string]bool {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := maps.Clone(e.tracked)
	for name, inf := range e.informers {
		out[name] = inf.HasSynced()
	}
	return out
}

// Errors returns the cumulative count of discovery and watch/normalize errors.
func (e *Engine) Errors() uint64 {
	return e.errors.Load()
}

func (e *Engine) resolveResources() []resourceSpec {
	if e.api == nil {
		return slicesCopy(builtinResources)
	}

	_, lists, err := e.api.ServerGroupsAndResources()
	if err != nil {
		e.errors.Add(1)
		e.log.Warn("discovery server resources error", "err", err)
	}
	if len(lists) == 0 {
		return slicesCopy(builtinResources)
	}

	available := make(map[string]map[string]struct{}, len(lists))
	for _, list := range lists {
		if list == nil {
			continue
		}
		resSet := make(map[string]struct{}, len(list.APIResources))
		for _, ar := range list.APIResources {
			if ar.Name == "secrets" {
				continue
			}
			resSet[ar.Name] = struct{}{}
		}
		available[list.GroupVersion] = resSet
	}

	var specs []resourceSpec
	for _, r := range builtinResources {
		if hasResource(available, r.gvr.Group, r.gvr.Version, r.gvr.Resource) {
			specs = append(specs, r)
			continue
		}
		if r.gvr.Resource == "horizontalpodautoscalers" && hasResource(available, "autoscaling", "v1", "horizontalpodautoscalers") {
			specs = append(specs, resourceSpec{
				gvr:        schema.GroupVersionResource{Group: "autoscaling", Version: "v1", Resource: "horizontalpodautoscalers"},
				namespaced: r.namespaced,
			})
			continue
		}
		e.log.Info("resource absent from discovery, skipping informer", "resource", r.gvr.Resource)
	}

	for _, opt := range optionalAllowlist {
		for _, ver := range opt.versions {
			if hasResource(available, opt.group, ver, opt.resource) {
				specs = append(specs, resourceSpec{
					gvr:        schema.GroupVersionResource{Group: opt.group, Version: ver, Resource: opt.resource},
					namespaced: opt.namespaced,
				})
				break
			}
		}
	}

	return specs
}

func hasResource(available map[string]map[string]struct{}, group, version, resource string) bool {
	gv := schema.GroupVersion{Group: group, Version: version}.String()
	resSet, ok := available[gv]
	if !ok {
		return false
	}
	_, exists := resSet[resource]
	return exists
}

func (e *Engine) newInformer(ctx context.Context, spec resourceSpec) cache.SharedIndexInformer {
	lw := &cache.ListWatch{
		ListFunc: func(opts metav1.ListOptions) (runtime.Object, error) {
			return e.resourceClient(spec).List(ctx, opts)
		},
		WatchFunc: func(opts metav1.ListOptions) (watch.Interface, error) {
			return e.resourceClient(spec).Watch(ctx, opts)
		},
	}

	inf := cache.NewSharedIndexInformer(lw, &unstructured.Unstructured{}, 0, cache.Indexers{})

	if err := inf.SetTransform(scrubUnstructured); err != nil {
		e.errors.Add(1)
		e.log.Warn("failed to set informer transform", "resource", spec.gvr.Resource, "err", err)
	}

	if err := inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
		e.errors.Add(1)
		e.log.Warn("informer watch error", "resource", spec.gvr.Resource, "err", err)
	}); err != nil {
		e.errors.Add(1)
		e.log.Warn("failed to set watch error handler", "resource", spec.gvr.Resource, "err", err)
	}

	if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			e.handleUpsert(obj)
		},
		UpdateFunc: func(_, newObj any) {
			e.handleUpsert(newObj)
		},
		DeleteFunc: func(obj any) {
			e.handleDelete(obj)
		},
	}); err != nil {
		e.errors.Add(1)
		e.log.Warn("failed to add event handler", "resource", spec.gvr.Resource, "err", err)
	}

	return inf
}

func (e *Engine) resourceClient(spec resourceSpec) dynamic.ResourceInterface {
	ri := e.client.Resource(spec.gvr)
	if spec.namespaced && e.namespace != "" {
		return ri.Namespace(e.namespace)
	}
	return ri
}

func (e *Engine) handleUpsert(obj any) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		e.errors.Add(1)
		e.log.Warn("unexpected object type in upsert handler")
		return
	}
	if e.namespace != "" && u.GetKind() == "Namespace" && u.GetName() != e.namespace {
		return
	}
	entity, err := Normalize(u)
	if err != nil {
		e.errors.Add(1)
		e.log.Warn("normalize object failed", "kind", u.GetKind(), "name", u.GetName(), "err", err)
		return
	}
	if e.upsert != nil {
		e.upsert(entity)
	}
}

func (e *Engine) handleDelete(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		e.errors.Add(1)
		e.log.Warn("unexpected object type in delete handler")
		return
	}
	if e.namespace != "" && u.GetKind() == "Namespace" && u.GetName() != e.namespace {
		return
	}
	uid := string(u.GetUID())
	if uid != "" && e.remove != nil {
		e.remove(uid)
	}
}

// scrubUnstructured strips sensitive or bulky fields before storing objects in the informer cache.
func scrubUnstructured(obj any) (any, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return obj, nil
	}

	u.SetManagedFields(nil)

	if ann := u.GetAnnotations(); len(ann) > 0 {
		if hint, exists := ann[assetAnnotationKey]; exists {
			u.SetAnnotations(map[string]string{assetAnnotationKey: hint})
		} else {
			u.SetAnnotations(nil)
		}
	}

	switch u.GetKind() {
	case "Pod":
		scrubPodSpec(u.Object, "spec")
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "Rollout":
		scrubPodSpec(u.Object, "spec", "template", "spec")
	case "CronJob":
		scrubPodSpec(u.Object, "spec", "jobTemplate", "spec", "template", "spec")
	case "Event":
		unstructured.RemoveNestedField(u.Object, "message")
		unstructured.RemoveNestedField(u.Object, "note")
	}

	return u, nil
}

func scrubPodSpec(obj map[string]any, path ...string) {
	rawSpec, ok, _ := unstructured.NestedFieldNoCopy(obj, path...)
	if !ok {
		return
	}
	specMap, ok := rawSpec.(map[string]any)
	if !ok {
		return
	}
	delete(specMap, "volumes")
	for _, key := range []string{"containers", "initContainers", "ephemeralContainers"} {
		raw, ok := specMap[key].([]any)
		if !ok {
			continue
		}
		for _, item := range raw {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			delete(cm, "env")
			delete(cm, "envFrom")
			delete(cm, "args")
			delete(cm, "command")
		}
	}
}

func slicesCopy(in []resourceSpec) []resourceSpec {
	out := make([]resourceSpec, len(in))
	copy(out, in)
	return out
}
