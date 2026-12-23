import "@fontsource/anton/400.css";
import "@fontsource/bebas-neue/400.css";
import "@fontsource/permanent-marker/400.css";
import "@fontsource-variable/caveat";
import "@fontsource-variable/playfair-display";
import "../studio/studio.css";
import "./design.css";
import { Dialog } from "@ark-ui/react/dialog";
import { Editable } from "@ark-ui/react/editable";
import { Portal } from "@ark-ui/react/portal";
import { Tabs } from "@ark-ui/react/tabs";
import { ArrowArcLeftIcon, ArrowArcRightIcon, ArrowLeftIcon, ImagesIcon, PlusIcon, ShapesIcon, TextTIcon } from "../icons.tsx";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type PointerEvent as Press } from "react";
import { api, type Library } from "../api.ts";
import { useKeys } from "../edit/parts.tsx";
import { onReady } from "../jobs.ts";
import { id as newID, type Words } from "../studio/project.ts";
import { Files, Texts, type Found } from "../studio/Shelf.tsx";
import { gone, measure, useHistory, useSaving, type Medium } from "../studio/state.ts";
import { Button, fail, Note, say, setTheme, theme } from "../ui.tsx";
import { onArrival } from "../uploads.ts";
import { BRUSH, Canvas, type Board, type Brush } from "./Board.tsx";
import { cutOut } from "./cutout.ts";
import { add, change, empty, find, remove, shapeOf, shapes, sizeOf, step, type Design, type Item } from "./design.ts";
import { Details, Layers, write } from "./Panel.tsx";
import Save from "./Save.tsx";

const small = matchMedia("(max-width: 900px)");
const watchSmall = (f: () => void) => { small.addEventListener("change", f); return () => small.removeEventListener("change", f); };
const none: ReadonlySet<string> = new Set();

interface Open { id: string; name: string; rev: number; d: Design; kept: boolean; mine: boolean }

const photoOf = (m: Medium, id = newID()): Item => ({ id, kind: "photo", name: m.name, file: m.id, w: m.w || 1000, h: m.h || 1000 });

async function begin(place: string): Promise<Open> {
  const [id, query] = place.split("?");
  if (id !== "new") {
    const { name, rev, kind, mine, body } = await api.project<Design>(id).catch((e: Error) => { throw e.message === "not found" ? new Error("It may have been deleted.") : e; });
    if (kind !== "design") { location.replace(`#/studio/${id}`); throw new Error("This is a video."); }
    return { id, name, rev, d: body, kept: true, mine };
  }
  const ids = (new URLSearchParams(query).get("media") ?? "").split(",").map(Number).filter(Boolean);
  const l = ids.length ? (await api.studioMedia(ids)).filter((m) => !m.missing && m.kind === 1) : [];
  let d = empty(...(l[0] ? sizeOf(photoOf(l[0])) : []));
  // The first photo is the background, at its own size, and the others go along the bottom.
  l.forEach((m, n) => {
    const p = photoOf(m), rest = l.length - 1;
    if (!n) { d = add(d, { ...p, scale: Math.max(d.w / p.w, d.h / p.h) / Math.min(d.w / p.w, d.h / p.h) }); return; }
    const scale = Math.min(0.4, 0.9 / rest);
    d = add(d, { ...p, scale, x: (n - 0.5) / rest, y: 0.72, mask: { shape: "round", corner: 0.06 } });
  });
  return { id: newID(), name: l.length === 1 ? l[0].name.replace(/\.[^.]+$/, "") : "Untitled design", rev: 0, d, kept: !l.length, mine: true };
}

export default function DesignPage({ place }: { place: string }) {
  const [open, setOpen] = useState<Open | null>(null), [error, setError] = useState("");
  const tiny = useSyncExternalStore(watchSmall, () => small.matches), now = useRef("");
  useLayoutEffect(() => { document.documentElement.dataset.theme = "dark"; return () => setTheme(theme()); }, []);
  useEffect(() => {
    if ((tiny && !now.current) || now.current === place.split("?")[0]) return; // a new design has only been given its address
    let on = true;
    setError("");
    setOpen(null);
    begin(place).then((o) => { if (on) { now.current = o.id; setOpen(o); } }, (e) => { if (on) setError((e as Error).message); });
    return () => { on = false; };
  }, [place, tiny]);
  if (tiny && !open) return <div className="studio empty"><Note title="Designing needs a larger screen">Open it on a computer or a tablet held sideways. <a href="#/">Back to the library</a></Note></div>;
  if (error) return <div className="studio empty"><Note title="This design did not open">{error} <a href="#/">Back to the library</a></Note></div>;
  return open ? <Editor key={open.id} {...open} onCopy={(id) => { now.current = id; }} /> : null;
}

