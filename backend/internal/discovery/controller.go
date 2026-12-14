package discovery

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/cache"
)

const (
	listPageSize    = 32
	listPageTimeout = 15 * time.Second
	listTimeout     = 5 * time.Minute
	watchTimeout    = int64(300)
	retryDelay      = time.Second
)

// resourceController has one synchronous consumer per resource. The watch is
// read only when the previous callback has returned, avoiding a growing FIFO
// or notification buffer. A relist is staged separately from the live inventory.
type resourceController struct {
	engine     *Engine
	client     dynamic.ResourceInterface
	resource   string
	ready      atomic.Bool
	mu         sync.RWMutex
	current    *inventory
	maxObjects int
	maxBytes   int
	done       <-chan struct{}
	private    bool
}

func newResourceController(e *Engine, spec resourceSpec) *resourceController {
	return &resourceController{
		engine: e, client: e.resourceClient(spec), resource: spec.gvr.Resource,
		current:    newInventory(maxResourceObjects, maxResourceBytes, e.budget),
		maxObjects: maxResourceObjects, maxBytes: maxResourceBytes,
	}
}

func newAgentPodController(e *Engine, namespace string, limit int) *resourceController {
	if limit <= 0 || limit > maxResourceObjects {
		limit = maxResourceObjects
	}
	return &resourceController{
		engine: e, resource: agentPodController, private: true,
		client:     e.client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "pods"}).Namespace(namespace),
		current:    newInventory(limit, maxResourceBytes, e.budget),
		maxObjects: limit, maxBytes: maxResourceBytes,
	}
}

func (c *resourceController) watchActive() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.watchActiveLocked()
}

func (c *resourceController) watchActiveLocked() bool {
	if !c.ready.Load() || c.done == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *resourceController) bindAgent(namespace, name, uid, node, serviceAccount string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.watchActiveLocked() {
		return false
	}
	entry, ok := c.current.entries[namespace+"/"+name]
	if !ok {
		return false
	}
	pod := entry.object.entity
	return pod.Kind == "Pod" && pod.Namespace == namespace && pod.UID == uid &&
		pod.Phase == "Running" && !pod.Terminating && pod.NodeName == node && pod.ServiceAccount == serviceAccount
}

func (c *resourceController) project(obj any) (any, error) {
	if c.private {
		return projectAgentPod(obj)
	}
	return projectEntity(obj)
}

