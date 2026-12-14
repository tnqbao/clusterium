package lifecycle

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

func boolPtr(v bool) *bool    { return &v }
func int32Ptr(v int32) *int32 { return &v }

func TestChangesNil(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	if got := Changes(nil, nil, now); got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
	if got := Changes(nil, &model.Entity{UID: "u1", Kind: "Unknown"}, now); got != nil {
		t.Fatalf("expected nil for unknown kind, got %v", got)
	}
}

func TestNodeChanges(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()

	// Discovered without readiness (missing readiness).
	n1 := &model.Entity{UID: "node-1", Kind: "Node", Name: "worker-1"}
	got := Changes(nil, n1, now)
	if len(got) != 1 || got[0].Type != "node.discovered" || got[0].Current != "worker-1" {
		t.Fatalf("unexpected node discovery events: %+v", got)
	}
	if got[0].ID != "" || got[0].Sequence != 0 || got[0].Source != sourceLifecycle || !got[0].Observed.Equal(now) {
		t.Fatalf("unexpected event metadata: %+v", got[0])
	}

	// Missing readiness -> missing readiness: no event.
	if got := Changes(n1, n1, now); len(got) != 0 {
		t.Fatalf("expected no events for identical node without readiness, got %+v", got)
	}

	// Readiness appears and changes.
	n2 := &model.Entity{UID: "node-1", Kind: "Node", Name: "worker-1", Ready: boolPtr(true)}
	got = Changes(n1, n2, now)
	if len(got) != 1 || got[0].Type != "node.readiness" || got[0].Previous != "" || got[0].Current != "true" {
		t.Fatalf("unexpected node readiness event: %+v", got)
	}

	n3 := &model.Entity{UID: "node-1", Kind: "Node", Name: "worker-1", Ready: boolPtr(false)}
	got = Changes(n2, n3, now)
	if len(got) != 1 || got[0].Type != "node.readiness" || got[0].Previous != "true" || got[0].Current != "false" {
		t.Fatalf("unexpected node readiness flip event: %+v", got)
	}

	// Identical update -> no duplicates.
	if got := Changes(n3, n3, now); len(got) != 0 {
		t.Fatalf("expected no events on identical node update, got %+v", got)
	}

	// Removed.
	got = Changes(n3, nil, now)
	if len(got) != 1 || got[0].Type != "node.removed" || got[0].Previous != "worker-1" || got[0].Current != "removed" {
		t.Fatalf("unexpected node removed event: %+v", got)
	}
}

func TestWorkloadChanges_ScaleDownAndRollingUpdate(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()

	w1 := &model.Entity{UID: "dep-1", Kind: "Deployment", Name: "web", Desired: int32Ptr(3), Replicas: int32Ptr(3), Updated: int32Ptr(3)}
	got := Changes(nil, w1, now)
	if len(got) != 1 || got[0].Type != "workload.discovered" || got[0].Current != "Deployment" {
		t.Fatalf("unexpected workload discovery: %+v", got)
	}

	// Rolling update: updated count progresses, then scaling down desired/replicas.
	w2 := &model.Entity{UID: "dep-1", Kind: "Deployment", Name: "web", Desired: int32Ptr(3), Replicas: int32Ptr(3), Updated: int32Ptr(1)}
	got = Changes(w1, w2, now)
	if len(got) != 1 || got[0].Type != "workload.rollout_progress" || got[0].Previous != "3" || got[0].Current != "1" {
		t.Fatalf("unexpected rollout progress event: %+v", got)
	}

	w3 := &model.Entity{UID: "dep-1", Kind: "Deployment", Name: "web", Desired: int32Ptr(1), Replicas: int32Ptr(2), Updated: int32Ptr(1)}
	got = Changes(w2, w3, now)
	if len(got) != 2 || got[0].Type != "workload.desired_changed" || got[0].Previous != "3" || got[0].Current != "1" ||
		got[1].Type != "workload.replicas_changed" || got[1].Previous != "3" || got[1].Current != "2" {
		t.Fatalf("unexpected scale down events: %+v", got)
	}

	if got := Changes(w3, w3, now); len(got) != 0 {
		t.Fatalf("expected no events for identical workload, got %+v", got)
	}

	got = Changes(w3, nil, now)
	if len(got) != 1 || got[0].Type != "workload.removed" || got[0].Current != "removed" {
		t.Fatalf("unexpected workload removed event: %+v", got)
	}
}

