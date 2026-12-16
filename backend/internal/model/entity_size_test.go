package model

import "testing"

func TestEstimatedEntityBytes(t *testing.T) {
	if got := EstimatedEntityBytes(Entity{}); got != 1024 {
		t.Fatalf("empty entity estimate = %d; want 1024", got)
	}

	entity := Entity{
		UID: "u", Kind: "k", ResourceKind: "r", Name: "é", Namespace: "n",
		NodeName: "n", OwnerUID: "o", Phase: "p", PodFailure: "f", ResourceVersion: "v",
		ServiceName: "s", ServiceType: "t", ExternalName: "e", ServiceAccount: "s", AssetHint: "a",

		IPs:        []string{"ip"},
		Backends:   []string{"back"},
		Labels:     map[string]string{"k": "v"},
		Selector:   map[string]string{"s": "w"},
		Containers: []Container{{Name: "n", Image: "i", ID: "d", State: "s"}},
		Endpoints:  []Endpoint{{IP: "i", TargetUID: "u", NodeName: "n"}},
		Ports:      []Port{{Protocol: "TCP"}},
	}
	entity.Asset = &Asset{
		AssetID: "a", Category: "c", MatchedRule: "m", Evidence: "e",
		ClassificationSource: "s", ComponentCategory: "c", ComponentType: "t",
		Product: "p", Variant: "v", Capabilities: "c", Accent: "a", Trim: "t",
	}
	// Legacy estimate: 1024 base, 16 scalar bytes, 70 IP/backend bytes,
	// 260 label/selector bytes, and 164/99/51/172 for container/endpoint/port/asset.
	const want = 1856
	if got := EstimatedEntityBytes(entity); got != want {
		t.Fatalf("entity estimate = %d; want %d", got, want)
	}
}
