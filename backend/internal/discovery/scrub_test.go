package discovery

import (
	"reflect"
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/tools/cache"
)

func TestProjectionRejectsUnexpectedKinds(t *testing.T) {
	for _, kind := range []string{"Secret", "ConfigMap", "", "Unknown"} {
		u := &unstructured.Unstructured{Object: map[string]any{
			"kind": kind, "metadata": map[string]any{"uid": "uid", "name": "name"},
			"data": map[string]any{"unexpectedField": "projection-fixture"},
		}}
		if _, err := projectEntity(u); err == nil {
			t.Errorf("projectEntity accepted kind %q", kind)
		}
	}
	if _, err := projectEntity((*unstructured.Unstructured)(nil)); err == nil {
		t.Fatal("accepted nil object")
	}
}

func TestProjectionPreservesCacheIdentityAndIsolatesCallbacks(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{
			"name": "pod", "namespace": "ns", "uid": "uid", "resourceVersion": "7",
			"labels":      map[string]any{"app": "api"},
			"annotations": map[string]any{"unrelated": "never retain"},
		},
		"spec": map[string]any{"containers": []any{map[string]any{
			"name": "api", "image": "app:v1", "env": []any{map[string]any{"name": "TOKEN", "value": "never retain"}},
		}}},
		"status": map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True", "message": "never retain"}}},
	}}
	obj, err := projectEntity(u)
	if err != nil {
		t.Fatal(err)
	}
	c := obj.(*cachedEntity)
	if !reflect.DeepEqual(c.ObjectMeta, metav1.ObjectMeta{Name: "pod", Namespace: "ns", UID: "uid", ResourceVersion: "7"}) {
		t.Fatalf("unexpected key metadata: %+v", c.ObjectMeta)
	}
	key, err := cache.MetaNamespaceKeyFunc(c)
	if err != nil || key != "ns/pod" {
		t.Fatalf("key=%q err=%v", key, err)
	}
	again, err := projectEntity(c)
	if err != nil || again != c {
		t.Fatal("projection must be idempotent")
	}
	eng := New(nil, nil, "", func(e model.Entity) {
		e.Labels["app"] = "mutated"
		e.Containers[0].Image = "mutated"
		*e.Ready = false
	}, nil, nil)
	eng.handleUpsert(c)
	if c.entity.Labels["app"] != "api" || c.entity.Containers[0].Image != "app:v1" || !*c.entity.Ready {
		t.Fatal("callback mutated informer cache")
	}
	copy := c.DeepCopyObject().(*cachedEntity)
	copy.entity.Labels["app"] = "mutated"
	if c.entity.Labels["app"] != "api" {
		t.Fatal("deep copy aliases informer cache")
	}
}
