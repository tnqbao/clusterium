package discovery

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
)

func TestNormalize_EntitiesAndFields(t *testing.T) {
	isCtrl := true
	pod := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Pod",
			"metadata": map[string]any{
				"uid":       "pod-uid-1",
				"name":      "api-0",
				"namespace": "prod",
				"labels": map[string]any{
					"app":                 "api",
					"clusterium.io/asset": "label-asset",
				},
				"annotations": map[string]any{
					"clusterium.io/asset": "ann-asset",
					"secret-note":         "ignore-me",
				},
				"ownerReferences": []any{
					map[string]any{
						"uid":        "rs-uid-1",
						"controller": isCtrl,
					},
				},
			},
			"spec": map[string]any{
				"nodeName":           "node-a",
				"hostNetwork":        true,
				"serviceAccountName": "api-sa",
				"containers": []any{
					map[string]any{"name": "app", "image": "nginx:1.25"},
					map[string]any{"name": "sidecar", "image": "envoy:1.30"},
				},
			},
			"status": map[string]any{
				"phase": "Running",
				"podIPs": []any{
					map[string]any{"ip": "10.0.0.1"},
				},
				"conditions": []any{
					map[string]any{"type": "Ready", "status": "True"},
				},
				"containerStatuses": []any{
					map[string]any{
						"name":         "app",
						"image":        "nginx:1.25",
						"containerID":  "containerd://abc",
						"ready":        true,
						"restartCount": int64(2),
						"state":        map[string]any{"running": map[string]any{}},
					},
					map[string]any{
						"name":         "sidecar",
						"image":        "envoy:1.30",
						"containerID":  "containerd://def",
						"ready":        false,
						"restartCount": int64(1),
						"state":        map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff"}},
					},
				},
			},
		},
	}

	got, err := Normalize(pod)
	if err != nil {
		t.Fatalf("Normalize(pod) unexpected error: %v", err)
	}
	if got.Kind != "Pod" || got.UID != "pod-uid-1" || got.NodeName != "node-a" || got.OwnerUID != "rs-uid-1" {
		t.Fatalf("unexpected pod identity/placement: %+v", got)
	}
	if got.AssetHint != "ann-asset" {
		t.Fatalf("expected annotation asset hint to win, got %q", got.AssetHint)
	}
	if got.Ready == nil || !*got.Ready || !got.HostNetwork || len(got.IPs) != 1 || got.IPs[0] != "10.0.0.1" {
		t.Fatalf("unexpected pod status/network: %+v", got)
	}
	if len(got.Containers) != 2 || got.Containers[0].State != "running" || got.Containers[0].Restarts != 2 || got.Containers[1].State != "waiting" {
		t.Fatalf("unexpected pod containers: %+v", got.Containers)
	}

	// Workload (Deployment & Rollout)
	deploy := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata": map[string]any{
				"uid":       "dep-uid-1",
				"name":      "web",
				"namespace": "prod",
				"labels":    map[string]any{"clusterium.io/asset": "nginx"},
			},
			"spec": map[string]any{
				"replicas": int64(3),
				"selector": map[string]any{"matchLabels": map[string]any{"app": "web"}},
				"template": map[string]any{
					"spec": map[string]any{
						"containers": []any{map[string]any{"name": "web", "image": "nginx:1.25"}},
					},
				},
			},
			"status": map[string]any{
				"readyReplicas":   int64(3),
				"updatedReplicas": int64(3),
			},
		},
	}
	depEnt, err := Normalize(deploy)
	if err != nil {
		t.Fatalf("Normalize(deploy) error: %v", err)
	}
	if depEnt.Kind != "Workload" || depEnt.ResourceKind != "Deployment" || depEnt.AssetHint != "nginx" {
		t.Fatalf("unexpected deployment entity: %+v", depEnt)
	}
	if depEnt.Desired == nil || *depEnt.Desired != 3 || depEnt.Ready == nil || !*depEnt.Ready || len(depEnt.Containers) != 1 {
		t.Fatalf("unexpected deployment replicas/containers: %+v", depEnt)
	}
	if depEnt.Selector["app"] != "web" {
		t.Fatalf("expected selector app=web, got %+v", depEnt.Selector)
	}

	// Service & EndpointSlice & Ingress & HPA & Event & HTTPRoute
	svc := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Service",
			"metadata":   map[string]any{"uid": "svc-1", "name": "api", "namespace": "prod"},
			"spec": map[string]any{
				"type":      "NodePort",
				"clusterIP": "10.96.0.10",
				"selector":  map[string]any{"app": "api"},
				"ports":     []any{map[string]any{"port": int64(80), "nodePort": int64(30080), "protocol": "TCP"}},
			},
		},
	}
	svcEnt, err := Normalize(svc)
	if err != nil || svcEnt.ServiceType != "NodePort" || len(svcEnt.Ports) != 1 || svcEnt.Ports[0].NodePort != 30080 {
		t.Fatalf("unexpected service: %+v err=%v", svcEnt, err)
	}

	es := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "discovery.k8s.io/v1",
			"kind":       "EndpointSlice",
			"metadata": map[string]any{
				"uid":       "es-1",
				"name":      "api-abc",
				"namespace": "prod",
				"labels":    map[string]any{"kubernetes.io/service-name": "api"},
			},
			"endpoints": []any{
				map[string]any{
					"addresses":  []any{"10.0.0.1"},
					"nodeName":   "node-a",
					"conditions": map[string]any{"ready": true},
					"targetRef":  map[string]any{"uid": "pod-uid-1"},
				},
			},
			"ports": []any{map[string]any{"port": int64(8080)}},
		},
	}
	esEnt, err := Normalize(es)
	if err != nil || esEnt.ServiceName != "api" || len(esEnt.Endpoints) != 1 || esEnt.Endpoints[0].TargetUID != "pod-uid-1" {
		t.Fatalf("unexpected endpointslice: %+v err=%v", esEnt, err)
	}

	ing := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "networking.k8s.io/v1",
			"kind":       "Ingress",
			"metadata":   map[string]any{"uid": "ing-1", "name": "web-ing", "namespace": "prod"},
			"spec": map[string]any{
				"rules": []any{
					map[string]any{
						"http": map[string]any{
							"paths": []any{
								map[string]any{"backend": map[string]any{"service": map[string]any{"name": "api"}}},
							},
						},
					},
				},
			},
		},
	}
	ingEnt, err := Normalize(ing)
	if err != nil || len(ingEnt.Backends) != 1 || ingEnt.Backends[0] != "api" {
		t.Fatalf("unexpected ingress: %+v err=%v", ingEnt, err)
	}

	hpa := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "autoscaling/v2",
			"kind":       "HorizontalPodAutoscaler",
			"metadata":   map[string]any{"uid": "hpa-1", "name": "web-hpa", "namespace": "prod"},
			"spec":       map[string]any{"scaleTargetRef": map[string]any{"name": "web"}},
			"status":     map[string]any{"desiredReplicas": int64(4), "currentReplicas": int64(3)},
		},
	}
	hpaEnt, err := Normalize(hpa)
	if err != nil || hpaEnt.Kind != "HPA" || hpaEnt.Desired == nil || *hpaEnt.Desired != 4 {
		t.Fatalf("unexpected hpa: %+v err=%v", hpaEnt, err)
	}

	ev := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion":     "v1",
			"kind":           "Event",
			"metadata":       map[string]any{"uid": "ev-1", "name": "ev", "namespace": "prod"},
			"reason":         "Scheduled",
			"message":        "sensitive message should be ignored",
			"involvedObject": map[string]any{"uid": "pod-uid-1"},
		},
	}
	evEnt, err := Normalize(ev)
	if err != nil || evEnt.Kind != "Event" || evEnt.Phase != "Scheduled" || evEnt.OwnerUID != "pod-uid-1" {
		t.Fatalf("unexpected event: %+v err=%v", evEnt, err)
	}

	if _, err := Normalize(nil); err == nil {
		t.Fatal("expected error for nil object")
	}
	if _, err := Normalize(&unstructured.Unstructured{}); err == nil {
		t.Fatal("expected error for missing uid")
	}
}

