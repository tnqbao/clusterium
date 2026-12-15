import type { IslandLayout } from './city-layout';

export const STREET_HALF_WIDTH = 1.75;
export const AVENUE_HALF_WIDTH = 1.85;
const CURB = 0.34;

type StreetIsland = Pick<IslandLayout, 'streets' | 'hasCrossAvenue' | 'avenueX'>;
type Strip = { xMin: number; xMax: number; zMin: number; zMax: number };

// Rows own the junction rectangles; the avenue fills only the gaps between
// them. Inset dashes stop before each junction, not in the middle of the turn.
export function streetSurfaces(island: StreetIsland, curb = false): Strip[] {
  const pad = curb ? CURB : 0;
  const half = STREET_HALF_WIDTH + pad;
  const hasAvenue = island.hasCrossAvenue && island.streets.length > 1;
  const avenueHalf = AVENUE_HALF_WIDTH + pad;
  const strips: Strip[] = [];
  for (const [i, row] of island.streets.entries()) {
    const prev = island.streets[i - 1];
    if (hasAvenue && prev && prev.z + half < row.z - half) {
      strips.push({
        xMin: island.avenueX - avenueHalf, xMax: island.avenueX + avenueHalf,
        zMin: prev.z + half, zMax: row.z - half,
      });
    }
    strips.push({
      xMin: hasAvenue ? island.avenueX - avenueHalf : row.xMin - pad,
      xMax: row.xMax + pad, zMin: row.z - half, zMax: row.z + half,
    });
  }
  return strips;
}
