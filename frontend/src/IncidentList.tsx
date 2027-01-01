import React, { useState } from "react";
import type { Incident, IncidentFreshness } from "./incidents";
import { paginate } from "./dashboard-state";
import { mapText, type MapLanguage } from "./map-copy";

type SeverityFilter = "all" | Incident["severity"];

export function IncidentList({ incidents, freshness, language, page, onPageChange, onSelect }: {
  incidents: readonly Incident[];
  freshness: IncidentFreshness;
  language: MapLanguage;
  page: number;
  onPageChange: (page: number) => void;
  onSelect: (incident: Incident) => void;
}) {
  const [severity, setSeverity] = useState<SeverityFilter>("all");
  const t = (label: string) => mapText(language, label);
  const errors = incidents.filter(incident => incident.severity === "error").length;
  const countsKnown = freshness === "current" || freshness === "sample";
  const filtered = severity === "all" ? incidents : incidents.filter(incident => incident.severity === severity);
  const paged = paginate(filtered, page);
  const metrics: { key: SeverityFilter; label: string; count: number }[] = [
    { key: "all", label: "All incidents", count: incidents.length },
    { key: "error", label: "Errors", count: errors },
    { key: "warning", label: "Warnings", count: incidents.length - errors },
  ];
  const chooseSeverity = (value: SeverityFilter) => {
    setSeverity(value);
    onPageChange(0);
  };
  return <section className="list-panel incidents-page" aria-label={t("Incidents")}>
    <div className="incidents-content">
      <header className="incidents-heading">
        <div>
          <p className="incidents-eyebrow">{t("Cluster health")}</p>
          <h1>{t("Incident Center")}</h1>
          <p>{t("Inspect current Kubernetes resource conditions and locate affected resources.")}</p>
        </div>
        <span className="incident-freshness" data-freshness={freshness}>{t(freshness === "current" ? "Discovery ready" : freshness === "stale" ? "Data may be stale" : freshness === "sample" ? "Sample only · Not connected" : "Awaiting inventory")}</span>
      </header>
      <div className="incident-metrics" aria-label={t("Filter by severity")}>
        {metrics.map(metric => <button type="button" key={metric.key} className="incident-metric" data-severity={metric.key} aria-pressed={severity === metric.key} onClick={() => chooseSeverity(metric.key)}>
          <span className="incident-metric-label"><span className="incident-metric-dot" aria-hidden="true" />{t(metric.label)}</span>
          <strong>{countsKnown ? metric.count : "—"}</strong>
        </button>)}
      </div>
      {freshness === "stale" && <p role="status" className="incident-notice">{t("Discovery not confirmed. Last observed conditions may be stale.")}</p>}
      <section className="incident-table" aria-label={t("Observed conditions")}>
        <header className="incident-table-heading">
          <h2>{t("Observed conditions")}</h2>
          <span className="panel-meta">{countsKnown ? `${filtered.length} ${t("Matching incidents")}` : "—"}</span>
        </header>
        <div className="incident-columns" aria-hidden="true">
          <span>{t("Severity")}</span><span>{t("Resource")}</span><span>{t("Condition")}</span><span />
        </div>
        {freshness === "waiting" && <p role="status" className="empty-state">{t("Waiting for cluster inventory.")}</p>}
        {freshness === "current" && filtered.length === 0 && <p className="empty-state">{t("No matching incidents in the current snapshot.")}</p>}
        {freshness === "sample" && filtered.length === 0 && <p className="empty-state">{t("No matching incidents in the sample.")}</p>}
        <ul className="incident-rows">
          {paged.items.map(incident => <li key={incident.entity.uid}>
            <button type="button" className="incident-row" onClick={() => onSelect(incident)}>
              <span className="incident-severity" data-severity={incident.severity}><span aria-hidden="true" />{t(incident.severity === "error" ? "Error" : "Warning")}</span>
              <span className="incident-resource">
                <strong>{incident.entity.name}</strong>
                <span>{[incident.entity.resource_kind || incident.entity.kind, incident.entity.namespace].filter(Boolean).join(" · ")}</span>
              </span>
              <span className="incident-condition">
                <strong>{t(incident.reason)}</strong>
                {incident.detail && <span>{incident.reason === "Replica deficit" ? t("Reported replicas") + " " : ""}{incident.detail}</span>}
              </span>
              <span className="incident-locate">{t("Locate")} <span aria-hidden="true">→</span></span>
            </button>
          </li>)}
        </ul>
        {paged.totalPages > 1 && <nav className="pager" aria-label={t("Incidents")}>
          <button type="button" disabled={paged.page === 0} onClick={() => onPageChange(paged.page - 1)}>{t("Previous")}</button>
          <span>{paged.start}–{paged.end} / {paged.total}</span>
          <button type="button" disabled={paged.page + 1 >= paged.totalPages} onClick={() => onPageChange(paged.page + 1)}>{t("Next")}</button>
        </nav>}
      </section>
      <p className="incidents-footnote">{t("Read-only · Conditions reflect the observed snapshot, not root-cause analysis.")}</p>
    </div>
  </section>;
}
