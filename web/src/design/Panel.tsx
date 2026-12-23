import { ArrowCounterClockwiseIcon, ArrowDownIcon, EraserIcon, ArrowUpIcon, CopySimpleIcon, EyeIcon, EyeSlashIcon, TextTIcon, TrashIcon } from "../icons.tsx";
import { useEffect, useState, type PointerEvent as Press } from "react";
import { Choice } from "../Choice.tsx";
import { Slide } from "../edit/parts.tsx";
import { Colour, Part, percent, Writing } from "../studio/Details.tsx";
import { api, thumbOf } from "../api.ts";
import { measure, type Medium, type Steps } from "../studio/state.ts";
import { ready } from "../studio/words.ts";
import type { Words } from "../studio/project.ts";
import { Switch } from "../Switch.tsx";
import { Button } from "../ui.tsx";
import { BRUSH, type Brush } from "./Board.tsx";
import { change, find, original, reorder, resize, sizes, LARGEST, type Design, type Item, type Mask, type Side } from "./design.ts";

type H = Steps<Design>;
const ROW = 44;

/** The layers, top first. Click to choose, Shift to choose several, drag to put one higher or lower. */
export function Layers({ h, d, picked, media, onPick }: { h: H; d: Design; picked: ReadonlySet<string>; media: ReadonlyMap<number, Medium>; onPick: (s: ReadonlySet<string>) => void }) {
  const [drag, setDrag] = useState<{ id: string; to: number } | null>(null);
  const hold = (e: Press, i: Item, n: number) => {
    if (e.button || (e.target as HTMLElement).closest("button")) return;
    if (e.shiftKey) { const s = new Set(picked); if (s.has(i.id)) s.delete(i.id); else s.add(i.id); onPick(s); return; }
    onPick(new Set([i.id]));
    const y0 = e.clientY, el = e.currentTarget as HTMLElement;
    let to = n, moved = false;
    el.setPointerCapture(e.pointerId);
    const go = (m: PointerEvent) => {
      if (!moved && Math.abs(m.clientY - y0) < 4) return;
      moved = true;
      to = Math.max(0, Math.min(d.items.length - 1, n + Math.round((m.clientY - y0) / ROW)));
      setDrag({ id: i.id, to });
    };
    const stop = () => {
      el.removeEventListener("pointermove", go);
      el.removeEventListener("pointerup", stop);
      el.removeEventListener("pointercancel", stop);
      setDrag(null);
      if (moved && to !== n) h.set((q) => reorder(q, i.id, to));
    };
    el.addEventListener("pointermove", go);
    el.addEventListener("pointerup", stop);
    el.addEventListener("pointercancel", stop);
  };
  if (!d.items.length) return <p className="hint">No layers yet</p>;
  return (
    <ol className="layers" aria-label="Layers" style={{ height: d.items.length * ROW }}>
      {d.items.map((i, n) => {
        // While one is dragged, those between where it was and where it goes make room.
        const from = drag ? d.items.findIndex((x) => x.id === drag.id) : -1;
        const at = !drag ? n : n === from ? drag.to : n > from && n <= drag.to ? n - 1 : n < from && n >= drag.to ? n + 1 : n;
        const m = i.file ? media.get(i.file) : undefined;
        return (
          <li key={i.id} aria-selected={picked.has(i.id)} data-moving={drag?.id === i.id ? "" : undefined} data-hidden={i.hidden ? "" : undefined} style={{ top: at * ROW }} onPointerDown={(e) => hold(e, i, n)}>
            <span className="look">
              {i.kind === "photo" ? (m && !m.missing ? <img src={thumbOf(m.id, m.v)} alt="" draggable={false} /> : null)
                : i.kind === "text" ? <TextTIcon /> : <i style={{ background: i.fill || "transparent", borderColor: i.line || "transparent", borderRadius: i.mask?.shape === "ellipse" ? "50%" : i.mask?.shape === "round" ? 5 : 1 }}></i>}
            </span>
            <span className="name">{i.kind === "text" ? i.words!.text.split("\n")[0] || "Text" : m?.missing ? `Missing: ${i.name}` : i.name}</span>
            <Button look="small icon quiet" aria-label={i.hidden ? `Show ${i.name}` : `Hide ${i.name}`} title={i.hidden ? "Show" : "Hide"} onClick={() => h.set((q) => change(q, i.id, { hidden: i.hidden ? undefined : true }))}>{i.hidden ? <EyeSlashIcon /> : <EyeIcon />}</Button>
          </li>
        );
      })}
    </ol>
  );
}