/** What is known about the photos in use. */
function useFiles(d: Design) {
  const [media, setMedia] = useState<ReadonlyMap<number, Medium>>(new Map());
  const learn = useCallback(async (ids: number[]) => {
    const l = ids.length ? await api.studioMedia(ids) : [];
    setMedia((m) => { const n = new Map(m); for (const x of l) n.set(x.id, x); return n; });
    return l;
  }, []);
  const need = [...new Set(d.items.flatMap((i) => i.file ?? []))].filter((i) => !media.has(i)).join();
  useEffect(() => { if (need) void learn(need.split(",").map(Number)).catch(fail); }, [need, learn]);
  return { media, learn };
}

const savedText = { saved: "Saved", saving: "Saving", failed: "Not saved yet, trying again" };
type Carry = { kind: "photo"; f: Found } | { kind: "text"; w: [string, Words] } | { kind: "shape"; s: [string, Partial<Item>] };

function Editor({ id: begun, onCopy, name: first, rev, d: start, kept, mine }: Open & { onCopy: (id: string) => void }) {
  const h = useHistory(start), [draft, setDraft] = useState<Design | null>(null), d = draft ?? h.p;
  const [own, setOwn] = useState(mine); // a copy belongs to whoever has it open
  const [id, setID] = useState(begun), [name, setName] = useState(first), saved = useSaving(begun, h.p, name, rev, kept, (id, name) => { onCopy(id); setID(id); setName(name); setOwn(true); }, "design");
  const { media, learn } = useFiles(h.p);
  const [brush, setBrush] = useState<Brush>({ of: "", on: "erase", size: 48, soft: 0.25 });
  const [picked, pick] = useState(none), setPicked = (s: ReadonlySet<string>) => { pick(s); setBrush((b) => (b.of ? { ...b, of: "" } : b)); }; // another layer, no eraser
  const [writing, setWriting] = useState(0), [saving, setSaving] = useState(false), [deleting, setDeleting] = useState(false);
  const [ghost, setGhost] = useState<{ x: number; y: number; c: Carry } | null>(null);
  const board = useRef<Board>(null), clip = useRef<Item[]>([]);

  useEffect(() => { document.title = `${name} - Storedit`; return () => { document.title = "Storedit"; }; }, [name]);
  const alive = [...picked].filter((k) => find(d, k)), chosen = alive.length === picked.size ? picked : new Set(alive);
  const one = chosen.size === 1 ? find(d, alive[0]) : undefined, erasing = one?.kind === "photo" && !one.hidden && brush.of === one.id;

  /** Puts something new on top, where it was dropped or in the middle. */
  const insert = async (c: Carry, at?: [number, number]) => {
    try {
      const where = at ? { x: at[0], y: at[1] } : {}, key = newID();
      if (c.kind === "photo") {
        const [m] = await learn([c.f.file]);
        if (!m || m.missing || m.kind !== 1) throw new Error("This photo cannot be opened.");
        h.set((q) => add(q, { ...photoOf(m, key), ...where, ...(q.items.length ? { scale: 0.6 } : { scale: Math.ceil((Math.max(q.w / m.w, q.h / m.h) / Math.min(q.w / m.w, q.h / m.h)) * 1000) / 1000 }) }));
      } else if (c.kind === "text") {
        const words = c.w[1];
        h.set((q) => add(q, { id: key, kind: "text", name: c.w[0], words, ...measure(q, words), ...where }));
        write(h, key, words);
      } else h.set((q) => add(q, { ...shapeOf(q, c.s[0], c.s[1], key), ...where }));
      setPicked(new Set([key]));
    } catch (e) { fail(e); }
  };
  const carry = (e: Press, c: Carry) => {
    if (e.button || e.pointerType === "touch") return; // a finger scrolls the list; + adds
    const x = e.clientX, y = e.clientY;
    let on = false;
    const go = (m: PointerEvent) => {
      if (!on && Math.hypot(m.clientX - x, m.clientY - y) < 5) return;
      on = true;
      setGhost({ x: m.clientX, y: m.clientY, c });
    };
    const stop = (m: PointerEvent) => {
      removeEventListener("pointermove", go);
      removeEventListener("pointerup", stop);
      removeEventListener("pointercancel", stop);
      setGhost(null);
      const at = board.current?.at(m.clientX, m.clientY);
      if (on && at && m.type === "pointerup") void insert(c, at);
    };
    addEventListener("pointermove", go);
    addEventListener("pointerup", stop as (e: Event) => void);
    addEventListener("pointercancel", stop as (e: Event) => void);
  };

  const [cutting, setCutting] = useState({ id: "", text: "" }), cutter = useRef<AbortController>(null);
  useEffect(() => () => cutter.current?.abort(), []);
  const cut = async (i: Item) => {
    const m = media.get(i.file!), stop = cutter.current = new AbortController();
    if (!m || m.missing) return;
    setCutting({ id: i.id, text: "Getting ready" });
    try {
      const cutout = await cutOut(m, (text) => setCutting({ id: i.id, text }), stop.signal);
      h.set((q) => (find(q, i.id)?.file === i.file ? change(q, i.id, { cutout }) : q));
    } catch (e) { if (!stop.signal.aborted) fail(e); }
    if (cutter.current === stop) setCutting({ id: "", text: "" });
  };

  const drop = () => { h.set((q) => remove(q, chosen)); setPicked(none); };
  const paste = (l: Item[], by = 0.03) => {
    if (!l.length) return;
    const made = l.map((i): Item => ({ ...i, id: newID(), x: (i.x ?? 0.5) + by, y: (i.y ?? 0.5) + by }));
    h.set((q) => made.toReversed().reduce((r, i) => add(r, i), q));
    setPicked(new Set(made.map((i) => i.id)));
  };
  const items = () => h.p.items.filter((i) => chosen.has(i.id));
  const nudge = (dx: number, dy: number) => h.set((q) => items().reduce((r, i) => change(r, i.id, { x: (i.x ?? 0.5) + dx / q.w, y: (i.y ?? 0.5) + dy / q.h }), q), "nudge");

  useKeys((e) => {
    const t = e.target as HTMLElement;
    if (t.closest("input:not([type=range]):not([type=checkbox]), textarea, [role=listbox], [role=combobox], [role=menu]")) return;
    const k = e.key.toLowerCase(), ctrl = e.ctrlKey || e.metaKey, far = e.shiftKey ? 10 : 1;
    if (ctrl) {
      if (k === "z" && !e.shiftKey) h.undo?.();
      else if (k === "y" || k === "z") h.redo?.();
      else if (k === "d") paste(items());
      else if (k === "c" && chosen.size) clip.current = items();
      else if (k === "x" && chosen.size) { clip.current = items(); drop(); }
      else if (k === "v") paste(clip.current);
      else if (k === "a") setPicked(new Set(d.items.map((i) => i.id)));
      else if (k !== "s") return; // it saves by itself
    } else if (k === "delete" || k === "backspace") { if (chosen.size) drop(); }
    else if (k.startsWith("arrow") && chosen.size && !t.closest("[data-scope=slider], [role=tablist], [data-scope=segment-group]")) nudge(k === "arrowleft" ? -far : k === "arrowright" ? far : 0, k === "arrowup" ? -far : k === "arrowdown" ? far : 0);
    else if (erasing && (k === "]" || k === "[")) setBrush((b) => ({ ...b, size: Math.min(BRUSH[1], Math.max(BRUSH[0], Math.round(k === "]" ? b.size * 1.2 + 1 : b.size / 1.2 - 1))) }));
    else if (k === "e" && one?.kind === "photo" && !one.hidden) setBrush((b) => ({ ...b, of: erasing ? "" : one.id, on: "erase" }));
    else if (k === "escape" && erasing) setBrush((b) => ({ ...b, of: "" }));
    else if (k === "]" && chosen.size) h.set((q) => step(q, chosen, -1));
    else if (k === "[" && chosen.size) h.set((q) => step(q, chosen, 1));
    else if (k === "enter" && chosen.size === 1 && find(d, [...chosen][0])?.kind === "text") setWriting((n) => n + 1);
    else if (k === "escape") setPicked(none);
    else return;
    e.preventDefault();
  });

  return (
    <div className="studio design" data-ghost={ghost ? "" : undefined}>
      <header>
        <div>
          <Button asChild look="icon small"><a href="#/" aria-label="Back to the library" title="Back to the library"><ArrowLeftIcon /></a></Button>
          <Editable.Root value={name} onValueChange={(x) => setName(x.value)} activationMode="click" selectOnFocus maxLength={120} placeholder="Untitled design" onValueCommit={(x) => { if (!x.value.trim()) setName("Untitled design"); }}>
            <Editable.Area><Editable.Input aria-label="Design name" /><Editable.Preview title="Click to rename" /></Editable.Area>
          </Editable.Root>
          <span className="saved" data-bad={saved === "failed" ? "" : undefined} role="status">{savedText[saved]}</span>
        </div>
        <div>
          <Button look="icon small" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!h.undo} onClick={h.undo}><ArrowArcLeftIcon /></Button>
          <Button look="icon small" aria-label="Redo" title="Redo (Ctrl+Y)" disabled={!h.redo} onClick={h.redo}><ArrowArcRightIcon /></Button>
        </div>
        <div><Button look="solid small" onClick={() => setSaving(true)}>Save picture</Button></div>
      </header>
      <aside aria-label="Add"><Shelf onCarry={carry} onAdd={(c) => void insert(c)} /></aside>
      <Canvas ref={board} {...{ h, d, media }} brush={erasing ? brush : undefined} picked={chosen} onPick={setPicked} onDraft={setDraft} onWrite={() => setWriting((n) => n + 1)} />
      <aside className="details" aria-label="Change">
        <section className="stack"><h3>Layers</h3><Layers {...{ h, d, media }} picked={chosen} onPick={setPicked} /></section>
        <Details {...{ h, d, writing, brush }} onBrush={(b) => setBrush((was) => ({ ...was, ...b }))} cutting={{ ...cutting, start: (i) => void cut(i), stop: () => cutter.current?.abort() }} picked={chosen} onStep={(by) => h.set((q) => step(q, chosen, by))} onTwin={() => paste(items())} onDrop={drop} onDelete={own ? () => setDeleting(true) : undefined} />
      </aside>
      {ghost && <div className="ghost" style={{ left: ghost.x, top: ghost.y }}>{ghost.c.kind === "photo" ? <img src={ghost.c.f.image} alt="" /> : <span>{ghost.c.kind === "text" ? ghost.c.w[0] : ghost.c.s[0]}</span>}</div>}
      <Save d={h.p} name={name} media={media} open={saving} onClose={() => setSaving(false)} />
      <Dialog.Root open={deleting} onOpenChange={(x) => setDeleting(x.open)} role="alertdialog" lazyMount unmountOnExit>
        <Portal>
          <Dialog.Backdrop />
          <Dialog.Positioner>
            <Dialog.Content className="float pop">
              <Dialog.Title>Delete this design?</Dialog.Title>
              <Dialog.Description>{name} cannot be brought back. Your photos and saved pictures stay in the library.</Dialog.Description>
              <div className="foot">
                <Button look="soft" onClick={() => setDeleting(false)}>Cancel</Button>
                <Button look="danger" onClick={() => { gone.add(id); api.removeProject(id).then(() => { location.hash = "#/"; say(`${name} was deleted`); }, (e) => { gone.delete(id); fail(e); }); }}>Delete</Button>
              </div>
            </Dialog.Content>
          </Dialog.Positioner>
        </Portal>
      </Dialog.Root>
    </div>
  );
}

