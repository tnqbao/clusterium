"use client";

import { useMemo, useState } from "react";
import type { Entity } from "./live";
import { podAlert } from "./city-layout";
import { paginate } from "./dashboard-state";

interface NodeGroup {
  name: string | null;
  node?: Entity;
  pods: Entity[];
}

function groupPlacement(records: readonly Entity[]): NodeGroup[] {
  const groups = new Map<string | null, NodeGroup>();
  const group = (name: string | null): NodeGroup => {
    const existing = groups.get(name);
    if (existing) return existing;
    const next = { name, pods: [] };
    groups.set(name, next);
    return next;
  };
  for (const entity of records) {
    if (entity.kind === "Node") group(entity.name).node = entity;
    if (entity.kind === "Pod") group(entity.node_name || null).pods.push(entity);
  }
  return [...groups.values()].sort((a, b) => (a.name ?? "").localeCompare(b.name ?? ""));
}

export function NodeDirectory({records, onSelect}: {records: readonly Entity[]; onSelect: (uid: string) => void}) {
  const groups = useMemo(() => groupPlacement(records), [records]);
  const [page, setPage] = useState(0);
  const [open, setOpen] = useState<{ name: string | null; page: number } | null>(null);
  const nodes = paginate(groups, page);
  const maxMatching = groups.reduce((max, group) => Math.max(max, group.pods.length), 1);
  return <div className="directory">
    <h2>Pod placement</h2>
    {groups.length === 0 && <p>No matching Nodes or Pods. See Inventory for other resources.</p>}
    {nodes.items.map(({name, node, pods}) => {
      const expanded = open !== null && open.name === name;
      const label = name || "Unscheduled";
      const readiness = node?.ready === true ? "Ready" : node?.ready === false ? "Not ready" : "Readiness unknown";
      const podPage = expanded ? paginate(pods, open.page) : null;
      return <section key={name ?? "unscheduled:"} aria-label={label}>
        {node ? <button type="button" className="node-entry" onClick={() => onSelect(node.uid)}>
          <strong>{label}</strong><span data-ready={node.ready}>{readiness}</span>
        </button> : <strong>{label}</strong>}
        <div>{pods.length} matching Pods</div>
        <div className="load-track" aria-hidden="true"><div style={{width: `${100 * pods.length / maxMatching}%`}} /></div>
        {pods.length > 0 && <button type="button" className="link-btn" aria-expanded={expanded}
          onClick={() => setOpen(expanded ? null : {name, page: 0})}>{expanded ? "Hide Pods" : "Show Pods"}</button>}
        {podPage && <>
          {podPage.items.map(pod => <button type="button" className="pod-entry" key={pod.uid} onClick={() => onSelect(pod.uid)}>
            <span>{pod.name}</span><small data-pod-state={podAlert(pod)}>{pod.namespace} / {pod.pod_failure || pod.phase || "Unknown"}</small>
          </button>)}
          {podPage.totalPages > 1 && <nav className="pager" aria-label={`${label} Pods pagination`}>
            <button type="button" disabled={podPage.page === 0} onClick={() => setOpen({name,page:podPage.page - 1})}>Previous</button>
            <span>{podPage.start}–{podPage.end} of {podPage.total}</span>
            <button type="button" disabled={podPage.page + 1 === podPage.totalPages} onClick={() => setOpen({name,page:podPage.page + 1})}>Next</button>
          </nav>}
        </>}
      </section>;
    })}
    {nodes.totalPages > 1 && <nav className="pager" aria-label="Node groups pagination">
      <button type="button" disabled={nodes.page === 0} onClick={() => {setPage(nodes.page - 1);setOpen(null);}}>Previous</button>
      <span>{nodes.start}–{nodes.end} of {nodes.total}</span>
      <button type="button" disabled={nodes.page + 1 === nodes.totalPages} onClick={() => {setPage(nodes.page + 1);setOpen(null);}}>Next</button>
    </nav>}
  </div>;
}
