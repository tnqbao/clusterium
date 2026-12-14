package main

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"

	discengine "github.com/tnqbao/clusterium/internal/discovery"
	"github.com/tnqbao/clusterium/internal/ingest"
	"github.com/tnqbao/clusterium/internal/state"
)

func formatExtraMetrics(
	engine *discengine.Engine,
	store *state.Store,
	ingestSrv *ingest.Server,
	aggDurationNanos *atomic.Uint64,
) string {
	var b strings.Builder

	writePromHeader(&b, "clusterium_discovery_errors_total", "counter", "Total discovery and watch/normalize errors.")
	fmt.Fprintf(&b, "clusterium_discovery_errors_total %d\n", engine.Errors())
	writePromHeader(&b, "clusterium_discovery_capacity_rejections_total", "counter", "Total fail-closed discovery inventory capacity rejections.")
	fmt.Fprintf(&b, "clusterium_discovery_capacity_rejections_total %d\n", engine.CapacityRejected())

	metricsAvail := 0
	if engine.MetricsAvailable() {
		metricsAvail = 1
	}
	writePromHeader(&b, "clusterium_metrics_api_available", "gauge", "Whether the optional Kubernetes metrics.k8s.io/v1beta1 API was available during discovery (1 = available, 0 = unavailable).")
	fmt.Fprintf(&b, "clusterium_metrics_api_available %d\n", metricsAvail)

	status := engine.Status()
	resources := make([]string, 0, len(status))
	for res := range status {
		resources = append(resources, res)
	}
	sort.Strings(resources)

	writePromHeader(&b, "clusterium_discovery_resource_synced", "gauge", "Whether each tracked Kubernetes resource has reconciled and is being watched (1 = active, 0 = unavailable).")
	for _, res := range resources {
		val := 0
		if status[res] {
			val = 1
		}
		fmt.Fprintf(&b, "clusterium_discovery_resource_synced{resource=%q} %d\n", escapePromLabel(res), val)
	}

	writePromHeader(&b, "clusterium_store_dropped_total", "counter", "Total items dropped or evicted by the state store.")
	fmt.Fprintf(&b, "clusterium_store_dropped_total %d\n", store.Dropped())

	var accepted, gaps uint64
	if ingestSrv != nil {
		accepted = ingestSrv.Accepted()
		gaps = ingestSrv.Gaps()
	}

	writePromHeader(&b, "clusterium_ingest_accepted_total", "counter", "Total flow records accepted by gRPC ingest.")
	fmt.Fprintf(&b, "clusterium_ingest_accepted_total %d\n", accepted)

	writePromHeader(&b, "clusterium_ingest_gaps_total", "counter", "Total sequence gaps detected by gRPC ingest.")
	fmt.Fprintf(&b, "clusterium_ingest_gaps_total %d\n", gaps)

	var aggSec float64
	if aggDurationNanos != nil {
		aggSec = float64(aggDurationNanos.Load()) / 1e9
	}
	writePromHeader(&b, "clusterium_ingest_aggregation_duration_seconds", "gauge", "Duration of the latest ingest aggregation call in seconds.")
	fmt.Fprintf(&b, "clusterium_ingest_aggregation_duration_seconds %g\n", aggSec)

	return b.String()
}

func writePromHeader(b *strings.Builder, name, metricType, help string) {
	b.WriteString("# HELP ")
	b.WriteString(name)
	b.WriteByte(' ')
	b.WriteString(help)
	b.WriteString("\n# TYPE ")
	b.WriteString(name)
	b.WriteByte(' ')
	b.WriteString(metricType)
	b.WriteByte('\n')
}

func escapePromLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return strings.ReplaceAll(v, `"`, `\"`)
}
