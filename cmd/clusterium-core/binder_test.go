package main

import (
	"log/slog"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestScrubAgentPodStripsUnrelatedData(t *testing.T) {
	pod := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Pod",
			"metadata": map[string]any{
				"uid":                        "pod-uid-1",
				"name":                       "agent-1",
				"namespace":                  "clusterium-system",
				"resourceVersion":            "42",
				"deletionTimestamp":          "2026-01-01T00:00:00Z",
				"deletionGracePeriodSeconds": int64(30),
				"annotations":                map[string]any{"secret": "value"},
				"labels":                     map[string]any{"app": "agent"},
				"managedFields":              []any{map[string]any{"manager": "kubelet"}},
				"ownerReferences":            []any{map[string]any{"uid": "ds-1"}},
			},
			"spec": map[string]any{
				"nodeName":           "node-1",
				"serviceAccountName": "clusterium-agent",
				"containers":         []any{map[string]any{"name": "agent", "env": []any{map[string]any{"name": "TOKEN"}}}},
				"volumes":            []any{map[string]any{"name": "varlog"}},
			},
			"status": map[string]any{
				"phase":             "Running",
				"podIP":             "10.0.0.5",
				"conditions":        []any{map[string]any{"type": "Ready"}},
				"containerStatuses": []any{map[string]any{"name": "agent"}},
			},
		},
	}

	out, err := scrubAgentPod(pod)
	if err != nil {
		t.Fatalf("scrubAgentPod error: %v", err)
	}
	scrubbed, ok := out.(*unstructured.Unstructured)
	if !ok {
		t.Fatalf("expected *unstructured.Unstructured, got %T", out)
	}

	if scrubbed.GetUID() != "pod-uid-1" ||
		scrubbed.GetName() != "agent-1" ||
		scrubbed.GetNamespace() != "clusterium-system" ||
		scrubbed.GetResourceVersion() != "42" {
		t.Fatalf("missing required metadata fields: %+v", scrubbed.Object["metadata"])
	}
	if scrubbed.GetDeletionTimestamp() == nil {
		t.Fatal("expected deletionTimestamp to be preserved")
	}
	if gp, ok, _ := unstructured.NestedInt64(scrubbed.Object, "metadata", "deletionGracePeriodSeconds"); !ok || gp != 30 {
		t.Fatalf("expected deletionGracePeriodSeconds=30, got %d (ok=%v)", gp, ok)
	}

	for _, stripped := range [][]string{
		{"metadata", "annotations"},
		{"metadata", "labels"},
		{"metadata", "managedFields"},
		{"metadata", "ownerReferences"},
		{"spec", "containers"},
		{"spec", "volumes"},
		{"status", "podIP"},
		{"status", "conditions"},
		{"status", "containerStatuses"},
	} {
		if _, exists, _ := unstructured.NestedFieldNoCopy(scrubbed.Object, stripped...); exists {
			t.Fatalf("expected %v to be stripped", stripped)
		}
	}

	if node, _, _ := unstructured.NestedString(scrubbed.Object, "spec", "nodeName"); node != "node-1" {
		t.Fatalf("expected nodeName node-1, got %q", node)
	}
	if sa, _, _ := unstructured.NestedString(scrubbed.Object, "spec", "serviceAccountName"); sa != "clusterium-agent" {
		t.Fatalf("expected serviceAccountName clusterium-agent, got %q", sa)
	}
	if phase, _, _ := unstructured.NestedString(scrubbed.Object, "status", "phase"); phase != "Running" {
		t.Fatalf("expected phase Running, got %q", phase)
	}

	// Verify scrubbed pod without deletionTimestamp binds in agentPodBinder.
	unstructured.RemoveNestedField(scrubbed.Object, "metadata", "deletionTimestamp")
	unstructured.RemoveNestedField(scrubbed.Object, "metadata", "deletionGracePeriodSeconds")

	binder := newAgentPodBinder(nil, "clusterium-system", slog.New(slog.DiscardHandler))
	binder.upsert(scrubbed)
	if !binder.Bind("pod-uid-1", "node-1", "clusterium-agent") {
		t.Fatal("expected scrubbed running pod to bind")
	}
}

func TestAgentPodBinderBoundedCache(t *testing.T) {
	binder := newAgentPodBinderWithLimit(nil, "clusterium-system", 2, slog.New(slog.DiscardHandler))

	makePod := func(uid, node string) *unstructured.Unstructured {
		return &unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "v1",
				"kind":       "Pod",
				"metadata": map[string]any{
					"uid":       uid,
					"name":      "agent-" + uid,
					"namespace": "clusterium-system",
				},
				"spec": map[string]any{
					"nodeName":           node,
					"serviceAccountName": "clusterium-agent",
				},
				"status": map[string]any{
					"phase": "Running",
				},
			},
		}
	}

	binder.upsert(makePod("uid-1", "node-1"))
	binder.upsert(makePod("uid-2", "node-2"))
	if binder.Dropped() != 0 {
		t.Fatalf("expected 0 dropped, got %d", binder.Dropped())
	}

	// Updating existing entry should not trigger eviction.
	binder.upsert(makePod("uid-2", "node-2"))
	if binder.Dropped() != 0 {
		t.Fatalf("expected 0 dropped after update, got %d", binder.Dropped())
	}

	// Inserting third entry evicts oldest (uid-1).
	binder.upsert(makePod("uid-3", "node-3"))
	if binder.Dropped() != 1 {
		t.Fatalf("expected 1 dropped, got %d", binder.Dropped())
	}
	if binder.Bind("uid-1", "node-1", "clusterium-agent") {
		t.Fatal("expected evicted uid-1 to fail bind")
	}
	if !binder.Bind("uid-2", "node-2", "clusterium-agent") || !binder.Bind("uid-3", "node-3", "clusterium-agent") {
		t.Fatal("expected uid-2 and uid-3 to remain bound")
	}

	// Deleting frees a slot so next insert does not evict.
	binder.delete(makePod("uid-3", "node-3"))
	binder.upsert(makePod("uid-4", "node-4"))
	if binder.Dropped() != 1 {
		t.Fatalf("expected dropped count to stay 1, got %d", binder.Dropped())
	}
	if !binder.Bind("uid-2", "node-2", "clusterium-agent") || !binder.Bind("uid-4", "node-4", "clusterium-agent") {
		t.Fatal("expected uid-2 and uid-4 to be bound")
	}
}
