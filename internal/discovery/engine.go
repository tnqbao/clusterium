package discovery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"

	"github.com/tnqbao/clusterium/internal/model"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
)

// OptionalAPIs describes the extra API groups explicitly enabled by the operator.
type OptionalAPIs struct {
	Gateway  bool
	Rollouts bool
}

// Options defines discovery policy and the scope of verified agent identity.
type Options struct {
	Optional       OptionalAPIs
	AgentNamespace string
	MaxAgentPods   int
}

const agentPodController = "agent_pods"

// Engine watches allowlisted Kubernetes resources via bounded dynamic list/watch controllers.
type Engine struct {
	client         dynamic.Interface
	api            discovery.DiscoveryInterface
	namespace      string
	optional       OptionalAPIs
	agentNamespace string
	maxAgentPods   int
	upsert         func(model.Entity)
	remove         func(string)
	log            *slog.Logger

	mu               sync.RWMutex
	controllers      map[string]*resourceController
	running          atomic.Bool
	budget           *inventoryBudget
	listSlots        chan struct{}
	tracked          map[string]bool
	errors           atomic.Uint64
	metricsAvailable atomic.Bool
	capacityRejected atomic.Uint64
}

// New constructs a discovery Engine with only standard resources enabled.
func New(
	client dynamic.Interface,
	api discovery.DiscoveryInterface,
	namespace string,
	upsert func(model.Entity),
	remove func(string),
	log *slog.Logger,
) *Engine {
	return NewConfigured(client, api, namespace, upsert, remove, log, Options{})
}

// NewWithOptionalAPIs constructs an Engine with explicit optional API permissions.
func NewWithOptionalAPIs(
	client dynamic.Interface, api discovery.DiscoveryInterface, namespace string,
	upsert func(model.Entity), remove func(string), log *slog.Logger, optional OptionalAPIs,
) *Engine {
	return NewConfigured(client, api, namespace, upsert, remove, log, Options{Optional: optional})
}

// NewConfigured constructs an Engine using a fixed discovery and agent binding scope.
func NewConfigured(
	client dynamic.Interface,
	api discovery.DiscoveryInterface,
	namespace string,
	upsert func(model.Entity),
	remove func(string),
	log *slog.Logger,
	options Options,
) *Engine {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	tracked := make(map[string]bool, len(builtinResources))
	for _, r := range builtinResources {
		tracked[r.gvr.Resource] = false
	}
	if options.AgentNamespace != "" && namespace != "" && options.AgentNamespace != namespace {
		tracked[agentPodController] = false
	}
	return &Engine{
		client:         client,
		api:            api,
		namespace:      namespace,
		optional:       options.Optional,
		agentNamespace: options.AgentNamespace,
		maxAgentPods:   options.MaxAgentPods,
		upsert:         upsert,
		remove:         remove,
		log:            log,
		controllers:    make(map[string]*resourceController),
		tracked:        tracked,
		budget:         &inventoryBudget{limit: maxDiscoveryBytes},
		listSlots:      make(chan struct{}, 2),
	}
}

// Run starts one bounded controller per allowlisted resource. Capacity exhaustion
// cancels discovery and returns an error rather than publishing a partial inventory.
func (e *Engine) Run(ctx context.Context) error {
	if ctx == nil {
		return errors.New("discovery: context is required")
	}
	if e.client == nil {
		return errors.New("discovery: dynamic client is required")
	}
	if !e.running.CompareAndSwap(false, true) {
		return errors.New("discovery: engine already started")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	specs, metricsAvailable := e.resolveResources(ctx)
	e.metricsAvailable.Store(metricsAvailable)
	e.mu.Lock()
	for _, spec := range specs {
		name := spec.gvr.Resource
		e.tracked[name] = false
		e.controllers[name] = newResourceController(e, spec)
	}
	if _, dedicated := e.tracked[agentPodController]; dedicated {
		e.controllers[agentPodController] = newAgentPodController(e, e.agentNamespace, e.maxAgentPods)
	}
	e.mu.Unlock()

	var wg sync.WaitGroup
	errs := make(chan error, 1)
	for name, controller := range e.controllers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.log.Debug("starting discovery controller", "resource", name, "namespace", e.namespace)
			if err := controller.run(ctx); err != nil {
				select {
				case errs <- fmt.Errorf("discovery %s: %w", name, err):
				default:
				}
				cancel()
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}

// Status reports whether each controller has reconciled a complete list and
// currently has an active watch. A failed/reconnecting controller is not ready.
func (e *Engine) Status() map[string]bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := maps.Clone(e.tracked)
	for name, controller := range e.controllers {
		out[name] = controller.watchActive()
	}
	return out
}

// BindAgentPod checks the same active watch used for readiness; it never
// authorizes from stale state while discovery is interrupted or relisting.
func (e *Engine) BindAgentPod(name, uid, node, serviceAccount string) bool {
	if e.agentNamespace == "" || name == "" || uid == "" || node == "" || serviceAccount == "" {
		return false
	}
	controllerName := "pods"
	if e.namespace != "" && e.namespace != e.agentNamespace {
		controllerName = agentPodController
	}
	e.mu.RLock()
	controller := e.controllers[controllerName]
	e.mu.RUnlock()
	return controller != nil && controller.bindAgent(e.agentNamespace, name, uid, node, serviceAccount)
}

// Errors counts discovery failures, watch interruptions and capacity rejection.
func (e *Engine) Errors() uint64 {
	return e.errors.Load()
}

// CapacityRejected counts fail-closed inventory limit rejections.
func (e *Engine) CapacityRejected() uint64 {
	return e.capacityRejected.Load()
}

// MetricsAvailable reports whether the optional metrics.k8s.io/v1beta1 API was present in discovery.
func (e *Engine) MetricsAvailable() bool {
	return e.metricsAvailable.Load()
}

func (e *Engine) resourceClient(spec resourceSpec) dynamic.ResourceInterface {
	ri := e.client.Resource(spec.gvr)
	if spec.namespaced && e.namespace != "" {
		return ri.Namespace(e.namespace)
	}
	return ri
}

func (e *Engine) handleUpsert(obj any) {
	cached, ok := obj.(*cachedEntity)
	if !ok || cached == nil {
		e.errors.Add(1)
		e.log.Warn("unexpected object type in upsert handler")
		return
	}
	if e.namespace != "" && cached.entity.ResourceKind == "Namespace" && cached.Name != e.namespace {
		return
	}
	if e.upsert != nil {
		e.upsert(copyEntity(cached.entity))
	}
}

func (e *Engine) handleDelete(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	cached, ok := obj.(*cachedEntity)
	if !ok || cached == nil {
		e.errors.Add(1)
		e.log.Warn("unexpected object type in delete handler")
		return
	}
	if e.namespace != "" && cached.entity.ResourceKind == "Namespace" && cached.Name != e.namespace {
		return
	}
	if cached.UID != "" && e.remove != nil {
		e.remove(string(cached.UID))
	}
}
