import { useAbout } from "./About.tsx";
import { brief } from "./facts.ts";
import { ArrowCounterClockwiseIcon, ArrowsClockwiseIcon, DotsThreeIcon, DownloadSimpleIcon, FolderIcon, FolderStarIcon, FunnelSimpleIcon, HeartStraightIcon, ImagesIcon, InfoIcon, LinkIcon, ListIcon, MagnifyingGlassIcon, PaletteIcon, PlusIcon, SlidersHorizontalIcon, TagIcon, TrashIcon, UploadSimpleIcon, XIcon } from "./icons.tsx";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { api, bytes, files, thumb, type Choice, type Automatic, type Details, type Group, type Kind, type Library, type Project, type Share, type Status, type Twins, type User } from "./api.ts";
import type { Act, MenuFor } from "./FileMenu.tsx";
import { Grid, type How } from "./Grid.tsx";
import type { Section } from "./Lists.tsx";
import type { Recipe } from "./edit/recipe.ts";
import { follow as makes, onReady, useJobs } from "./jobs.ts";
import { align, arrange, everything, filtering, heads, needsDetails, newest, passes, ways, type Filters, type Sort } from "./sorting.ts";
import { StorageRing } from "./Storage.tsx";
import { Switch } from "./Switch.tsx";
import { Chooser } from "./Chooser.tsx";
import { Button, fail, Mark, Note, say } from "./ui.tsx";
import { ACCEPT, add, dropped, onArrival, useUploads } from "./uploads.ts";

const Browse = lazy(() => import("./Browse.tsx"));
const PhoneBrowse = lazy(() => import("./PhoneBrowse.tsx"));
const PhonePanel = lazy(() => import("./PhonePanel.tsx"));
const FileMenu = lazy(() => import("./FileMenu.tsx"));
const Viewer = lazy(() => import("./Viewer.tsx"));
const Dialogs = lazy(() => import("./Dialogs.tsx"));
const Sorting = lazy(() => import("./Sorting.tsx"));
const Tray = lazy(() => import("./Tray.tsx"));
const UploadScreen = lazy(() => import("./UploadScreen.tsx"));
const Work = lazy(() => import("./Work.tsx"));
const narrow = matchMedia("(max-width: 800px)"); // the same width as in style.css
const watchNarrow = (f: () => void) => { narrow.addEventListener("change", f); return () => narrow.removeEventListener("change", f); };

export type View =
  | { at: "all" | "favourites" | "trash" }
  | { at: "folder"; folder: string }
  | { at: "automatic"; name: string }
  | { at: Kind; id: number; name: string };

export type Ask =
  | { do: "pick"; kind: Kind; ids: number[] }
  | { do: "rename"; kind: Kind; id: number; name: string }
  | { do: "remove"; kind: Kind; id: number; name: string }
  | { do: "erase"; ids: number[] }
  | { do: "join"; ids: number[] }
  | { do: "convert"; ids: number[] }
  | { do: "compress"; ids: number[] }
  | { do: "name"; id: number; name: string }
  | { do: "final"; id: number; name: string }
  | { do: "date"; ids: number[] }
  | { do: "share"; ids?: number[]; album?: number; name?: string; link?: Share }
  | { do: "zip"; ids: number[]; name: string }
  | { do: "settings" }
  | { do: "backup" }
  | { do: "twins"; id?: number };

const none: ReadonlySet<number> = new Set();
const kinds: [string, string][] = [["0", "All"], ["1", "Photos"], ["2", "Videos"]];
const AT_ONCE = 50; // files the studio is asked to open together