func TestPodAndContainerChanges(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()

	// Pending pod without NodeName: no fabricated scheduling, no readiness event when Ready is nil.
	p1 := &model.Entity{UID: "pod-1", Kind: "Pod", Name: "web-0", Phase: "Pending"}
	got := Changes(nil, p1, now)
	if len(got) != 1 || got[0].Type != "pod.pending" || got[0].Current != "Pending" {
		t.Fatalf("unexpected pending pod events: %+v", got)
	}

	// Scheduled via NodeName + Running + Ready + Container starting.
	p2 := &model.Entity{
		UID:      "pod-1",
		Kind:     "Pod",
		Name:     "web-0",
		Phase:    "Running",
		NodeName: "worker-1",
		Ready:    boolPtr(true),
		Containers: []model.Container{
			{Name: "app", State: "running", Restarts: 0, Ready: true},
		},
	}
	got = Changes(p1, p2, now)
	wantTypes := []string{"pod.scheduled", "pod.running", "pod.ready"}
	if len(got) != len(wantTypes) {
		t.Fatalf("expected %d events, got %d: %+v", len(wantTypes), len(got), got)
	}
	for i, wt := range wantTypes {
		if got[i].Type != wt {
			t.Fatalf("event[%d] type = %q, want %q", i, got[i].Type, wt)
		}
	}

	// Identical update -> no duplicates.
	if got := Changes(p2, p2, now); len(got) != 0 {
		t.Fatalf("expected no events for identical pod, got %+v", got)
	}

	// Container restart increment + missing readiness (Ready becomes nil) + terminating.
	p3 := &model.Entity{
		UID:         "pod-1",
		Kind:        "Pod",
		Name:        "web-0",
		Phase:       "Running",
		NodeName:    "worker-1",
		Ready:       nil,
		Terminating: true,
		Containers: []model.Container{
			{Name: "app", State: "running", Restarts: 2, Ready: false},
		},
	}
	got = Changes(p2, p3, now)
	if len(got) != 3 ||
		got[0].Type != "pod.ready" || got[0].Previous != "true" || got[0].Current != "" ||
		got[1].Type != "pod.terminating" || got[1].Current != "true" ||
		got[2].Type != "container.restarted" || got[2].Previous != "app:0" || got[2].Current != "app:2" {
		t.Fatalf("unexpected pod update events: %+v", got)
	}

	// Deleted.
	got = Changes(p3, nil, now)
	if len(got) != 1 || got[0].Type != "pod.deleted" || got[0].Current != "deleted" {
		t.Fatalf("unexpected pod deleted event: %+v", got)
	}
}

