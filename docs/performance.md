# Clusterium Local Microbenchmark Results

> [!NOTE]
> These measurements are local in-process microbenchmarks, not production SLOs or live-cluster guarantees.

## Environment

- **Measurement date**: 2026-12-14 (ICT), integration tree based on develop `877aa31`.

- **Go**: `1.26.0` (`linux/amd64`)
- **CPU**: AMD Ryzen 7 4800HS (16 logical CPUs)

## Measured Results

### Integration Benchmarks (`./tests/integration`)

Executed before the source move via compiled test binary (`go test -c ./tests/integration`) with `-test.run='^$' -test.bench='Benchmark(Inventory|Flows)$' -test.benchtime=1x -test.benchmem -test.count=3`:

| Benchmark | Scope | Wall Time (3 runs) | Allocated / op |
| --- | --- | --- | --- |
| `BenchmarkInventory` | 100 nodes, 1,000 services, 5,000 pods | `148.673 ms`, `174.244 ms`, `171.381 ms` | ~`58.7 MB` |
| `BenchmarkFlows` | 100,000 external flow keys | `530.063 ms`, `511.342 ms`, `538.957 ms` | ~`235.3 MB` |

- **Combined process peak RSS**: `168388 KiB` (measured via `/usr/bin/time`).
- **Concurrency note**: `BenchmarkInventory` and `BenchmarkFlows` ran sequentially in the same process, not concurrently.

### Delta Propagation (`TestDeltaPropagationSince`)

- **Scope**: 1,000 upsert + `Since` calls per run, in-process.
- **p95 latency (3 runs)**: `47.562 µs`, `20.185 µs`, `21.791 µs`.

### Agent Flow Aggregation (`BenchmarkAgentAdd`)

Executed separately with `-test.benchtime=1s`:

- **Scope**: 4,096 tuples.
- **Result**: `92.99 ns/op`, `0 B/op` (rounded over `13,405,770` iterations, prepopulated steady state; verified no sender loss).

## Exclusions & Gaps

- Allocation totals are cumulative per operation, not retained heap or process RSS. No production CPU, memory or latency budget has been validated.

- **No concurrent workload**: Inventory and flow benchmarks were measured separately, not under simultaneous load.
- **Missing live-cluster measurements**:
  - Idle CPU and memory footprint.
  - Sustained resource usage under real cluster churn.
  - Network, gRPC transport, TLS/auth, and kernel eBPF (`cgroup/skb`) overhead.

## Reproduction Commands

```bash
# Build integration test binary and run Inventory/Flows benchmarks
go -C backend test -c ./tests/integration
/usr/bin/time -v ./backend/integration.test -test.run='^$' -test.bench='Benchmark(Inventory|Flows)$' -test.benchtime=1x -test.benchmem -test.count=3

# Run BenchmarkAgentAdd separately
go -C backend test -run='^$' -bench='^BenchmarkAgentAdd$' -benchtime=1s -benchmem ./tests/integration

# CPU and memory profiling with pprof
go -C backend test -run='^$' -bench='Benchmark(Inventory|Flows)$' -benchtime=1x -benchmem -cpuprofile=cpu.prof -memprofile=mem.prof ./tests/integration
go -C backend tool pprof -http=127.0.0.1:0 cpu.prof

# Race detector verification
go -C backend test -race ./...
```
