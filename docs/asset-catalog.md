# Functional asset catalog

The first-batch baseline was the local release checkpoint `release/beta-1` at `2880441efe7ec36138fc264336f1bb0b150d90c0`, the source used for ui.13. The first batch below is historical; see the full catalog section for the current scope.

The embedded manifest owns model identifiers, size, category, type, and geometry variant. Optional `component_category`, `component_type`, and `variant` fields are catalog data, not additions to the live snapshot wire format. Classifier precedence remains UID override, asset hint, component label, image, names, heuristics, fallback. Kubernetes resource kinds and Service types are distinct from the functional role. Envoy and HAProxy exact image basenames map to the proxy terminal; Kafka and Redpanda map to event streaming. Unknown workloads retain the application fallback. The existing kind-based presentation of Services and Ingress is unchanged.

| Role | Presentation | State |
| --- | --- | --- |
| Application | Modern office | Preserved |
| Database | PostgreSQL warehouse | Preserved, forklift parked by default |
| Cache | Redis memory/depot asset | Preserved; express-depot variants pending |
| Object storage | Container yard | Preserved, machinery parked |
| Message broker | Sorting depot | Preserved, conveyors parked |
| Event streaming | Two parallel tracks and a dispatch gantry | Rebuilt for Kafka; reused by Redpanda |
| DNS | Wireframe-globe Directory Center | Preserved |
| API gateway | Request dispatch center | Existing visual; separate product detection and variant pending |
| Load balancer | Distribution terminal | Preserved; junction redesign pending |
| Reverse proxy | Sheltered transit lanes | New, for Envoy and HAProxy |

The railway is 73,108 bytes and 1,372 triangles vs. 92,012 bytes and 1,548 triangles for the previous Kafka mesh. The proxy is 56,952 bytes and 1,048 triangles. Each new model is one mesh with six material groups, bottom-center origin, and no textures, lights, or clips. Blender generator: `frontend/scripts/blender/build_functional_batch.py`; set `PACK_OUT` and run via Blender MCP. Architecture is static by default; runtime-observed traffic and pod lifecycle motion are separate.

## Measured on the local fixture

Chromium headless SwiftShader at 1300×860, scripted alternating wheel movement, 20 sampled intervals, no cluster connection. GPU memory was not available on this fixture. The map caps presented models at 120; 500/1,000 represent input resources, not simultaneously rendered buildings. Draws and submitted triangles are totals across the sample, not per-asset budgets.

| Input Pods | Draw calls before → after | Submitted triangles before → after | RAF p95 before → after |
| --- | ---: | ---: | ---: |
| 100 | 20,400 → 17,540 | 3,591,480 → 3,659,080 | 16.8 → 16.7 ms |
| 500 | 24,200 → 20,900 | 4,252,440 → 4,330,440 | 16.8 → 16.7 ms |
| 1,000 | 24,200 → 20,900 | 4,252,440 → 4,330,440 | 16.7 → 16.7–16.8 ms on two serial pairs |

The initial 1,000-input run reached 33.3 ms p95; the serial repeats did not reproduce it. These samples do not prove a production FPS improvement. Both variants issued zero idle draws in the dense 720 ms sample. In the serial 1,000-Pod runs, Kafka transfers took 3.4–5.8 ms before and 4.7–5.6 ms after on loopback; reduced payload size was verified, not faster transfer. Run `node --experimental-websocket frontend/scripts/bench-assets.cjs /path/to/chromium /path/to/static/export 1000 candidate` (or `baseline` against the checkpoint export).

## First-batch limitations (historical)

At that checkpoint the product/capability hierarchy and product-specific material overrides are not wired through the API. Existing non-PostgreSQL database variants may still use the common warehouse. Remaining Phase 1 redesigns and Phases 2–3 are unimplemented in this batch. Cross-instance GPU batching, actual GPU memory, and production performance remain unverified.

## Full functional library

The gallery branch expands the model registry to all 43 functional roles. The catalog records one default per role, plus legacy variants and named products. Blender sources are split by group under `frontend/scripts/blender/catalog/`. Run `build_catalog_pack.py` with `PACK_OUT`; optionally select groups with `PACK_GROUPS` and review specific assets with `PACK_RENDER`. The importer checks geometry budgets, unit scale, and manifest sizes. The retained Directory Center and warehouse keep their existing origins and footprints.

An explicit `clusterium.io/component-type` label selects a known functional type without claiming a product. An asset hint or UID override still wins. The Core can then match the declared image and enrich the DTO with the role, product, variant and up to eight functional capabilities. A match from an image is evidence for the visual classification, not proof a capability is enabled. Additional capabilities describe matched images in the resource, not measurements. Unknown workloads use the neutral building. Kubernetes resource kind and Service type remain independently represented.

Product colors reuse the base mesh with a bounded cache of material overrides. Those colors do not encode health. Base architecture remains static, including the railcars and warehouse equipment. Topology dynamics still come from actual Pod lifecycle and observed flows.