func TestEngine_FakeWatchSyncAddUpdateDeleteAndScrub(t *testing.T) {
	scheme := runtime.NewScheme()
	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		{Group: "", Version: "v1", Resource: "pods"}:                              "PodList",
		{Group: "", Version: "v1", Resource: "namespaces"}:                        "NamespaceList",
		{Group: "", Version: "v1", Resource: "services"}:                          "ServiceList",
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}: "GatewayList",
		{Group: "argoproj.io", Version: "v1alpha1", Resource: "rollouts"}:         "RolloutList",
	})

	seedFakeCollectionVersions(dynClient)
	fakeWatch := watch.NewFake()
	dynClient.PrependWatchReactor("pods", func(_ k8stesting.Action) (bool, watch.Interface, error) {
		return true, fakeWatch, nil
	})

	clientset := fake.NewSimpleClientset()
	clientset.Resources = []*metav1.APIResourceList{
		{
			GroupVersion: "v1",
			APIResources: []metav1.APIResource{
				{Name: "pods", Namespaced: true, Kind: "Pod"},
				{Name: "namespaces", Namespaced: false, Kind: "Namespace"},
				{Name: "services", Namespaced: true, Kind: "Service"},
				{Name: "secrets", Namespaced: true, Kind: "Secret"},
			},
		},
		{
			GroupVersion: "gateway.networking.k8s.io/v1",
			APIResources: []metav1.APIResource{
				{Name: "gateways", Namespaced: true, Kind: "Gateway"},
			},
		},
		{
			GroupVersion: "argoproj.io/v1alpha1",
			APIResources: []metav1.APIResource{
				{Name: "rollouts", Namespaced: true, Kind: "Rollout"},
			},
		},
	}

	var mu sync.Mutex
	upserts := make(map[string]model.Entity)
	var removed []string

	eng := NewWithOptionalAPIs(
		dynClient,
		clientset.Discovery(),
		"app-ns",
		func(e model.Entity) {
			mu.Lock()
			upserts[e.UID] = e
			mu.Unlock()
		},
		func(uid string) {
			mu.Lock()
			removed = append(removed, uid)
			mu.Unlock()
		},
		nil,
		OptionalAPIs{Gateway: true, Rollouts: true},
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- eng.Run(ctx)
	}()

	waitForCondition(t, 3*time.Second, func() bool {
		st := eng.Status()
		return st["pods"] && st["namespaces"] && st["services"] && st["gateways"] && st["rollouts"] && !st["ingresses"]
	})

	if _, hasSecrets := eng.Status()["secrets"]; hasSecrets {
		t.Fatal("secrets must never be tracked")
	}

	// Verify namespace filtering in handleUpsert for Namespace kind.
	otherNS := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Namespace",
			"metadata":   map[string]any{"uid": "ns-other", "name": "kube-system"},
		},
	}
	projectedNS, err := projectEntity(otherNS)
	if err != nil {
		t.Fatal(err)
	}
	eng.handleUpsert(projectedNS)
	mu.Lock()
	_, gotOtherNS := upserts["ns-other"]
	mu.Unlock()
	if gotOtherNS {
		t.Fatal("expected other namespace to be filtered out")
	}

	// Watch Add -> Modify -> Delete
	podObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Pod",
			"metadata": map[string]any{
				"uid":           "p1",
				"name":          "worker-1",
				"namespace":     "app-ns",
				"managedFields": []any{map[string]any{"manager": "kubectl"}},
				"annotations": map[string]any{
					"clusterium.io/asset":                              "redis",
					"kubectl.kubernetes.io/last-applied-configuration": "secret-stuff",
				},
			},
			"spec": map[string]any{
				"nodeName": "node-1",
				"volumes":  []any{map[string]any{"name": "secret-vol"}},
				"containers": []any{
					map[string]any{
						"name":    "redis",
						"image":   "redis:7",
						"env":     []any{map[string]any{"name": "PASS", "value": "1234"}},
						"command": []any{"redis-server"},
					},
				},
			},
			"status": map[string]any{"phase": "Pending"},
		},
	}
	fakeWatch.Add(podObj)
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		e, ok := upserts["p1"]
		return ok && e.Phase == "Pending" && e.AssetHint == "redis"
	})

	// Verify the actual discovery cache stores only the DTO and key metadata.
	eng.mu.RLock()
	podController := eng.controllers["pods"]
	eng.mu.RUnlock()
	cachedObj, exists := podController.getByKey("app-ns/worker-1")
	if !exists {
		t.Fatal("expected pod in discovery cache")
	}
	cached, ok := cachedObj.(*cachedEntity)
	if !ok {
		t.Fatalf("unexpected raw cache object %T", cachedObj)
	}
	want, err := Normalize(podObj)
	if err != nil || !reflect.DeepEqual(cached.entity, want) {
		t.Fatalf("unexpected cached DTO: %+v err=%v", cached.entity, err)
	}
	wantMeta := metav1.ObjectMeta{Name: "worker-1", Namespace: "app-ns", UID: "p1"}
	if !reflect.DeepEqual(cached.ObjectMeta, wantMeta) {
		t.Fatalf("unexpected retained metadata: %+v", cached.ObjectMeta)
	}
	if _, exists, _ := unstructured.NestedSlice(podObj.Object, "spec", "volumes"); !exists {
		t.Fatal("projection mutated original input")
	}

	podUpdated := podObj.DeepCopy()
	_ = unstructured.SetNestedField(podUpdated.Object, "Running", "status", "phase")
	fakeWatch.Modify(podUpdated)
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return upserts["p1"].Phase == "Running"
	})

	fakeWatch.Delete(podUpdated)
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(removed) == 1 && removed[0] == "p1"
	})

	// Tombstone delete handling.
	tomb, err := projectEntity(&unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Pod",
			"metadata":   map[string]any{"uid": "p-tomb", "name": "worker-tomb", "namespace": "app-ns"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	eng.handleDelete(cache.DeletedFinalStateUnknown{Key: "app-ns/worker-tomb", Obj: tomb})
	mu.Lock()
	gotTomb := len(removed) == 2 && removed[1] == "p-tomb"
	mu.Unlock()
	if !gotTomb {
		t.Fatalf("expected tombstone delete for p-tomb, got %v", removed)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned unexpected error on cancel: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Engine.Run did not exit promptly after context cancellation")
	}
}

func TestEngine_PartialAvailabilityAndRBAC(t *testing.T) {
	scheme := runtime.NewScheme()
	dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		{Group: "", Version: "v1", Resource: "pods"}:            "PodList",
		{Group: "apps", Version: "v1", Resource: "deployments"}: "DeploymentList",
	})
	seedFakeCollectionVersions(dynClient)
	dynClient.PrependReactor("list", "deployments", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, &apierrors.StatusError{
			ErrStatus: metav1.Status{
				Status:  metav1.StatusFailure,
				Reason:  metav1.StatusReasonForbidden,
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		}
	})

	clientset := fake.NewSimpleClientset()
	clientset.Resources = []*metav1.APIResourceList{
		{
			GroupVersion: "v1",
			APIResources: []metav1.APIResource{
				{Name: "pods", Namespaced: true, Kind: "Pod"},
			},
		},
		{
			GroupVersion: "apps/v1",
			APIResources: []metav1.APIResource{
				{Name: "deployments", Namespaced: true, Kind: "Deployment"},
			},
		},
	}

	eng := New(dynClient, clientset.Discovery(), "", nil, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- eng.Run(ctx)
	}()

	waitForCondition(t, 3*time.Second, func() bool {
		st := eng.Status()
		return st["pods"] && !st["deployments"] && eng.Errors() > 0
	})

	if st := eng.Status(); st["ingresses"] {
		t.Fatal("absent API ingresses should not be marked synced")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected Run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Engine.Run hung on shutdown with RBAC errors")
	}
}

