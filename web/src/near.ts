/** How much larger a picture is than when all of it is seen, and how far its middle is from the middle of its room, in pixels. */
export interface Near { z: number; x: number; y: number }

export const MOST = 16;
export const far: Near = { z: 1, x: 0, y: 0 };

/** Zooms around a spot, from the middle of the room, and keeps the picture where it can be seen. */
export function zoomed(n: Near, k: number, [px, py]: [number, number], [dx, dy]: [number, number], size: [number, number], room: [number, number], edge = 0): Near {
  const z = Math.min(MOST, Math.max(1, n.z * k)), f = z / n.z;
  if (z < 1.01) return far;
  const keep = (v: number, i: number) => { const most = Math.max(0, (size[i] * z - room[i]) / 2 + edge); return Math.min(most, Math.max(-most, v)); };
  return { z, x: keep(px - (px - n.x) * f + dx, 0), y: keep(py - (py - n.y) * f + dy, 1) };
}
