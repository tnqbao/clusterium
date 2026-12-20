import type { MapLanguage } from "../map-copy";

const en = {
  "podNames.label": "Pod names",
  "podNames.hint": "Show Pod names when there is enough space",
} as const;

type MapControlKey = keyof typeof en;

const catalogs = {
  en,
  vi: {
    "podNames.label": "Tên Pod",
    "podNames.hint": "Hiện tên Pod khi đủ chỗ",
  },
} satisfies Record<MapLanguage, Record<MapControlKey, string>>;

export function mapControlText(language: MapLanguage, key: MapControlKey): string {
  return catalogs[language][key];
}
