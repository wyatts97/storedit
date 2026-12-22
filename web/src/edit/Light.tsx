import { EyeIcon, SparkleIcon } from "../icons.tsx";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Button } from "../ui.tsx";
import { within } from "./Editor.tsx";
import { Slide, type Edits } from "./parts.tsx";
import { apply, auto, filterNames, histogram, look, LOOK, place, sliders, turned, type Box, type Recipe } from "./recipe.ts";

const whole: Box = [0, 0, 1, 1];

/** A small copy without the edits' colours, for the bars, the filters and Auto. */
export function sampled(of: CanvasImageSource, r: Recipe, w: number, h: number): ImageData {
  const crop = r.crop ?? whole, [tw, th] = turned(r, w, h), [x, y] = within((crop[2] * tw) / (crop[3] * th), [176, 132]).map(Math.ceil);
  const c = new OffscreenCanvas(x, y).getContext("2d", { willReadFrequently: true })!;
  c.setTransform(...place(r, w, h, crop, x, y));
  c.drawImage(of, 0, 0, w, h);
  return c.getImageData(0, 0, x, y);
}

/** The tabs Adjust and Filters. */
export function LightPanel({ tab, sample, edits: { r, set } }: { tab: string; sample: ImageData | null; edits: Edits }) {
  if (tab === "adjust") return (
    <div className="stack">
      <Bars sample={sample} r={r} />
      <div className="slides">
        {sliders.map(([k, label]) => <Slide key={k} label={label} value={r[k] ?? 0} onChange={(x) => set({ ...r, [k]: x }, k)} />)}
      </div>
      <div className="two">
        <Button look="soft" disabled={!sample} onClick={() => set({ ...r, ...auto(sample!.data) })}><SparkleIcon />Auto</Button>
        <Button look="soft" disabled={!LOOK.some((k) => r[k])} onClick={() => set({ ...r, ...Object.fromEntries(LOOK.map((k) => [k, undefined])) })}>Reset</Button>
      </div>
    </div>
  );
  return (
    <div className="stack">
      <div className="filters" role="group" aria-label="Filter">
        {sample && filterNames.map(([f, name]) => <Swatch key={f} name={name} on={(r.filter ?? "") === f} sample={sample} r={r} filter={f} onPick={() => set({ ...r, filter: f, strength: f ? r.strength || 100 : 0 })} />)}
      </div>
      {r.filter && <Slide label="Strength" min={1} max={100} from="start" value={r.strength ?? 100} onChange={(x) => set({ ...r, strength: x }, "strength")} />}
    </div>
  );
}

/** Shows the picture without colour changes for as long as it is held. */
export function Before({ disabled, look, onHold }: { disabled?: boolean; look?: string; onHold: (on: boolean) => void }) {
  const [held, setHeld] = useState(false), hold = (on: boolean) => { setHeld(on); onHold(on); };
  useEffect(() => () => onHold(false), [onHold]);
  return (
    <Button look={look} aria-label="Hold to see it without colour changes" aria-pressed={held} disabled={disabled} onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); hold(true); }} onPointerUp={() => hold(false)} onPointerCancel={() => hold(false)}
      onKeyDown={(e) => { if (e.key === " " || e.key === "Enter") hold(true); }} onKeyUp={() => hold(false)} onBlur={() => hold(false)} onContextMenu={(e) => e.preventDefault()}><EyeIcon />Before</Button>
  );
}

/** How much of the picture is dark, middling and bright. */
function Bars({ sample, r }: { sample: ImageData | null; r: Recipe }) {
  const line = useMemo(() => {
    if (!sample) return "";
    const p = new Uint8ClampedArray(sample.data);
    apply(look(r), p);
    return Array.from(histogram(p), (v, i) => `M${i * 4 + 2} 60v${(-1 - 55 * v).toFixed(1)}`).join("");
  }, [sample, r]);
  return <svg className="bars" viewBox="0 0 256 60" preserveAspectRatio="none" role="img" aria-label="How dark and bright tones are spread"><path d={line} /></svg>;
}

function Swatch({ name, on, sample, r, filter, onPick }: { name: string; on: boolean; sample: ImageData; r: Recipe; filter: string; onPick: () => void }) {
  const c = useRef<HTMLCanvasElement>(null);
  const { exposure, contrast, highlights, shadows, warmth, colour } = r;
  useLayoutEffect(() => {
    const m = new ImageData(new Uint8ClampedArray(sample.data), sample.width, sample.height);
    apply(look({ exposure, contrast, highlights, shadows, warmth, colour, filter, strength: 100 }), m.data);
    c.current!.width = m.width;
    c.current!.height = m.height;
    c.current!.getContext("2d")!.putImageData(m, 0, 0);
  }, [sample, filter, exposure, contrast, highlights, shadows, warmth, colour]);
  return <button aria-pressed={on} onClick={onPick}><canvas ref={c} aria-hidden />{name}</button>;
}
