import manifest from "../../backend/assets/manifest.json";
import { ALLOWLISTED_ASSET_IDS, normalizeKind, resolveAssetId } from "./city-layout";
import type { Entity } from "./live";
import { assetForStyle, type AssetStyle } from "./asset-style";

export const DISPLAY_CONFIG_KEY = "clusterium:map-display:v1";
export const MAX_DISPLAY_CONFIG_CHARS = 48_000;
const MAX_RULES = 150;
const types = new Map<string, string>();
for (const item of manifest) if (item.component_type) types.set(item.id, item.component_type);
const knownTypes = new Set(types.values());
const defaultTypeAssets = Object.fromEntries(manifest.flatMap((item) =>
  item.default_for_type && item.component_type ? [[item.component_type, item.id]] : [],
)) as Record<string, string>;
const knownKinds = new Set([
  "pod", "node", "service", "ingress", "deployment", "statefulset", "daemonset",
  "replicaset", "job", "cronjob", "gateway", "httproute", "workload", "rollout",
]);
const configKeys = new Set(["version", "hiddenKinds", "hiddenTypes", "hiddenAssets", "typeAssets", "defaultTypes", "objects"]);

type ObjectRule = { hidden?: boolean; asset?: string };
export interface DisplayConfig {
  version: 1;
  hiddenKinds: string[];
  hiddenTypes: string[];
  hiddenAssets: string[];
  typeAssets: Record<string, string>;
  objects: Record<string, ObjectRule>;
}

