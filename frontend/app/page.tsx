"use client";

import dynamic from "next/dynamic";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import type { Aggregate, Edge, Entity, FlowActivity } from "../src/live";
import { NodeDirectory } from "../src/NodeDirectory";
import { useCluster } from "../src/useCluster";

import type { CityProps } from "../src/City";
import { collectRelated, MAX_ROWS, namespaceScope, paginate, type PageSlice } from "../src/dashboard-state";
import { nodeComponentHints, normalizeKind, scopeCityEntities } from "../src/city-layout";

const City = dynamic<CityProps>(() => import("../src/City"), { ssr: false });

type TabKey = "topology" | "inventory" | "flows" | "agents";

const TABS: { key: TabKey; label: string }[] = [
  { key: "topology", label: "Topology" },
  { key: "inventory", label: "Inventory" },
  { key: "flows", label: "Flows" },
  { key: "agents", label: "Agents" },
];

const KIND_PRIORITY: Record<string, number> = {
  Node: 0,
  Workload: 1,
  Service: 2,
  Pod: 3,
  Event: 5,
};

const kindPriority = (kind: string) => KIND_PRIORITY[kind] ?? 4;

function formatRangeMeta(start: number, end: number, total: number): string {
  return total === 0 ? "Showing 0 of 0" : `Showing ${start}-${end} of ${total}`;
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const exp = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / 1024 ** exp;
  return `${val >= 10 || exp === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[exp]}`;
}

function formatConfidence(confidence: number): string {
  if (!Number.isFinite(confidence)) return "";
  if (confidence >= 0 && confidence <= 1) return `${Math.round(confidence * 100)}%`;
  return String(confidence);
}

const entityName = (e: Entity) => (e.namespace ? `${e.namespace}/${e.name}` : e.name);

function compareEntities(a: Entity, b: Entity): number {
  const prioDiff = kindPriority(a.kind) - kindPriority(b.kind);
  if (prioDiff !== 0) return prioDiff;
  const nameDiff = entityName(a).localeCompare(entityName(b));
  return nameDiff !== 0 ? nameDiff : a.uid.localeCompare(b.uid);
}

const resolveName = (uid: string, byUid: Map<string, Entity>) => {
  const e = byUid.get(uid);
  return e ? entityName(e) : uid;
};

const matchesQuery = (parts: Array<string | number | undefined>, q: string) =>
  !q || parts.filter((v) => v !== undefined && v !== "").join(" ").toLowerCase().includes(q);

function Pager({
  paged,
  label,
  onPageChange,
}: {
  paged: PageSlice<unknown>;
  label: string;
  onPageChange: (nextPage: number) => void;
}) {
  if (paged.total <= MAX_ROWS) return null;
  return (
    <nav className="pager" aria-label={`${label} pagination`}>
      <button type="button" onClick={() => onPageChange(paged.page - 1)} disabled={paged.page <= 0}>
        Previous
      </button>
      <span aria-live="polite">
        {paged.start}-{paged.end} of {paged.total}
      </span>
      <button type="button" onClick={() => onPageChange(paged.page + 1)} disabled={paged.page >= paged.totalPages - 1}>
        Next
      </button>
    </nav>
  );
}

function EntityList({
  paged,
  selectedUid,
  onSelect,
  onPageChange,
  title,
  emptyMessage,
  showMeta,
}: {
  paged: PageSlice<Entity>;
  selectedUid: string | null;
  onSelect: (uid: string) => void;
  onPageChange: (nextPage: number) => void;
  title: string;
  emptyMessage: string;
  showMeta?: boolean;
}) {
  return (
    <>
      <div className="panel-header">
        <h2>{title}</h2>
        <span className="panel-meta">{formatRangeMeta(paged.start, paged.end, paged.total)}</span>
      </div>
      <ul className="entity-list">
        {paged.items.length > 0 ? (
          paged.items.map((e) => (
            <li key={e.uid}>
              <button type="button" className={selectedUid === e.uid ? "row-btn active" : "row-btn"} onClick={() => onSelect(e.uid)}>
                <span className="row-kind" data-kind={e.kind}>{e.kind}</span>
                <span className="row-name">{entityName(e)}</span>
                {showMeta && <span className="row-meta">{e.phase ?? (e.ready ? "Ready" : e.node_name ?? "")}</span>}
              </button>
            </li>
          ))
        ) : (
          <li className="empty-state">{emptyMessage}</li>
        )}
      </ul>
      <Pager paged={paged} label={title} onPageChange={onPageChange} />
    </>
  );
}

