package classification

import (
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestNewValidation(t *testing.T) {
	if _, err := New(map[string]string{"": "application"}); err == nil {
		t.Fatal("expected error for empty override uid")
	}
	if _, err := New(map[string]string{"uid-1": "does-not-exist"}); err == nil {
		t.Fatal("expected error for unknown manifest id")
	}
	c, err := New(map[string]string{"uid-1": "database"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c == nil {
		t.Fatal("expected non-nil classifier")
	}
}

func TestClassifyPrecedenceAndRules(t *testing.T) {
	c, err := New(map[string]string{
		"uid-override": "redis",
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	tests := []struct {
		name         string
		entity       model.Entity
		wantAssetID  string
		wantCategory string
		wantSource   string
	}{
		{
			name: "explicit override wins over hint and image",
			entity: model.Entity{
				UID:       "uid-override",
				AssetHint: "database",
				Containers: []model.Container{
					{Image: "postgres:16"},
				},
			},
			wantAssetID:  "redis",
			wantCategory: CategoryCache,
			wantSource:   SourceOverride,
		},
		{
			name: "valid asset hint wins over component and image",
			entity: model.Entity{
				UID:       "uid-hint",
				AssetHint: "object-storage",
				Labels:    map[string]string{"component": "etcd"},
				Containers: []model.Container{
					{Image: "postgres:16"},
				},
			},
			wantAssetID:  "object-storage",
			wantCategory: CategoryObjectStorage,
			wantSource:   SourceAssetHint,
		},
		{
			name: "invalid asset hint falls through",
			entity: model.Entity{
				UID:       "uid-bad-hint",
				AssetHint: "nonexistent-asset",
				Labels:    map[string]string{"component": "kube-apiserver"},
			},
			wantAssetID:  "kube-apiserver",
			wantCategory: CategoryControlPlane,
			wantSource:   SourceK8sComponent,
		},
		{
			name: "normalized image strips registry tag and digest",
			entity: model.Entity{
				UID: "uid-img",
				Containers: []model.Container{
					{Image: "ghcr.io/bitnami/postgresql:16.2@sha256:abcdef123456"},
				},
			},
			wantAssetID:  "database",
			wantCategory: CategoryDatabase,
			wantSource:   SourceImage,
		},
		{
			name: "Kafka gets its own postal hub",
			entity: model.Entity{UID: "uid-kafka", Kind: "Pod",
				Containers: []model.Container{{Image: "apache/kafka:4.1"}}},
			wantAssetID: "kafka", wantCategory: CategoryMessageBroker, wantSource: SourceImage,
		},
		{
			name: "RabbitMQ keeps its own conveyor hub",
			entity: model.Entity{UID: "uid-rabbit", Kind: "Pod",
				Containers: []model.Container{{Image: "rabbitmq:4"}}},
			wantAssetID: "message-broker", wantCategory: CategoryMessageBroker, wantSource: SourceImage,
		},
		{
			name: "Memcached shares the distinct RAM bank model",
			entity: model.Entity{UID: "uid-cache", Kind: "Pod",
				Containers: []model.Container{{Image: "memcached:1.6"}}},
			wantAssetID: "redis", wantCategory: CategoryCache, wantSource: SourceImage,
		},
		{
			name: "business services classify as Application",
			entity: model.Entity{
				UID:    "uid-biz",
				Name:   "payment-gateway-v2",
				Labels: map[string]string{"app": "payment"},
			},
			wantAssetID:  "application",
			wantCategory: CategoryApplication,
			wantSource:   SourceLabel,
		},
		{
			name: "service type LoadBalancer alone never claims external LB",
			entity: model.Entity{
				UID:         "uid-lb",
				Kind:        "Service",
				Name:        "checkout-svc",
				ServiceType: "LoadBalancer",
			},
			wantAssetID:  "application",
			wantCategory: CategoryGenericWorkload,
			wantSource:   SourceFallback,
		},
		{
			name: "port heuristic",
			entity: model.Entity{
				UID:   "uid-port",
				Kind:  "Service",
				Name:  "events-bus",
				Ports: []model.Port{{Protocol: "TCP", Port: 9092}},
			},
			wantAssetID:  "message-broker",
			wantCategory: CategoryMessageBroker,
			wantSource:   SourceHeuristic,
		},
		{
			name: "fallback generic workload",
			entity: model.Entity{
				UID:  "uid-fallback",
				Kind: "Pod",
				Name: "custom-job-123",
			},
			wantAssetID:  "application",
			wantCategory: CategoryGenericWorkload,
			wantSource:   SourceFallback,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := c.Classify(tc.entity)
			if got.AssetID != tc.wantAssetID {
				t.Errorf("AssetID = %q, want %q", got.AssetID, tc.wantAssetID)
			}
			if got.Category != tc.wantCategory {
				t.Errorf("Category = %q, want %q", got.Category, tc.wantCategory)
			}
			if got.ClassificationSource != tc.wantSource {
				t.Errorf("ClassificationSource = %q, want %q", got.ClassificationSource, tc.wantSource)
			}
			if got.MatchedRule == "" || got.Evidence == "" || got.Confidence <= 0 {
				t.Errorf("expected all Asset fields populated, got %+v", got)
			}
		})
	}
}
