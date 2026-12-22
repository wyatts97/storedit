import "@fontsource/anton/400.css";
import "@fontsource/bebas-neue/400.css";
import "@fontsource/permanent-marker/400.css";
import "@fontsource-variable/caveat";
import "@fontsource-variable/playfair-display";
import "./studio.css";
import { Dialog } from "@ark-ui/react/dialog";
import { Editable } from "@ark-ui/react/editable";
import { Menu } from "@ark-ui/react/menu";
import { Portal } from "@ark-ui/react/portal";
import { Slider } from "@ark-ui/react/slider";
import { ArrowArcLeftIcon, ArrowArcRightIcon, ArrowLeftIcon, ArrowsInLineHorizontalIcon, ArrowsOutIcon, CopySimpleIcon, MagnetIcon, MagnifyingGlassMinusIcon, MagnifyingGlassPlusIcon, PauseIcon, PlayIcon, ScissorsIcon, SpeakerHighIcon, TrashIcon } from "../icons.tsx";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type PointerEvent as Press, type ReactNode } from "react";
import { api } from "../api.ts";
import { useKeys } from "../edit/parts.tsx";
import { follow, useJobs } from "../jobs.ts";
import { Button, fail, Note, say, setTheme, theme } from "../ui.tsx";
import { Details } from "./Details.tsx";
import Make from "./Make.tsx";
import type { Player } from "./player.ts";
import { detach, empty, end, find, id as newID, length, put, remove, split, trackOf, type Clip, type Project } from "./project.ts";
import { Screen } from "./Screen.tsx";
import Shelf, { type Carried } from "./Shelf.tsx";
import { append, Beat, clipOf, fitWords, gone, measure, shapes, timecode, useBeat, useHistory, useMedia, useSaving, type Medium } from "./state.ts";
import { FARTHEST, NEAREST, Timeline, type Handle, type Landing } from "./Timeline.tsx";

const small = matchMedia("(max-width: 900px)");
const watchSmall = (f: () => void) => { small.addEventListener("change", f); return () => small.removeEventListener("change", f); };
const none: ReadonlySet<string> = new Set();

interface Open { id: string; name: string; rev: number; p: Project; kept: boolean; mine: boolean }

/** The frame that suits a file. */
const suits = (m: Medium): [number, number] => { const r = m.w / (m.h || 1), s = shapes[!m.w || r > 1.15 ? 0 : r < 0.9 ? 1 : 2]; return [s[2], s[3]]; };

async function begin(place: string): Promise<Open> {
  const [id, query] = place.split("?");
  if (id !== "new") {
    const { name, rev, kind, mine, body } = await api.project(id).catch((e: Error) => { throw e.message === "not found" ? new Error("It may have been deleted.") : e; });
    if (kind === "design") { location.replace(`#/design/${id}`); throw new Error("This is a design."); }
    return { id, name, rev, p: body, kept: true, mine };
  }
  const ids = (new URLSearchParams(query).get("media") ?? "").split(",").map(Number).filter(Boolean);
  const l = ids.length ? (await api.studioMedia(ids)).filter((m) => !m.missing) : [];
  let p = empty(...(l[0] ? suits(l[0]) : []));
  for (const m of l) p = append(p, clipOf(m, p.fps), length(p));
  return { id: newID(), name: l.length === 1 ? l[0].name.replace(/\.[^.]+$/, "") : "Untitled", rev: 0, p, kept: !l.length, mine: true };
}

export default function Studio({ place }: { place: string }) {
  const [open, setOpen] = useState<Open | null>(null), [error, setError] = useState("");
  const tiny = useSyncExternalStore(watchSmall, () => small.matches), now = useRef("");
  // Pictures look best in the dark, as in an opened file.
  useLayoutEffect(() => { document.documentElement.dataset.theme = "dark"; return () => setTheme(theme()); }, []);
  useEffect(() => {
    if ((tiny && !now.current) || now.current === place.split("?")[0]) return; // a new project has only been given its address
    let on = true;
    setError("");
    setOpen(null);
    begin(place).then((o) => { if (on) { now.current = o.id; setOpen(o); } }, (e) => { if (on) setError((e as Error).message); });
    return () => { on = false; };
  }, [place, tiny]);
  if (tiny && !open) return <div className="studio empty"><Note title="The studio needs a larger screen">Open it on a computer or a tablet held sideways. <a href="#/">Back to the library</a></Note></div>;
  if (error) return <div className="studio empty"><Note title="This project did not open">{error} <a href="#/">Back to the library</a></Note></div>;
  return open ? <Editor key={open.id} {...open} onCopy={(id) => { now.current = id; }} /> : null;
}

