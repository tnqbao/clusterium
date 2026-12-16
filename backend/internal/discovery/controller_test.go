package discovery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
)

type testResourceClient struct {
	dynamic.ResourceInterface
	listFn  func(context.Context, metav1.ListOptions) (*unstructured.UnstructuredList, error)
	watchFn func(context.Context, metav1.ListOptions) (watch.Interface, error)
}

func (f *testResourceClient) List(ctx context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	return f.listFn(ctx, opts)
}
func (f *testResourceClient) Watch(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
	return f.watchFn(ctx, opts)
}

func controllerPod(name, uid, rv string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": name, "namespace": "ns", "uid": uid, "resourceVersion": rv},
		"spec":     map[string]any{"nodeName": "node-a"},
	}}
}

func controllerList(rv, token string, objs ...*unstructured.Unstructured) *unstructured.UnstructuredList {
	list := &unstructured.UnstructuredList{}
	list.SetResourceVersion(rv)
	list.SetContinue(token)
	for _, obj := range objs {
		list.Items = append(list.Items, *obj.DeepCopy())
	}
	return list
}

func testController(e *Engine, client dynamic.ResourceInterface, limit int) *resourceController {
	return &resourceController{engine: e, client: client, resource: "pods", current: newInventory(limit, maxResourceBytes, e.budget), maxObjects: limit, maxBytes: maxResourceBytes}
}

func TestControllerPaginatedListUsesConsistentVersion(t *testing.T) {
	e := New(nil, nil, "", nil, nil, nil)
	var tokens []string
	client := &testResourceClient{listFn: func(_ context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
		if opts.Limit != listPageSize {
			t.Fatalf("unexpected list limit: %d", opts.Limit)
		}
		tokens = append(tokens, opts.Continue)
		switch opts.Continue {
		case "":
			return controllerList("100", "page2", controllerPod("a", "a1", "98")), nil
		case "page2":
			return controllerList("100", "", controllerPod("b", "b1", "99")), nil
		default:
			t.Fatalf("unexpected continuation: %q", opts.Continue)
			return nil, nil
		}
	}}
	c := testController(e, client, 2)
	next, rv, err := c.list(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer next.release()
	if rv != "100" || len(next.entries) != 2 || !reflect.DeepEqual(tokens, []string{"", "page2"}) {
		t.Fatalf("unexpected snapshot rv=%q count=%d tokens=%v", rv, len(next.entries), tokens)
	}
}

func TestControllerFailedListNeverPublishesPartialSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name     string
		second   *unstructured.UnstructuredList
		err      error
		capacity bool
	}{
		{name: "expired", err: apierrors.NewResourceExpired("expired")},
		{name: "missing version", second: controllerList("", "", controllerPod("b", "b1", "99"))},
		{name: "changed version", second: controllerList("101", "", controllerPod("b", "b1", "99"))},
		{name: "duplicate", second: controllerList("100", "", controllerPod("a", "a1", "99"))},
		{name: "overflow", second: controllerList("100", "", controllerPod("b", "b1", "99")), capacity: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			callbacks := 0
			e := New(nil, nil, "", func(model.Entity) { callbacks++ }, func(string) { callbacks++ }, nil)
			client := &testResourceClient{listFn: func(_ context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
				if opts.Continue == "" {
					return controllerList("100", "page2", controllerPod("a", "a1", "98")), nil
				}
				return tc.second, tc.err
			}}
			limit := 2
			if tc.capacity {
				limit = 1
			}
			c := testController(e, client, limit)
			err := c.syncAndWatch(context.Background())
			if err == nil || errors.Is(err, errCapacity) != tc.capacity || c.ready.Load() || callbacks != 0 || e.budget.used.Load() != 0 || len(c.current.entries) != 0 {
				t.Fatalf("partial publication or incorrect error: err=%v callbacks=%d bytes=%d", err, callbacks, e.budget.used.Load())
			}
		})
	}
}

