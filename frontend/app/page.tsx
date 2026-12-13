"use client";

import dynamic from "next/dynamic";
import { Fragment, useCallback, useMemo, useState } from "react";
import type { Aggregate, Edge, Entity } from "../src/live";
import { useCluster } from "../src/useCluster";

interface CityProps {
  entities: Entity[];
  edges: Edge[];
  selected: string | null;
  onSelect: (uid: string) => void;
  filterKey?: string;
  flows: Aggregate[];
  baseline: number;
  onTrip: (flow: Aggregate, packets: number) => void;
  connected: boolean;
}

const City = dynamic<CityProps>(() => import("../src/City"), { ssr: false });

type TabKey = "topology" | "inventory" | "flows" | "agents";

const TABS: { key: TabKey; label: string }[] = [
  { key: "topology", label: "Topology" },
  { key: "inventory", label: "Inventory" },
  { key: "flows", label: "Flows" },
  { key: "agents", label: "Agents" },
];

const MAX_ROWS = 120;

const KIND_PRIORITY: Record<string, number> = {
  Node: 0,
  Workload: 1,
  Service: 2,
  Pod: 3,
  Event: 5,
};

const kindPriority = (kind: string) => KIND_PRIORITY[kind] ?? 4;

interface PageSlice<T> {
  items: T[];
  page: number;
  totalPages: number;
  total: number;
  start: number;
  end: number;
}

function paginate<T>(items: T[], page: number, pageSize = MAX_ROWS): PageSlice<T> {
  const total = items.length;
  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const safePage = Math.min(Math.max(0, page), totalPages - 1);
  const startIndex = safePage * pageSize;
  const endIndex = Math.min(total, startIndex + pageSize);
  return {
    items: items.slice(startIndex, endIndex),
    page: safePage,
    totalPages,
    total,
    start: total === 0 ? 0 : startIndex + 1,
    end: endIndex,
  };
}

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
        {entity.control_plane && <><dt>Role</dt><dd>Control plane</dd></>}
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

function NodeDirectory({ records, onSelect }: { records: Entity[]; onSelect: (uid: string) => void }) {
  const nodes = records.filter(e => e.kind === "Node");
  const pods = records.filter(e => e.kind === "Pod");
  const groups = new Map<string, Entity[]>();
  for (const node of nodes) groups.set(node.name, []);
  for (const pod of pods) {
    const key = pod.node_name || "";
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key)!.push(pod);
  }
  const byName = new Map(nodes.map(n => [n.name, n]));
  const largest = Math.max(1, ...Array.from(groups.values(), items => items.length));
  return <div className="directory">
    <h2>Pod placement</h2>
    {groups.size === 0 && <p>No nodes or pods match. See Inventory for other resources.</p>}
    {Array.from(groups).slice(0, MAX_ROWS).map(([name, list]) => {
      const node = byName.get(name);
      return <section key={name}>
        <button className="node-entry" disabled={!node} onClick={() => node && onSelect(node.uid)}>
          <strong>{name || "Unscheduled"}{node?.control_plane && <small className="role-label">Control plane</small>}</strong>
          {node && <span data-ready={node.ready}>{node.ready ? "Ready" : "Not ready"}</span>}
          <b>{list.length}</b>
        </button>
        <div className="load-track"><div style={{width: 100*list.length/largest+"%"}} /></div>
        {list.length > 0 && <details>
          <summary>Pods · {list.length}</summary>
          {list.slice(0,MAX_ROWS).map(pod => <button className="pod-entry" key={pod.uid} onClick={() => onSelect(pod.uid)}>
            <span>{pod.name}</span><small>{pod.namespace} / {pod.phase || "Unknown"}</small>
          </button>)}
          {list.length > MAX_ROWS && <p>Use Inventory to browse all pods.</p>}
        </details>}
      </section>;
    })}
    {groups.size > MAX_ROWS && <p>Showing the first {MAX_ROWS} groups. See Inventory for all nodes.</p>}
  </div>;
}

