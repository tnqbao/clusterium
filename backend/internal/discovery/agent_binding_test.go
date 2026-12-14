package discovery

import (
	"context"
	"errors"
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"
)

func agentPod(namespace, name, uid string, deleting bool) *unstructured.Unstructured {
	metadata := map[string]any{"namespace": namespace, "name": name, "uid": uid, "resourceVersion": uid}
	if deleting {
		metadata["deletionTimestamp"] = "2026-12-14T00:00:00Z"
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Pod", "metadata": metadata,
		"status": map[string]any{"phase": "Running"},
		"spec": map[string]any{"nodeName": "worker", "serviceAccountName": "agent",
			"containers": []any{map[string]any{"name": "app", "image": "discarded"}}},
	}}
}

func TestAgentBindingRequiresFreshControllerInventory(t *testing.T) {
	for _, watchNamespace := range []string{"", "apps"} {
		t.Run("watch="+watchNamespace, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			writes := 0
			engine := NewConfigured(nil, nil, watchNamespace,
				func(model.Entity) { writes++ }, func(string) { writes++ }, nil,
				Options{AgentNamespace: "system", MaxAgentPods: 2})
			key := "pods"
			if watchNamespace != "" {
				key = agentPodController
			}
			c := &resourceController{engine: engine, current: newInventory(2, maxResourceBytes, engine.budget),
				private: watchNamespace != "", done: ctx.Done()}
			engine.controllers[key] = c
			defer c.current.release()
			object := agentPod("system", "agent-1", "uid-1", false)
			if err := c.apply(watch.Event{Type: watch.Added, Object: object}); err != nil {
				t.Fatal(err)
			}
			bind := func(uid string) bool { return engine.BindAgentPod("agent-1", uid, "worker", "agent") }
			if bind("uid-1") || engine.Status()[key] {
				t.Fatal("unreconciled inventory authorizes")
			}
			c.ready.Store(true)
			if !bind("uid-1") || !engine.Status()[key] {
				t.Fatal("fresh matching Pod did not authorize")
			}
			if engine.BindAgentPod("agent-1", "uid-1", "other", "agent") ||
				engine.BindAgentPod("agent-1", "uid-1", "worker", "other") {
				t.Fatal("binding ignored identity")
			}
			if err := c.apply(watch.Event{Type: watch.Modified, Object: agentPod("system", "agent-1", "uid-2", false)}); err != nil {
				t.Fatal(err)
			}
			if err := c.apply(watch.Event{Type: watch.Deleted, Object: object}); err != nil || bind("uid-1") || !bind("uid-2") {
				t.Fatal("replacement identity or late delete was mishandled")
			}
			stop()
			if bind("uid-2") || engine.Status()[key] {
				t.Fatal("binding remained active after watch cancellation")
			}
			if watchNamespace != "" && writes != 0 {
				t.Fatal("scoped identity objects leaked into topology callbacks")
			}
		})
	}
}

func TestPrivateProjectionAndCapacityRejectionAreFailClosed(t *testing.T) {
	engine := NewConfigured(nil, nil, "apps", nil, nil, nil, Options{AgentNamespace: "system", MaxAgentPods: 1})
	c := &resourceController{engine: engine, current: newInventory(1, maxResourceBytes, engine.budget),
		private: true, done: t.Context().Done()}
	engine.controllers[agentPodController] = c
	defer c.current.release()
	if err := c.apply(watch.Event{Type: watch.Added, Object: agentPod("system", "agent-1", "uid", false)}); err != nil {
		t.Fatal(err)
	}
	c.ready.Store(true)
	if pod := c.current.entries["system/agent-1"].object.entity; len(pod.Containers) != 0 || len(pod.Labels) != 0 {
		t.Fatal("private identity projection retained extra fields")
	}
	err := c.apply(watch.Event{Type: watch.Added, Object: agentPod("system", "agent-2", "other-uid", false)})
	if !errors.Is(err, errCapacity) || engine.Status()[agentPodController] || engine.BindAgentPod("agent-1", "uid", "worker", "agent") {
		t.Fatal("capacity rejection did not close binding")
	}
}
