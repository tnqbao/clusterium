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
			name: "Kafka uses the event railway",
			entity: model.Entity{UID: "uid-kafka", Kind: "Pod",
				Containers: []model.Container{{Image: "apache/kafka:4.1"}}},
			wantAssetID: "kafka", wantCategory: CategoryEventStreaming, wantSource: SourceImage,
		},
		{
			name: "RabbitMQ keeps its own conveyor hub",
			entity: model.Entity{UID: "uid-rabbit", Kind: "Pod",
				Containers: []model.Container{{Image: "rabbitmq:4"}}},
			wantAssetID: "message-broker", wantCategory: CategoryMessageBroker, wantSource: SourceImage,
		},
		{
			name: "Memcached uses the express depot",
			entity: model.Entity{UID: "uid-cache", Kind: "Pod",
				Containers: []model.Container{{Image: "memcached:1.6"}}},
			wantAssetID: "cache-express", wantCategory: CategoryCache, wantSource: SourceImage,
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
			wantAssetID:  "generic-building",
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
			wantAssetID:  "generic-building",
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

func TestTransportArchitecturesAreNotInferredFromKubernetesKind(t *testing.T) {
	c, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		image, asset, category string
	}{
		{"docker.io/envoyproxy/envoy:v1", "reverse-proxy-transit", CategoryReverseProxy},
		{"docker.io/library/haproxy:3", "reverse-proxy-transit", CategoryReverseProxy},
		{"docker.io/redpandadata/redpanda:v1", "kafka", CategoryEventStreaming},
		{"docker.io/library/rabbitmq:4", "message-broker", CategoryMessageBroker},
		{"docker.io/library/nginx:stable", "generic-building", CategoryGenericWorkload},
	} {
		got := c.Classify(model.Entity{Kind: "Pod", Name: "workload", Containers: []model.Container{{Image: tc.image}}})
		if got.AssetID != tc.asset || got.Category != tc.category {
			t.Errorf("%s: got %s (%s), want %s (%s)", tc.image, got.AssetID, got.Category, tc.asset, tc.category)
		}
	}
}

func TestSemanticRoleProductAndCapabilities(t *testing.T) {
	c, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Classify(model.Entity{
		Kind: "Pod",
		Containers: []model.Container{
			{Image: "docker.io/library/mysql:8"},
			{Image: "quay.io/prometheus/prometheus:v3"},
		},
	})
	if got.AssetID != "database-generic" || got.ComponentCategory != "data" ||
		got.ComponentType != "database" || got.Product != "mysql" || got.Accent != "#4C819F" ||
		got.Capabilities != "metrics,metrics-scrape,relational-storage" {
		t.Fatalf("unexpected catalog identity: %+v", got)
	}
	got = c.Classify(model.Entity{
		Kind: "Pod", Labels: map[string]string{componentTypeLabel: "reverse_proxy"},
		Containers: []model.Container{{Image: "nginx:stable"}},
	})
	if got.AssetID != "reverse-proxy-transit" || got.Product != "" || got.ClassificationSource != SourceLabel {
		t.Fatalf("metadata role must not fabricate a product: %+v", got)
	}
	got = c.Classify(model.Entity{Kind: "Service", ServiceType: "LoadBalancer"})
	if got.ComponentType != "unknown" || got.Product != "" {
		t.Fatalf("Kubernetes Service type is not a component role: %+v", got)
	}
}

func TestSharedModelPreservesProductIdentity(t *testing.T) {
	c, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"gitlab-runner", "gitlab-runner"}, {"jenkins", "jenkins"}, {"opensearch", "opensearch"}, {"meilisearch", "meilisearch"}, {"kube-dns", "kube-dns"}, {"cilium", "cilium"}, {"calico/node", "calico"}} {
		got := c.Classify(model.Entity{Containers: []model.Container{{Image: pair[0] + ":test"}}})
		if got.Product != pair[1] {
			t.Errorf("%q: got product %q, want %q", pair[0], got.Product, pair[1])
		}
	}
}