export default function HomePage() {
  const { snapshot, status, error } = useCluster();
  const baseline = snapshot?.baseline ?? 0;
  const [trips, setTrips] = useState<{agg: Aggregate; packets: number; baseline: number}[]>([]);
  const recordTrip = useCallback((agg: Aggregate, packets: number) => {
    setTrips(old => [{agg, packets, baseline}, ...old].slice(0, 5));
  }, [baseline]);
  const [tab, setTab] = useState<TabKey>("topology");
  const [namespace, setNamespace] = useState("");
  const [search, setSearch] = useState("");
  const [selectedUid, setSelectedUid] = useState<string | null>(null);
  const [entityPage, setEntityPage] = useState(0);
  const [flowPage, setFlowPage] = useState(0);
  const [agentPage, setAgentPage] = useState(0);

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
  const podFlows = useMemo(() => allFlows.filter((f) => f.level === "pod"), [allFlows]);

  const filteredEntities = useMemo(
    () =>
      entities
        .filter(
          (e) => (!namespace || e.namespace === namespace) && matchesQuery([e.uid, e.name, e.namespace, e.kind, e.resource_kind, e.node_name, e.phase, ...(e.ips ?? [])], query),
        )
        .sort(compareEntities),
    [entities, namespace, query],
  );
  const filteredUids = useMemo(() => new Set(filteredEntities.map((e) => e.uid)), [filteredEntities]);
  const filteredEdges = useMemo(() => edges.filter((e) => filteredUids.has(e.from) && filteredUids.has(e.to)), [edges, filteredUids]);
  const filteredFlows = useMemo(
    () =>
      podFlows.filter((agg) => {
        if (namespace && entityByUid.get(agg.from)?.namespace !== namespace && entityByUid.get(agg.to)?.namespace !== namespace) return false;
        const f = agg.flow;
        return matchesQuery([resolveName(agg.from, entityByUid), resolveName(agg.to, entityByUid), agg.from, agg.to, f.protocol, f.src_ip, f.dst_ip, f.src_port, f.dst_port, f.node], query);
      }),
    [podFlows, namespace, query, entityByUid],
  );
  const filteredAgents = useMemo(() => agents.filter((a) => matchesQuery([a.id, a.node, a.capability, a.session], query)), [agents, query]);

  const counts = useMemo(() => {
    let nodes = 0, pods = 0, services = 0;
    for (const e of filteredEntities) {
      if (e.kind === "Node") nodes += 1;
      else if (e.kind === "Pod") pods += 1;
      else if (e.kind === "Service") services += 1;
    }
    return { nodes, pods, services, flows: filteredFlows.length };
  }, [filteredEntities, filteredFlows]);

  const kindBreakdown = useMemo(() => {
    const map = new Map<string, number>();
    for (const e of filteredEntities) {
      map.set(e.kind, (map.get(e.kind) ?? 0) + 1);
    }
    return Array.from(map.entries())
      .map(([kind, count]) => ({ kind, count }))
      .sort((a, b) => kindPriority(a.kind) - kindPriority(b.kind) || a.kind.localeCompare(b.kind));
  }, [filteredEntities]);

  const selectedEntity = selectedUid ? (entityByUid.get(selectedUid) ?? null) : null;
  const allRelatedEdges = useMemo(() => (selectedEntity ? edges.filter((e) => e.from === selectedEntity.uid || e.to === selectedEntity.uid) : []), [edges, selectedEntity]);
  const allRelatedFlows = useMemo(() => (selectedEntity ? podFlows.filter((f) => f.from === selectedEntity.uid || f.to === selectedEntity.uid) : []), [podFlows, selectedEntity]);
  const relatedEdges = useMemo(() => allRelatedEdges.slice(0, MAX_ROWS), [allRelatedEdges]);
  const relatedFlows = useMemo(() => allRelatedFlows.slice(0, MAX_ROWS), [allRelatedFlows]);

  const pagedEntities = useMemo(() => paginate(filteredEntities, entityPage), [filteredEntities, entityPage]);
  const pagedFlows = useMemo(() => paginate(filteredFlows, flowPage), [filteredFlows, flowPage]);
  const pagedAgents = useMemo(() => paginate(filteredAgents, agentPage), [filteredAgents, agentPage]);

  const capture = agents.some(a => a.capability?.startsWith("ebpf:"));
  const entityEmptyMessage = entities.length === 0 ? "No entities reported yet." : "No entities match the current filters.";
  const flowEmptyMessage = !capture && !podFlows.length ? "No eBPF agent connected. Kubernetes discovery provides placement only." : podFlows.length === 0 ? "No pod flows observed yet." : "No pod flows match the current filters.";
  const agentEmptyMessage = agents.length === 0 ? "No agents connected yet." : "No agents match the current filters.";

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
        <select className="namespace-select" aria-label="Filter by namespace" value={namespace} onChange={(e) => handleNamespaceChange(e.target.value)}>
          <option value="">All namespaces</option>
          {namespaces.map((ns) => <option key={ns} value={ns}>{ns}</option>)}
        </select>
        <input className="search-input" type="search" aria-label="Search entities, flows, or agents" placeholder="Filter by name, node or IP" value={search} onChange={(e) => handleSearchChange(e.target.value)} />
        <div className="counts">
          <span className="count-item">Nodes {counts.nodes}</span>
          <span className="count-item">Pods {counts.pods}</span>
          <span className="count-item">Services {counts.services}</span>
          <span className="count-item">{capture || counts.flows ? "Flows " + counts.flows : snapshot ? "Discovery only" : "Connecting"}</span>
        </div>
      </section>

      <main className="workspace">
        {tab === "topology" && (
          <section className="map" aria-label="Cluster topology map">
            <City flows={podFlows} baseline={baseline} onTrip={recordTrip} connected={capture && status === "live"} entities={filteredEntities} edges={filteredEdges} selected={selectedUid} onSelect={setSelectedUid} filterKey={JSON.stringify([namespace, query])} />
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
              <h2>Agents</h2>
              <span className="panel-meta">{formatRangeMeta(pagedAgents.start, pagedAgents.end, pagedAgents.total)}</span>
            </div>
            <ul className="agent-list">
              {pagedAgents.items.length > 0 ? (
                pagedAgents.items.map((a) => (
                  <li key={a.id} className="agent-row">
                    <div className="agent-main"><strong>{a.node}</strong><span className="agent-id">{a.id}</span></div>
                    <div className="agent-meta"><span>capability: {a.capability}</span><span>lost: {a.lost}</span><span>seq: {a.sequence}</span></div>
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
            <EntityInspector
              entity={selectedEntity}
              entityByUid={entityByUid}
              relatedEdges={relatedEdges}
              totalRelatedEdges={allRelatedEdges.length}
              relatedFlows={relatedFlows}
              totalRelatedFlows={allRelatedFlows.length}
              onSelect={setSelectedUid}
              onReset={() => setSelectedUid(null)}
            />
          ) : tab === "topology" ? (
            <>
              <NodeDirectory records={filteredEntities} onSelect={setSelectedUid} />
              <div className="capture-note">
                <h2>Recent trips · eBPF</h2>
                {status !== "live" ? "Waiting for the live stream" : !capture ? "No eBPF agent connected" :
                  !trips.some(t => t.baseline === baseline) ? "Waiting for new traffic between visible endpoints" :
                  trips.filter(t => t.baseline === baseline).map(({agg, packets}, i) => (
                    <button className="pod-entry" key={agg.key + i} data-flow-key={agg.key}
                      data-observed={agg.flow.observed} onClick={() => setSelectedUid(agg.to)}>
                      <span>{resolveName(agg.from, entityByUid)} → {resolveName(agg.to, entityByUid)}</span>
                      <small>{entityByUid.get(agg.to)?.kind} · {agg.flow.protocol}/{agg.flow.dst_port} · +{packets} packets · {new Date(agg.flow.observed).toLocaleTimeString()}</small>
                    </button>
                  ))}
                <p>Trips sample network activity. Service IPs are virtual destinations, not confirmed backend pods.</p>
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