func (c *resourceController) run(ctx context.Context) error {
	defer func() {
		c.ready.Store(false)
		c.mu.Lock()
		c.current.release()
		c.mu.Unlock()
	}()
	for ctx.Err() == nil {
		err := c.syncAndWatch(ctx)
		c.ready.Store(false)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, errCapacity) {
			c.engine.errors.Add(1)
			c.engine.capacityRejected.Add(1)
			return err
		}
		// Even a clean watch close may hide intermediate transitions during
		// relist. Count the interruption, not an invented number of lost events.
		c.engine.errors.Add(1)
		if err != nil {
			c.engine.log.Warn("discovery list/watch interrupted", "resource", c.resource, "error", err)
		}
		timer := time.NewTimer(retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func (c *resourceController) syncAndWatch(ctx context.Context) error {
	next, rv, err := c.list(ctx)
	if err != nil {
		return err
	}
	adopted := false
	defer func() {
		if !adopted {
			next.release()
		}
	}()
	timeout := watchTimeout
	watchCtx, cancel := context.WithTimeout(ctx, time.Duration(watchTimeout+10)*time.Second)
	defer cancel()
	stream, err := c.client.Watch(watchCtx, metav1.ListOptions{ResourceVersion: rv, TimeoutSeconds: &timeout, AllowWatchBookmarks: true})
	if err != nil {
		return fmt.Errorf("open watch: %w", err)
	}
	defer stream.Stop()
	defer c.ready.Store(false)
	if watchCtx.Err() != nil {
		return watchCtx.Err()
	}
	c.replace(next)
	adopted = true
	c.mu.Lock()
	c.done = watchCtx.Done()
	c.ready.Store(true)
	c.mu.Unlock()
	for {
		select {
		case <-watchCtx.Done():
			return watchCtx.Err()
		case event, ok := <-stream.ResultChan():
			if !ok {
				return nil
			}
			if watchCtx.Err() != nil {
				return watchCtx.Err()
			}
			if err := c.apply(event); err != nil {
				return err
			}
		}
	}
}

// list uses server-side pagination with a bounded staging inventory. It never
// publishes a partial snapshot, including when a continuation expires.
func (c *resourceController) list(ctx context.Context) (*inventory, string, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	next := newInventory(c.maxObjects, c.maxBytes, c.engine.budget)
	complete := false
	defer func() {
		if !complete {
			next.release()
		}
	}()
	opts := metav1.ListOptions{Limit: listPageSize}
	var rv string
	for page := 0; page <= c.maxObjects; page++ {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		token, pageRV, err := c.readPage(ctx, opts, next, rv)
		if err != nil {
			return nil, "", err
		}
		rv = pageRV
		if token == "" {
			complete = true
			return next, rv, nil
		}
		if token == opts.Continue {
			return nil, "", errors.New("discovery: repeated list continuation")
		}
		opts.Continue = token
	}
	return nil, "", errCapacity
}

// readPage holds a shared slot through response decoding and projection, not
// only the HTTP request, so at most two raw LIST pages are being processed.
func (c *resourceController) readPage(ctx context.Context, opts metav1.ListOptions, next *inventory, expectedRV string) (string, string, error) {
	select {
	case c.engine.listSlots <- struct{}{}:
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
	defer func() { <-c.engine.listSlots }()
	pageCtx, cancel := context.WithTimeout(ctx, listPageTimeout)
	defer cancel()
	result, err := c.client.List(pageCtx, opts)
	if err != nil {
		return "", "", fmt.Errorf("list page: %w", err)
	}
	if result == nil {
		return "", "", errors.New("discovery: nil list response")
	}
	if len(result.Items) > listPageSize {
		return "", "", errCapacity
	}
	rv := result.GetResourceVersion()
	if rv == "" {
		return "", "", errors.New("discovery: list missing resource version")
	}
	if expectedRV != "" && expectedRV != rv {
		return "", "", errors.New("discovery: inconsistent list resource version")
	}
	for idx := range result.Items {
		if pageCtx.Err() != nil {
			return "", "", pageCtx.Err()
		}
		obj, err := c.project(&result.Items[idx])
		if err != nil {
			return "", "", err
		}
		key, err := cache.MetaNamespaceKeyFunc(obj)
		if err != nil {
			return "", "", err
		}
		if _, exists := next.entries[key]; exists {
			return "", "", errors.New("discovery: duplicate object in paginated list")
		}
		if _, err := next.put(obj.(*cachedEntity)); err != nil {
			return "", "", err
		}
	}
	return result.GetContinue(), rv, nil
}

func (c *resourceController) replace(next *inventory) {
	c.mu.Lock()
	old := c.current
	c.current = next
	c.mu.Unlock()
	defer old.release()
	if c.private {
		return
	}
	for _, key := range old.keys() {
		prev := old.entries[key].object
		cur, exists := next.entries[key]
		if !exists || cur.object.UID != prev.UID {
			c.engine.handleDelete(prev)
		}
	}
	for _, key := range next.keys() {
		cur := next.entries[key].object
		prev, exists := old.entries[key]
		if exists && sameVersion(prev.object, cur) {
			continue
		}
		c.engine.handleUpsert(cur)
	}
}

func sameVersion(a, b *cachedEntity) bool {
	return a.UID == b.UID && a.ResourceVersion != "" && a.ResourceVersion == b.ResourceVersion
}

func (c *resourceController) apply(event watch.Event) error {
	switch event.Type {
	case watch.Bookmark:
		return nil
	case watch.Error:
		return errors.New("discovery: watch returned error; relist required")
	case watch.Added, watch.Modified, watch.Deleted:
	default:
		return errors.New("discovery: unsupported watch event")
	}
	projected, err := c.project(event.Object)
	if err != nil {
		return err
	}
	obj := projected.(*cachedEntity)
	key, err := cache.MetaNamespaceKeyFunc(obj)
	if err != nil {
		return err
	}
	if obj.Name == "" || obj.UID == "" {
		return errors.New("discovery: missing watch object identity")
	}
	c.mu.Lock()
	prev, exists := c.current.entries[key]
	if event.Type == watch.Deleted {
		if exists && prev.object.UID == obj.UID {
			c.current.remove(key)
		}
		c.mu.Unlock()
		if !c.private && exists && prev.object.UID == obj.UID {
			c.engine.handleDelete(prev.object)
		}
		return nil
	}
	if exists && sameVersion(prev.object, obj) {
		c.mu.Unlock()
		return nil
	}
	_, err = c.current.put(obj)
	if err != nil {
		c.ready.Store(false)
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if !c.private {
		if exists && prev.object.UID != obj.UID {
			c.engine.handleDelete(prev.object)
		}
		c.engine.handleUpsert(obj)
	}
	return nil
}

func (c *resourceController) getByKey(key string) (any, bool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.current.entries[key]
	if !ok {
		return nil, false, nil
	}
	return entry.object.DeepCopyObject(), true, nil
}
