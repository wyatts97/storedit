// Moves the pictures on the screen to their new places when files arrive, and fades the new
// ones in. Only what is on the screen is looked at, so it costs the same in a library of any size.
import type { Library } from "./api.ts";
import { rowAt, rowOf, GAP, type Layout } from "./layout.ts";

interface Drawn { l: Layout; lib: Library }
interface Spot { x: number; y: number }

const DAY = 86400, EASE = "cubic-bezier(0.22, 1, 0.36, 1)";
const headed = ({ l, lib }: Drawn, r: number) => `day ${Math.floor(lib.t[l.order[l.start[r]]] / DAY)}`;

/** Where the pictures and headings of some rows are. Headings go by their day. */
export function spots(d: Drawn, from: number, to: number): Map<number | string, Spot> {
  const { l, lib } = d, out = new Map<number | string, Spot>();
  for (let r = rowAt(l, from); r < l.count && l.top[r] < to; r++) {
    if (l.start[r] === l.end[r]) { out.set(headed(d, r), { x: 0, y: l.top[r] }); continue; }
    for (let k = l.start[r], x = 0; k < l.end[r]; k++) {
      out.set(lib.id[l.order[k]], { x, y: l.top[r] });
      x += (lib.r[l.order[k]] / 1000) * l.height[r] + GAP;
    }
  }
  return out;
}

/** How far the list has to move for what was at the top of the screen to stay there. */
export function shift(old: Drawn, now: Drawn, y: number, tall: number): number {
  for (let r = rowAt(old.l, y); r < old.l.count && old.l.top[r] < y + tall; r++)
    for (let k = old.l.start[r]; k < old.l.end[r]; k++) {
      const i = now.lib.id.indexOf(old.lib.id[old.l.order[k]]), at = i < 0 ? -1 : now.l.order.indexOf(i);
      if (at >= 0) return now.l.top[rowOf(now.l, at)] - old.l.top[r];
    }
  return 0; // nothing that was there is left
}

export function slide(box: HTMLElement, body: HTMLElement, old: Drawn, now: Drawn, ahead: number, head: number, moves: boolean) {
  const from = box.scrollTop - body.offsetTop, tall = box.clientHeight;
  // At the top new files push the others down. Someone further down stays with what they look at.
  if (box.scrollTop >= 8) box.scrollTop += shift(old, now, from + head, tall);
  if (!moves || document.hidden) return;
  const was = spots(old, from - ahead, from + tall + ahead);
  requestAnimationFrame(() => { // drawn by then, and not on the screen yet
    const to = box.scrollTop - body.offsetTop, there = spots(now, to, to + tall), tiles = new Map<number | string, HTMLElement>(), fresh = new Set<number>();
    for (const t of body.querySelectorAll<HTMLElement>("[data-i]")) tiles.set(now.lib.id[Number(t.dataset.i)], t);
    for (const t of body.querySelectorAll<HTMLElement>("[data-run]")) if (Number(t.dataset.run) < now.l.count) tiles.set(headed(now, Number(t.dataset.run)), t.parentElement!);
    for (const [id, p] of there) {
      const o = was.get(id), t = tiles.get(id);
      if (!o) { if (typeof id === "number") fresh.add(id); continue; }
      const x = o.x - p.x, y = o.y - from - (p.y - to);
      if (t && (Math.abs(x) > 1 || Math.abs(y) > 1)) t.animate([{ transform: `translate(${x}px, ${y}px)` }, { transform: "none" }], { duration: 420, easing: EASE });
    }
    if (fresh.size) for (const id of old.lib.id) fresh.delete(id); // it was only further down
    for (const id of fresh) {
      const t = tiles.get(id), img = t?.querySelector("img");
      if (!t) continue;
      const a = t.animate([{ opacity: 0, transform: "translateY(18px)" }, { opacity: 1, transform: "none" }], { duration: 560, easing: EASE, fill: "backwards" });
      if (!img || img.complete) continue;
      const go = () => a.play();
      a.pause(); // until there is a picture to show
      img.addEventListener("load", go, { once: true });
      img.addEventListener("error", go, { once: true });
      setTimeout(go, 5000);
    }
  });
}