/** Removing a background, which goes on while other layers are worked on. Text says how far it is with the layer id, if any. */
export interface Cutting { id: string; text: string; start: (i: Item) => void; stop: () => void }
export interface Erasing { brush: Brush; onBrush: (b: Partial<Brush>) => void }
interface DetailsProps extends Erasing { cutting: Cutting; h: H; d: Design; picked: ReadonlySet<string>; writing: number; onStep: (by: -1 | 1) => void; onTwin: () => void; onDrop: () => void; onDelete?: () => void }

/** What can be changed about the chosen layer, or about the design when there is none. */
export function Details({ cutting, brush, onBrush, h, d, picked, writing, onStep, onTwin, onDrop, onDelete }: DetailsProps) {
  const i = picked.size === 1 ? find(d, [...picked][0]) : undefined;
  const acts = picked.size > 0 && (
    <div className="shapes acts">
      <Button look="small icon" aria-label="Up a layer" title="Up a layer (])" onClick={() => onStep(-1)}><ArrowUpIcon /></Button>
      <Button look="small icon" aria-label="Down a layer" title="Down a layer ([)" onClick={() => onStep(1)}><ArrowDownIcon /></Button>
      <Button look="small icon" aria-label="Duplicate" title="Duplicate (Ctrl+D)" onClick={onTwin}><CopySimpleIcon /></Button>
      <Button look="small icon" aria-label="Delete" title="Delete (Del)" onClick={onDrop}><TrashIcon /></Button>
    </div>
  );
  if (i) return <>{acts}<One key={i.id} {...{ h, d, i, writing, cutting, brush, onBrush }} /></>;
  if (picked.size) return <>{acts}<p className="hint">{picked.size} layers chosen</p></>;
  return <Whole {...{ h, d, onDelete }} />;
}

function Whole({ h, d, onDelete }: { h: H; d: Design; onDelete?: () => void }) {
  const first = original(d), all: typeof sizes = [...(first ? [["original", "Original", ...first] as (typeof sizes)[number]] : []), ...sizes];
  const known = all.find((s) => s[2] === d.w && s[3] === d.h), [w, setW] = useState(`${d.w}`), [hh, setH] = useState(`${d.h}`);
  const own = () => { const a = Number(w), b = Number(hh); if (a > 0 && b > 0 && (a !== d.w || b !== d.h)) h.set((q) => resize(q, a, b)); };
  return (
    <>
      <h2>Design</h2>
      <Choice label="Size" value={known?.[0] ?? ""} items={[...all.map((s): [string, string] => [s[0], `${s[1]}, ${s[2]} × ${s[3]}`]), ...(known ? [] : [["", `Your own, ${d.w} × ${d.h}`] as [string, string]])]}
        onChange={(v) => { const s = all.find((x) => x[0] === v); if (s) { setW(`${s[2]}`); setH(`${s[3]}`); h.set((q) => resize(q, s[2], s[3])); } }} />
      <div className="pair">
        <label className="field"><span>Width</span><input className="input" type="number" min={16} max={LARGEST} value={w} onChange={(e) => setW(e.target.value)} onBlur={own} onKeyDown={(e) => { if (e.key === "Enter") own(); }} /></label>
        <label className="field"><span>Height</span><input className="input" type="number" min={16} max={LARGEST} value={hh} onChange={(e) => setH(e.target.value)} onBlur={own} onKeyDown={(e) => { if (e.key === "Enter") own(); }} /></label>
      </div>
      <Part>
        <div className="extra"><span>Background</span>{d.bg && <input type="color" aria-label="Background colour" title="Background colour" value={d.bg} onChange={(e) => h.set((q) => ({ ...q, bg: e.target.value }), "bg")} />}</div>
        <div className="extra"><label><input type="checkbox" checked={!d.bg} onChange={(e) => h.set((q) => ({ ...q, bg: e.target.checked ? "" : "#ffffff" }))} />See-through</label></div>
      </Part>
      <dl className="keys">
        {[["Drag a side", "Crop a photo"], ["E", "Erase from a photo"], ["Shift click", "Choose several"], ["Space drag", "Move the view"], ["Arrows", "Move a pixel"], ["Shift arrows", "Move ten"], ["[ ]", "Down or up a layer"], ["Ctrl D", "Duplicate"], ["Del", "Delete"]].map(([k, t]) => <div key={k}><dt>{k}</dt><dd>{t}</dd></div>)}
      </dl>
      {onDelete && <Button look="small" className="last" onClick={onDelete}>Delete design</Button>}
    </>
  );
}

type Set = (to: Partial<Item>, name?: string) => void;