func TestEngine_MetricsAvailable(t *testing.T) {
	runWithResources := func(t *testing.T, resources []*metav1.APIResourceList, want bool) {
		t.Helper()
		scheme := runtime.NewScheme()
		dynClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
			{Group: "", Version: "v1", Resource: "pods"}: "PodList",
		})
		seedFakeCollectionVersions(dynClient)
		clientset := fake.NewSimpleClientset()
		clientset.Resources = resources

		eng := New(dynClient, clientset.Discovery(), "", nil, nil, nil)
		if eng.MetricsAvailable() {
			t.Fatal("expected MetricsAvailable() to be false before Run")
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		done := make(chan error, 1)
		go func() {
			done <- eng.Run(ctx)
		}()

		waitForCondition(t, 3*time.Second, func() bool {
			return eng.Status()["pods"] && eng.MetricsAvailable() == want
		})

		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if eng.MetricsAvailable() != want {
					t.Errorf("unexpected concurrent MetricsAvailable() = %v, want %v", !want, want)
				}
			}()
		}
		wg.Wait()

		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("unexpected Run error: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Engine.Run did not exit promptly after context cancellation")
		}
	}

	t.Run("present", func(t *testing.T) {
		runWithResources(t, []*metav1.APIResourceList{
			{
				GroupVersion: "v1",
				APIResources: []metav1.APIResource{
					{Name: "pods", Namespaced: true, Kind: "Pod"},
				},
			},
			{
				GroupVersion: "metrics.k8s.io/v1beta1",
				APIResources: []metav1.APIResource{
					{Name: "pods", Namespaced: true, Kind: "PodMetrics"},
					{Name: "nodes", Namespaced: false, Kind: "NodeMetrics"},
				},
			},
		}, true)
	})

	t.Run("absent", func(t *testing.T) {
		runWithResources(t, []*metav1.APIResourceList{
			{
				GroupVersion: "v1",
				APIResources: []metav1.APIResource{
					{Name: "pods", Namespaced: true, Kind: "Pod"},
				},
			},
		}, false)
	})
}