/** Photos, text and shapes to add. */
function Shelf({ onCarry, onAdd }: { onCarry: (e: Press, c: Carry) => void; onAdd: (c: Carry) => void }) {
  const [lib, setLib] = useState<Library | null>(null);
  const load = useCallback(() => { api.library().then(setLib, fail); }, []);
  useEffect(() => { load(); onArrival(load); onReady(load); }, [load]);
  return (
    <Tabs.Root className="shelf" defaultValue="files" lazyMount>
      <Tabs.List aria-label="Add to the design">
        <Tabs.Trigger value="files"><ImagesIcon />Photos</Tabs.Trigger>
        <Tabs.Trigger value="words"><TextTIcon />Text</Tabs.Trigger>
        <Tabs.Trigger value="shapes"><ShapesIcon />Shapes</Tabs.Trigger>
      </Tabs.List>
      <Tabs.Content value="files"><Files lib={lib} photos onCarry={(e, f) => onCarry(e, { kind: "photo", f })} onAdd={(f) => onAdd({ kind: "photo", f })} /></Tabs.Content>
      <Tabs.Content value="words"><Texts where="design" onCarry={(e, w) => onCarry(e, { kind: "text", w })} onAdd={(w) => onAdd({ kind: "text", w })} /></Tabs.Content>
      <Tabs.Content value="shapes">
        <div className="texts">
          {shapes.map((s) => (
            <div key={s[0]} className="text shape" onPointerDown={(e) => onCarry(e, { kind: "shape", s })} onDoubleClick={() => onAdd({ kind: "shape", s })}>
              <i style={{ aspectRatio: `${s[1].w} / ${s[1].h}`, background: s[1].fill === "" ? "transparent" : "#d97757", border: s[1].line ? "2px solid #fff" : 0, borderRadius: s[1].mask?.shape === "ellipse" ? "50%" : s[1].mask?.shape === "round" ? 8 : 0 }} />
              <small>{s[0]}</small>
              <Button look="small icon" aria-label={`Add ${s[0]}`} title="Add to the design" onPointerDown={(e) => e.stopPropagation()} onClick={() => onAdd({ kind: "shape", s })}><PlusIcon /></Button>
            </div>
          ))}
        </div>
      </Tabs.Content>
    </Tabs.Root>
  );
}