function KindBreakdown({ breakdown, total }: { breakdown: Array<{ kind: string; count: number }>; total: number }) {
  return (
    <div className="inspector-detail">
      <div className="inspector-header">
        <div>
          <div className="inspector-kind">Inventory Summary</div>
          <h2 className="inspector-title">By Kind</h2>
        </div>
      </div>
      {total > 0 ? (
        <dl className="detail-grid">
          <dt>Total</dt>
          <dd>{total}</dd>
          {breakdown.map(({ kind, count }) => (
            <Fragment key={kind}>
              <dt>{kind}</dt>
              <dd>{count}</dd>
            </Fragment>
          ))}
        </dl>
      ) : (
        <p className="panel-meta">No entities to summarize.</p>
      )}
      <p className="panel-meta">Select an entity from the inventory list to inspect its details, edges, and flows.</p>
    </div>
  );
}

function EntityInspector({
  entity,
  entityByUid,
  relatedEdges,
  totalRelatedEdges,
  relatedFlows,
  totalRelatedFlows,
  onSelect,
  onReset,
}: {
  entity: Entity;
  entityByUid: Map<string, Entity>;
  relatedEdges: Edge[];
  totalRelatedEdges: number;
  relatedFlows: Aggregate[];
  totalRelatedFlows: number;
  onSelect: (uid: string) => void;
  onReset: () => void;
}) {
  const edgeHeading = totalRelatedEdges > relatedEdges.length ? `${relatedEdges.length} of ${totalRelatedEdges}` : String(totalRelatedEdges);
  const flowHeading = totalRelatedFlows > relatedFlows.length ? `${relatedFlows.length} of ${totalRelatedFlows}` : String(totalRelatedFlows);

  return (
    <div className="inspector-detail">
      <div className="inspector-header">
        <div>
          <div className="inspector-kind" data-kind={entity.kind}>{entity.kind}</div>
          <h2 className="inspector-title">{entityName(entity)}</h2>
        </div>
        <button type="button" className="reset-btn" onClick={onReset}>Reset</button>
      </div>
      <dl className="detail-grid">
        <dt>UID</dt><dd>{entity.uid}</dd>
        {entity.resource_kind && <><dt>Resource</dt><dd>{entity.resource_kind}</dd></>}
        {entity.namespace && <><dt>Namespace</dt><dd>{entity.namespace}</dd></>}
        {entity.node_name && <><dt>Node</dt><dd>{entity.node_name}</dd></>}
        {entity.phase && <><dt>Phase</dt><dd>{entity.phase}</dd></>}
        {entity.ips?.length ? <><dt>IPs</dt><dd>{entity.ips.join(", ")}</dd></> : null}
        {entity.ports?.length ? <><dt>Ports</dt><dd>{entity.ports.map((p) => `${p.protocol}/${p.port}`).join(", ")}</dd></> : null}
      </dl>
      {entity.asset && (
        <div className="inspector-section">
          <h3>Asset Classification</h3>
          <dl className="detail-grid">
            {entity.asset.asset_id && <><dt>Asset</dt><dd>{entity.asset.asset_id}</dd></>}
            {entity.asset.category && <><dt>Category</dt><dd>{entity.asset.category}</dd></>}
            {Number.isFinite(entity.asset.confidence) && <><dt>Confidence</dt><dd>{formatConfidence(entity.asset.confidence)}</dd></>}
            {entity.asset.classification_source && <><dt>Source</dt><dd>{entity.asset.classification_source}</dd></>}
            {entity.asset.matched_rule && <><dt>Rule</dt><dd>{entity.asset.matched_rule}</dd></>}
          </dl>
          {entity.asset.evidence && (
            <details className="inspector-details">
              <summary>Evidence</summary>
              <p className="detail-note">{entity.asset.evidence}</p>
            </details>
          )}
        </div>
      )}
      {relatedEdges.length > 0 && (
        <div className="inspector-section">
          <h3>Edges ({edgeHeading})</h3>
          <ul className="compact-list">
            {relatedEdges.map((edge) => {
              const peerUid = edge.from === entity.uid ? edge.to : edge.from;
              const peerKnown = entityByUid.has(peerUid);
              const hasConfidence = Number.isFinite(edge.confidence);
              return (
                <li key={edge.id}>
                  <button type="button" className="link-btn" disabled={!peerKnown} onClick={() => peerKnown && onSelect(peerUid)}>
                    {edge.type} ({edge.origin}): {resolveName(peerUid, entityByUid)}
                  </button>
                  {hasConfidence && (
                    <div className="edge-meta">Confidence: {formatConfidence(edge.confidence)}</div>
                  )}
                  {edge.evidence && (
                    <details className="inspector-details">
                      <summary>Evidence</summary>
                      <p className="detail-note">{edge.evidence}</p>
                    </details>
                  )}
                </li>
              );
            })}
          </ul>
        </div>
      )}
      {relatedFlows.length > 0 && (
        <div className="inspector-section">
          <h3>Pod Flows ({flowHeading})</h3>
          <ul className="compact-list">
            {relatedFlows.map((agg) => (
              <li key={agg.key}>
                {resolveName(agg.from, entityByUid)} -&gt; {resolveName(agg.to, entityByUid)} ({agg.flow.protocol} {agg.flow.dst_port}, {formatBytes(agg.flow.bytes)})
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

export default function HomePage() {
  const { snapshot, status, error, observations, podStarts, baseline } = useCluster();
  const [tab, setTab] = useState<TabKey>("topology");
  const [namespace, setNamespace] = useState("");
  const [namespaceSearch, setNamespaceSearch] = useState("");
  const [namespaceView, setNamespaceView] = useState(0);
  const [search, setSearch] = useState("");
  const [selectedUid, setSelectedUid] = useState<string | null>(null);
  const [entityPage, setEntityPage] = useState(0);
  const [flowPage, setFlowPage] = useState(0);
  const [agentPage, setAgentPage] = useState(0);
  const [recent, setRecent] = useState<FlowActivity[]>([]);
  const seenObservations = useRef(observations);
  const recentScope = useRef<string | null>(null);


  const entities = snapshot?.entities ?? [];
  const edges = snapshot?.edges ?? [];
  const allFlows = snapshot?.flows ?? [];
  const agents = snapshot?.agents ?? [];
  const query = search.trim().toLowerCase();

  const resetSelectionAndPages = () => {
    setSelectedUid(null);
    setEntityPage(0);
    setFlowPage(0);
    setAgentPage(0);
  };

  const handleNamespaceChange = (nextNamespace: string) => {
    setNamespace(nextNamespace);
    resetSelectionAndPages();
  };

  const handleSearchChange = (nextSearch: string) => {
    setSearch(nextSearch);
    resetSelectionAndPages();
  };

  const entityByUid = useMemo(() => new Map(entities.map((e) => [e.uid, e])), [entities]);
  const namespaces = useMemo(() => Array.from(new Set(entities.map((e) => e.namespace).filter(Boolean) as string[])).sort(), [entities]);
  const scope = useMemo(() => namespaceScope(namespaces, namespace, namespaceSearch), [namespaces, namespace, namespaceSearch]);
  const activeNamespace = scope.active;
  const podFlows = useMemo(() => allFlows.filter((f) => f.level === "pod"), [allFlows]);

  const filteredEntities = useMemo(
    () =>
      entities
        .filter(
          (e) => (!activeNamespace || e.namespace === activeNamespace) && (!query || matchesQuery([e.uid, e.name, e.namespace, e.kind, e.resource_kind, e.node_name, e.phase, ...(e.ips ?? [])], query)),
        )
        .sort(compareEntities),
    [entities, activeNamespace, query],
  );
  const cityEntities = useMemo(() => scopeCityEntities(filteredEntities, entities, activeNamespace, Boolean(query)), [filteredEntities, entities, activeNamespace, query]);
  const systemPods = useMemo(() => entities.filter((e) => e.namespace === "kube-system" && normalizeKind(e) === "pod"), [entities]);
  const filteredUids = useMemo(() => activeNamespace || query ? new Set(filteredEntities.map((e) => e.uid)) : null, [filteredEntities, activeNamespace, query]);
  const filteredEdges = useMemo(() => filteredUids ? edges.filter((e) => filteredUids.has(e.from) && filteredUids.has(e.to)) : edges, [edges, filteredUids]);
  const filteredFlows = useMemo(
    () =>
      !activeNamespace && !query ? podFlows : podFlows.filter((agg) => {
        if (activeNamespace && entityByUid.get(agg.from)?.namespace !== activeNamespace && entityByUid.get(agg.to)?.namespace !== activeNamespace) return false;
        if (!query) return true;
        const f = agg.flow;
        return matchesQuery([resolveName(agg.from, entityByUid), resolveName(agg.to, entityByUid), agg.from, agg.to, f.protocol, f.src_ip, f.dst_ip, f.src_port, f.dst_port, f.node], query);
      }),
    [podFlows, activeNamespace, query, entityByUid],
  );
  const filteredAgents = useMemo(() => agents.filter((a) => matchesQuery([a.id, a.node, a.capability, a.session], query)), [agents, query]);

  const counts = useMemo(() => {
    const nodes = cityEntities.filter((entity) => normalizeKind(entity) === "node").length;
    let pods = 0, services = 0;
    for (const e of filteredEntities) {
      const kind = normalizeKind(e);
      if (kind === "pod") pods += 1;
      else if (kind === "service") services += 1;
    }
    return { nodes, pods, services, flows: filteredFlows.length };
  }, [cityEntities, filteredEntities, filteredFlows]);

  const kindBreakdown = useMemo(() => {
    const map = new Map<string, number>();
    for (const e of filteredEntities) {
      map.set(e.kind, (map.get(e.kind) ?? 0) + 1);
    }
    return Array.from(map.entries())
      .map(([kind, count]) => ({ kind, count }))
      .sort((a, b) => kindPriority(a.kind) - kindPriority(b.kind) || a.kind.localeCompare(b.kind));
  }, [filteredEntities]);

  const recentKey = JSON.stringify([baseline, activeNamespace, query]);
  useEffect(() => {
    const changed = seenObservations.current !== observations;
    seenObservations.current = observations;
    if (status !== "live" || recentScope.current !== recentKey) {
      recentScope.current = recentKey;
      setRecent([]);
      return;
    }
    if (changed && observations?.length) {
      const scoped = observations.filter(({aggregate}) => {
        const {from,to} = aggregate;
        const source = entityByUid.get(from);
        const target = entityByUid.get(to);
        return source?.kind === "Pod" && (target?.kind === "Pod" || target?.kind === "Service")
          && (!filteredUids || (filteredUids.has(from) && filteredUids.has(to)));
      });
      if (scoped.length) setRecent((old) => [...scoped.slice(-5).reverse(), ...old].slice(0, 5));
    }
  }, [recentKey, observations, status, entityByUid, filteredUids]);
  const recentVisible = recent.filter(({aggregate}) =>
    entityByUid.has(aggregate.from) && entityByUid.has(aggregate.to)
      && (!filteredUids || (filteredUids.has(aggregate.from) && filteredUids.has(aggregate.to))));

  const selectedEntity = selectedUid ? (entityByUid.get(selectedUid) ?? null) : null;
  const selectedNodeComponents = useMemo(() => selectedEntity ? nodeComponentHints(selectedEntity, systemPods) : [], [selectedEntity, systemPods]);
  const related = useMemo(() => ({
    edges: selectedUid ? collectRelated(edges, (e) => e.from === selectedUid || e.to === selectedUid) : { items: [], total: 0 },
    flows: selectedUid ? collectRelated(podFlows, (f) => f.from === selectedUid || f.to === selectedUid) : { items: [], total: 0 },
  }), [selectedUid, edges, podFlows]);
  const revealInMap = () => {
    setNamespace("");
    setSearch("");
    setNamespaceView((view) => view + 1);
    setTab("topology");
  };

  const pagedEntities = useMemo(() => paginate(filteredEntities, entityPage), [filteredEntities, entityPage]);
  const pagedFlows = useMemo(() => paginate(filteredFlows, flowPage), [filteredFlows, flowPage]);
  const pagedAgents = useMemo(() => paginate(filteredAgents, agentPage), [filteredAgents, agentPage]);

  const entityEmptyMessage = !snapshot ? "Waiting for cluster inventory." : entities.length === 0 ? "No entities reported yet." : "No entities match the current filters.";
  const ebpfReports = agents.filter((agent) => agent.capability.startsWith("ebpf:")).length;
  const flowEmptyMessage = !snapshot ? "Waiting for flow data."
    : podFlows.length === 0 ? (ebpfReports ? "No pod flows observed yet."
      : "No retained eBPF reports or pod flows. Discovery still shows pod placement.")
    : "No pod flows match the current filters.";
  const agentEmptyMessage = !snapshot ? "Waiting for agent reports." : agents.length === 0 ? "No agent reports yet." : "No agents match the current filters.";

  return (
    <div className="shell">
      <header className="topbar">
        <div className="brand">
          <img className="logo" src="/clusterium-icon.png" alt="Clusterium" width={28} height={28} />
          <span className="wordmark">Cluster<span>ium</span></span>
        </div>
        <nav className="tabs" aria-label="Primary views">
          {TABS.map((t) => (
            <button key={t.key} type="button" className={tab === t.key ? "tab active" : "tab"} aria-pressed={tab === t.key} onClick={() => setTab(t.key)}>
              {t.label}
            </button>
          ))}
        </nav>
        <span className={`status ${status}`} title={error ?? status}>{status}{error ? ` (${error})` : ""}</span>
      </header>

      <section className="toolbar" aria-label="Filters and cluster counts">
        {namespaces.length > MAX_ROWS && <input className="search-input" type="search" aria-label="Find namespace" placeholder="Find namespace…" value={namespaceSearch} onChange={(e) => setNamespaceSearch(e.target.value)} />}
        <select className="namespace-select" aria-label="Filter by namespace" value={activeNamespace} onChange={(e) => handleNamespaceChange(e.target.value)}>
          <option value="">All namespaces</option>
          {scope.choices.map((ns) => <option key={ns} value={ns}>{ns}</option>)}
        </select>
        {scope.unavailable && <span role="status">Namespace unavailable in this snapshot; showing all.</span>}
        <input className="search-input" type="search" aria-label="Search entities, flows, or agents" placeholder="Search name, UID, IP, node..." value={search} onChange={(e) => handleSearchChange(e.target.value)} />
        <div className="counts">
          <span className="count-item">Nodes {snapshot ? counts.nodes : "–"}</span>
          <span className="count-item">Pods {snapshot ? counts.pods : "–"}</span>
          <span className="count-item">Services {snapshot ? counts.services : "–"}</span>
          <span className="count-item">Pod flows {snapshot ? counts.flows : "–"}</span>
        </div>
      </section>

      <main className="workspace">
        {tab === "topology" && (
          <section className="map" aria-label="Cluster topology map">
            <City key={namespaceView} initialGroupMode={namespaceView ? "namespace" : "node"} observations={observations} podStarts={podStarts} flowEvidence={podFlows} telemetryLive={status === "live"} baseline={baseline} entities={cityEntities} systemPods={systemPods} edges={filteredEdges} selected={selectedUid} onSelect={setSelectedUid} filterKey={JSON.stringify([activeNamespace, query])} />
          </section>
        )}

        {tab === "inventory" && (
          <section className="list-panel" aria-label="Cluster inventory">
            <EntityList
              paged={pagedEntities}
              selectedUid={selectedUid}
              onSelect={setSelectedUid}
              onPageChange={setEntityPage}
              title="Inventory"
              emptyMessage={entityEmptyMessage}
              showMeta
            />
          </section>
        )}

        {tab === "flows" && (
          <section className="list-panel" aria-label="Pod-level network flows">
            <div className="panel-header">
              <h2>Pod Flows</h2>
              <span className="panel-meta">{formatRangeMeta(pagedFlows.start, pagedFlows.end, pagedFlows.total)}</span>
            </div>
            <ul className="flow-list">
              {pagedFlows.items.length > 0 ? (
                pagedFlows.items.map((agg) => {
                  const f = agg.flow;
                  const srcKnown = entityByUid.has(agg.from);
                  const dstKnown = entityByUid.has(agg.to);
                  return (
                    <li key={agg.key} className="flow-row">
                      <div className="flow-endpoints">
                        <button type="button" className="link-btn" disabled={!srcKnown} onClick={() => srcKnown && setSelectedUid(agg.from)}>{resolveName(agg.from, entityByUid)}</button>
                        <span className="flow-arrow">-&gt;</span>
                        <button type="button" className="link-btn" disabled={!dstKnown} onClick={() => dstKnown && setSelectedUid(agg.to)}>{resolveName(agg.to, entityByUid)}</button>
                      </div>
                      <div className="flow-meta">
                        <span>{f.protocol} {f.src_port}-&gt;{f.dst_port}</span>
                        <span>{formatBytes(f.bytes)}</span>
                        <span>{f.packets} pkts</span>
                        <span>{agg.evidence}</span>
                      </div>
                    </li>
                  );
                })
              ) : (
                <li className="empty-state">{flowEmptyMessage}</li>
              )}
            </ul>
            <Pager paged={pagedFlows} label="Pod Flows" onPageChange={setFlowPage} />
          </section>
        )}

        {tab === "agents" && (
          <section className="list-panel" aria-label="Cluster agents">
            <div className="panel-header">
              <h2>Agent reports (cluster-wide)</h2>
              <span className="panel-meta">{formatRangeMeta(pagedAgents.start, pagedAgents.end, pagedAgents.total)}</span>
            </div>
            <ul className="agent-list">
              {pagedAgents.items.length > 0 ? (
                pagedAgents.items.map((a) => (
                  <li key={a.id} className="agent-row">
                    <div className="agent-main"><strong>{a.node}</strong><span className="agent-id">{a.id}</span></div>
                    <div className="agent-meta"><span>capability: {a.capability}</span><span>lost: {a.lost}</span><span>seq: {a.sequence}</span><span>last seen: {a.last_seen || "unknown"}</span></div>
                  </li>
                ))
              ) : (
                <li className="empty-state">{agentEmptyMessage}</li>
              )}
            </ul>
            <Pager paged={pagedAgents} label="Agents" onPageChange={setAgentPage} />
          </section>
        )}

        <aside className="inspector" aria-label="Entity inspector">
          {selectedEntity ? (
            <div>
            <div className="panel-meta">
              {filteredUids && !filteredUids.has(selectedEntity.uid) && !cityEntities.some((entity) => entity.uid === selectedEntity.uid) && <p>Selection is outside the current filters.</p>}
              {normalizeKind(selectedEntity) !== "node" && <button type="button" className="reset-btn" onClick={revealInMap}>Show in namespace view</button>}
            </div>
            <EntityInspector
              entity={selectedEntity}
              entityByUid={entityByUid}
              relatedEdges={related.edges.items}
              totalRelatedEdges={related.edges.total}
              relatedFlows={related.flows.items}
              totalRelatedFlows={related.flows.total}
              onSelect={setSelectedUid}
              onReset={() => setSelectedUid(null)}
            />
            {selectedNodeComponents.length > 0 && (
              <section className="capture-note" aria-label="Node components">
                <h2>Node components</h2>
                <dl className="detail-grid">
                  {selectedNodeComponents.map(({ name, evidence }) => (
                    <div key={name} style={{ display: "contents" }}>
                      <dt>{name}</dt><dd>{evidence === "observed-pod" ? "Pod discovered" : evidence === "role" ? "Expected by role" : "Unverified"}</dd>
                    </div>
                  ))}
                </dl>
                <p>Component evidence is not a health check.</p>
              </section>
            )}
            </div>
          ) : tab === "topology" ? (
            <>
              <NodeDirectory records={cityEntities} onSelect={setSelectedUid} />
              <div className="capture-note">
                <h2>Traffic</h2>
                {snapshot ? ebpfReports
                  ? `${ebpfReports} agents last reported eBPF capability. See Agents for last seen.`
                  : "No retained reports of eBPF capture. Placement comes from Kubernetes discovery."
                  : "Waiting for the first snapshot."}
                {status === "live" && recentVisible.length > 0 && <section aria-label="Recent observed traffic">
                  <h3>Recent observed traffic</h3>
                  <ul>{recentVisible.map(({aggregate,packets}, index) => <li key={`${aggregate.key}:${index}`}>
                    {resolveName(aggregate.from, entityByUid)} to {resolveName(aggregate.to, entityByUid)} · +{packets} packets
                  </li>)}</ul>
                </section>}
              </div>
            </>
          ) : tab === "inventory" ? (
            <KindBreakdown breakdown={kindBreakdown} total={filteredEntities.length} />
          ) : (
            <div className="inspector-list">
              <EntityList
                paged={pagedEntities}
                selectedUid={selectedUid}
                onSelect={setSelectedUid}
                onPageChange={setEntityPage}
                title="Entities"
                emptyMessage={entityEmptyMessage}
              />
            </div>
          )}
        </aside>
      </main>
    </div>
  );
}
