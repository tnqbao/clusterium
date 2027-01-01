export const MAX_ROWS = 120;

export interface PageSlice<T> {
  items: T[];
  page: number;
  totalPages: number;
  total: number;
  start: number;
  end: number;
}

export function paginate<T>(items: readonly T[], page: number): PageSlice<T> {
  const total = items.length;
  const totalPages = Math.max(1, Math.ceil(total / MAX_ROWS));
  const safePage = Math.min(Math.max(0, page), totalPages - 1);
  const startIndex = safePage * MAX_ROWS;
  const endIndex = Math.min(total, startIndex + MAX_ROWS);
  return { items: items.slice(startIndex, endIndex), page: safePage, totalPages, total,
    start: total === 0 ? 0 : startIndex + 1, end: endIndex };
}

export function collectRelated<T>(items: readonly T[], isRelated: (item: T) => boolean) {
  let total = 0;
  const visible: T[] = [];
  for (const item of items) {
    if (!isRelated(item)) continue;
    total++;
    if (visible.length < MAX_ROWS) visible.push(item);
  }
  return { total, items: visible };
}

export function namespaceScope(namespaces: readonly string[], selected: string, query: string) {
  const active = selected && namespaces.includes(selected) ? selected : '';
  const search = namespaces.length > MAX_ROWS ? query.trim().toLowerCase() : "";
  const choices: string[] = [];
  if (active) choices.push(active);
  for (const candidate of namespaces) {
    if (choices.length === MAX_ROWS) break;
    if (candidate !== active && (!search || candidate.toLowerCase().includes(search))) choices.push(candidate);
  }
  return { active, unavailable: Boolean(selected && !active), choices };
}

type ResourceTab = "topology" | "inventory" | "flows" | "agents" | "incidents";

export function resourceViewTab(current: ResourceTab, hasMap: boolean, embedded: boolean): ResourceTab {
  if (current === "incidents") return current;
  if (!hasMap) return "inventory";
  if (embedded || current === "flows" || current === "agents") return "topology";
  return current;
}