func TestEndpointSliceServiceHPAAndK8sEvent(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()

	// EndpointSlice: unordered identical -> no event; changed -> updated.
	es1 := &model.Entity{
		UID:         "es-1",
		Kind:        "EndpointSlice",
		ServiceName: "web",
		Endpoints: []model.Endpoint{
			{IP: "10.0.0.2", TargetUID: "p2", Ready: boolPtr(true)},
			{IP: "10.0.0.1", TargetUID: "p1", Ready: boolPtr(true)},
		},
		Ports: []model.Port{{Protocol: "TCP", Port: 80}},
	}
	es1Reordered := &model.Entity{
		UID:         "es-1",
		Kind:        "EndpointSlice",
		ServiceName: "web",
		Endpoints: []model.Endpoint{
			{IP: "10.0.0.1", TargetUID: "p1", Ready: boolPtr(true)},
			{IP: "10.0.0.2", TargetUID: "p2", Ready: boolPtr(true)},
		},
		Ports: []model.Port{{Protocol: "TCP", Port: 80}},
	}
	if got := Changes(es1, es1Reordered, now); len(got) != 0 {
		t.Fatalf("expected no events for reordered identical EndpointSlice, got %+v", got)
	}
	es2 := &model.Entity{
		UID:         "es-1",
		Kind:        "EndpointSlice",
		ServiceName: "web",
		Endpoints:   []model.Endpoint{{IP: "10.0.0.1", TargetUID: "p1", Ready: boolPtr(false)}},
		Ports:       []model.Port{{Protocol: "TCP", Port: 80}},
	}
	if got := Changes(es1, es2, now); len(got) != 1 || got[0].Type != "endpointslice.updated" {
		t.Fatalf("expected endpointslice.updated, got %+v", got)
	}

	// Service routing changed.
	svc1 := &model.Entity{UID: "svc-1", Kind: "Service", ServiceType: "ClusterIP", IPs: []string{"10.96.0.1"}, Selector: map[string]string{"app": "web"}}
	svc2 := &model.Entity{UID: "svc-1", Kind: "Service", ServiceType: "ClusterIP", IPs: []string{"10.96.0.1"}, Selector: map[string]string{"app": "api"}}
	if got := Changes(svc1, svc1, now); len(got) != 0 {
		t.Fatalf("expected no events for identical service, got %+v", got)
	}
	if got := Changes(svc1, svc2, now); len(got) != 1 || got[0].Type != "service.routing_changed" {
		t.Fatalf("expected service.routing_changed, got %+v", got)
	}

	// HPA desired changed (including scaling down).
	hpa1 := &model.Entity{UID: "hpa-1", Kind: "HorizontalPodAutoscaler", Desired: int32Ptr(5)}
	hpa2 := &model.Entity{UID: "hpa-1", Kind: "HorizontalPodAutoscaler", Desired: int32Ptr(2)}
	if got := Changes(hpa1, hpa1, now); len(got) != 0 {
		t.Fatalf("expected no events for identical HPA, got %+v", got)
	}
	if got := Changes(hpa1, hpa2, now); len(got) != 1 || got[0].Type != "hpa.desired_changed" || got[0].Previous != "5" || got[0].Current != "2" {
		t.Fatalf("expected hpa.desired_changed, got %+v", got)
	}

	// Kubernetes Event entity: Phase = reason only, OwnerUID = involved UID.
	ev1 := &model.Entity{UID: "ev-1", Kind: "Event", OwnerUID: "pod-1", Phase: "Scheduled"}
	got := Changes(nil, ev1, now)
	if len(got) != 1 || got[0].Type != "k8s.event" || got[0].Source != sourceKubernetes || got[0].UID != "pod-1" || got[0].Current != "Scheduled" {
		t.Fatalf("unexpected k8s event: %+v", got)
	}
	if got := Changes(ev1, ev1, now); len(got) != 0 {
		t.Fatalf("expected no duplicate k8s event, got %+v", got)
	}
	if got := Changes(nil, &model.Entity{UID: "ev-2", Kind: "Event", OwnerUID: "pod-1"}, now); len(got) != 0 {
		t.Fatalf("expected no k8s event when Phase is empty, got %+v", got)
	}
}