export function defaultDisplayConfig(): DisplayConfig {
  return { version: 1, hiddenKinds: [], hiddenTypes: [], hiddenAssets: [], typeAssets: {}, objects: {} };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function readonlyIDs(value: unknown, label: string, verify: (id: string) => boolean): string[] {
  if (value === undefined) return [];
  if (!Array.isArray(value) || value.length > MAX_RULES) throw new Error(label + ": expected a list of IDs");
  const ids = new Set<string>();
  for (const id of value) {
    if (typeof id !== "string" || !verify(id)) throw new Error(label + ": unknown ID " + String(id).slice(0, 50));
    ids.add(id);
  }
  return [...ids];
}

function dictionary(value: unknown, label: string): Array<[string, unknown]> {
  if (value === undefined) return [];
  if (!isRecord(value) || Object.keys(value).length > MAX_RULES) throw new Error(label + ": expected an object with at most " + MAX_RULES + " entries");
  return Object.entries(value);
}

function isAsset(id: unknown): id is string {
  return typeof id === "string" && ALLOWLISTED_ASSET_IDS.has(id);
}

export function parseDisplayConfig(text: string): DisplayConfig {
  if (text.length > MAX_DISPLAY_CONFIG_CHARS) throw new Error("Configuration is too large");
  const value: unknown = JSON.parse(text);
  if (!isRecord(value) || value.version !== 1) throw new Error("Expected an object with version: 1");
  for (const key of Object.keys(value)) if (!configKeys.has(key)) throw new Error("Unknown setting: " + key.slice(0, 50));
  const config = defaultDisplayConfig();
  config.hiddenKinds = readonlyIDs(value.hiddenKinds, "hiddenKinds", (id) => knownKinds.has(id.toLowerCase())).map((id) => id.toLowerCase());
  config.hiddenTypes = readonlyIDs(value.hiddenTypes, "hiddenTypes", (id) => knownTypes.has(id));
  config.hiddenAssets = readonlyIDs(value.hiddenAssets, "hiddenAssets", isAsset);
  const initialTypes = new Set(readonlyIDs(value.defaultTypes, "defaultTypes", (id) => knownTypes.has(id)));
  for (const [type, id] of dictionary(value.typeAssets, "typeAssets")) {
    if (!knownTypes.has(type) || !isAsset(id)) throw new Error("typeAssets: unknown component type or asset: " + type.slice(0, 50));
    // The built-in listing is editable, but saving it unchanged is not an override.
    if (!initialTypes.has(type) || defaultTypeAssets[type] !== id) config.typeAssets[type] = id;
  }
  for (const [uid, rule] of dictionary(value.objects, "objects")) {
    if (!/^[a-zA-Z0-9._:/-]{1,160}$/.test(uid) || Object.hasOwn(Object.prototype, uid) || !isRecord(rule) ||
      Object.keys(rule).some((k) => !["hidden", "asset", "name", "autoAsset"].includes(k)) ||
      (rule.name !== undefined && (typeof rule.name !== "string" || rule.name.length > 256)) ||
      (rule.autoAsset !== undefined && !isAsset(rule.autoAsset)) ||
      (rule.hidden !== undefined && typeof rule.hidden !== "boolean") ||
      (rule.asset !== undefined && !isAsset(rule.asset))) {
      throw new Error("objects: expected a UID with optional hidden or registered asset");
    }
    const asset = isAsset(rule.asset) && rule.asset !== rule.autoAsset ? rule.asset : undefined;
    if (rule.hidden === true || asset) config.objects[uid] = { hidden: rule.hidden === true || undefined, asset };
  }
  return config;
}

/** Display-only projection. Raw inventory, classification and Kubernetes objects are untouched. */
export function applyDisplayConfig(entities: readonly Entity[], config: DisplayConfig): readonly Entity[] {
  const kinds = new Set(config.hiddenKinds);
  const hidden = new Set(config.hiddenTypes);
  const assets = new Set(config.hiddenAssets);
  const hasTypeOverrides = Object.keys(config.typeAssets).length > 0;
  if (!kinds.size && !hidden.size && !assets.size && !hasTypeOverrides && !Object.keys(config.objects).length) return entities;
  const visible: Entity[] = [];
  for (const entity of entities) {
    const kind = normalizeKind(entity);
    const inferredType = entity.asset?.component_type || types.get(entity.asset?.asset_id || "") ||
      ((hidden.size || hasTypeOverrides) ? types.get(resolveAssetId(entity)) : undefined) ||
      (kind === "pod" ? "unknown" : "");
    const rule = Object.hasOwn(config.objects, entity.uid) ? config.objects[entity.uid] : undefined;
    if (rule?.hidden || kinds.has(kind) || hidden.has(inferredType)) continue;
    if (assets.size && (assets.has(entity.asset?.asset_id || "") || assets.has(resolveAssetId(entity)))) continue;
    const replacement = rule?.asset ?? (Object.hasOwn(config.typeAssets, inferredType) ? config.typeAssets[inferredType] : undefined);
    if (!replacement) {
      visible.push(entity);
      continue;
    }
    if (assets.has(replacement)) continue;
    visible.push({
      ...entity,
      asset: {
        ...entity.asset, asset_id: replacement,
        category: entity.asset?.category || inferredType, classification_source: "view_override",
        matched_rule: "local-display-override", evidence: "user-display-preference", confidence: 1,
      },
    });
  }
  return visible;
}

/** Editable export of registered defaults and real, already-visible inventory. */
export function displayConfigDraft(config: DisplayConfig, inventory: readonly Entity[], style: AssetStyle): string {
  type Row = ObjectRule & { name?: string; autoAsset?: string };
  const objects: Record<string, Row> = Object.fromEntries(Object.entries(config.objects));
  const defaultTypes = Object.keys(defaultTypeAssets).filter((type) => !Object.hasOwn(config.typeAssets, type));
  const out = { ...config, typeAssets: { ...defaultTypeAssets, ...config.typeAssets }, defaultTypes, objects };
  const encode = () => JSON.stringify(out, null, 2) + "\n";
  let remaining = MAX_DISPLAY_CONFIG_CHARS - encode().length;
  let count = Object.keys(objects).length;
  for (const entity of inventory) {
    const uid = entity.uid;
    if (!/^[a-zA-Z0-9._:/-]{1,160}$/.test(uid) || Object.hasOwn(Object.prototype, uid)) continue;
    const saved = Object.hasOwn(objects, uid) ? objects[uid] : undefined;
    if (!saved && count >= Math.min(MAX_RULES, 96)) continue;
    const type = entity.asset?.component_type || types.get(entity.asset?.asset_id || "") || "unknown";
    const configured = Object.hasOwn(config.typeAssets, type) ? config.typeAssets[type] : undefined;
    const autoAsset = configured || assetForStyle(resolveAssetId(entity), type, style);
    if (!isAsset(autoAsset)) continue;
    const row = { name: [entity.namespace, entity.name].filter(Boolean).join("/").slice(0, 256),
      autoAsset, asset: saved?.asset || autoAsset, ...(saved?.hidden ? { hidden: true } : {}) };
    const cost = JSON.stringify(row).length + uid.length + 80;
    if (cost > remaining) continue;
    objects[uid] = row;
    remaining -= cost;
    if (!saved) count++;
  }
  return encode();
}