export function App({ user }: { user: User }) {
  const [lib, setLib] = useState<Library | null>(null);
  const [trash, setTrash] = useState<Library | null>(null);
  const [status, setStatus] = useState<Status | null>(null);
  const [projects, setProjects] = useState<Project[]>([]);
  const [groups, setGroups] = useState<Record<Kind, Group[]>>({ albums: [], tags: [] });
  const [automatic, setAutomatic] = useState<Automatic | null>(null);
  const [favourites, setFavourites] = useState<ReadonlySet<number>>(none);
  const [members, setMembers] = useState<{ of: string; ids: Set<number> } | null>(null);
  const [gone, setGone] = useState<ReadonlySet<number>>(none); // hidden at once, before the server has answered
  const [twins, setTwins] = useState<Twins>({ checking: true, groups: [] });
  const [changes, setChanges] = useState(0); // counts edits to albums and tags
  const [error, setError] = useState("");
  const [view, setView] = useState<View>({ at: "all" });
  const [kind, setKind] = useState("0"); // as in Library.k; 0 is both
  const [sort, setSort] = useState<Sort>(newest);
  const [filters, setFilters] = useState<Filters>(everything);
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<Set<number> | null>(null);
  const [current, setCurrent] = useState(0); // a file id; 0 is none
  const [picked, setPicked] = useState<ReadonlySet<number>>(none);
  const [selecting, setSelecting] = useState(false);
  const [viewing, setViewing] = useState(false);
  const [editing, setEditing] = useState(false);
  const leaving = useRef<(() => boolean) | null>(null);
  const [copied, setCopied] = useState<Recipe | null>(null); // light and colour, to paste on other photos
  const [info, setInfo] = useState(false);
  const [browse, setBrowse] = useState<Section | "lists" | "more" | "sort" | null>(null);
  const [ask, setAsk] = useState<Ask | null>(null);
  const [menuFor, setMenuFor] = useState<MenuFor | null>(null);
  const [over, setOver] = useState(false); // files are being dragged over the page
  const search = useRef<HTMLInputElement>(null);
  const chooser = useRef<HTMLInputElement>(null);
  const anchor = useRef(0);
  const phone = useSyncExternalStore(watchNarrow, () => narrow.matches);

  // Loading

  const loadLibrary = useCallback(() => Promise.all([
    api.library().then((l) => { setLib(l); setGone(none); setError(""); }, (e) => setError(e.message)),
    api.trashed().then(setTrash, () => {}),
  ]), []);
  const loadGroups = useCallback(() => {
    setChanges((n) => n + 1);
    void Promise.all([api.groups("albums"), api.groups("tags")]).then(([albums, tags]) => setGroups({ albums, tags }), () => {});
  }, []);
  const reading = useRef(0), told = useRef("");
  const loadAutomatic = useCallback(() => {
    clearTimeout(reading.current);
    void api.automatic().then((a) => {
      const now = JSON.stringify([a.on, a.tags]);
      if (now !== told.current) {
        told.current = now;
        setAutomatic(a);
        setChanges((n) => n + 1);
        setKnown((k) => k && { ...k, of: null }); // fetched again when next needed
      }
      if (!a.on) {
        setFilters((f) => (f.autos.length ? { ...f, autos: [] } : f));
        setView((v) => (v.at === "automatic" ? { at: "all" } : v));
      }
      if (a.left) reading.current = window.setTimeout(loadAutomatic, 3000); // it goes on in the server
    }, () => {});
  }, []);
  const later = useRef(0);
  const loadTwins = useCallback(() => {
    clearTimeout(later.current);
    void api.duplicates().then((d) => {
      setTwins(d);
      if (d.checking) later.current = window.setTimeout(loadTwins, 10_000); // it goes on in the server
    }, () => {});
  }, []);
  const refresh = useCallback(() => { void loadLibrary(); loadGroups(); loadTwins(); loadAutomatic(); }, [loadLibrary, loadGroups, loadTwins, loadAutomatic]);

  useEffect(() => {
    refresh();
    void api.favourites().then((l) => setFavourites(new Set(l)), () => {});
    // The last known library shows at once; a scan that is still running is followed to its end.
    let timer = 0, was = false;
    const follow = () => void api.status().then((s) => {
      setStatus(s);
      if (s.scanning) timer = window.setTimeout(follow, 500);
      else if (was) refresh();
      was = s.scanning;
    }, () => {});
    follow();
    const load = () => void api.projects().then(setProjects, () => {});
    load();
    const back = () => { load(); makes(); }; // from the studio, or while rules were at work
    makes();
    addEventListener("focus", back);
    // Many files can land in a second; the library is fetched at most every two.
    let due = 0;
    const soon = () => { due ||= window.setTimeout(() => { due = 0; refresh(); }, 2000); };
    let last = 0;
    onReady(() => { if (Date.now() - last > 2000) { last = Date.now(); refresh(); } else soon(); });
    onArrival(() => { soon(); makes(); });
    return () => { clearTimeout(timer); clearTimeout(due); clearTimeout(later.current); clearTimeout(reading.current); removeEventListener("focus", back); };
  }, [refresh]);

  // Photos shared from a phone's gallery wait in the browser for the app. See sw.js.
  useEffect(() => {
    if (!new URLSearchParams(location.search).has("shared")) return;
    history.replaceState(history.state, "", location.pathname + location.hash);
    void import("./saved.ts").then(async ({ sharedFiles, forgetShared }) => {
      const all = await sharedFiles();
      if (!all.length) { say("Nothing arrived. Try sharing again."); return; }
      for (const { key, files } of all) {
        let left = files.length;
        add(files, "", { then: () => { if (--left === 0) void forgetShared(key); } });
      }
    }).catch(fail);
  }, []);

  useEffect(() => {
    const q = query.trim();
    if (!q) { setHits(null); return; }
    const c = new AbortController();
    const t = setTimeout(() => {
      api.search(q, c.signal).then((ids) => setHits(new Set(ids)), () => {});
    }, 80);
    return () => { clearTimeout(t); c.abort(); };
  }, [query, changes]);

  const group = view.at === "albums" || view.at === "tags" ? `${view.at}/${view.id}` : view.at === "automatic" ? `${view.at}/${view.name}` : "";
  useEffect(() => {
    if (!group) return;
    const c = new AbortController(), [kind, id] = group.split("/");
    (kind === "automatic" ? api.automaticFiles(id, c.signal) : api.members(kind as Kind, Number(id), c.signal)).then((ids) => setMembers({ of: group, ids: new Set(ids) }), () => {});
    return () => c.abort();
  }, [group, changes]);

  // What is shown

  const shown = view.at === "trash" ? trash : lib;
  const within = group ? (members?.of === group ? members.ids : undefined) : view.at === "favourites" ? favourites : null;
  // Sizes, types and names are only fetched to sort or filter by them, and again when the library has changed since.
  const [known, setKnown] = useState<{ of: Library | null; d: Details } | null>(null);
  const need = browse === "sort" || needsDetails(sort, filters), weigh = phone && picked.size > 1;
  useEffect(() => {
    if (!(need || weigh) || !lib || known?.of === lib) return;
    let on = true;
    api.details().then((d) => { if (on) setKnown({ of: lib, d }); }, (e) => { if (on) fail(e); });
    return () => { on = false; };
  }, [need, weigh, lib, known]);
  const extra = useMemo(() => (need && shown && known ? align(shown, known.d) : null), [need, shown, known]);

  const headings = useMemo(() => shown && heads(shown, sort, extra), [shown, sort, extra]);
  const order = useMemo(() => {
    if (!shown || within === undefined) return new Int32Array(0);
    const passing = passes(shown, filters, extra);
    const only = Number(kind);
    const inFolder = view.at === "folder" ? shown.dirs.map((d) => d === view.folder || d.startsWith(view.folder + "/")) : null;
    const out = new Int32Array(shown.id.length);
    let n = 0;
    for (let i = 0; i < out.length; i++) {
      const id = shown.id[i];
      if (only && shown.k[i] !== only) continue;
      if (inFolder && !inFolder[shown.f[i]]) continue;
      if (within && !within.has(id)) continue;
      if (hits && !hits.has(id)) continue;
      if (gone.has(id)) continue;
      if (passing && !passing(i)) continue;
      out[n++] = i;
    }
    return arrange(shown, out.slice(0, n), sort, extra);
  }, [shown, view, kind, within, hits, gone, sort, filters, extra]);
  const narrowed = filtering(filters);
  const total = useMemo(() => (extra ? order.reduce((n, i) => n + extra.size[i], 0) * 1000 : 0), [order, extra]);

  const doubled = useMemo(() => (view.at === "trash" ? none : new Set(twins.groups.flatMap((g) => g.files))), [twins, view.at]);
  const at = useMemo(() => (shown && current ? shown.id.indexOf(current) : -1), [shown, current]);

  const go = useCallback((v: View) => { setView(v); setPicked(none); setCurrent(0); setSelecting(false); }, []);

  // Picking and opening

  const open = useCallback((i: number) => {
    if (!shown) return;
    setCurrent(shown.id[i]);
    setViewing((was) => { if (!was) history.pushState({ viewer: true }, ""); return true; }); // so Back closes it
  }, [shown]);
  const close = useCallback(() => history.back(), []);
  useEffect(() => {
    const back = () => {
      if (leaving.current && !leaving.current()) { history.pushState({ viewer: true }, ""); return; } // unsaved changes: ask first
      setViewing(false);
      setInfo(false);
      setEditing(false);
    };
    addEventListener("popstate", back);
    return () => removeEventListener("popstate", back);
  }, []);

  const picking = selecting || picked.size > 0;
  const pick = useCallback((i: number, how: How) => {
    if (!shown) return;
    const id = shown.id[i];
    const a = how === "range" && anchor.current ? order.indexOf(shown.id.indexOf(anchor.current)) : -1, b = order.indexOf(i);
    setCurrent(id);
    if (a >= 0) {
      setPicked((p) => { const n = new Set(p); for (const k of order.subarray(Math.min(a, b), Math.max(a, b) + 1)) n.add(shown.id[k]); return n; });
      return;
    }
    anchor.current = id;
    setPicked((p) => { const n = new Set(p); if (!n.delete(id)) n.add(id); return n; });
  }, [shown, order]);
  const press = useCallback((i: number) => { if (picking) pick(i, "toggle"); else open(i); }, [picking, pick, open]);
  const compare = useCallback((i: number) => { if (picking) pick(i, "toggle"); else if (shown) setAsk({ do: "twins", id: shown.id[i] }); }, [picking, pick, shown]);
  const move = useCallback((i: number) => { if (shown) setCurrent(shown.id[i]); }, [shown]);

  const clear = useCallback(() => { setPicked(none); setCurrent(0); setSelecting(false); }, []);

  // Changing things

  const favourite = useCallback((ids: number[], on: boolean) => {
    const change = (on: boolean) => setFavourites((f) => { const n = new Set(f); for (const id of ids) if (on) n.add(id); else n.delete(id); return n; });
    change(on);
    api.favourite(ids, on).catch((e) => { change(!on); fail(e); });
  }, []);

  const hide = (ids: number[]) => setGone((g) => new Set([...g, ...ids]));
  const restore = useCallback(async (ids: number[]) => {
    try { await api.restore(ids); } catch (e) { fail(e); }
    refresh();
  }, [refresh]);
  const discard = useCallback(async (ids: number[]) => {
    if (!ids.length) return;
    hide(ids);
    setPicked(none);
    setSelecting(false);
    try {
      await api.trash(ids);
      say({ title: `Moved ${files(ids.length)} to the trash`, duration: 10_000, action: { label: "Undo", onClick: () => void restore(ids) } });
    } catch (e) { fail(e); }
    refresh();
  }, [refresh, restore]);

  // Moved to the trash because another copy stays.
  const doubles = (ids: number[], left = 0) => {
    const kept = left ? `${files(left)} stayed: edited, or not quite the same` : undefined;
    if (!ids.length) { if (kept) say({ title: "Nothing was moved to the trash", description: kept }); return; }
    hide(ids);
    setPicked((p) => new Set([...p].filter((id) => !ids.includes(id))));
    say({ title: `Moved ${files(ids.length)} to the trash`, description: kept, duration: 10_000, action: { label: "Undo", onClick: () => void restore(ids) } });
    refresh();
  };

  const choose = async (set: Choice[]) => {
    try { await api.choose(set); } catch (e) { fail(e); }
    makes(); // a video may have to be made again
    await loadLibrary();
  };
  // The edited video is another file now: go on with that one.
  const finalized = async (was: number, id: number) => {
    await loadLibrary();
    loadGroups();
    setCurrent((c) => (c === was ? id : c));
    setPicked((p) => (p.has(was) ? new Set([...p].map((x) => (x === was ? id : x))) : p));
  };
  const paste = async (ids: number[]) => {
    try {
      const { before } = await api.paste(ids, copied!);
      await loadLibrary();
      setPicked(none);
      setSelecting(false);
      if (before.length) say({ title: `Pasted onto ${before.length === 1 ? "1 photo" : `${before.length} photos`}`, duration: 10_000, action: { label: "Undo", onClick: () => void choose(before) } });
      else say("Nothing to change");
    } catch (e) { fail(e); }
  };

  const take = async (kind: Kind, id: number, ids: number[]) => {
    try { await api.take(kind, id, ids); } catch (e) { fail(e); }
    loadGroups();
  };

  const zip = async (ids: number[]) => {
    try {
      const { url, left } = await api.zip(ids), a = document.createElement("a");
      a.href = url;
      a.download = ""; // the server names it
      document.body.append(a);
      a.click();
      a.remove();
      if (left) say({ title: `${files(left)} could not be found`, description: "The rest is in the download" });
    } catch (e) { fail(e); }
  };

  const rename = (id: number) => void api.item(id).then((i) => setAsk({ do: "name", id, name: i.name }), fail);

  // Keys that work anywhere outside a form or an open window.
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (viewing || ask || t.closest("input:not([type=radio]), textarea, video, [role=dialog], [role=menu], [data-scope=popover]")) return;
      const mod = e.ctrlKey || e.metaKey;
      if (mod && e.key === "a" && shown) { e.preventDefault(); setPicked(new Set(Array.from(order, (i) => shown.id[i]))); }
      else if (mod || e.altKey) return;
      else if (e.key === "/") { e.preventDefault(); search.current?.focus(); }
      else if (e.key === "Escape") clear();
      else if (e.key === "F2" && view.at !== "trash" && (picked.size === 1 || !picked.size && current)) { e.preventDefault(); rename(picked.size ? [...picked][0] : current); }
      else if (e.key === "Delete" && view.at !== "trash") void discard([...picked]);
      else if (e.key === "f" && picked.size && view.at !== "trash") favourite([...picked], ![...picked].every((id) => favourites.has(id)));
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, [viewing, ask, shown, order, picked, current, favourites, view, clear, discard, favourite]);

  // Uploading

  const into = view.at === "albums" ? view.name : "";
  const depth = useRef(0);
  const drag = {
    onDragEnter: (e: React.DragEvent) => { if (e.dataTransfer.types.includes("Files")) { depth.current++; setOver(true); } },
    onDragLeave: () => { if (--depth.current <= 0) { depth.current = 0; setOver(false); } },
    onDragOver: (e: React.DragEvent) => { if (e.dataTransfer.types.includes("Files")) e.preventDefault(); },
    onDrop: (e: React.DragEvent) => {
      if (!e.dataTransfer.types.includes("Files")) return;
      e.preventDefault();
      depth.current = 0;
      setOver(false);
      void dropped(e.dataTransfer).then((l) => { if (l.length) add(l, into); else say("There were no photos or videos in that"); }, fail);
    },
  };

  const studio = !phone && !!status?.convert; // it needs ffmpeg and some room

  const chosen = [...picked];
  const allLiked = chosen.length > 0 && chosen.every((id) => favourites.has(id));
  // The opened file leaves the list: show the one after it, or go back.
  const onward = () => {
    const k = order.indexOf(at), next = order[k + 1] ?? order[k - 1];
    if (next === undefined) close(); else setCurrent(shown!.id[next]);
  };
  // For the opened file, and on phones for the one that is selected.
  const detailsOf = (i: number, current: number, leave: () => void, onward: () => void) => ({
    lib: shown!, i, studio: studio && view.at !== "trash", changes, trashed: view.at === "trash",
    favourite: favourites.has(current), onFavourite: () => favourite([current], !favourites.has(current)),
    onAdd: (kind: Kind) => setAsk({ do: "pick", kind, ids: [current] }),
    onTake: (kind: Kind, id: number) => void take(kind, id, [current]),
    onGo: (kind: Kind, g: Group) => { leave(); go({ at: kind, id: g.id, name: g.name }); },
    onAutomatic: (name: string) => { leave(); go({ at: "automatic", name }); },
    copied, onCopyLook: (r: Recipe) => { setCopied(r); say("Copied. Open or select other photos to paste it."); }, onPaste: () => void paste([current]),
    onDate: () => setAsk({ do: "date", ids: [current] }),
    onVersion: (edit: number) => void choose([{ file: current, edit }]),
    onFinal: (name: string) => setAsk({ do: "final", id: current, name }),
    onTrash: () => { onward(); void discard([current]); },
    onRestore: () => { onward(); hide([current]); void restore([current]); },
    onShare: () => setAsk({ do: "share", ids: [current] }), onConvert: () => setAsk({ do: "convert", ids: [current] }),
    onFile: (id: number) => {
      const i = lib!.id.indexOf(id);
      if (i < 0) { say("That file is no longer in the library"); refresh(); return; }
      if (!order.includes(i)) { setView({ at: "all" }); setKind("0"); setFilters(everything); setQuery(""); setPicked(none); } // leave what hides it
      setCurrent(id);
      if (!viewing) setPicked(new Set([id]));
    },
  });
  const details = shown && at >= 0 && detailsOf(at, current, close, onward);
  const one = phone && !viewing && shown && picked.size === 1 ? shown.id.indexOf(chosen[0]) : -1;
  const shut = () => setInfo(false);
  if (info && !viewing && one < 0) setInfo(false); // the file went away

  const act = (what: Act, ids: number[]) => {
    const i = shown!.id.indexOf(ids[0]);
    if (what === "open") open(i);
    else if (what === "edit") { clear(); open(i); setEditing(true); }
    else if (what === "share" || what === "convert" || what === "compress") setAsk({ do: what, ids: ids.length > 1 ? Array.from(order, (i) => shown!.id[i]).filter((id) => ids.includes(id)) : ids });
    else if (what === "name") rename(ids[0]);
    else if (what === "date") setAsk({ do: "date", ids });
    else if (what === "zip") void zip(Array.from(order, (i) => shown!.id[i]).filter((id) => ids.includes(id)));
    else if (what === "favourite") favourite(ids, !ids.every((id) => favourites.has(id)));
    else if (what === "album" || what === "tag") setAsk({ do: "pick", kind: `${what}s`, ids });
    else if (what === "select") { anchor.current = ids[0]; setPicked(new Set(ids)); }
    else if (what === "join" || what === "erase") setAsk({ do: what, ids });
    else if (what === "paste") void paste(ids);
    else if (what === "twins") setAsk({ do: "twins", id: ids[0] });
    else if (what === "take" && "id" in view) { setPicked(none); void take(view.at, view.id, ids); }
    else if (what === "trash") void discard(ids);
    else if (what === "restore") { hide(ids); setPicked(none); void restore(ids); }
  };
  const showMenu = (ids: number[], at: { x: number; y: number; width?: number; height?: number }, from: HTMLElement) =>
    setMenuFor((m) => ({ n: (m?.n ?? 0) + 1, ids, at: { x: at.x, y: at.y, width: at.width ?? 0, height: at.height ?? 0 }, from })); // a DOMRect cannot be spread
  const fileMenu = () => {
    const { ids } = menuFor!, kinds = ids.slice(0, 500).map((id) => shown!.k[shown!.id.indexOf(id)]); // enough to know what fits
    return (
      <Suspense>
        <FileMenu key={menuFor!.n} {...menuFor!} kinds={kinds} liked={ids.every((id) => favourites.has(id))} trashed={view.at === "trash"} admin={user.admin}
          pastes={!!copied && kinds.includes(1)} joins={ids.length > 1 && ids.length <= AT_ONCE && kinds.every((k) => k === 2)} twin={ids.length === 1 && doubled.has(ids[0])} group={"id" in view ? view.name : ""}
          studio={studio && ids.length <= AT_ONCE} onAct={act} onClose={(n) => setMenuFor((m) => (m?.n === n ? null : m))} />
      </Suspense>
    );
  };

  // Pressing the button of an open menu closes it on the way down. It must not open again on the way up.
  const was = useRef<typeof browse>(null);

  const searching = !!query.trim(), bare = view.at === "all" && !searching && !narrowed;
  const name = searching ? `“${query.trim()}”` : "name" in view ? view.name : view.at === "folder" ? view.folder.split("/").pop() : view.at === "trash" ? "Trash" : view.at === "favourites" ? "Favourites" : "All files";
  const title = !!lib?.id.length && (
    <div className={bare ? "title bare" : "title"}>
      {!bare && <><h1>{name}</h1><p>{files(order.length)}{total > 0 && `, ${bytes(total)}`}</p></>}
      {!bare && <div className="does">
        {view.at !== "trash" && order.length > 0 && <Button look="small soft" onClick={() => setAsk({ do: "zip", ids: Array.from(order, (i) => shown!.id[i]), name: searching ? query.trim() : name! })}><DownloadSimpleIcon />Download all</Button>}
        {"id" in view && !searching && <>
          {view.at === "albums" && <Button look="small" onClick={() => setAsk({ do: "share", album: view.id, name: view.name })}>Share</Button>}
          <Button look="small" onClick={() => setAsk({ do: "rename", kind: view.at, id: view.id, name: view.name })}>Rename</Button>
          <Button look="small" onClick={() => setAsk({ do: "remove", kind: view.at, id: view.id, name: view.name })}>Delete {view.at === "albums" ? "album" : "tag"}</Button>
        </>}
      </div>}
      <div className="kinds">
        <Switch label="Show" value={kind} onChange={setKind} items={kinds} />
        <button id="rail-sort" className="btn sort" data-on={narrowed > 0 || undefined} aria-haspopup="dialog" aria-expanded={browse === "sort"} aria-label={`Sort and filter. ${ways[sort.by].name}, ${ways[sort.by].said[Number(sort.up)].toLowerCase()}${narrowed ? `, ${narrowed === 1 ? "1 filter" : `${narrowed} filters`}` : ""}`}
          onPointerDown={() => { was.current = browse; }} onClick={() => { if (was.current !== "sort") setBrowse("sort"); was.current = null; }}>
          <FunnelSimpleIcon /><span>{ways[sort.by].said[Number(sort.up)]}</span>{narrowed > 0 && <b>{narrowed}</b>}
        </button>
      </div>
    </div>
  );

  const empty = within === undefined || !shown ? null
    : searching ? <Note title="Nothing matches">Try part of a file name, a folder or a tag.</Note>
    : lib?.id.length === 0 && status?.scanning ? <Note title="Scanning your folder">{status.found.toLocaleString("en")} files so far</Note>
    : view.at === "trash" && !trash?.id.length ? <Note title="The trash is empty" />
    : lib?.id.length === 0 ? <Note title="No photos or videos yet">Drop some here, or put them in your media folder.</Note>
    : narrowed ? <Note title="No file fits your filters"><Button look="soft" onClick={() => setFilters(everything)}>Clear filters</Button></Note>
    : kind !== "0" ? <Note title={kind === "1" ? "No photos here" : "No videos here"}>Choose All to see everything.</Note>
    : view.at === "favourites" ? <Note title="No favourites yet">Press the heart on a file.</Note>
    : view.at === "albums" ? <Note title="This album is empty">Select files and choose Album.</Note>
    : <Note title="Nothing here" />;

  const lists = { view, groups, automatic, lib, projects, onGo: go, onLink: (link: Share) => setAsk({ do: "share", link }) };
  const tab = (label: string, icon: ReactNode, v: "all" | "favourites" | "trash") => (
    <button className="tab" aria-label={label} aria-current={view.at === v || undefined} onClick={() => go({ at: v })}>{icon}</button>
  );
  const menu = (label: string, icon: ReactNode, what: NonNullable<typeof browse>, here = false) => (
    <button id={`rail-${what}`} className="tab" aria-label={label} aria-haspopup="dialog" aria-expanded={browse === what} aria-current={here || undefined}
      onPointerDown={() => { was.current = browse; }} onClick={() => { if (was.current !== what) setBrowse(what); was.current = null; }}>{icon}</button>
  );

  const dialogs = ask && (
    <Suspense>
      <Dialogs ask={ask} user={user} lib={shown!} groups={groups} status={status} onClose={() => setAsk(null)} onBackup={() => setAsk({ do: "backup" })}
        phone={phone} all={lib ?? shown!} twins={twins} onReview={() => setAsk({ do: "twins" })} onLook={loadTwins} onAutomatic={loadAutomatic} onTrashed={doubles} onCompressed={clear} onFinal={finalized} onDated={() => { loadGroups(); return loadLibrary(); }}
        onChanged={loadGroups} onScanned={(s) => { setStatus(s); refresh(); }}
        onRenamed={(name) => { setView((v) => ("id" in v ? { ...v, name } : v)); loadGroups(); }}
        onRemoved={() => { go({ at: "all" }); loadGroups(); }}
        onErased={(ids) => { hide(ids); setPicked(none); setCurrent(0); refresh(); }} />
    </Suspense>
  );

  return (
    <>
      <div className={picking ? "app selecting" : "app"} {...drag}>
        <main>
          {error && !lib ? <Note title="The library did not load">{error}</Note>
            : shown && <Grid lib={shown} order={order} heads={headings} current={at} picked={picked} favourites={favourites} twins={doubled} place={JSON.stringify([view, sort, filters]) + query + kind}
                onPress={press} onPick={pick} onTwin={compare} onOpen={open} onMove={move}
                onMenu={(i, at, from) => { const id = shown.id[i]; showMenu(picked.has(id) ? chosen : [id], at, from); }} empty={empty} title={title} />}
        </main>
        <header className="head">
          <strong className="brand"><Mark /><span>Storedit</span></strong>
          <label className="search float">
            <MagnifyingGlassIcon aria-hidden />
            <input ref={search} type="search" aria-label="Search names, folders and tags" placeholder={lib ? `Search ${files(lib.id.length)}` : "Search"} value={query} onChange={(e) => setQuery(e.target.value)} />
            {query ? <Button look="small icon" aria-label="Clear search" onClick={() => { setQuery(""); search.current?.focus(); }}><XIcon /></Button> : <kbd aria-hidden>/</kbd>}
          </label>
          <div className="mine">
            {status?.scanning && !!lib?.id.length && <span className="spin" role="status" aria-label="Checking for changes" title="Checking for changes" />}
            <Button look="solid" onClick={() => chooser.current?.click()}><UploadSimpleIcon />Upload</Button>
            <Button className="me" aria-label="Settings" title="Settings" onClick={() => setAsk({ do: "settings" })}>{user.name.slice(0, 1)}</Button>
          </div>
          <Chooser input={chooser} accept={ACCEPT} onFiles={(l) => add(l, into)} />
        </header>
        {!phone && (
          <nav className="rail float" aria-label="Library">
            {tab("All files", <ImagesIcon />, "all")}
            {tab("Favourites", <HeartStraightIcon />, "favourites")}
            {menu("Albums", <FolderStarIcon />, "albums", view.at === "albums")}
            {menu("Folders", <FolderIcon />, "folders", view.at === "folder")}
            {menu("Tags", <TagIcon />, "tags", view.at === "tags" || view.at === "automatic")}
            {menu("Shared links", <LinkIcon />, "links")}
            {studio && menu("Studio", <PaletteIcon />, "studio")}
            <hr />
            {tab("Trash", <TrashIcon />, "trash")}
            <StorageRing fresh={lib} />
          </nav>
        )}
        {phone && !picking && (
          <Dock>
            <nav className="float" aria-label="Library">
              {tab("All files", <ImagesIcon />, "all")}
              {tab("Favourites", <HeartStraightIcon />, "favourites")}
              {menu("Albums, folders and tags", <FolderStarIcon />, "lists", "id" in view || view.at === "folder" || view.at === "automatic")}
              {menu("More", <ListIcon />, "more", view.at === "trash")}
            </nav>
            <Button look="solid" aria-label="Upload" onClick={() => chooser.current?.click()}><PlusIcon /></Button>
          </Dock>
        )}
        {picking && (
          <div className="actions float" role="toolbar" aria-label="Selected files">
            {phone ? <Chosen lib={shown!} one={one} picked={picked} sizes={known?.d ?? null} onInfo={() => setInfo(true)} /> : <strong>
              <span className="pile">{chosen.slice(-3).map((id) => { const i = shown!.id.indexOf(id); return i >= 0 && <img key={id} src={thumb(shown!, i)} alt="" />; })}</span>
              {picked.size.toLocaleString("en")} selected
            </strong>}
            {view.at === "trash" ? <>
              <Button aria-label="Restore" disabled={!picked.size} onClick={() => { hide(chosen); setPicked(none); void restore(chosen); }}><ArrowCounterClockwiseIcon /><span>Restore</span></Button>
              {user.admin && <Button aria-label="Delete forever" disabled={!picked.size} onClick={() => setAsk({ do: "erase", ids: chosen })}><TrashIcon /><span>Delete forever</span></Button>}
            </> : <>
              <Button aria-label={allLiked ? "Unfavourite" : "Favourite"} data-liked={allLiked || undefined} disabled={!picked.size} onClick={() => act("favourite", chosen)}><HeartStraightIcon /><span>Favourite</span></Button>
              <Button aria-label="Album" disabled={!picked.size} onClick={() => act("album", chosen)}><FolderStarIcon /><span>Album</span></Button>
              <Button aria-label="Share" disabled={!picked.size} onClick={() => act("share", chosen)}><LinkIcon /><span>Share</span></Button>
              {!phone && <Button aria-label="Convert" disabled={!picked.size} onClick={() => act("convert", chosen)}><ArrowsClockwiseIcon /><span>Convert</span></Button>}
              <Button aria-label="Trash" disabled={!picked.size} onClick={() => act("trash", chosen)}><TrashIcon /><span>Trash</span></Button>
              <Button look="icon" aria-label="More" aria-haspopup="menu" disabled={!picked.size} onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); showMenu(chosen, r, e.currentTarget); }}><DotsThreeIcon /></Button>
              {picked.size === 1 && !phone && <Button look="solid" onClick={() => act("edit", chosen)}><SlidersHorizontalIcon />Edit</Button>}
              {studio && picked.size > 1 && picked.size <= AT_ONCE && <Button asChild look="solid"><a href={`#/studio/new?media=${chosen.join()}`}><PaletteIcon />Studio</a></Button>}
            </>}
            <Button look="icon" aria-label="Stop selecting" onClick={clear}><XIcon /></Button>
          </div>
        )}
        <div className={picking ? "trays up" : "trays"}><Working /><Uploads /></div>
        {over && <div className="drop" aria-hidden>Drop to upload{into && ` to ${into}`}</div>}
      </div>
      {browse && (
        <Suspense>
          {phone && (browse === "lists" || browse === "more" || browse === "links")
            ? <PhoneBrowse key={browse} what={browse} {...lists} onClose={() => setBrowse((b) => (b === browse ? null : b))} more={{ onLinks: () => setBrowse("links"), trash: trash?.id.length ?? 0, onSelect: () => setSelecting(true), onSettings: () => setAsk({ do: "settings" }), onBackup: () => setAsk({ do: "backup" }) }} />
            : browse === "sort" ? <Sorting sort={sort} onSort={setSort} filters={filters} onFilters={setFilters} extra={extra} count={order.length} phone={phone} onClose={() => setBrowse((b) => (b === "sort" ? null : b))} />
            : browse !== "lists" && browse !== "more" && <Browse key={browse} section={browse} {...lists} onClose={() => setBrowse((b) => (b === browse ? null : b))} />}
        </Suspense>
      )}
      {viewing && details && (
        <Suspense>
          <Viewer {...details} order={order} phone={phone} onMove={move} onClose={close} onInfo={() => setInfo(true)}
            editing={editing} onEditing={setEditing} leaving={leaving} onSaved={loadLibrary} />
          {phone && <PhonePanel open={info} onOpen={setInfo} {...details} />}
        </Suspense>
      )}
      {one >= 0 && <Suspense><PhonePanel open={info} onOpen={setInfo} {...detailsOf(one, chosen[0], shut, () => { shut(); clear(); })} /></Suspense>}
      {dialogs}
      {menuFor && shown && fileMenu()}
    </>
  );
}

