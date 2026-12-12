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
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
)

// Engine watches allowlisted Kubernetes resources via dynamic SharedIndexInformers.
type Engine struct {
	client    dynamic.Interface
	api       discovery.DiscoveryInterface
	namespace string
	upsert    func(model.Entity)
	remove    func(string)
	log       *slog.Logger

	mu               sync.RWMutex
	informers        map[string]cache.SharedIndexInformer
	tracked          map[string]bool
	errors           atomic.Uint64
	metricsAvailable atomic.Bool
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

	specs, metricsAvailable := e.resolveResources()
	e.metricsAvailable.Store(metricsAvailable)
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

// MetricsAvailable reports whether the optional metrics.k8s.io/v1beta1 API was present in discovery.
func (e *Engine) MetricsAvailable() bool {
	return e.metricsAvailable.Load()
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