// client-go's dynamic fake does not populate collection resource versions.
// These engine fixtures start with empty lists and then drive watch events.
func seedFakeCollectionVersions(client *dynamicfake.FakeDynamicClient) {
	client.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		list := &unstructured.UnstructuredList{}
		list.SetResourceVersion("1")
		return true, list, nil
	})
}

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestOptionalAPISelectionRequiresExplicitEnablement(t *testing.T) {
	advertised := map[string]map[string]struct{}{
		"gateway.networking.k8s.io/v1": {"gateways": {}, "httproutes": {}},
		"argoproj.io/v1alpha1":         {"rollouts": {}},
	}
	for _, scenario := range []struct {
		options OptionalAPIs
		want    int
	}{
		{OptionalAPIs{}, 0},
		{OptionalAPIs{Gateway: true}, 2},
		{OptionalAPIs{Rollouts: true}, 1},
		{OptionalAPIs{Gateway: true, Rollouts: true}, 3},
	} {
		engine := NewWithOptionalAPIs(nil, nil, "", nil, nil, nil, scenario.options)
		if got := engine.selectOptionalResources(advertised); len(got) != scenario.want {
			t.Fatalf("options=%+v selected %d resources; want %d", scenario.options, len(got), scenario.want)
		}
	}
}

func (c *resourceController) getByKey(key string) (any, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.current.entries[key]
	if !ok {
		return nil, false
	}

	return entry.object.DeepCopyObject(), true
}
