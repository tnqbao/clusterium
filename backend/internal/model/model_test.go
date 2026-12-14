package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestEntityJSONRedaction(t *testing.T) {
	ready := false
	replicas := int32(0)
	desired := int32(3)
	updated := int32(2)
	created := time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC)

	entity := Entity{
		UID:             "uid-pod-1",
		Kind:            "Pod",
		ResourceKind:    "Pod",
		Name:            "api-0",
		Namespace:       "prod",
		NodeName:        "node-a",
		OwnerUID:        "uid-rs-1",
		Phase:           "Running",
		ResourceVersion: "rv-secret-99999",
		ServiceName:     "api-svc",
		ServiceType:     "ClusterIP",
		ExternalName:    "ext.example.com",
		ServiceAccount:  "sa-super-secret",
		AssetHint:       "hint-internal-only",
		IPs:             []string{"10.0.0.5"},
		Backends:        []string{"db-svc"},
		Labels:          map[string]string{"secret-label-key": "secret-label-val"},
		Selector:        map[string]string{"secret-selector-key": "secret-selector-val"},
		Containers: []Container{
			{
				Name:     "app",
				Image:    "ghcr.io/example/app:v1",
				ID:       "containerd://abc",
				State:    "running",
				Restarts: 1,
				Ready:    true,
				CgroupID: 42,
			},
		},
		Endpoints: []Endpoint{
			{IP: "10.0.0.5", TargetUID: "uid-pod-1", NodeName: "node-a", Ready: &ready},
		},
		Ports:       []Port{{Protocol: "TCP", Port: 8080, NodePort: 30080}},
		Ready:       &ready,
		Replicas:    &replicas,
		Desired:     &desired,
		Updated:     &updated,
		HostNetwork: false,
		Terminating: true,
		Created:     created,
		Asset: &Asset{
			AssetID:              "postgres",
			Category:             "database",
			MatchedRule:          "image:postgres",
			Evidence:             "container image",
			ClassificationSource: "heuristic",
			Confidence:           0.95,
		},
	}

	raw, err := json.Marshal(entity)
	if err != nil {
		t.Fatalf("marshal entity: %v", err)
	}
	payload := string(raw)

	redactedTokens := []string{
		"resource_version",
		"rv-secret-99999",
		"service_account",
		"sa-super-secret",
		"asset_hint",
		"hint-internal-only",
		"labels",
		"secret-label-key",
		"secret-label-val",
		"selector",
		"secret-selector-key",
		"secret-selector-val",
	}
	for _, tok := range redactedTokens {
		if strings.Contains(payload, tok) {
			t.Errorf("redacted token %q leaked in JSON: %s", tok, payload)
		}
	}

	// Ensure redacted fields stay redacted when nested in Snapshot and Delta.
	snapRaw, err := json.Marshal(Snapshot{
		Epoch:    "e1",
		Sequence: 10,
		Entities: []Entity{entity},
	})
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	for _, tok := range redactedTokens {
		if strings.Contains(string(snapRaw), tok) {
			t.Errorf("redacted token %q leaked in Snapshot JSON", tok)
		}
	}

	deltaRaw, err := json.Marshal(Delta{
		Epoch:    "e1",
		Type:     "upsert",
		ID:       entity.UID,
		Sequence: 11,
		Entity:   &entity,
	})
	if err != nil {
		t.Fatalf("marshal delta: %v", err)
	}
	for _, tok := range redactedTokens {
		if strings.Contains(string(deltaRaw), tok) {
			t.Errorf("redacted token %q leaked in Delta JSON", tok)
		}
	}
}

func TestEntityUnmarshalIgnoresRedactedFields(t *testing.T) {
	input := `{
		"uid": "u1",
		"kind": "Pod",
		"name": "p1",
		"service_account": "should-not-bind",
		"resource_version": "999",
		"asset_hint": "postgres",
		"labels": {"a": "b"},
		"selector": {"c": "d"}
	}`

	var got Entity
	if err := json.Unmarshal([]byte(input), &got); err != nil {
		t.Fatalf("unmarshal entity: %v", err)
	}
	if got.UID != "u1" || got.Kind != "Pod" || got.Name != "p1" {
		t.Fatalf("unexpected core fields: %+v", got)
	}
	if got.ServiceAccount != "" || got.ResourceVersion != "" || got.AssetHint != "" || got.Labels != nil || got.Selector != nil {
		t.Fatalf("redacted fields must not be populated from JSON: %+v", got)
	}
}