function One({ h, d, i, writing, cutting, brush, onBrush }: { h: H; d: Design; i: Item; writing: number; cutting: Cutting } & Erasing) {
  const tabs: [string, string][] = i.kind === "text" ? [["words", "Text"], ["place", "Place"]] : i.kind === "shape" ? [["shape", "Shape"], ["place", "Place"]] : [["place", "Picture"], ["colour", "Colour"], ["mask", "Edges"]];
  const [tab, setTab] = useState(tabs[0][0]);
  const set: Set = (to, name = "") => h.set((q) => change(q, i.id, to), name && `${name} ${i.id}`);
  return (
    <>
      <h2 title={i.name}>{i.kind === "text" ? "Text" : i.name}</h2>
      <Switch label="Change" value={tab} items={tabs} onChange={setTab} />
      {tab === "words" && <Writing words={i.words!} writing={writing} onWords={(w) => write(h, i.id, w)} />}
      {tab === "place" && <Place {...{ d, i, set }} />}
      {tab === "place" && i.kind === "photo" && <Background {...{ i, set, cutting }} />}
      {tab === "place" && i.kind === "photo" && <Eraser {...{ i, set, brush, onBrush }} />}
      {tab === "colour" && <Colour look={i.look} onLook={(look, name) => set({ look }, name)} />}
      {tab === "mask" && <Edges {...{ i, set }} />}
      {tab === "shape" && <Shape {...{ i, d, set }} />}
    </>
  );
}

function Place({ d, i, set }: { d: Design; i: Item; set: Set }) {
  // As large as it needs to be to leave no empty edges, with what is cropped away.
  const [l, t, r, b] = i.crop ?? [0, 0, 0, 0], fill = (Math.max(d.w / (i.w * (1 - l - r)), d.h / (i.h * (1 - t - b))) / Math.min(d.w / i.w, d.h / i.h));
  return (
    <Part>
      <Slide label="Size" from="start" min={2} max={i.kind === "photo" ? 400 : 1000} value={Math.round(100 * (i.scale ?? 1))} text={percent} onChange={(v) => set({ scale: v === 100 ? undefined : v / 100 }, "size")} />
      <Slide label="Rotation" min={-180} max={180} value={Math.round(i.turn ?? 0)} text={(v) => `${v}°`} onChange={(v) => set({ turn: v || undefined }, "turn")} />
      <Slide label="Opacity" from="start" min={0} max={100} value={Math.round(100 * (i.opacity ?? 1))} text={percent} onChange={(v) => set({ opacity: v === 100 ? undefined : v / 100 }, "opacity")} />
      <div className="shapes">
        {i.kind === "photo" && <Button look="small" title="Show all of it" onClick={() => set({ x: undefined, y: undefined, turn: undefined, scale: undefined, crop: undefined })}>Fit</Button>}
        {i.kind === "photo" && <Button look="small" title="Leave no empty edges" onClick={() => set({ x: undefined, y: undefined, turn: undefined, scale: Math.ceil(fill * 1000) / 1000 })}>Fill</Button>}
        {i.crop && <Button look="small" onClick={() => set({ crop: undefined })}>Uncrop</Button>}
        <Button look="small" onClick={() => set({ x: undefined, y: undefined })}>Centre</Button>
      </div>
    </Part>
  );
}

function Background({ i, set, cutting }: { i: Item; set: Set; cutting: Cutting }) {
  const [size, setSize] = useState(0), here = cutting.id === i.id;
  useEffect(() => { if (!i.cutout) api.cutout().then((c) => setSize(c.ready ? 0 : c.size), () => {}); }, [i.cutout]);
  return (
    <Part title="Background">
      {here ? <div className="extra"><span role="status">{cutting.text}</span><Button look="small" onClick={cutting.stop}>Cancel</Button></div> : (
        <div className="shapes">
          {i.cutout ? <Button look="small" onClick={() => set({ cutout: undefined })}>Put back</Button>
            : <Button look="small" disabled={!!cutting.id} onClick={() => cutting.start(i)}>Remove</Button>}
        </div>
      )}
      {!i.cutout && (here ? <p className="hint">This can take a minute. You can go on working.</p>
        : size > 0 && <p className="hint">The first time, Storedit downloads the model for it from Hugging Face ({Math.round(size / 1e6)} MB). Your photos stay here.</p>)}
    </Part>
  );
}

