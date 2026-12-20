import { useEffect, useRef, useState, type ReactNode } from "react";
import { Choice } from "../Choice.tsx";
import { Slide } from "../edit/parts.tsx";
import { filterNames, lookOf, sliders, type Recipe } from "../edit/recipe.ts";
import { Switch } from "../Switch.tsx";
import { Button } from "../ui.tsx";
import { change, detach, end, find, length, pace, rate, trackOf, type Blend, type Clip, type Project, type Words } from "./project.ts";
import { fonts, setWords, shapes, single, timecode, type History, type Medium } from "./state.ts";

interface Props { h: History; p: Project; picked: ReadonlySet<string>; media: ReadonlyMap<number, Medium>; writing: number; onShape: () => void; onDelete: () => void }

/** What can be changed about the chosen clip, or about the project when there is none. */
export function Details({ h, p, picked, media, writing, onShape, onDelete }: Props) {
  const c = picked.size === 1 ? find(p, [...picked][0]) : undefined;
  if (c) return <One key={c.id} {...{ h, p, c, writing }} m={c.file ? media.get(c.file) : undefined} />;
  if (picked.size) return <><h2>{picked.size} clips</h2><p className="hint">Drag one of them to move all of them along the timeline.</p></>;
  const shape = shapes.find((s) => s[2] === p.w && s[3] === p.h);
  return (
    <>
      <h2>Project</h2>
      <Choice label="Format" value={shape?.[0] ?? ""} items={[...shapes.map((s): [string, string] => [s[0], s[1]]), ...(shape ? [] : [["", `${p.w} × ${p.h}`] as [string, string]])]}
        onChange={(v) => { const s = shapes.find((x) => x[0] === v); if (s) { onShape(); h.set((q) => ({ ...q, w: s[2], h: s[3] })); } }} />
      <Choice label="Frames per second" value={`${p.fps}`} items={[...new Set([24, 25, 30, 50, 60, p.fps])].sort((a, b) => a - b).map((n) => [`${n}`, `${n}`])} onChange={(v) => h.set((q) => rate(q, Number(v)))} />
      <p className="hint">Length {timecode(length(p), p.fps)}. Choose a clip to change how it looks and sounds.</p>
      <dl className="keys">
        {[["Space", "Play or pause"], ["S", "Split"], ["Del", "Delete"], ["Shift Del", "Delete and close the gap"], ["← →", "One frame"], ["Ctrl D", "Duplicate"], ["Alt drag", "Copy a clip"], ["Ctrl wheel", "Zoom"]].map(([k, t]) => <div key={k}><dt>{k}</dt><dd>{t}</dd></div>)}
      </dl>
      <Button look="small" className="last" onClick={onDelete}>Delete project</Button>
    </>
  );
}

export const percent = (v: number) => `${v}%`, time = (v: number) => (v ? `${v.toFixed(1)} s` : "None");
export const Part = ({ title, children }: { title?: string; children: ReactNode }) => <section>{title && <h3>{title}</h3>}{children}</section>;