func TestControllerWatchIdentityAndRelistReconciliation(t *testing.T) {
	var changes []string
	e := New(nil, nil, "", func(x model.Entity) { changes = append(changes, "up:"+x.UID) }, func(uid string) { changes = append(changes, "del:"+uid) }, nil)
	c := testController(e, nil, 2)
	defer func() { c.current.release() }()
	for _, ev := range []watch.Event{
		{Type: watch.Added, Object: controllerPod("a", "old", "1")},
		{Type: watch.Modified, Object: controllerPod("a", "old", "1")},
		{Type: watch.Added, Object: controllerPod("a", "new", "2")},
		{Type: watch.Deleted, Object: controllerPod("a", "old", "3")},
		{Type: watch.Added, Object: controllerPod("b", "b1", "4")},
	} {
		if err := c.apply(ev); err != nil {
			t.Fatal(err)
		}
	}
	next := newInventory(2, maxResourceBytes, e.budget)
	projected, err := projectEntity(controllerPod("a", "new", "2"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = next.put(projected.(*cachedEntity)); err != nil {
		t.Fatal(err)
	}
	c.replace(next)
	want := []string{"up:old", "del:old", "up:new", "up:b1", "del:b1"}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("changes=%v want=%v", changes, want)
	}
	if len(c.current.entries) != 1 || e.budget.used.Load() != int64(c.current.bytes) {
		t.Fatal("inventory budget not reconciled")
	}
}

func TestControllerWatchOverflowFailsClosed(t *testing.T) {
	var changes []string
	e := New(nil, nil, "", func(x model.Entity) { changes = append(changes, x.UID) }, nil, nil)
	stream := watch.NewRaceFreeFake()
	client := &testResourceClient{
		listFn: func(context.Context, metav1.ListOptions) (*unstructured.UnstructuredList, error) {
			return controllerList("100", "", controllerPod("a", "a1", "99")), nil
		},
		watchFn: func(_ context.Context, opts metav1.ListOptions) (watch.Interface, error) {
			if opts.ResourceVersion != "100" {
				t.Errorf("watch version=%q", opts.ResourceVersion)
			}
			return stream, nil
		},
	}
	c := testController(e, client, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.run(ctx) }()
	waitForCondition(t, time.Second, c.ready.Load)
	stream.Add(controllerPod("b", "b1", "101"))
	select {
	case err := <-done:
		if !errors.Is(err, errCapacity) {
			t.Fatalf("err=%v", err)
		}
	case <-ctx.Done():
		t.Fatal("controller did not stop on capacity exhaustion")
	}
	if c.ready.Load() || e.Errors() != 1 || !reflect.DeepEqual(changes, []string{"a1"}) || e.budget.used.Load() != 0 {
		t.Fatalf("overflow state ready=%v errors=%d changes=%v bytes=%d", c.ready.Load(), e.Errors(), changes, e.budget.used.Load())
	}
}

func TestCachedEntityBytesIncludesMetadata(t *testing.T) {
	obj := &cachedEntity{
		ObjectMeta: metav1.ObjectMeta{Name: "pod", Namespace: "ns", UID: "u", ResourceVersion: "42"},
		entity:     model.Entity{UID: "u", PodFailure: "error"},
	}
	const metadataBytes = 3 + 2 + 1 + 2
	want := model.EstimatedEntityBytes(obj.entity) + metadataBytes
	if got := cachedEntityBytes(obj); got != want {
		t.Fatalf("cachedEntityBytes = %d; want %d", got, want)
	}
}

func TestInventoryLimitsAndGlobalReservation(t *testing.T) {
	pod := func(name string) *cachedEntity {
		t.Helper()
		x, err := projectEntity(controllerPod(name, name, "1"))
		if err != nil {
			t.Fatal(err)
		}
		return x.(*cachedEntity)
	}
	a, b := pod("a"), pod("b")
	budget := &inventoryBudget{limit: int64(cachedEntityBytes(a))}
	first := newInventory(10, maxResourceBytes, budget)
	second := newInventory(10, maxResourceBytes, budget)
	defer first.release()
	defer second.release()
	if _, err := first.put(a); err != nil {
		t.Fatal(err)
	}
	if _, err := second.put(b); !errors.Is(err, errCapacity) {
		t.Fatalf("global limit err=%v", err)
	}
	first.remove("ns/a")
	if _, err := second.put(b); err != nil {
		t.Fatal(err)
	}
	big := pod("b")
	big.entity.AssetHint = strings.Repeat("x", maxObjectBytes)
	if _, err := second.put(big); !errors.Is(err, errCapacity) {
		t.Fatalf("object limit err=%v", err)
	}
	if second.entries["ns/b"].object != b || budget.used.Load() != int64(cachedEntityBytes(b)) {
		t.Fatal("failed update modified inventory or budget")
	}
}

func TestControllerWatchInterruptionRelistsBeforeReady(t *testing.T) {
	var changes []string
	var mu sync.Mutex
	e := New(nil, nil, "", func(x model.Entity) {
		mu.Lock()
		defer mu.Unlock()
		changes = append(changes, "up:"+x.UID)
	}, func(uid string) {
		mu.Lock()
		defer mu.Unlock()
		changes = append(changes, "del:"+uid)
	}, nil)
	first, second := watch.NewRaceFreeFake(), watch.NewRaceFreeFake()
	relisting := make(chan struct{})
	allowRelist := make(chan struct{})
	listCalls, watchCalls := 0, 0
	client := &testResourceClient{
		listFn: func(ctx context.Context, _ metav1.ListOptions) (*unstructured.UnstructuredList, error) {
			listCalls++
			if listCalls == 1 {
				return controllerList("100", "", controllerPod("a", "a1", "99")), nil
			}
			close(relisting)
			select {
			case <-allowRelist:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return controllerList("200", "", controllerPod("b", "b1", "199")), nil
		},
		watchFn: func(_ context.Context, opts metav1.ListOptions) (watch.Interface, error) {
			watchCalls++
			if watchCalls == 1 {
				if opts.ResourceVersion != "100" {
					t.Errorf("first watch rv=%q", opts.ResourceVersion)
				}
				return first, nil
			}
			if opts.ResourceVersion != "200" {
				t.Errorf("second watch rv=%q", opts.ResourceVersion)
			}
			return second, nil
		},
	}
	c := testController(e, client, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.run(ctx) }()
	waitForCondition(t, time.Second, c.ready.Load)
	first.Error(&metav1.Status{Status: metav1.StatusFailure, Code: 410, Reason: metav1.StatusReasonExpired})
	select {
	case <-relisting:
	case <-ctx.Done():
		t.Fatal("watch interruption did not trigger a relist")
	}
	if c.ready.Load() {
		t.Fatal("controller reported ready during relist")
	}
	close(allowRelist)
	waitForCondition(t, time.Second, c.ready.Load)
	mu.Lock()
	got := append([]string(nil), changes...)
	mu.Unlock()
	if !reflect.DeepEqual(got, []string{"up:a1", "del:a1", "up:b1"}) {
		t.Fatalf("changes=%v", got)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("controller failed to cancel")
	}
	if c.ready.Load() || e.Errors() != 1 || e.budget.used.Load() != 0 {
		t.Fatal("unexpected shutdown state")
	}
}
