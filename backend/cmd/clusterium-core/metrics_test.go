package main

import (
	"strings"
	"sync/atomic"
	"testing"

	discengine "github.com/tnqbao/clusterium/internal/discovery"
	"github.com/tnqbao/clusterium/internal/state"
)

func TestFormatExtraMetrics_EmptyDiscoveryNoGRPC(t *testing.T) {
	engine := discengine.New(nil, nil, "", nil, nil, nil)
	store := state.New(nil, nil, nil, nil, 0, 0, 0, 0)
	var aggDurationNanos atomic.Uint64
	aggDurationNanos.Store(250_000_000)

	out := formatExtraMetrics(engine, store, nil, &aggDurationNanos)

	wantLines := []string{
		"# HELP clusterium_discovery_errors_total Total discovery and watch/normalize errors.",
		"# TYPE clusterium_discovery_errors_total counter",
		"clusterium_discovery_errors_total 0",
		"# HELP clusterium_discovery_capacity_rejections_total Total fail-closed discovery inventory capacity rejections.",
		"# TYPE clusterium_discovery_capacity_rejections_total counter",
		"clusterium_discovery_capacity_rejections_total 0",
		"# HELP clusterium_metrics_api_available Whether the optional Kubernetes metrics.k8s.io/v1beta1 API was available during discovery (1 = available, 0 = unavailable).",
		"# TYPE clusterium_metrics_api_available gauge",
		"clusterium_metrics_api_available 0",
		"# HELP clusterium_discovery_resource_synced Whether each tracked Kubernetes resource has reconciled and is being watched (1 = active, 0 = unavailable).",
		"# TYPE clusterium_discovery_resource_synced gauge",
		"# HELP clusterium_store_dropped_total Total items dropped or evicted by the state store.",
		"# TYPE clusterium_store_dropped_total counter",
		"clusterium_store_dropped_total 0",
		"# HELP clusterium_ingest_accepted_total Total flow records accepted by gRPC ingest.",
		"# TYPE clusterium_ingest_accepted_total counter",
		"clusterium_ingest_accepted_total 0",
		"# HELP clusterium_ingest_gaps_total Total sequence gaps detected by gRPC ingest.",
		"# TYPE clusterium_ingest_gaps_total counter",
		"clusterium_ingest_gaps_total 0",
		"# HELP clusterium_ingest_aggregation_duration_seconds Duration of the latest ingest aggregation call in seconds.",
		"# TYPE clusterium_ingest_aggregation_duration_seconds gauge",
		"clusterium_ingest_aggregation_duration_seconds 0.25",
	}

	for _, want := range wantLines {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("output missing %q\nfull output:\n%s", want, out)
		}
	}

	if strings.Contains(out, "clusterium_metrics_api_available{") {
		t.Errorf("clusterium_metrics_api_available must not have labels\nfull output:\n%s", out)
	}
}
