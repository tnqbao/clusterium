# Clusterium Local Microbenchmark Results

> [!NOTE]
> These measurements are local in-process microbenchmarks, not production SLOs or live-cluster guarantees.

## Environment

- **Go**: `1.26.11` (`linux/amd64`)
- **CPU**: AMD Ryzen 7 4800HS (16 logical CPUs)

## Measured Results

### Integration Benchmarks (`./tests/integration`)

Executed via compiled test binary (`go test -c ./tests/integration`) with `-test.v -test.bench='Benchmark(Inventory|Flows)$' -test.benchtime=1x -test.benchmem -test.count=3`:

| Benchmark | Scope | Wall Time (3 runs) | Allocated / op |
| --- | --- | --- | --- |
| `BenchmarkInventory` | 100 nodes, 1,000 services, 5,000 pods | `115.784 ms`, `111.351 ms`, `100.928 ms` | ~`60.6 MB` |
| `BenchmarkFlows` | 100,000 external flow keys | `477.005 ms`, `483.853 ms`, `557.659 ms` | ~`235.2 MB` |

- **Combined process peak RSS**: `169388 KiB` (measured via `/usr/bin/time`).
- **Concurrency note**: `BenchmarkInventory` and `BenchmarkFlows` ran sequentially in the same process, not concurrently.

### Delta Propagation (`TestDeltaPropagationSince`)

- **Scope**: 1,000 upsert + `Since` calls per run, in-process.
- **p95 latency (3 runs)**: `31.728 µs`, `27.540 µs`, `20.368 µs`.

### Agent Flow Aggregation (`BenchmarkAgentAdd`)

Executed separately with `-test.benchtime=1s`:

- **Scope**: 4,096 tuples.
- **Result**: `100.5 ns/op`, `0 B/op` (rounded over `10,980,180` iterations).

## Exclusions & Gaps

- **No concurrent workload**: Inventory and flow benchmarks were measured separately, not under simultaneous load.
- **Missing live-cluster measurements**:
  - Idle CPU and memory footprint.
  - Sustained resource usage under real cluster churn.
  - Network, gRPC transport, TLS/auth, and kernel eBPF (`cgroup/skb`) overhead.

## Reproduction Commands

```bash
# Build integration test binary and run Inventory/Flows benchmarks
go test -c ./tests/integration
/usr/bin/time -v ./integration.test -test.v -test.bench='Benchmark(Inventory|Flows)$' -test.benchtime=1x -test.benchmem -test.count=3

# Run BenchmarkAgentAdd separately
go test -run='^$' -bench='^BenchmarkAgentAdd$' -benchtime=1s -benchmem ./tests/integration

# CPU and memory profiling with pprof
go test -run='^$' -bench='Benchmark(Inventory|Flows)$' -benchtime=1x -benchmem -cpuprofile=cpu.prof -memprofile=mem.prof ./tests/integration
go tool pprof -http=:0 cpu.prof

# Race detector verification
go test -race ./...
```
