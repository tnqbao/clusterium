package discovery

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"testing"
)

func TestNodeRoleUsesLabelPresence(t *testing.T) {
	for _, label := range []string{"control-plane", "master", "worker"} {
		node := &unstructured.Unstructured{}
		node.SetUID("uid")
		node.SetName("master")
		node.SetKind("Node")
		node.SetLabels(map[string]string{"node-role.kubernetes.io/" + label: ""})
		got, err := Normalize(node)
		if err != nil || got.ControlPlane == nil || *got.ControlPlane != (label != "worker") {
			t.Fatalf("incorrect role for %q: %v", label, err)
		}
	}
}
