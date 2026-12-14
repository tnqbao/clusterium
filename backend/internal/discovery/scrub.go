package discovery

import (
	"errors"
	"maps"
	"slices"

	"github.com/tnqbao/clusterium/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// cachedEntity retains only the normalized DTO and the metadata required by
// the controller for cache keys and resource-version comparisons. No raw object is retained.
type cachedEntity struct {
	metav1.ObjectMeta
	entity model.Entity
}

func (c *cachedEntity) GetObjectKind() schema.ObjectKind {
	return schema.EmptyObjectKind
}

func (c *cachedEntity) DeepCopyObject() runtime.Object {
	if c == nil {
		return nil
	}
	return &cachedEntity{ObjectMeta: *c.ObjectMeta.DeepCopy(), entity: copyEntity(c.entity)}
}

// projectEntity runs immediately after receiving an object, before caching or
// dispatch. The projection is idempotent for objects already projected.
func projectEntity(obj any) (any, error) {
	if cached, ok := obj.(*cachedEntity); ok && cached != nil {
		return cached, nil
	}
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return nil, errors.New("discovery: expected unstructured object")
	}
	entity, err := Normalize(u)
	if err != nil {
		return nil, err
	}
	return &cachedEntity{
		ObjectMeta: metav1.ObjectMeta{
			Name: u.GetName(), Namespace: u.GetNamespace(),
			UID: u.GetUID(), ResourceVersion: u.GetResourceVersion(),
		},
		entity: entity,
	}, nil
}

func copyEntity(e model.Entity) model.Entity {
	e.IPs = slices.Clone(e.IPs)
	e.Backends = slices.Clone(e.Backends)
	e.Labels = maps.Clone(e.Labels)
	e.Selector = maps.Clone(e.Selector)
	e.Containers = slices.Clone(e.Containers)
	e.Endpoints = slices.Clone(e.Endpoints)
	for i := range e.Endpoints {
		e.Endpoints[i].Ready = copyPointer(e.Endpoints[i].Ready)
	}
	e.Ports = slices.Clone(e.Ports)
	e.Ready = copyPointer(e.Ready)
	e.ControlPlane = copyPointer(e.ControlPlane)
	e.Replicas = copyPointer(e.Replicas)
	e.Desired = copyPointer(e.Desired)
	e.Updated = copyPointer(e.Updated)
	e.Asset = copyPointer(e.Asset)
	return e
}

func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func projectAgentPod(obj any) (*cachedEntity, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil || u.GetKind() != "Pod" || u.GetNamespace() == "" {
		return nil, errors.New("discovery: expected a namespaced agent Pod")
	}
	node, _, _ := unstructured.NestedString(u.Object, "spec", "nodeName")
	serviceAccount, _, _ := unstructured.NestedString(u.Object, "spec", "serviceAccountName")
	if serviceAccount == "" {
		serviceAccount, _, _ = unstructured.NestedString(u.Object, "spec", "serviceAccount")
	}
	phase, _, _ := unstructured.NestedString(u.Object, "status", "phase")
	return &cachedEntity{
		ObjectMeta: metav1.ObjectMeta{Name: u.GetName(), Namespace: u.GetNamespace(),
			UID: u.GetUID(), ResourceVersion: u.GetResourceVersion()},
		entity: model.Entity{Kind: "Pod", UID: string(u.GetUID()), Name: u.GetName(), Namespace: u.GetNamespace(),
			NodeName: node, ServiceAccount: serviceAccount, Phase: phase, Terminating: u.GetDeletionTimestamp() != nil},
	}, nil
}