The public `/test` route is a separate, token-free asset gallery with labeled sample resources, no Kubernetes client, and no production API calls. Its deployment lives under `deploy/preview`. Builds set `NEXT_PUBLIC_CLUSTERIUM_PREVIEW=1`, generate the preview catalog via `frontend/scripts/stage-catalog.mjs`, then embed the export in `clusterium-preview`. Root builds must leave this flag unset. The preview route has no control or log APIs.

Use `/test/?scenario=rollout` → **Run sample rollout** to see the synthetic
replacement sequence. The sample sends scheduled, Ready, terminating and
removed events to the normal map renderer. It does not restart workloads.
In the Pod map, Pending Pods awaiting a node stay in Inventory. Once a node
is assigned, the foundation rises and a crane swings two prefabricated
sections from a striped loading bay into place. Waiting Pods can show an
amber roof lamp. Pause motion stops crash icon sway without hiding warnings.
Removal reverses the route to the same bay, roof
first. Each rig stays in its lot; six sites share one motion budget, with no
queue. The timings are illustrative, not rollout-duration measurements.

The preview is opt-in. From the repository root, render its Deployment,
Service, Middleware and Ingress with an explicit DNS name, e.g.
`python3 deploy/render-ingress.py preview --host gallery.example.org > preview.yaml`.
Do not apply the raw template. Review the local image, host and edge TLS
configuration before applying the output; this preview does not configure TLS.

The map still limits visible models to 120; 500 and 1,000 are input counts. The expanded catalog is not a claim that thousands of buildings can be rendered concurrently. New models are single-mesh, use at most six materials, and have no cosmetic animation or external texture dependencies. Product variants are visual classifications and not certification or endorsement.

## Final pre-promotion render benchmark

The same 43-role fixture feeds each build; Beta 1 uses legacy or generic stand-ins where it has no matching model. Browser and sample method are as above. Manufacturing movement and traffic are not synthesized. Resource timings are loopback, not Internet SLAs.

| Input Pods | Submitted draw calls before → after | Submitted triangles before → after | RAF p95 before → after |
| --- | ---: | ---: | ---: |
| 100 | 19,215 → 12,700 | 3,199,182 → 2,374,920 | 200.0 → 16.7 ms |
| 500 | 22,701 → 15,040 | 3,817,422 → 2,782,040 | 399.9 → 16.7 ms |
| 1,000 | 22,701 → 15,040 | 3,817,422 → 2,782,040 | 249.9 → 16.7 ms |

Candidate issued zero WebGL draw calls while idle in all sampled scenes. The shorter software-renderer sample at the 120-model cap is not a device-level performance guarantee. Gallery smoke loaded all 48 published models with no production API traffic.

## Map display preferences and Service visuals

**Simple** keeps a small set of familiar silhouettes, bakes opaque colors into a single compact mesh where possible, and uses a 1× drawing buffer. It does not reduce the resource count or disable observed traffic. **Detailed** uses the full catalog. Each browser remembers its choice. Switching keeps the drawing context, positions, and previously visible geometry until replacements load; model load/decode concurrency is limited to three.

**Map JSON** opens the local display editor. Download `clusterium-display.json`, edit it, then choose **Open JSON file** and **Apply**. The editor also accepts direct edits. All preferences are local to the browser and affect the map only (not the inventory or Kubernetes). Example:

```json
{
  "version": 1,
  "hiddenKinds": ["service"],
  "hiddenTypes": ["cache"],
  "hiddenAssets": [],
  "typeAssets": { "database": "database-generic" },
  "objects": { "pod-uid-from-inspector": { "hidden": true } }
}
```

Individual object entries can set `asset` to a registered ID instead of `hidden`. Explicit local object choices win over type choices; hiding wins over an appearance override. An invalid document leaves saved preferences unchanged.

A ClusterIP Service may reuse a backend model only when its declared EndpointSlices expose ready Pod targets in the same namespace and those Pods agree on the role and model. The map marks this as **Backend asset**; it does not indicate actual traffic or health of the Service. Empty, ambiguous, external and selector-only targets fall back instead of guessing. DNS and the distinct LoadBalancer silhouette retain their existing representations. ServiceLB Pods and metrics-server are recognized by their actual controller or image roles.

**Settings → Map display** now owns the asset detail choice and JSON mapping editor. The initial document includes the registered defaults in `typeAssets` and current map objects keyed by UID, with names and their automatic asset (`autoAsset`). Saving an unchanged export does not create overrides or pin recognized product variants. Change an `asset` value to override an object, or set `hidden: true` to hide it locally. `defaultTypes` marks the type entries that came from the built-in catalog; remove a custom type entry or reset the draft to restore automatic selection.

### Clusterium workload landmarks

The standard Core, Agent, private Console, and asset gallery manifests set a
`clusterium.io/asset` annotation on the Pod template. The map uses the existing
allowlisted asset hint regardless of the Pod name or namespace, and retains an
explicit hint in the simple and detailed map styles. Override the Core or Agent
hint in their Helm `podAnnotations` values; edit the Console or gallery Pod
template annotations if installed from the raw manifests. This affects visuals
only; it does not change Pod health, traffic, or privileges.