function One({ h, p, c, m, writing }: { h: History; p: Project; c: Clip; m?: Medium; writing: number }) {
  const tabs: [string, string][] = c.kind === "text" ? [["words", "Text"], ["place", "Place"]] : c.kind === "sound" ? [] : [["place", "Picture"], ["colour", "Colour"], ...(c.kind === "video" ? [["sound", "Sound"] as [string, string]] : [])];
  const [tab, setTab] = useState(tabs[0]?.[0] ?? "sound");
  const set = (to: Partial<Clip>, name = "") => h.set((q) => change(q, c.id, to), name && `${name} ${c.id}`);
  const s = (f = 0) => Math.round((10 * f) / p.fps) / 10, longest = Math.min(5, Math.max(0.1, s(c.len)));
  const fades = <>
    <Slide label="Fade in" from="start" min={0} max={longest} step={0.1} value={s(c.fadeIn)} text={time} onChange={(v) => set({ fadeIn: Math.round(v * p.fps) || undefined }, "in")} />
    <Slide label="Fade out" from="start" min={0} max={longest} step={0.1} value={s(c.fadeOut)} text={time} onChange={(v) => set({ fadeOut: Math.round(v * p.fps) || undefined }, "out")} />
  </>;
  const speed = (c.kind === "video" || c.kind === "sound") && (
    <Part title="Speed"><div className="shapes">{[0.25, 0.5, 1, 1.5, 2, 4].map((v) => <Button key={v} look="small" aria-pressed={(c.speed ?? 1) === v} onClick={() => h.set((q) => pace(q, c.id, v))}>{v}×</Button>)}</div></Part>
  );
  return (
    <>
      <h2 title={c.name}>{c.kind === "text" ? "Text" : c.name}</h2>
      {m?.making && <p className="hint">A lighter copy is being made, so that this plays smoothly. The finished video uses the original.</p>}
      {m?.missing && <p className="hint error">This file is no longer in the library.</p>}
      {tabs.length > 0 && <Switch label="Change" value={tab} items={tabs} onChange={setTab} />}
      {tab === "words" && <Writing words={c.words!} writing={writing} onWords={(w) => setWords(h, c.id, w)} />}
      {tab === "place" && <><Place {...{ p, c, set }} /><Part title="Fade">{fades}</Part>{speed}<Takeover {...{ p, c, set }} /></>}
      {tab === "colour" && <Colour look={c.look} onLook={(look, name) => set({ look }, name)} />}
      {tab === "sound" && (c.kind === "video" && m && m.seconds === 0 ? null : <>
        <Part><Slide label="Volume" from="start" min={0} max={200} value={Math.round(100 * (c.volume ?? 1))} text={percent} onChange={(v) => set({ volume: v === 100 ? undefined : v / 100 }, "volume")} />
          {c.kind === "sound" && fades}</Part>
        {c.kind === "video" && <Button look="soft small" onClick={() => h.set((q) => detach(q, c.id))}>Move sound to its own track</Button>}
        {c.kind === "sound" && <>{speed}<Takeover {...{ p, c, set }} /></>}
      </>)}
    </>
  );
}

type Set = (to: Partial<Clip>, name?: string) => void;
function Place({ p, c, set }: { p: Project; c: Clip; set: Set }) {
  const fill = c.kind !== "text" && c.w && c.h ? Math.max(p.w / c.w, p.h / c.h) / Math.min(p.w / c.w, p.h / c.h) : 1, round = (v: number) => Math.round(v * 1000) / 1000;
  const still = { x: undefined, y: undefined, turn: undefined };
  return (
    <Part>
      <Slide label="Size" from="start" min={5} max={400} value={Math.round(100 * (c.scale ?? 1))} text={percent} onChange={(v) => set({ scale: v === 100 ? undefined : v / 100 }, "size")} />
      <Slide label="Rotation" min={-180} max={180} value={Math.round(c.turn ?? 0)} text={(v) => `${v}°`} onChange={(v) => set({ turn: v || undefined }, "turn")} />
      <Slide label="Opacity" from="start" min={0} max={100} value={Math.round(100 * (c.opacity ?? 1))} text={percent} onChange={(v) => set({ opacity: v === 100 ? undefined : v / 100 }, "opacity")} />
      <div className="shapes">
        {c.kind !== "text" && <Button look="small" title="Show all of it" onClick={() => set({ ...still, scale: undefined })}>Fit</Button>}
        {fill > 1.005 && <Button look="small" title="Leave no empty edges" onClick={() => set({ ...still, scale: round(fill + 0.0005) })}>Fill</Button>}
        <Button look="small" onClick={() => set({ x: undefined, y: undefined })}>Centre</Button>
      </div>
    </Part>
  );
}

/** Filters, light and colour, as in quick edits. */
export function Colour({ look, onLook }: { look?: Recipe; onLook: (r: Recipe | undefined, name: string) => void }) {
  const r = look ?? {};
  const to = (next: typeof r, name: string) => { const l = lookOf(next); onLook(Object.keys(l).length ? l : undefined, name); };
  return (
    <>
      <Part title="Filter">
        <div className="shapes">{filterNames.map(([k, name]) => <Button key={k} look="small" aria-pressed={(r.filter ?? "") === k} onClick={() => to({ ...r, filter: k, strength: k ? r.strength ?? 70 : 0 }, "")}>{name}</Button>)}</div>
        {r.filter && <Slide label="Strength" from="start" min={1} max={100} value={r.strength ?? 70} text={percent} onChange={(v) => to({ ...r, strength: v }, "strength")} />}
      </Part>
      <Part title="Light and colour">{sliders.map(([k, name]) => <Slide key={k} label={name} value={r[k] ?? 0} onChange={(v) => to({ ...r, [k]: v }, k)} />)}</Part>
    </>
  );
}

