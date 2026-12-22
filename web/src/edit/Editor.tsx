import { EyeIcon, SparkleIcon } from "../icons.tsx";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { api, type Item, type Library } from "../api.ts";
import { follow } from "../jobs.ts";
import { Switch } from "../Switch.tsx";
import { Button, fail, say } from "../ui.tsx";
import { Cropper, CropPanel } from "./Crop.tsx";
import { Paint } from "./paint.ts";
import { Frame, Slide, useEdits, useRoom } from "./parts.tsx";
import { apply, auto, filterNames, histogram, look, LOOK, place, sliders, tidy, turned, type Box, type Recipe } from "./recipe.ts";
import { VideoEditor } from "./Video.tsx";

export interface EditorProps {
  lib: Library;
  i: number;
  leaving: RefObject<(() => boolean) | null>;
  /** Back to looking at the file. */
  onClose: () => void;
  /** Fetches the library again; done when the new picture can be shown. */
  onSaved: () => Promise<unknown>;
}

/** Changes one photo or video. What is saved is the list of changes, never the file. */
export default function Editor(p: EditorProps) {
  const id = p.lib.id[p.i];
  const [item, setItem] = useState<Item | null>(null);
  useEffect(() => {
    const c = new AbortController();
    api.item(id, c.signal).then((x) => { if (x.editable) setItem(x); else { say("This file cannot be edited"); p.onClose(); } }, (e) => { if (!c.signal.aborted) { fail(e); p.onClose(); } });
    return () => c.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);
  if (!item) return <div className="look"><span className="spin" role="status" aria-label="Opening the editor" /></div>;
  const save = async (r: Recipe) => {
    try {
      const was = item.edit, done = await api.edit(id, r);
      if (done.job) {
        follow();
        say("Making the new version. You can go on meanwhile.");
      } else {
        await p.onSaved();
        say({ title: "Saved", action: { label: "Undo", onClick: () => void api.choose([{ file: id, edit: was }]).then(p.onSaved, fail) } });
      }
      p.onClose();
    } catch (e) { fail(e); }
  };
  const copy = async (r: Recipe) => {
    try {
      const done = await api.copy(id, r);
      if (done.job) { follow(); say("Making the copy. You can go on meanwhile."); } else { await p.onSaved(); say("Saved as a new file"); }
      p.onClose();
    } catch (e) { fail(e); }
  };
  const both = { item, leaving: p.leaving, onClose: p.onClose, onSave: save, onCopy: copy };
  return item.kind === 2 ? <VideoEditor {...both} v={p.lib.v[p.i]} /> : <PhotoEditor {...both} v={p.lib.v[p.i]} />;
}

export interface KindProps { item: Item; leaving: EditorProps["leaving"]; onClose: () => void; onSave: (r: Recipe) => Promise<void>; onCopy: (r: Recipe) => Promise<void> }

const tabs: [string, string][] = [["adjust", "Adjust"], ["filters", "Filters"], ["crop", "Crop"]];
const whole: Box = [0, 0, 1, 1];

/** The size of a box this wide for its height that fits the room. */
export function within(shape: number, [w, h]: [number, number], edge = 0): [number, number] {
  const rw = Math.max(1, w - 2 * edge), rh = Math.max(1, h - 2 * edge);
  return rw / rh > shape ? [rh * shape, rh] : [rw, rw / shape];
}

function PhotoEditor({ item, v, leaving, onClose, onSave, onCopy }: KindProps & { v: number }) {
  const edits = useEdits(item.recipe), { r, set } = edits;
  const [tab, setTab] = useState("adjust");
  const [lock, setLock] = useState(0);
  const [plain, setPlain] = useState(false);
  const [photo, setPhoto] = useState<HTMLImageElement | null>(null);
  const stage = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), paint = useRef<Paint | null>(null);
  const room = useRoom(stage);

  useEffect(() => {
    const m = new Image();
    // Without an edit this is the picture already on screen, so it is there at once.
    m.src = item.edit ? `/api/preview/${item.id}?original&v=${v}` : `/api/preview/${item.id}?v=${v}`;
    let here = true;
    m.decode().then(() => { if (here) setPhoto(m); }, () => { if (here) fail(new Error("This photo could not be opened.")); });
    return () => { here = false; };
  }, [item.id, item.edit, v]);
  useLayoutEffect(() => { // before the first drawing below
    if (!photo) return;
    try { paint.current = new Paint(canvas.current!, photo); } catch (e) { fail(e); onClose(); }
    return () => { paint.current?.close(); paint.current = null; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [photo]);

  const w = item.original.w, h = item.original.h, cropping = tab === "crop";
  const [tw, th] = turned(r, w, h), view = cropping ? whole : (r.crop ?? whole);
  const [cw, ch] = within((view[2] * tw) / (view[3] * th), room, cropping ? 26 : 0);
  useLayoutEffect(() => {
    const draw = () => paint.current?.draw(r, view, Math.max(1, Math.round(cw * devicePixelRatio)), Math.max(1, Math.round(ch * devicePixelRatio)), plain);
    const t = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(t);
  });

  // A small copy without the edits' colours, for the bars, the filters and Auto.
  const { crop, turn, tilt, flip } = r;
  const sample = useMemo(() => {
    if (!photo) return null;
    const s: Recipe = { crop, turn, tilt, flip }, [tw, th] = turned(s, w, h), [x, y] = within(((crop ?? whole)[2] * tw) / ((crop ?? whole)[3] * th), [176, 132]).map(Math.ceil);
    const c = new OffscreenCanvas(x, y).getContext("2d", { willReadFrequently: true })!;
    c.setTransform(...place(s, w, h, crop ?? whole, x, y));
    c.drawImage(photo, 0, 0, w, h);
    return c.getImageData(0, 0, x, y);
  }, [photo, crop, turn, tilt, flip, w, h]);

  const reset = () => set({ ...r, ...Object.fromEntries(LOOK.map((k) => [k, undefined])) });
  const coloured = LOOK.some((k) => r[k]);
  const side = (
    <>
      <Switch label="Tools" value={tab} onChange={setTab} items={tabs} />
      <div className="panel">
        {tab === "adjust" && (
          <div className="stack">
            <Bars sample={sample} r={r} />
            <div className="slides">
              {sliders.map(([k, label]) => <Slide key={k} label={label} value={r[k] ?? 0} onChange={(x) => set({ ...r, [k]: x }, k)} />)}
            </div>
            <div className="two">
              <Button look="soft" disabled={!sample} onClick={() => set({ ...r, ...auto(sample!.data) })}><SparkleIcon />Auto</Button>
              <Button look="soft" disabled={!coloured} onClick={reset}>Reset</Button>
            </div>
          </div>
        )}
        {tab === "filters" && (
          <div className="stack">
            <div className="filters" role="group" aria-label="Filter">
              {sample && filterNames.map(([f, name]) => <Swatch key={f} name={name} on={(r.filter ?? "") === f} sample={sample} r={r} filter={f} onPick={() => set({ ...r, filter: f, strength: f ? r.strength || 100 : 0 })} />)}
            </div>
            {r.filter && <Slide label="Strength" min={1} max={100} from="start" value={r.strength ?? 100} onChange={(x) => set({ ...r, strength: x }, "strength")} />}
          </div>
        )}
        {cropping && <CropPanel r={r} w={w} h={h} lock={lock} onLock={setLock} onChange={(x) => set(x, "crop")} />}
      </div>
    </>
  );
  return (
    <Frame edits={edits} name={item.name} leaving={leaving} onClose={onClose} onSave={() => onSave(tidy(r))} onCopy={() => onCopy(tidy(r))} side={side}
      stage={
        <div className="look" ref={stage}>
          {!photo && <span className="spin" role="status" aria-label="Opening the photo" />}
          <div className="picture" style={{ width: cw, height: ch }}>
            <canvas ref={canvas} role="img" aria-label={item.name} />
            {cropping && photo && <Cropper r={r} w={w} h={h} lock={lock} onChange={(x) => set(x, "crop")} />}
          </div>
        </div>
      }
      tools={<>
        <div />
        <div>
          <Button aria-label="Hold to see it without colour changes" disabled={!coloured} onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); setPlain(true); }} onPointerUp={() => setPlain(false)} onPointerCancel={() => setPlain(false)}
            onKeyDown={(e) => { if (e.key === " " || e.key === "Enter") setPlain(true); }} onKeyUp={() => setPlain(false)} onBlur={() => setPlain(false)} onContextMenu={(e) => e.preventDefault()}><EyeIcon />Before</Button>
        </div>
      </>} />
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