const savedText = { saved: "Saved", saving: "Saving", failed: "Not saved yet, trying again" };

function Editor({ id: begun, onCopy, name: first, rev, p: start, kept, mine }: Open & { onCopy: (id: string) => void }) {
  const h = useHistory(start), [draft, setDraft] = useState<Project | null>(null), p = draft ?? h.p;
  const [own, setOwn] = useState(mine); // a copy belongs to whoever has it open
  const [id, setID] = useState(begun), [name, setName] = useState(first), saved = useSaving(begun, h.p, name, rev, kept, (id, name) => { onCopy(id); setID(id); setName(name); setOwn(true); });
  const { media, learn } = useMedia(h.p);
  const [picked, setPicked] = useState(none), [playing, setPlaying] = useState(false), [magnet, setMagnet] = useState(true), [z, setZ] = useState(4);
  const [making, setMaking] = useState(false), [deleting, setDeleting] = useState(false), [writing, setWriting] = useState(0);
  const [menu, setMenu] = useState<{ x: number; y: number; n: number; open: boolean } | null>(null);
  const [ghost, setGhost] = useState<{ x: number; y: number; c: Carried } | null>(null);
  const player = useRef<Player | null>(null), line = useRef<Handle>(null), [beat] = useState(() => new Beat()), chose = useRef(!!length(start)), board = useRef<Clip[]>([]);
  const total = length(p), jobs = useJobs(), work = jobs.jobs.find((j) => j.kind === "studio" && !j.error), light = [...media.values()].filter((m) => m.making).length;

  useEffect(() => { follow(); line.current!.fit(); }, []);
  useEffect(() => { document.title = `${name} - Storedit`; return () => { document.title = "Storedit"; }; }, [name]);
  // What undoing has taken away cannot stay chosen.
  const alive = [...picked].filter((k) => find(p, k)), chosen = alive.length === picked.size ? picked : new Set(alive);

  const seek = useCallback((f: number) => player.current?.seek(f), []);
  const jump = (f: number) => { seek(f); line.current!.reveal(); };
  const toggle = () => { const it = player.current; if (it) { if (it.playing) it.pause(); else it.play(); } };

  const insert = async (c: Carried, land: Landing | null) => {
    try {
      const m = c.file ? (await learn([c.file]))[0] : undefined;
      if (c.file && (!m || m.missing || (m.kind !== 1 && !m.seconds))) throw new Error("This file cannot be opened.");
      h.set((q) => {
        if (!length(q) && !chose.current && m?.w) { const [w, hi] = suits(m); q = { ...q, w, h: hi }; } // the first file decides the format
        const clip = { ...(m ? clipOf(m, q.fps) : { ...c.clip, ...measure(q, c.words!) }), id: c.clip.id };
        return land ? put(q, clip, land.track, land.at, land.fresh) : append(q, clip, Math.round(beat.at));
      });
      if (c.words) fitWords(h, c.clip.id, c.words);
      setPicked(new Set([c.clip.id]));
    } catch (e) { fail(e); }
  };
  const carry = (e: Press, c: Carried) => {
    if (e.button || e.pointerType === "touch") return; // a finger scrolls the list; + adds
    const x = e.clientX, y = e.clientY;
    let on = false;
    const go = (m: PointerEvent) => {
      if (!on && Math.hypot(m.clientX - x, m.clientY - y) < 5) return;
      on = true;
      setGhost({ x: m.clientX, y: m.clientY, c });
      line.current?.over(m.clientX, m.clientY, c.clip);
    };
    const stop = (m: Event) => {
      removeEventListener("pointermove", go);
      removeEventListener("pointerup", stop);
      removeEventListener("pointercancel", stop);
      setGhost(null);
      const land = line.current?.drop();
      if (on && land && m.type === "pointerup") void insert(c, land);
    };
    addEventListener("pointermove", go);
    addEventListener("pointerup", stop);
    addEventListener("pointercancel", stop);
  };

  const cut = () => {
    const f = Math.round(beat.at), under = new Set(p.tracks.flatMap((t) => t.clips.filter((c) => c.at < f && end(c) > f).map((c) => c.id))), ids = new Set([...chosen].filter((k) => under.has(k)));
    h.set((q) => split(q, ids.size ? ids : under, f)); // without a choice, everything at the playhead
  };
  const drop = (close = false) => { h.set((q) => remove(q, chosen, close)); setPicked(none); };
  /** Puts copies in place, all moved by the same time, with the first one at a frame. */
  const paste = (l: Clip[], at: number) => {
    if (!l.length) return;
    const by = at - Math.min(...l.map((c) => c.at)), made = l.map((c): Clip => ({ ...c, id: newID(), at: c.at + by, blend: undefined }));
    h.set((q) => made.reduce((r, c, i) => { const t = trackOf(r, l[i].id); return put(r, c, t < 0 ? (c.kind === "sound" ? r.tracks.length : 0) : t); }, q));
    setPicked(new Set(made.map((c) => c.id)));
  };
  const clips = () => [...chosen].map((k) => find(h.p, k)!), twin = () => { const l = clips(); paste(l, Math.max(0, ...l.map(end))); };

  useKeys((e) => {
    const t = e.target as HTMLElement;
    if (t.closest("input:not([type=range]), textarea, [role=listbox], [role=combobox], [role=menu]")) return;
    const k = e.key.toLowerCase(), ctrl = e.ctrlKey || e.metaKey;
    if (ctrl) {
      if (k === "z" && !e.shiftKey) h.undo?.();
      else if (k === "y" || k === "z") h.redo?.();
      else if (k === "d") twin();
      else if (k === "c" && chosen.size) board.current = clips();
      else if (k === "x" && chosen.size) { board.current = clips(); drop(); }
      else if (k === "v" && board.current.length) paste(board.current, Math.round(beat.at));
      else if (k === "a") setPicked(new Set(p.tracks.flatMap((x) => x.clips.map((c) => c.id))));
      else if (k !== "s") return; // it saves by itself
    } else if (k === " " || k === "k") { if (!e.repeat) toggle(); }
    else if (k === "s") cut();
    else if (k === "delete" || k === "backspace") { if (chosen.size) drop(e.shiftKey); }
    else if ((k === "arrowleft" || k === "arrowright") && !t.closest("[data-scope=slider], [role=tablist], [data-scope=segment-group]")) jump(Math.round(beat.at) + (k === "arrowleft" ? -1 : 1) * (e.shiftKey ? p.fps : 1));
    else if (k === "home") jump(0);
    else if (k === "end") jump(total);
    else if (k === "+" || k === "=") line.current!.zoom(1.4);
    else if (k === "-") line.current!.zoom(1 / 1.4);
    else if (k === "n") setMagnet((m) => !m);
    else if (k === "escape") setPicked(none);
    else return;
    e.preventDefault();
  });

  const one = chosen.size === 1 ? find(p, [...chosen][0]) : undefined;
  const acts: [key: string, icon: ReactNode, text: string, hint: string, act: () => void][] = [
    ["cut", <ScissorsIcon />, "Split here", "S", cut], ["twin", <CopySimpleIcon />, "Duplicate", "Ctrl D", twin],
    ["detach", <SpeakerHighIcon />, "Move sound to its own track", "", () => h.set((q) => detach(q, one!.id))],
    ["drop", <TrashIcon />, "Delete", "Del", () => drop()], ["close", <ArrowsInLineHorizontalIcon />, "Delete and close the gap", "Shift Del", () => drop(true)],
  ];

  return (
    <div className="studio" data-ghost={ghost ? "" : undefined}>
      <header>
        <div>
          <Button asChild look="icon small"><a href="#/" aria-label="Back to the library" title="Back to the library"><ArrowLeftIcon /></a></Button>
          <Editable.Root value={name} onValueChange={(d) => setName(d.value)} activationMode="click" selectOnFocus maxLength={120} placeholder="Untitled" onValueCommit={(d) => { if (!d.value.trim()) setName("Untitled"); }}>
            <Editable.Area><Editable.Input aria-label="Project name" /><Editable.Preview title="Click to rename" /></Editable.Area>
          </Editable.Root>
          <span className="saved" data-bad={saved === "failed" ? "" : undefined} role="status">{savedText[saved]}</span>
        </div>
        <div>
          <Button look="icon small" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!h.undo} onClick={h.undo}><ArrowArcLeftIcon /></Button>
          <Button look="icon small" aria-label="Redo" title="Redo (Ctrl+Y)" disabled={!h.redo} onClick={h.redo}><ArrowArcRightIcon /></Button>
        </div>
        <div>
          {light > 0 && <span className="saved">Getting {light === 1 ? "a file" : `${light} files`} ready</span>}
          {work && <span className="saved">{work.progress < 0 ? "Waiting to export" : `Exporting, ${Math.round(100 * work.progress)}%`}</span>}
          <Button look="solid small" onClick={() => { player.current?.pause(); setMaking(true); }}>Export</Button>
        </div>
      </header>
      <aside aria-label="Add"><Shelf fps={p.fps} onCarry={carry} onAdd={(c) => void insert(c, null)} /></aside>
      <Screen {...{ player, h, p, beat, media, playing }} picked={chosen} onPick={setPicked} onDraft={setDraft} onPlay={setPlaying} onWrite={() => setWriting((n) => n + 1)} />
      <aside className="details" aria-label="Change"><Details {...{ h, p, media, writing }} picked={chosen} onShape={() => { chose.current = true; }} onDelete={own ? () => setDeleting(true) : undefined} /></aside>
      <div className="bar">
        <div>
          <Button look="small" title="Split at the playhead (S)" disabled={!total} onClick={cut}><ScissorsIcon />Split</Button>
          <Button look="icon small" aria-label="Duplicate" title="Duplicate (Ctrl+D)" disabled={!chosen.size} onClick={twin}><CopySimpleIcon /></Button>
          <Button look="icon small" aria-label="Delete" title="Delete (Del)" disabled={!chosen.size} onClick={() => drop()}><TrashIcon /></Button>
          <Button look="icon small" aria-label="Snap" aria-pressed={magnet} title="Snap to edges (N)" onClick={() => setMagnet(!magnet)}><MagnetIcon /></Button>
        </div>
        <div>
          <Time beat={beat} fps={p.fps} />
          <Button look="icon" aria-label={playing ? "Pause" : "Play"} title={playing ? "Pause (Space)" : "Play (Space)"} disabled={!total} onClick={toggle}>{playing ? <PauseIcon /> : <PlayIcon />}</Button>
          <span className="clock">{timecode(total, p.fps)}</span>
        </div>
        <div>
          <Button look="icon small" aria-label="Zoom out" title="Zoom out (-)" onClick={() => line.current!.zoom(1 / 1.4)}><MagnifyingGlassMinusIcon /></Button>
          <Slider.Root className="zoom" aria-label={["Zoom"]} min={0} max={100} value={[(100 * Math.log(z / FARTHEST)) / Math.log(NEAREST / FARTHEST)]} onValueChange={(d) => line.current!.zoom((FARTHEST * (NEAREST / FARTHEST) ** (d.value[0] / 100)) / z)}>
            <Slider.Control><Slider.Track><Slider.Range /></Slider.Track><Slider.Thumb index={0}><Slider.HiddenInput /></Slider.Thumb></Slider.Control>
          </Slider.Root>
          <Button look="icon small" aria-label="Zoom in" title="Zoom in (+)" onClick={() => line.current!.zoom(1.4)}><MagnifyingGlassPlusIcon /></Button>
          <Button look="icon small" aria-label="Show all of it" title="Show all of it" onClick={() => line.current!.fit()}><ArrowsOutIcon /></Button>
        </div>
      </div>
      <Timeline ref={line} {...{ h, p, beat, media, magnet, z }} picked={chosen} onPick={setPicked} onDraft={setDraft} onSeek={seek} onZoom={setZ} onMenu={(_, x, y) => setMenu((m) => ({ x, y, n: (m?.n ?? 0) + 1, open: true }))} />

      {ghost && <div className="ghost" style={{ left: ghost.x, top: ghost.y }}>{ghost.c.image ? <img src={ghost.c.image} alt="" /> : <span>{ghost.c.clip.name}</span>}</div>}
      {menu && (
        <Menu.Root key={menu.n} open={menu.open} onOpenChange={(d) => setMenu({ ...menu, open: d.open })} aria-label="Clip" positioning={{ placement: "bottom-start", gutter: 4, getAnchorRect: () => ({ x: menu.x, y: menu.y, width: 0, height: 0 }) }}
          onSelect={(d) => acts.find((a) => a[0] === d.value)?.[4]()}>
          <Portal><Menu.Positioner><Menu.Content className="float">
            {acts.filter((a) => a[0] !== "detach" || one?.kind === "video").map(([k, icon, text, key]) => <Menu.Item key={k} value={k} className="item">{icon}<span>{text}</span>{key && <kbd>{key}</kbd>}</Menu.Item>)}
          </Menu.Content></Menu.Positioner></Portal>
        </Menu.Root>
      )}
      <Make p={h.p} name={name} media={media} open={making} onClose={() => setMaking(false)} />
      <Dialog.Root open={deleting} onOpenChange={(d) => setDeleting(d.open)} role="alertdialog" lazyMount unmountOnExit>
        <Portal>
          <Dialog.Backdrop />
          <Dialog.Positioner>
            <Dialog.Content className="float pop">
              <Dialog.Title>Delete this project?</Dialog.Title>
              <Dialog.Description>{name} cannot be brought back. Your files and exported videos stay in the library.</Dialog.Description>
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

function Time({ beat, fps }: { beat: Beat; fps: number }) {
  return <span className="clock now">{useBeat(beat, (f) => timecode(f, fps))}</span>;
}
