"use client";

import { useRef, useState } from "react";
import { MAX_DISPLAY_CONFIG_CHARS, defaultDisplayConfig, displayConfigDraft, parseDisplayConfig, type DisplayConfig } from "./map-display-config";
import type { Entity } from "./live";
import type { AssetStyle } from "./asset-style";
import { mapText, type MapLanguage } from "./map-copy";

interface Props {
  language: MapLanguage;
  config: DisplayConfig;
  inventory: readonly Entity[];
  style: AssetStyle;
  onStyle: (style: AssetStyle) => void;
  onChange: (value: DisplayConfig) => boolean;
  selectedUid?: string | null;
}

export function MapDisplayEditor({ language, onChange, selectedUid, config, inventory, style, onStyle }: Props) {
  const t = (label: string) => mapText(language, label);
  const dialog = useRef<HTMLDialogElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const openID = useRef(0);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  function open() {
    openID.current++;
    setDraft(displayConfigDraft(config, inventory, style));
    setError("");
    dialog.current?.showModal();
  }

  function apply() {
    try {
      const next = parseDisplayConfig(draft);
      setNotice(onChange(next) ? "" : t("Display updated for this tab. Browser storage is unavailable."));
      dialog.current?.close();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t("Invalid display JSON."));
    }
  }

  function download() {
    const url = URL.createObjectURL(new Blob([draft], { type: "application/json" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "clusterium-display.json";
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function load(file?: File) {
    if (!file) return;
    const transaction = openID.current;
    if (file.size > MAX_DISPLAY_CONFIG_CHARS) {
      setError(t("Configuration is too large"));
      return;
    }
    try {
      const next = await file.text();
      if (!dialog.current?.open || transaction !== openID.current) return;
      setDraft(next);
      setError("");
    } catch {
      if (transaction === openID.current) setError(t("Could not read the JSON file."));
    }
  }

  return (
    <>
      <button className="namespace-select map-json-button" type="button" aria-haspopup="dialog" onClick={open}>
        {t("Settings")}
      </button>
      {notice && <span role="status" className="map-json-notice">{notice}</span>}
      <dialog ref={dialog} className="map-json-dialog" aria-label={t("Map display settings")} onClose={() => openID.current++}>
        <h2>{t("Map display settings")}</h2>
        <p>{t("Only changes this browser's map. It does not edit or delete Kubernetes resources.")}</p>
        <div className="map-mode-setting" role="group" aria-label={t("Asset detail")}>
          {(["simple", "detailed"] as const).map((value) => (
            <button key={value} type="button" aria-pressed={style === value} onClick={() => {
              if (draft === displayConfigDraft(config, inventory, style)) setDraft(displayConfigDraft(config, inventory, value));
              onStyle(value);
            }}>
              {t(value === "simple" ? "Simple" : "Detailed")}
            </button>
          ))}
        </div>
        {selectedUid && <p className="map-json-uid">{t("Selected UID")}: <code>{selectedUid}</code></p>}
        <label>
          <span>{t("Display configuration JSON")}</span>
          <textarea spellCheck={false} autoCapitalize="off" aria-invalid={Boolean(error)} value={draft}
            maxLength={MAX_DISPLAY_CONFIG_CHARS} onChange={(event) => { setDraft(event.target.value); setError(""); }} />
        </label>
        <details>
          <summary>{t("What can I edit?")}</summary>
          <pre>{`"hiddenKinds": ["service"],
"hiddenTypes": ["cache"],
"hiddenAssets": ["coredns-directory"],
"typeAssets": { "database": "database-generic" },
"objects": { "<UID>": { "hidden": true } }`}</pre>
        </details>
        {error && <p className="map-json-error" role="alert">{error}</p>}
        <div className="map-json-actions">
          <input ref={fileInput} type="file" accept=".json,application/json" hidden
            onChange={(event) => { void load(event.target.files?.[0]); event.target.value = ""; }} />
          <button type="button" onClick={() => fileInput.current?.click()}>{t("Open JSON file")}</button>
          <button type="button" onClick={download}>{t("Download JSON")}</button>
          <button type="button" onClick={() => { setDraft(displayConfigDraft(defaultDisplayConfig(), inventory, style)); setError(""); }}>{t("Reset draft")}</button>
          <button type="button" onClick={() => dialog.current?.close()}>{t("Cancel")}</button>
          <button type="button" className="map-json-apply" onClick={apply}>{t("Apply")}</button>
        </div>
      </dialog>
    </>
  );
}