func TestAllDTOsSnakeCaseTagsAndRedactionTags(t *testing.T) {
	expectedRedacted := map[string]bool{
		"ResourceVersion": true,
		"ServiceAccount":  true,
		"AssetHint":       true,
		"Labels":          true,
		"Selector":        true,
	}

	entityType := reflect.TypeOf(Entity{})
	for i := 0; i < entityType.NumField(); i++ {
		f := entityType.Field(i)
		tag := f.Tag.Get("json")
		if expectedRedacted[f.Name] {
			if tag != "-" {
				t.Errorf("Entity.%s must have json:\"-\", got %q", f.Name, tag)
			}
		} else if tag == "-" || tag == "" {
			t.Errorf("Entity.%s must have a non-empty snake_case json tag, got %q", f.Name, tag)
		}
	}

	dtos := []any{
		Entity{},
		Container{},
		Endpoint{},
		Port{},
		Asset{},
		Edge{},
		Flow{},
		Aggregate{},
		Agent{},
		Event{},
		Snapshot{},
		Delta{},
	}

	for _, dto := range dtos {
		rt := reflect.TypeOf(dto)
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			tag := f.Tag.Get("json")
			if tag == "" {
				t.Errorf("%s.%s missing json tag", rt.Name(), f.Name)
				continue
			}
			if tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]
			if name == "" || strings.ToLower(name) != name || strings.Contains(name, "-") {
				t.Errorf("%s.%s json tag %q is not valid snake_case", rt.Name(), f.Name, tag)
			}
		}
	}
}

func TestDTORoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	readyFalse := false
	zero := int32(0)

	snap := Snapshot{
		Epoch:    "epoch-1",
		Sequence: 42,
		Entities: []Entity{
			{
				UID:         "svc-1",
				Kind:        "Service",
				Name:        "web",
				Namespace:   "default",
				ServiceName: "web",
				ServiceType: "ClusterIP",
				Backends:    []string{"pod-1"},
				Ports:       []Port{{Protocol: "TCP", Port: 80}},
				Ready:       &readyFalse,
				Replicas:    &zero,
				Created:     now,
			},
		},
		Edges: []Edge{
			{
				ID:         "edge-1",
				From:       "pod-1",
				To:         "svc-1",
				Type:       "connects",
				Origin:     "ebpf",
				Evidence:   "tcp_connect",
				Confidence: 0.9,
			},
		},
		Flows: []Aggregate{
			{
				Key:        "k1",
				Level:      "pod",
				From:       "pod-1",
				To:         "svc-1",
				Evidence:   "conntrack",
				Confidence: 1.0,
				Flow: Flow{
					SrcIP:       "10.0.0.1",
					DstIP:       "10.96.0.10",
					Protocol:    "TCP",
					Direction:   "egress",
					Node:        "node-1",
					BackendIP:   "10.0.0.2",
					SrcPort:     45000,
					DstPort:     80,
					BackendPort: 8080,
					Bytes:       1024,
					Packets:     10,
					CgroupID:    77,
					Observed:    now,
				},
			},
		},
		Agents: []Agent{
			{
				ID:         "agent-1",
				Node:       "node-1",
				Session:    "sess-1",
				Capability: "cgroup_skb",
				Lost:       0,
				Sequence:   42,
				LastSeen:   now,
			},
		},
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}

	var decoded Snapshot
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}

	if !reflect.DeepEqual(snap, decoded) {
		t.Fatalf("snapshot round-trip mismatch:\ngot:  %+v\nwant: %+v", decoded, snap)
	}

	delta := Delta{
		Epoch:    "epoch-1",
		Type:     "event",
		ID:       "ev-1",
		Sequence: 43,
		Event: &Event{
			ID:       "ev-1",
			UID:      "svc-1",
			Type:     "updated",
			Source:   "k8s",
			Previous: "0",
			Current:  "1",
			Observed: now,
			Sequence: 43,
		},
	}

	dRaw, err := json.Marshal(delta)
	if err != nil {
		t.Fatalf("marshal delta: %v", err)
	}

	var dDecoded Delta
	if err := json.Unmarshal(dRaw, &dDecoded); err != nil {
		t.Fatalf("unmarshal delta: %v", err)
	}

	if !reflect.DeepEqual(delta, dDecoded) {
		t.Fatalf("delta round-trip mismatch:\ngot:  %+v\nwant: %+v", dDecoded, delta)
	}
}
