package discovery

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"
)

func TestDedicatedAgentBindingIsClosedDuringWatchRecovery(t *testing.T) {
	var writes atomic.Int32
	e := NewConfigured(nil, nil, "apps", func(model.Entity) { writes.Add(1) }, func(string) { writes.Add(1) }, nil, Options{AgentNamespace: "system", MaxAgentPods: 3})
	first, second := watch.NewRaceFreeFake(), watch.NewRaceFreeFake()
	relist, allow := make(chan struct{}), make(chan struct{})
	attempts := 0
	resource := &testResourceClient{
		listFn: func(ctx context.Context, _ metav1.ListOptions) (*unstructured.UnstructuredList, error) {
			attempts++
			if attempts == 1 {
				return controllerList("100", "", agentPod("system", "agent-1", "old", false)), nil
			}
			if attempts == 2 {
				close(relist)
				select {
				case <-allow:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return controllerList("200", "", agentPod("system", "agent-1", "new", false)), nil
		},
		watchFn: func(_ context.Context, opts metav1.ListOptions) (watch.Interface, error) {
			if opts.ResourceVersion == "100" {
				return first, nil
			}
			return second, nil
		},
	}
	controller := testController(e, resource, 3)
	controller.private = true
	e.controllers[agentPodController] = controller
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- controller.run(ctx) }()
	bind := func(uid string) bool { return e.BindAgentPod("agent-1", uid, "worker", "agent") }
	waitForCondition(t, time.Second, func() bool { return bind("old") })
	first.Stop()
	select {
	case <-relist:
	case <-ctx.Done():
		t.Fatal("watch close did not start relist")
	}
	if bind("old") || e.Status()[agentPodController] {
		t.Fatal("stale identity remains accepted during relist")
	}
	close(allow)
	waitForCondition(t, time.Second, func() bool { return bind("new") })
	if bind("old") || e.BindAgentPod("wrong", "new", "worker", "agent") {
		t.Fatal("unexpected stale or wrong identity")
	}
	terminating := agentPod("system", "agent-1", "new", true)
	terminating.SetResourceVersion("201")
	second.Modify(terminating)
	waitForCondition(t, time.Second, func() bool { return !bind("new") })
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("controller did not stop")
	}
	if writes.Load() != 0 || e.Status()[agentPodController] || e.budget.used.Load() != 0 {
		t.Fatal("identity controller leaked data, readiness or budget")
	}
}

func TestDedicatedAgentBindingOverflowRejectsBeforeWatch(t *testing.T) {
	e := NewConfigured(nil, nil, "apps", nil, nil, nil, Options{AgentNamespace: "system", MaxAgentPods: 1})
	resource := &testResourceClient{
		listFn: func(context.Context, metav1.ListOptions) (*unstructured.UnstructuredList, error) {
			return controllerList("10", "", agentPod("system", "agent-1", "one", false), agentPod("system", "agent-2", "two", false)), nil
		},
		watchFn: func(context.Context, metav1.ListOptions) (watch.Interface, error) {
			t.Fatal("watch should not start with an incomplete inventory")
			return nil, nil
		},
	}
	c := testController(e, resource, 1)
	c.private = true
	e.controllers[agentPodController] = c
	if err := c.run(t.Context()); !errors.Is(err, errCapacity) {
		t.Fatalf("expected capacity rejection: %v", err)
	}
	if e.CapacityRejected() != 1 || e.Errors() != 1 || e.Status()[agentPodController] || e.budget.used.Load() != 0 {
		t.Fatal("overflow did not reject exactly once and release budget")
	}
}
