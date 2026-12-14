package discovery

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestNodeRoleUsesLabelPresence(t *testing.T) {
	for _, label := range []string{"control-plane", "master", "worker", ""} {
		node := &unstructured.Unstructured{}
		node.SetUID("uid")
		node.SetName("master")
		node.SetKind("Node")
		if label != "" {
			node.SetLabels(map[string]string{"node-role.kubernetes.io/" + label: ""})
		}
		got, err := Normalize(node)
		if err != nil || got.ControlPlane == nil || *got.ControlPlane != (label == "control-plane" || label == "master") {
			t.Fatalf("incorrect role for %q: %v", label, err)
		}
	}
}