function Eraser({ i, set, brush, onBrush }: { i: Item; set: Set } & Erasing) {
  const on = brush.of === i.id;
  const hold = (what: Brush["on"]) => onBrush(on && brush.on === what ? { of: "" } : { of: i.id, on: what });
  return (
    <Part title="Eraser">
      <div className="shapes">
        <Button look="small" aria-pressed={on && brush.on === "erase"} disabled={i.hidden} title="Erase (E)" onClick={() => hold("erase")}><EraserIcon />Erase</Button>
        <Button look="small" aria-pressed={on && brush.on === "back"} disabled={i.hidden} title="Paint the photo back where it is missing" onClick={() => hold("back")}><ArrowCounterClockwiseIcon />Bring back</Button>
        {!!i.strokes?.length && <Button look="small" title="Undo everything the eraser did" onClick={() => set({ strokes: undefined })}>Clear</Button>}
      </div>
      {on && <>
        <Slide label="Brush size" from="start" min={BRUSH[0]} max={BRUSH[1]} value={brush.size} text={(v) => `${v} px`} onChange={(size) => onBrush({ size })} />
        <Slide label="Soft edge" from="start" min={0} max={100} value={Math.round(100 * brush.soft)} text={(v) => (v ? `${v}%` : "None")} onChange={(v) => onBrush({ soft: v / 100 })} />
      </>}
    </Part>
  );
}

const fades: [string, string][] = [["", "None"], ["down", "To the bottom"], ["up", "To the top"], ["right", "To the right"], ["left", "To the left"]];
/** The outline of a photo or shape: corners, an ellipse, soft edges and a fade. */
function Edges({ i, set, plain }: { i: Item; set: Set; plain?: boolean }) {
  const m = i.mask ?? {}, to = (n: Partial<Mask>, name = "") => { const x: Mask = { ...m, ...n }; for (const k of Object.keys(x) as (keyof Mask)[]) if (!x[k]) delete x[k]; set({ mask: Object.keys(x).length ? x : undefined }, name); };
  return (
    <>
      <Switch label="Outline" value={m.shape ?? ""} items={[["", "Square"], ["round", "Rounded"], ["ellipse", "Ellipse"]]} onChange={(v) => to({ shape: (v || undefined) as Mask["shape"], corner: v === "round" ? m.corner ?? 0.12 : undefined })} />
      <Part>
        {m.shape === "round" && <Slide label="Corners" from="start" min={1} max={50} value={Math.round(100 * (m.corner ?? 0.12))} text={percent} onChange={(v) => to({ corner: v / 100 }, "corner")} />}
        <Slide label="Soft edges" from="start" min={0} max={50} value={Math.round(100 * (m.soft ?? 0))} text={(v) => (v ? `${v}%` : "None")} onChange={(v) => to({ soft: v / 100 }, "soft")} />
      </Part>
      {!plain && (
        <Part title="Fade">
          <Choice label="Fades out" value={m.fade?.to ?? ""} items={fades} onChange={(v) => to({ fade: v ? { to: v as Side, length: m.fade?.length ?? 0.5 } : undefined })} />
          {m.fade && <Slide label="Length" from="start" min={5} max={100} value={Math.round(100 * m.fade.length)} text={percent} onChange={(v) => to({ fade: { ...m.fade!, length: v / 100 } }, "fade")} />}
        </Part>
      )}
    </>
  );
}

function Shape({ i, d, set }: { i: Item; d: Design; set: Set }) {
  const short = Math.min(d.w, d.h);
  return (
    <>
      <Part>
        <div className="extra"><label><input type="checkbox" checked={!!i.fill} onChange={(e) => set({ fill: e.target.checked ? "#d97757" : "", line: e.target.checked ? i.line : i.line || "#ffffff", lineWidth: i.lineWidth || 0.012 })} />Fill</label>{i.fill && <input type="color" aria-label="Fill colour" title="Fill colour" value={i.fill} onChange={(e) => set({ fill: e.target.value }, "fill")} />}</div>
        <div className="extra"><label><input type="checkbox" checked={!!i.line} disabled={!i.fill && !!i.line} onChange={(e) => set({ line: e.target.checked ? "#ffffff" : undefined, lineWidth: i.lineWidth || 0.012 })} />Outline</label>{i.line && <input type="color" aria-label="Outline colour" title="Outline colour" value={i.line} onChange={(e) => set({ line: e.target.value }, "line")} />}</div>
        {i.line && <Slide label="Outline width" from="start" min={1} max={Math.round(short / 8)} value={Math.max(1, Math.round((i.lineWidth ?? 0.012) * short))} text={(v) => `${v} px`} onChange={(v) => set({ lineWidth: v / short }, "width")} />}
      </Part>
      <Edges {...{ i, set }} plain />
    </>
  );
}

/** Gives a text layer other words, measured at once and again when the browser has the font. */
export function write(h: H, id: string, words: Words) {
  h.set((q) => change(q, id, { words, ...measure(q, words) }), `words ${id}`);
  if (!document.fonts.check(`${words.weight} 40px "${words.font}"`)) {
    void ready(words).then(() => h.fix((q) => { const i = find(q, id); return i?.words && JSON.stringify(i.words) === JSON.stringify(words) ? change(q, id, measure(q, words)) : q; }));
  }
}
