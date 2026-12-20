export const MAP_THEMES = ["console", "landing", "contrast", "dusk", "sand"] as const;

export type MapTheme = typeof MAP_THEMES[number];

export function isMapTheme(value: unknown): value is MapTheme {
  return MAP_THEMES.some((theme) => value === theme);
}
