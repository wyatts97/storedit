import { ArrowClockwiseIcon, FlipHorizontalIcon } from "../icons.tsx";
import { useEffect, useRef, useState, type RefObject } from "react";
import { Button } from "../ui.tsx";
import { fit, mirror, shaped, turned, turnRight, type Box, type Recipe } from "./recipe.ts";
import { Slide } from "./parts.tsx";

const whole: Box = [0, 0, 1, 1];
const shapes: [string, number][] = [["Free", 0], ["Original", -1], ["1:1", 1], ["4:5", 4 / 5], ["5:4", 5 / 4], ["9:16", 9 / 16], ["16:9", 16 / 9]];

const inside = (c: Box, tilt: number, w: number, h: number) =>
  tilt ? fit(c, tilt, w, h)[2] >= c[2] * (1 - 1e-5) : c[0] >= -1e-9 && c[1] >= -1e-9 && c[0] + c[2] <= 1 + 1e-9 && c[1] + c[3] <= 1 + 1e-9;

/** Goes from one crop towards another for as long as the picture covers it. */
function towards(a: Box, b: Box, ok: (c: Box) => boolean): Box {
  const mix = (t: number) => a.map((v, i) => v + (b[i] - v) * t) as Box;
  if (ok(b)) return b;
  let low = 0, high = 1;
  for (let i = 0; i < 18; i++) { const t = (low + high) / 2; if (ok(mix(t))) low = t; else high = t; }
  return mix(low);
}

interface Props { r: Recipe; w: number; h: number; lock: number; onChange: (r: Recipe) => void }

/** The frame over the picture: drag inside it to move it, or an edge or corner to change its size. */
export function Cropper({ r, w, h, lock, onChange, near, letGo }: Props & { near: number; letGo: RefObject<(() => void) | null> }) {
  const box = useRef<HTMLDivElement>(null);
  const start = useRef<{ x: number; y: number; c: Box; grip: string; was?: Box } | null>(null);
  const [held, setHeld] = useState(false);
  const [tw, th] = turned(r, w, h), tilt = r.tilt ?? 0, c = r.crop ?? whole;
  const ok = (c: Box) => inside(c, tilt, tw, th);
  const put = (from: Box, to: Box) => {
    // Along one direction at a time, so that the frame slides along an edge. A fixed shape has to change both at once.
    let next = lock && to[2] !== from[2] ? towards(from, to, ok) : towards(from, [to[0], from[1], to[2], from[3]], ok);
    if (!(lock && to[2] !== from[2])) next = towards(next, [next[0], to[1], next[2], to[3]], ok);
    onChange({ ...r, crop: next });
  };
  useEffect(() => {
    letGo.current = () => { // as if it had not been touched
      if (start.current) onChange({ ...r, crop: start.current.was });
      start.current = null;
      setHeld(false);
    };
    return () => { letGo.current = null; };
  });
  const move = (e: React.PointerEvent) => {
    const s = start.current;
    if (!s) return;
    const area = box.current!.getBoundingClientRect(), dx = (e.clientX - s.x) / area.width, dy = (e.clientY - s.y) / area.height;
    let [x, y, cw, ch] = s.c;
    const least = Math.min(0.5, 40 / Math.min(area.width, area.height));
    if (s.grip === "move") { x += dx; y += dy; }
    else {
      const right = x + cw, low = y + ch;
      if (s.grip.includes("w")) { x = Math.min(x + dx, right - least); cw = right - x; }
      if (s.grip.includes("e")) cw = Math.max(least, cw + dx);
      if (s.grip.includes("n")) { y = Math.min(y + dy, low - least); ch = low - y; }
      if (s.grip.includes("s")) ch = Math.max(least, ch + dy);
      if (lock) {
        const k = Math.max(cw / s.c[2], ch / s.c[3]);
        cw = s.c[2] * k;
        ch = s.c[3] * k;
        if (s.grip.includes("w")) x = right - cw;
        if (s.grip.includes("n")) y = low - ch;
      }
    }
    put(s.c, [x, y, cw, ch]);
  };
  const key = (e: React.KeyboardEvent) => {
    const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
    if (!step) return;
    e.preventDefault();
    const n = (e.shiftKey ? 0.05 : 0.01) / near;
    put(c, [c[0] + step[0] * n, c[1] + step[1] * n, c[2], c[3]]);
  };
  const place = { left: `${c[0] * 100}%`, top: `${c[1] * 100}%`, width: `${c[2] * 100}%`, height: `${c[3] * 100}%` };
  return (
    <div className="cropper" ref={box} onPointerMove={move} onPointerUp={() => { start.current = null; setHeld(false); }} onPointerCancel={() => { start.current = null; setHeld(false); }}
      onPointerDown={(e) => {
        const grip = (e.target as HTMLElement).dataset.grip;
        if (!grip) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        start.current = { x: e.clientX, y: e.clientY, c, grip, was: r.crop };
        setHeld(true);
      }}>
      <div className="shade"><i style={place} /></div>
      <div className="frame" data-grip="move" data-held={held || undefined} style={place} tabIndex={0} role="group" aria-label="Crop. Arrow keys move it." onKeyDown={key}>
        {(lock ? ["nw", "ne", "sw", "se"] : ["n", "s", "w", "e", "nw", "ne", "sw", "se"]).map((g) => <b key={g} data-grip={g} />)}
      </div>
    </div>
  );
}

/** The controls beside it. Videos cannot be straightened. */
export function CropPanel({ r, w, h, lock, onLock, onChange, video }: Props & { onLock: (shape: number) => void; video?: boolean }) {
  const [tw, th] = turned(r, w, h);
  const choose = (shape: number) => {
    onLock(shape);
    if (shape) onChange({ ...r, crop: shaped(shape < 0 ? tw / th : shape, tw, th, r.tilt ?? 0) });
  };
  // The frame as it was before straightening began, so that tilting back gives it back.
  const before = useRef<Box | null>(null);
  return (
    <div className="stack">
      <div className="two">
        <Button look="soft" onClick={() => { before.current = null; onLock(0); onChange(turnRight(r)); }}><ArrowClockwiseIcon />Turn</Button>
        <Button look="soft" onClick={() => { before.current = null; onChange(mirror(r)); }}><FlipHorizontalIcon />Mirror</Button>
      </div>
      {!video && (
        <Slide label="Straighten" min={-45} max={45} step={0.5} value={r.tilt ?? 0} text={(v) => `${v.toFixed(1)}°`}
          onStart={() => { before.current ??= r.crop ?? whole; }}
          onChange={(tilt) => onChange({ ...r, tilt, crop: tilt ? fit(before.current ?? r.crop ?? whole, tilt, tw, th) : (before.current ?? r.crop) })} />
      )}
      <h3>Shape</h3>
      <div className="shapes" role="group" aria-label="Shape">
        {shapes.map(([name, s]) => <Button key={name} look="small soft" aria-pressed={lock === s} onClick={() => { before.current = null; choose(s); }}>{name}</Button>)}
      </div>
      <Button look="soft" disabled={!r.crop && !r.tilt && !r.turn && !r.flip} onClick={() => { before.current = null; onLock(0); onChange({ ...r, crop: undefined, tilt: 0, turn: 0, flip: false }); }}>Reset crop</Button>
    </div>
  );
}
