# Clusterium Engineering Rules (`RULE_MUST_FOLLOW.md`)

All contributors and implementation workers for `github.com/tnqbao/clusterium` MUST follow these rules.

## 1. Architecture & Scope
- **Go Module**: `github.com/tnqbao/clusterium`.
- **Binaries**: Modular monolith `cmd/clusterium-core` and separate node daemon `cmd/clusterium-agent`.
- **No Extra Infrastructure**: No external databases, message brokers, or sidecar services required. State is bounded and in-memory.
- **Authorized Scope**: Same-repo Next.js frontend is permitted when consuming Core read-only APIs using existing GLBs; no invented telemetry/metrics and no claims of unimplemented features. Mark all unverified work as open in `TODO.md`.

## 2. Idiomatic Go & Dependency Injection
- **Explicit Constructor Injection**: Wire all dependencies explicitly in `cmd/` entrypoints. Avoid global mutable state, package-level singletons, and `init()` side effects.
- **Narrow Interfaces**: Define small, consumer-owned interfaces at the point of use rather than large provider-side interfaces.
- **Contexts**: Pass `context.Context` as the first parameter of all blocking, I/O, and lifecycle methods. Respect cancellation and deadlines; never call `context.Background()` inside internal packages.
- **Structured Logging**: Use `log/slog` exclusively with structured key-value fields. Do not use `fmt.Print*` or the standard `log` package for runtime logging.
- **Graceful Shutdown**: Handle `SIGINT`/`SIGTERM` cleanly, cancel root contexts, drain or bound-wait for goroutines, close gRPC/HTTP/eBPF/discovery resources within a bounded shutdown timeout.

## 3. Bounded Memory, Concurrency & Backpressure
- **Bounded Resources**: Every queue, channel, cache, ring buffer, IP history, and delta stream MUST have explicit upper bounds and deterministic eviction or drop policies.
- **Bounded Concurrency**: Use explicit worker pools or semaphores; never spawn unbounded goroutines per request, pod, or packet.
- **Backpressure & Loss Accounting**: When buffers saturate, apply explicit backpressure or drop with atomic loss counters and capability heartbeats—never block the kernel/eBPF fast path or OOM the process.

## 4. Kubernetes & Security Boundaries
- **Read-Only Discovery**: Use `client-go` dynamic clients with bounded, paginated list/watch controllers; allow only `get`, `list`, and `watch` operations. Do not use unbounded informer notification queues. Require complete-snapshot reconciliation, readiness invalidation on interruption, and fail-closed capacity rejection. Never request `Secret` resources or inspect packet/application payloads.
- **Allowlisted Normalization**: Normalize Kubernetes objects into strict allowlisted DTOs immediately. Use UID-based ownership resolution and `spec.nodeName` only for pod-to-node placement.
- **Agent Authentication**: `clusterium-agent` authenticates to `clusterium-core` gRPC v1 over TLS using projected, audience-bound Kubernetes ServiceAccount tokens. Core validates tokens against Kubernetes public JWKS and binds each stream/batch to live Pod UID and node identity.
- **Least Privilege**: Helm charts and manifests MUST enforce least-privilege RBAC, minimal Linux capabilities for `clusterium-agent` eBPF (`cgroup/skb`), and non-root execution for `clusterium-core`.

## 5. Testing & Verification
- **Formatting & Static Checks**: Run `gofmt` and `go vet` on all Go code.
- **Unit & Race Tests**: Hand-written logic MUST have unit test coverage and pass `go -C backend test -race ./...`; generated files are tested via their consumers (no blanket coverage rules for test helpers).
- **Live & Performance Verification**: Maintain explicit verification gates for live cluster discovery, real traffic eBPF observation, rollout/resync behavior, Helm installation, and benchmarks targeting 100 nodes / 1,000 services / 5,000 pods / 100,000 flows.
- **Honest Reporting**: Only mark tasks complete in `TODO.md` after direct verification; keep unverified items open.

## 6. Git Flow, Commits & Review
- **Branching Model**: Use Git Flow with `master` (releases), `develop` (integration), and short-lived `feat/*`, `fix/*`, and `refactor/*` branches.
- **Conventional Commits**: All commits MUST follow Conventional Commits (`feat:`, `fix:`, `refactor:`, `docs:`, `test:`, `chore:`, `build:`, `ci:`).
- **Small PRs & Independent Review**: Keep pull requests small, focused, and scoped to a single concern. Require passing CI (build, `gofmt`, `go vet`, unit + `-race` tests) and independent review before merging.
- **Authorization & PR Checks**: Local feature commits are allowed. Destructive actions, production deployments, and remote merges into `master` or `develop` require explicit authorization from the repository owner and passing PR checks.

## 7. Clean Code (Go)
- **Guard Clauses & Shallow Control Flow**: Validate inputs and return early on errors or edge cases to keep indentation shallow and the happy path unindented.
- **Single Domain Responsibility**: Keep each function focused on one coherent domain responsibility rather than mixing unrelated state mutations, branching, and formatting.
- **Concrete Helper Names**: Give extracted helpers specific, domain-meaningful names that describe what they do instead of generic labels like `process`, `handle`, or `helper`.
- **Layered Separation**: Separate lifecycle/request orchestration from pure domain rules and transport (HTTP/gRPC/wire) encoding or decoding.
- **Limit Duplication**: Extract shared logic when non-trivial rules or transformations repeat, while keeping trivial code clear and avoiding premature abstraction.
- **Edge Cases & Counter Resets**: Cover boundary conditions, invalid inputs, error paths, and metric/loss counter resets explicitly in unit tests.
- **No Arbitrary Line Limits or Mandatory Tools**: Judge readability by clarity and cohesion—do not enforce arbitrary line-count caps or require new mandatory linters.
- **Optional Complexity Review**: When reviewing complex hand-written Go code, optionally run `gocognit` excluding tests and generated files:
  ```bash
  gocognit -over 15 -ignore '(_test|\.pb|_bpfel|_bpfeb)\.go$' .
  ```