/** What is selected on a phone, above the buttons: the file and its size, or how many and their size together. */
function Chosen({ lib, one, picked, sizes, onInfo }: { lib: Library; one: number; picked: ReadonlySet<number>; sizes: Details | null; onInfo: () => void }) {
  const { item } = useAbout(lib, one, false);
  const sum = useMemo(() => {
    if (!sizes || picked.size < 2) return 0;
    let n = 0, found = 0;
    for (let k = 0; k < sizes.id.length; k++) if (picked.has(sizes.id[k])) { n += sizes.s[k]; found++; }
    return found === picked.size ? n * 1000 : 0; // less would mislead
  }, [sizes, picked]);
  return (
    <div className="chosen">
      <div role="status"><strong>{one >= 0 ? item?.name ?? "\u00a0" : `${picked.size.toLocaleString("en")} selected`}</strong><small>{one >= 0 ? item && brief(item) : picked.size ? sum > 0 && bytes(sum) : "Tap files to add them"}{"\u00a0"}</small></div>
      {one >= 0 && <Button look="icon" aria-label="Details" aria-haspopup="dialog" onClick={onInfo}><InfoIcon /></Button>}
    </div>
  );
}

const TURN = 12; // pixels scrolled one way before the phone's bar moves

/** The bar at the bottom of a phone. Scrolling down slides it out of view, scrolling up brings it back, without drawing anything again. */
function Dock({ children }: { children: ReactNode }) {
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = bar.current!, app = el.parentElement!;
    // Bouncing past either end is not scrolling.
    const where = (b: Element) => Math.max(0, Math.min(b.scrollTop, b.scrollHeight - b.clientHeight));
    const box = app.querySelector(".scroller");
    let turn = box ? where(box) : 0; // where the scrolling last changed direction
    const show = () => { delete el.dataset.away; };
    const scrolled = (e: Event) => {
      const b = e.target as Element;
      if (!b.classList.contains("scroller")) return;
      const y = where(b), away = "away" in el.dataset;
      turn = away ? Math.max(turn, y) : Math.min(turn, y);
      if (y <= TURN) { show(); turn = y; }
      else if (!away && y - turn > TURN) { el.dataset.away = ""; turn = y; }
      else if (away && turn - y > TURN) { show(); turn = y; }
    };
    const focused = () => { // the keyboard can reach it while it is out of view
      if (!("away" in el.dataset)) return;
      const b = app.querySelector(".scroller");
      if (b) turn = where(b);
      show();
    };
    app.addEventListener("scroll", scrolled, { capture: true, passive: true }); // the list may come later, and its scrolling does not bubble
    el.addEventListener("focusin", focused);
    return () => { app.removeEventListener("scroll", scrolled, { capture: true }); el.removeEventListener("focusin", focused); };
  }, []);
  return <div className="dock" ref={bar}>{children}</div>;
}

/** Follows the uploads by itself, so their progress never draws the whole page again. */
function Uploads() {
  const u = useUploads();
  return u && <Suspense>{u.open ? <UploadScreen u={u} /> : <Tray u={u} />}</Suspense>;
}

function Working() {
  const q = useJobs();
  return q.jobs.length > 0 && <Suspense><Work {...q} /></Suspense>;
}