/** How a clip takes over from the one that touches it. */
function Takeover({ p, c, set }: { p: Project; c: Clip; set: Set }) {
  const l = p.tracks[trackOf(p, c.id)]?.clips ?? [], before = l[l.indexOf(c) - 1], joins = !!before && end(before) === c.at;
  if (!joins) return <Part title="Transition"><p className="hint">Put a clip right before this one to have them blend.</p></Part>;
  const most = Math.min(3, Math.min(c.len, before.len) / p.fps);
  const items: [string, string][] = c.kind === "sound" ? [["", "None"], ["fade", "Cross over"]] : [["", "None"], ["fade", "Cross-fade"], ["black", "Through black"], ["slide", "Slide over"], ["push", "Push"]];
  return (
    <Part title="Transition">
      <Choice label="From the clip before" value={c.blend?.kind ?? ""} items={items} onChange={(v) => set({ blend: v ? { kind: v as Blend, len: c.blend?.len ?? Math.round(p.fps / 2) } : undefined })} />
      {c.blend && most > 0.1 && <Slide label="Length" from="start" min={0.1} max={Math.round(most * 10) / 10} step={0.1} value={Math.round((10 * c.blend.len) / p.fps) / 10} text={time} onChange={(v) => set({ blend: { ...c.blend!, len: Math.max(1, Math.round(v * p.fps)) } }, "blend")} />}
    </Part>
  );
}

/** The words and how they look. Writing goes up by one to have the words chosen for typing. */
export function Writing({ words: w, writing, onWords }: { words: Words; writing: number; onWords: (w: Words) => void }) {
  const to = (n: Partial<Words>) => onWords({ ...w, ...n }), box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => { if (writing) { box.current?.focus(); box.current?.select(); } }, [writing]);
  const paint = (label: string, value: string, f: (v: string) => void) => <input type="color" aria-label={label} title={label} value={value} onChange={(e) => f(e.target.value)} />;
  const extra = (label: string, key: "box" | "outline", first: string) => (
    <div className="extra"><label><input type="checkbox" checked={!!w[key]} onChange={(e) => to({ [key]: e.target.checked ? first : undefined })} />{label}</label>{w[key] && paint(`${label} colour`, w[key], (v) => to({ [key]: v }))}</div>
  );
  return (
    <>
      <textarea ref={box} className="input" aria-label="Text" rows={3} value={w.text} onChange={(e) => to({ text: e.target.value })} onKeyDown={(e) => { if (e.key === "Escape") e.currentTarget.blur(); }} />
      <Choice label="Font" value={w.font} items={fonts} onChange={(font) => to({ font, weight: single.has(font) ? 400 : Math.max(500, w.weight) })} />
      <Part>
        <Slide label="Size" from="start" min={2} max={50} step={0.5} value={Math.round(200 * w.size) / 2} text={(v) => `${v}`} onChange={(v) => to({ size: v / 100 })} />
        {!single.has(w.font) && <Slide label="Weight" from="start" min={400} max={w.font.startsWith("Caveat") ? 700 : 900} step={50} value={w.weight} onChange={(weight) => to({ weight })} />}
      </Part>
      {w.text.includes("\n") && <Switch label="Align" value={w.align} items={[["left", "Left"], ["center", "Centre"], ["right", "Right"]]} onChange={(v) => to({ align: v as Words["align"] })} />}
      <Part>
        <div className="extra"><span>Colour</span>{paint("Text colour", w.colour, (colour) => to({ colour }))}</div>
        {extra("Box", "box", "#000000")}
        {extra("Outline", "outline", "#000000")}
        <div className="extra"><label><input type="checkbox" checked={!!w.shadow} onChange={(e) => to({ shadow: e.target.checked || undefined })} />Shadow</label></div>
      </Part>
    </>
  );
}
