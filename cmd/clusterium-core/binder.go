package main

import (
	"container/list"
	"context"
	"log/slog"
	"sync"
	"sync/atomic"

	discengine "github.com/tnqbao/clusterium/internal/discovery"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
)

type agentPodBinding struct {
	nodeName       string
	serviceAccount string
	phase          string
	terminating    bool
	elem           *list.Element
}

type agentPodBinder struct {
	client    dynamic.Interface
	namespace string
	maxPods   int
	log       *slog.Logger

	mu      sync.RWMutex
	pods    map[string]agentPodBinding
	order   *list.List
	dropped atomic.Uint64
}

func newAgentPodBinder(client dynamic.Interface, namespace string, log *slog.Logger) *agentPodBinder {
	return newAgentPodBinderWithLimit(client, namespace, defaultMaxEntities, log)
}

func newAgentPodBinderWithLimit(client dynamic.Interface, namespace string, maxPods int, log *slog.Logger) *agentPodBinder {
	if maxPods <= 0 {
		maxPods = defaultMaxEntities
	}
	return &agentPodBinder{
		client:    client,
		namespace: namespace,
		maxPods:   maxPods,
		log:       log,
		pods:      make(map[string]agentPodBinding),
		order:     list.New(),
	}
}

func (b *agentPodBinder) Run(ctx context.Context) {
	podsGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}
	lw := &cache.ListWatch{
		ListFunc: func(opts metav1.ListOptions) (runtime.Object, error) {
			return b.client.Resource(podsGVR).Namespace(b.namespace).List(ctx, opts)
		},
		WatchFunc: func(opts metav1.ListOptions) (watch.Interface, error) {
			return b.client.Resource(podsGVR).Namespace(b.namespace).Watch(ctx, opts)
		},
	}

	inf := cache.NewSharedIndexInformer(lw, &unstructured.Unstructured{}, 0, cache.Indexers{})
	if err := inf.SetTransform(scrubAgentPod); err != nil {
		b.log.Warn("failed to set agent pod binder transform", "err", err)
	}
	if err := inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
		b.log.Warn("agent pod binder watch error", "namespace", b.namespace, "err", err)
	}); err != nil {
		b.log.Warn("failed to set agent pod binder watch error handler", "err", err)
	}

	if _, err := inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    b.upsert,
		UpdateFunc: func(_, newObj any) { b.upsert(newObj) },
		DeleteFunc: b.delete,
	}); err != nil {
		b.log.Warn("failed to add agent pod binder event handler", "err", err)
	}

	inf.Run(ctx.Done())
}

func (b *agentPodBinder) upsert(obj any) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return
	}
	ent, err := discengine.Normalize(u)
	if err != nil || ent.UID == "" || ent.Kind != "Pod" {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if existing, exists := b.pods[ent.UID]; exists {
		existing.nodeName = ent.NodeName
		existing.serviceAccount = ent.ServiceAccount
		existing.phase = ent.Phase
		existing.terminating = ent.Terminating
		b.order.MoveToBack(existing.elem)
		b.pods[ent.UID] = existing
		return
	}

	if len(b.pods) >= b.maxPods {
		if front := b.order.Front(); front != nil {
			b.order.Remove(front)
			if oldestUID, ok := front.Value.(string); ok {
				delete(b.pods, oldestUID)
			}
			b.dropped.Add(1)
		}
	}

	elem := b.order.PushBack(ent.UID)
	b.pods[ent.UID] = agentPodBinding{
		nodeName:       ent.NodeName,
		serviceAccount: ent.ServiceAccount,
		phase:          ent.Phase,
		terminating:    ent.Terminating,
		elem:           elem,
	}
}

func (b *agentPodBinder) delete(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return
	}
	uid := string(u.GetUID())
	if uid == "" {
		return
	}

	b.mu.Lock()
	if entry, exists := b.pods[uid]; exists {
		b.order.Remove(entry.elem)
		delete(b.pods, uid)
	}
	b.mu.Unlock()
}

func (b *agentPodBinder) Bind(uid, node, sa string) bool {
	if uid == "" || node == "" || sa == "" {
		return false
	}
	b.mu.RLock()
	pod, ok := b.pods[uid]
	b.mu.RUnlock()
	if !ok {
		return false
	}
	return !pod.terminating &&
		pod.phase == "Running" &&
		pod.nodeName == node &&
		pod.serviceAccount == sa
}

func (b *agentPodBinder) Dropped() uint64 {
	return b.dropped.Load()
}

// scrubAgentPod strips all fields not needed for agent pod identity binding before informer caching.
func scrubAgentPod(obj any) (any, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return obj, nil
	}

	clean := make(map[string]any, 5)
	setIfNonEmpty(clean, "apiVersion", u.GetAPIVersion())
	setIfNonEmpty(clean, "kind", u.GetKind())

	if meta := scrubPodMetadata(u); len(meta) > 0 {
		clean["metadata"] = meta
	}
	if spec := scrubPodSpecFields(u.Object); len(spec) > 0 {
		clean["spec"] = spec
	}
	if phase, ok, _ := unstructured.NestedString(u.Object, "status", "phase"); ok && phase != "" {
		clean["status"] = map[string]any{"phase": phase}
	}

	return &unstructured.Unstructured{Object: clean}, nil
}

func scrubPodMetadata(u *unstructured.Unstructured) map[string]any {
	meta := make(map[string]any, 6)
	setIfNonEmpty(meta, "uid", string(u.GetUID()))
	setIfNonEmpty(meta, "name", u.GetName())
	setIfNonEmpty(meta, "namespace", u.GetNamespace())
	setIfNonEmpty(meta, "resourceVersion", u.GetResourceVersion())

	rawMeta, ok := u.Object["metadata"].(map[string]any)
	if !ok {
		return meta
	}
	if ts, exists := rawMeta["deletionTimestamp"]; exists {
		meta["deletionTimestamp"] = ts
	}
	if gp, exists := rawMeta["deletionGracePeriodSeconds"]; exists {
		meta["deletionGracePeriodSeconds"] = gp
	}
	return meta
}

func scrubPodSpecFields(obj map[string]any) map[string]any {
	spec := make(map[string]any, 2)
	if nodeName, ok, _ := unstructured.NestedString(obj, "spec", "nodeName"); ok && nodeName != "" {
		spec["nodeName"] = nodeName
	}
	if sa, ok, _ := unstructured.NestedString(obj, "spec", "serviceAccountName"); ok && sa != "" {
		spec["serviceAccountName"] = sa
	} else if sa, ok, _ := unstructured.NestedString(obj, "spec", "serviceAccount"); ok && sa != "" {
		spec["serviceAccount"] = sa
	}
	return spec
}

func setIfNonEmpty(dst map[string]any, key, value string) {
	if value != "" {
		dst[key] = value
	}
}
