import React from "react";
import type { Incident, IncidentFreshness } from "./incidents";
import { paginate } from "./dashboard-state";
import { mapText, type MapLanguage } from "./map-copy";

export function IncidentList({ incidents, freshness, language, page, onPageChange, onSelect }: {
  incidents: readonly Incident[];
  freshness: IncidentFreshness;
  language: MapLanguage;
  page: number;
  onPageChange: (page: number) => void;
  onSelect: (incident: Incident) => void;
}) {
  const t = (label: string) => mapText(language, label);
  const paged = paginate(incidents, page);
  const errors = incidents.filter(incident => incident.severity === "error").length;
  return <section className="list-panel" aria-label={t("Incidents")}>
    <div className="panel-header">
      <h2>{t("Incidents")}</h2>
      <span className="panel-meta">{freshness === "current" || freshness === "sample" ? `${errors} ${t("Errors")} · ${incidents.length - errors} ${t("Warnings")}` : "—"}</span>
    </div>
    {freshness === "sample" && <p className="incident-notice">{t("Sample only · Not connected")}</p>}
    {freshness === "stale" && <p role="status" className="incident-notice">{t("Discovery not confirmed. Last observed conditions may be stale.")}</p>}
    {freshness === "waiting" && <p role="status" className="empty-state">{t("Waiting for cluster inventory.")}</p>}
    {freshness === "current" && incidents.length === 0 && <p className="empty-state">{t("No matching incidents in the current snapshot.")}</p>}
    {freshness === "sample" && incidents.length === 0 && <p className="empty-state">{t("No matching incidents in the sample.")}</p>}
    <ul className="entity-list">
      {paged.items.map(incident => <li key={incident.entity.uid}>
        <button type="button" className="row-btn incident-row" onClick={() => onSelect(incident)}>
          <span className="incident-severity" data-severity={incident.severity}>{t(incident.severity === "error" ? "Error" : "Warning")}</span>
          <span className="incident-resource">
            <span className="row-name">{[incident.entity.namespace, incident.entity.name].filter(Boolean).join("/")}</span>
            <span className="panel-meta">{incident.entity.resource_kind || incident.entity.kind} · {t(incident.reason)}{incident.detail ? ` · ${incident.reason === "Replica deficit" ? t("Reported replicas") + " " : ""}${incident.detail}` : ""}</span>
          </span>
        </button>
      </li>)}
    </ul>
    {paged.totalPages > 1 && <nav className="pager" aria-label={t("Incidents")}>
      <button type="button" disabled={paged.page === 0} onClick={() => onPageChange(paged.page - 1)}>{t("Previous")}</button>
      <span>{paged.start}–{paged.end} / {paged.total}</span>
      <button type="button" disabled={paged.page + 1 >= paged.totalPages} onClick={() => onPageChange(paged.page + 1)}>{t("Next")}</button>
    </nav>}
  </section>;
}
