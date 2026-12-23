import { forwardRef, useEffect, useImperativeHandle, useRef, useState, type PointerEvent as Press } from "react";
import { useRoom } from "../edit/parts.tsx";
import { Stage, type Sprite } from "../studio/stage.ts";
import type { Medium, Steps } from "../studio/state.ts";
import { change, cropTo, size, sprite, under, type Design, type Item } from "./design.ts";
import { Pictures } from "./draw.ts";

interface Props {
  h: Steps<Design>;
  d: Design;
  media: ReadonlyMap<number, Medium>;
  picked: ReadonlySet<string>;
  onPick: (ids: ReadonlySet<string>) => void;
  onDraft: (d: Design | null) => void;
  onWrite: () => void;
}
/** Where a point of the window is on the design, as parts of it, if it is on it at all. */
export interface Board { at: (x: number, y: number) => [number, number] | null }

const SIDES = ["w", "n", "e", "s"] as const; // in the order of a crop: left, top, right, bottom
type Line = { x?: number; y?: number };

/** The design, with grips around the chosen layer. */
export const Canvas = forwardRef<Board, Props>(function Canvas({ h, d, media, picked, onPick, onDraft, onWrite }, ref) {
  const room = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), [rw, rh] = useRoom(room);
  const stage = useRef<Stage | null>(null), [pics] = useState(() => new Pictures(() => setLoaded((n) => n + 1))), [loaded, setLoaded] = useState(0);
  const [lines, setLines] = useState<Line[]>([]), [error, setError] = useState("");
  const k = Math.max(0.01, Math.min((rw - 48) / d.w, (rh - 48) / d.h)), cw = Math.round(d.w * k), ch = Math.round(d.h * k);

  useImperativeHandle(ref, () => ({
    at: (x, y) => {
      const b = canvas.current!.getBoundingClientRect();
      return x < b.left || y < b.top || x > b.right || y > b.bottom ? null : [(x - b.left) / b.width, (y - b.top) / b.height];
    },
  }), []);
  useEffect(() => {
    try { stage.current = new Stage(canvas.current!, { seeThrough: true }); } catch (e) { setError((e as Error).message); }
    return () => { stage.current?.close(); stage.current = null; };
  }, []);
  useEffect(() => {
    const s = stage.current;
    if (!s || !rw) return;
    const r = Math.max(1, Math.min(devicePixelRatio, d.w / cw)), f = requestAnimationFrame(() => {
      const sprites: Sprite[] = d.items.toReversed().map((i) => sprite(d, i, i.kind === "photo" ? pics.photo(media.get(i.file!), i.cutout) : pics.words(d, i, k * r)))
        .filter((s) => s.pic || s.fill !== undefined || s.line);
      s.paint(d.w, d.h, sprites, Math.round(cw * r), Math.round(ch * r), d.bg);
    });
    return () => cancelAnimationFrame(f);
  }, [d, media, cw, ch, k, rw, pics, loaded]);

  const one = picked.size === 1 ? d.items.find((i) => picked.has(i.id)) : undefined, c = one && !one.hidden ? one : undefined;

  /** The highest layer under a point of the window. */
  const top = (x: number, y: number): Item | undefined => {
    const b = canvas.current!.getBoundingClientRect(), px = (x - b.left) / k, py = (y - b.top) / k;
    return d.items.find((i) => !i.hidden && under(d, i, px, py));
  };

  const hold = (e: Press) => {
    if (e.button) return;
    const grip = (e.target as HTMLElement).dataset.grip, hit = grip && c ? c : top(e.clientX, e.clientY);
    if (!hit) { if (!e.shiftKey) onPick(new Set()); return; }
    if (e.shiftKey && !grip) { const n = new Set(picked); if (n.has(hit.id)) n.delete(hit.id); else n.add(hit.id); onPick(n); return; }
    const moving = !grip && picked.has(hit.id) ? d.items.filter((i) => picked.has(i.id)) : [hit];
    if (!picked.has(hit.id)) onPick(new Set([hit.id]));
    const el = e.currentTarget as HTMLElement, b = canvas.current!.getBoundingClientRect(), x0 = e.clientX, y0 = e.clientY;
    const mx = b.left + (hit.x ?? 0.5) * cw, my = b.top + (hit.y ?? 0.5) * ch, far = Math.max(8, Math.hypot(x0 - mx, y0 - my));
    const a = ((hit.turn ?? 0) * Math.PI) / 180, base = h.p;
    let next: Design | null = null, moved = false;
    el.setPointerCapture(e.pointerId);
    const go = (m: PointerEvent) => {
      if (!moved && Math.hypot(m.clientX - x0, m.clientY - y0) < 4) return;
      moved = true;
      const dx = (m.clientX - x0) / k, dy = (m.clientY - y0) / k; // in pixels of the design
      const along = dx * Math.cos(a) + dy * Math.sin(a), across = -dx * Math.sin(a) + dy * Math.cos(a);
      let to: Partial<Item> | null = null;
      if (grip === "turn") {
        const t = (Math.atan2(m.clientY - my, m.clientX - mx) * 180) / Math.PI + 90, r = Math.round(t / 45) * 45;
        to = { turn: ((Math.abs(t - r) < 3 ? r : Math.round(t)) + 540) % 360 - 180 };
      } else if (grip && grip.length === 2) {
        const s = (hit.scale ?? 1) * (Math.hypot(m.clientX - mx, m.clientY - my) / far);
        to = { scale: Math.min(40, Math.max(0.02, Math.abs(s - 1) < 0.02 ? 1 : s)) };
      } else if (grip) {
        const side = SIDES.indexOf(grip as (typeof SIDES)[number]) as 0 | 1 | 2 | 3, by = side % 2 ? across : along, sign = side < 2 ? 1 : -1;
        if (hit.kind === "photo") {
          const kk = size(d, { ...hit, crop: undefined })[side % 2] ;
          to = cropTo(d, hit, side, (hit.crop ?? [0, 0, 0, 0])[side] + (sign * by) / kk);
        } else {
          const s = hit.scale ?? 1, key = side % 2 ? "h" : "w", now = Math.max(4 / s, hit[key] - (sign * by) / s), grow = (now - hit[key]) * s;
          const ox = side % 2 ? 0 : (-sign * grow) / 2, oy = side % 2 ? (-sign * grow) / 2 : 0;
          to = { [key]: now, x: (hit.x ?? 0.5) + (ox * Math.cos(a) - oy * Math.sin(a)) / d.w, y: (hit.y ?? 0.5) + (ox * Math.sin(a) + oy * Math.cos(a)) / d.h };
        }
      }
      if (to) { next = change(base, hit.id, to); onDraft(next); return; }
      // Moving: the middle and edges of the frame and of the other layers hold on to it a little.
      const [w, hi] = hit.turn ? [0, 0] : size(d, hit), reach = 6 / k, others = d.items.filter((i) => !moving.includes(i) && !i.hidden && !i.turn);
      const xs = [0, d.w / 2, d.w, ...others.flatMap((i) => { const [ow] = size(d, i), x = (i.x ?? 0.5) * d.w; return [x - ow / 2, x, x + ow / 2]; })];
      const ys = [0, d.h / 2, d.h, ...others.flatMap((i) => { const [, oh] = size(d, i), y = (i.y ?? 0.5) * d.h; return [y - oh / 2, y, y + oh / 2]; })];
      const best = (v: number, half: number, l: number[]): [number, number | undefined] => {
        let pick: [number, number | undefined] = [0, undefined];
        for (const s of l) for (const o of half ? [-half, 0, half] : [0]) if (Math.abs(v + o - s) < reach && (pick[1] === undefined || Math.abs(v + o - s) < Math.abs(pick[0]))) pick = [s - v - o, s];
        return pick;
      };
      const [sx, lx] = best((hit.x ?? 0.5) * d.w + dx, w / 2, xs), [sy, ly] = best((hit.y ?? 0.5) * d.h + dy, hi / 2, ys);
      next = moving.reduce((q, i) => change(q, i.id, { x: (i.x ?? 0.5) + (dx + sx) / d.w, y: (i.y ?? 0.5) + (dy + sy) / d.h }), base);
      setLines([...(lx === undefined ? [] : [{ x: lx }]), ...(ly === undefined ? [] : [{ y: ly }])]);
      onDraft(next);
    };
    const stop = (m: PointerEvent) => {
      el.removeEventListener("pointermove", go);
      el.removeEventListener("pointerup", stop);
      el.removeEventListener("pointercancel", stop);
      setLines([]);
      onDraft(null);
      if (next && m.type === "pointerup") { const n = next; h.set(() => n); }
    };
    el.addEventListener("pointermove", go);
    el.addEventListener("pointerup", stop);
    el.addEventListener("pointercancel", stop);
  };

  const box = c && size(d, c), sides = c && c.kind !== "text" ? SIDES : [];
  const outlines = d.items.filter((i) => picked.has(i.id) && i !== c && !i.hidden);
  return (
    <div className="screen" ref={room} onPointerDown={hold} onDoubleClick={(e) => { if (top(e.clientX, e.clientY)?.kind === "text") onWrite(); }}>
      <div className="paper" data-clear={d.bg ? undefined : ""} style={{ width: cw, height: ch }}>
        <canvas ref={canvas} aria-label="Design" />
        {lines.map((l, n) => <i key={n} className={l.x === undefined ? "middle" : "middle down"} style={l.x === undefined ? { top: l.y! * k } : { left: l.x * k }} />)}
        {outlines.map((i) => { const [w, hh] = size(d, i); return <div key={i.id} className="box quiet" style={{ left: (i.x ?? 0.5) * cw, top: (i.y ?? 0.5) * ch, width: w * k, height: hh * k, transform: `translate(-50%, -50%) rotate(${i.turn ?? 0}deg)` }} />; })}
        {c && box && (
          <div className="box" style={{ left: (c.x ?? 0.5) * cw, top: (c.y ?? 0.5) * ch, width: box[0] * k, height: box[1] * k, transform: `translate(-50%, -50%) rotate(${c.turn ?? 0}deg)` }}>
            {["nw", "ne", "sw", "se"].map((g) => <b key={g} data-grip={g} />)}
            {sides.map((g) => <b key={g} data-grip={g} className="crop" title={c.kind === "photo" ? "Drag to crop" : "Drag to stretch"} />)}
            <b data-grip="turn" />
          </div>
        )}
        {error && <p className="hint error">{error}</p>}
      </div>
    </div>
  );
});
