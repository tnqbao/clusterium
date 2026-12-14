package discovery

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kdiscovery "k8s.io/client-go/discovery"
	"k8s.io/client-go/kubernetes/fake"
)

type discoveryProbeRecorder struct {
	kdiscovery.DiscoveryInterface
	groups []string
}

func (r *discoveryProbeRecorder) ServerResourcesForGroupVersion(gv string) (*metav1.APIResourceList, error) {
	r.groups = append(r.groups, gv)
	return r.DiscoveryInterface.ServerResourcesForGroupVersion(gv)
}

func TestDisabledOptionalGroupsAreNotProbed(t *testing.T) {
	client := fake.NewSimpleClientset()
	client.Resources = []*metav1.APIResourceList{
		{GroupVersion: "v1", APIResources: []metav1.APIResource{{Name: "pods", Namespaced: true, Kind: "Pod"}}},
		{GroupVersion: "gateway.networking.k8s.io/v1", APIResources: []metav1.APIResource{{Name: "gateways", Namespaced: true, Kind: "Gateway"}}},
		{GroupVersion: "argoproj.io/v1alpha1", APIResources: []metav1.APIResource{{Name: "rollouts", Namespaced: true, Kind: "Rollout"}}},
	}
	recorder := &discoveryProbeRecorder{DiscoveryInterface: client.Discovery()}
	engine := New(nil, recorder, "", nil, nil, nil)
	specs, _ := engine.resolveResources(t.Context())
	if len(specs) != 1 || specs[0].gvr.Resource != "pods" {
		t.Fatalf("unexpected default selection: %v", specs)
	}
	for _, group := range recorder.groups {
		if strings.HasPrefix(group, "gateway.networking.k8s.io/") || strings.HasPrefix(group, "argoproj.io/") {
			t.Fatalf("disabled optional API was probed: %q", group)
		}
	}
	recorder.groups = nil
	enabled := NewWithOptionalAPIs(nil, recorder, "", nil, nil, nil, OptionalAPIs{Gateway: true})
	specs, _ = enabled.resolveResources(t.Context())
	if len(specs) != 2 || specs[1].gvr.Resource != "gateways" {
		t.Fatalf("explicit Gateway API was not selected: %v", specs)
	}
	for _, group := range recorder.groups {
		if strings.HasPrefix(group, "argoproj.io/") {
			t.Fatalf("unrelated disabled Rollouts API was probed: %q", group)
		}
	}
}