func TestContainerFirstSightRegression(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()

	// First sight of a running container with nonzero restarts must not emit
	// container.starting or container.restarted.
	p1 := &model.Entity{
		UID:   "pod-first-sight",
		Kind:  "Pod",
		Phase: "Running",
		Containers: []model.Container{
			{Name: "app", State: "running", Restarts: 3},
		},
	}
	got := Changes(nil, p1, now)
	for _, ev := range got {
		if ev.Type == "container.starting" || ev.Type == "container.restarted" {
			t.Fatalf("unexpected container event on first sight: %+v", ev)
		}
	}

	// First sight of a container explicitly in starting state emits container.starting,
	// but still must not emit container.restarted even with nonzero restarts.
	p2 := &model.Entity{
		UID:   "pod-starting",
		Kind:  "Pod",
		Phase: "Pending",
		Containers: []model.Container{
			{Name: "init", State: "starting", Restarts: 2},
		},
	}
	got = Changes(nil, p2, now)
	var sawStarting bool
	for _, ev := range got {
		if ev.Type == "container.restarted" {
			t.Fatalf("unexpected container.restarted on first sight: %+v", ev)
		}
		if ev.Type == "container.starting" {
			sawStarting = true
		}
	}
	if !sawStarting {
		t.Fatalf("expected container.starting for initial starting container, got %+v", got)
	}

	// Transition from existing waiting state to running emits container.starting.
	p3Prev := &model.Entity{
		UID:   "pod-transition",
		Kind:  "Pod",
		Phase: "Pending",
		Containers: []model.Container{
			{Name: "app", State: "waiting", Restarts: 1},
		},
	}
	p3Curr := &model.Entity{
		UID:   "pod-transition",
		Kind:  "Pod",
		Phase: "Running",
		Containers: []model.Container{
			{Name: "app", State: "running", Restarts: 1},
		},
	}
	got = Changes(p3Prev, p3Curr, now)
	sawStarting = false
	for _, ev := range got {
		if ev.Type == "container.starting" {
			sawStarting = true
		}
	}
	if !sawStarting {
		t.Fatalf("expected container.starting on waiting->running transition, got %+v", got)
	}
}

func TestServiceSelectorNotLeakedAndEndpointsBounded(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()

	svc1 := &model.Entity{
		UID:         "svc-1",
		Kind:        "Service",
		ServiceType: "ClusterIP",
		Selector:    map[string]string{"secret-label-key": "secret-label-val"},
	}
	svc2 := &model.Entity{
		UID:         "svc-1",
		Kind:        "Service",
		ServiceType: "ClusterIP",
		Selector:    map[string]string{"secret-label-key": "updated-secret-val"},
	}
	got := Changes(svc1, svc2, now)
	if len(got) != 1 || got[0].Type != "service.routing_changed" {
		t.Fatalf("expected service.routing_changed, got %+v", got)
	}
	for _, forbidden := range []string{"secret-label-key", "secret-label-val", "updated-secret-val"} {
		if strings.Contains(got[0].Previous, forbidden) || strings.Contains(got[0].Current, forbidden) {
			t.Fatalf("selector value %q leaked into event: %+v", forbidden, got[0])
		}
	}
	if got[0].Previous == got[0].Current {
		t.Fatalf("expected distinct Previous/Current summaries, got %q", got[0].Previous)
	}

	// Large endpoint transitions must produce bounded summaries.
	largeEndpoints1 := make([]model.Endpoint, 200)
	largeEndpoints2 := make([]model.Endpoint, 200)
	for i := 0; i < 200; i++ {
		largeEndpoints1[i] = model.Endpoint{IP: fmt.Sprintf("10.0.0.%d", i), TargetUID: fmt.Sprintf("pod-%d", i), NodeName: "node-1"}
		largeEndpoints2[i] = model.Endpoint{IP: fmt.Sprintf("10.0.1.%d", i), TargetUID: fmt.Sprintf("pod-%d", i), NodeName: "node-2"}
	}
	es1 := &model.Entity{UID: "es-large", Kind: "EndpointSlice", ServiceName: "api", Endpoints: largeEndpoints1}
	es2 := &model.Entity{UID: "es-large", Kind: "EndpointSlice", ServiceName: "api", Endpoints: largeEndpoints2}
	got = Changes(es1, es2, now)
	if len(got) != 1 || got[0].Type != "endpointslice.updated" {
		t.Fatalf("expected endpointslice.updated, got %+v", got)
	}
	if len(got[0].Previous) > 128 || len(got[0].Current) > 128 {
		t.Fatalf("expected bounded endpointslice summary <= 128 chars, got prev=%d curr=%d", len(got[0].Previous), len(got[0].Current))
	}
}
