import { useAbout } from "./About.tsx";
import { brief } from "./facts.ts";
import { ArrowCounterClockwiseIcon, ArrowsClockwiseIcon, DotsThreeIcon, DownloadSimpleIcon, EyeSlashIcon, FilmStripIcon, FolderIcon, FolderStarIcon, FunnelSimpleIcon, HeartStraightIcon, ImagesIcon, InfoIcon, LinkIcon, ListChecksIcon, ListIcon, LockIcon, LockOpenIcon, MagnifyingGlassIcon, MagnifyingGlassMinusIcon, MagnifyingGlassPlusIcon, PlusIcon, SlidersHorizontalIcon, TagIcon, TrashIcon, UploadSimpleIcon, XIcon } from "./icons.tsx";
import { Suspense, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { api, bytes, files, hereZone, placeOf, thumb, type Apart, type Choice, type Automatic, type Details, type Failed, type Group, type Inlet, type Kind, type Library, type Project, type Share, type Shelf, type Status, type Twins, type User } from "./api.ts";
import type { Act, MenuFor } from "./FileMenu.tsx";
import { Grid, type How } from "./Grid.tsx";
import type { Section } from "./Lists.tsx";
import type { Recipe } from "./edit/recipe.ts";
import { follow as makes, onReady, useJobs } from "./jobs.ts";
import { align, arrange, everything, filtering, heads, needsDetails, passes, ways, type Filters, type Sort } from "./sorting.ts";
import { close as closeLocked, load as loadLocked, onScreen, useVault } from "./locked.ts";
import { live } from "./live.ts";
import { part } from "./parts.tsx";
import { elsewhere, here, keep, listOf, type Place, type Top } from "./place.ts";
import { StorageRing } from "./Storage.tsx";
import { Switch } from "./Switch.tsx";
import { Chooser } from "./Chooser.tsx";
import { Button, fail, Lost, Mark, Note, say } from "./ui.tsx";
import { ACCEPT, add, dropped, onArrival, useUploads } from "./uploads.ts";
import { keepZoom, SIZES, zoomKept } from "./zoom.ts";

const Browse = part(() => import("./Browse.tsx"));
const PhoneBrowse = part(() => import("./PhoneBrowse.tsx"));
const PhonePanel = part(() => import("./PhonePanel.tsx"));
const FileMenu = part(() => import("./FileMenu.tsx"));
const Viewer = part(() => import("./Viewer.tsx"));
const Dialogs = part(() => import("./Dialogs.tsx"));
const Albums = part(() => import("./Albums.tsx"));
const Sorting = part(() => import("./Sorting.tsx"));
const Tray = part(() => import("./Tray.tsx"));
const Door = part(() => import("./Locked.tsx"));
const UploadScreen = part(() => import("./UploadScreen.tsx"));
const Work = part(() => import("./Work.tsx"));
const narrow = matchMedia("(max-width: 800px)"); // the same width as in style.css
const watchNarrow = (f: () => void) => { narrow.addEventListener("change", f); return () => narrow.removeEventListener("change", f); };

export type View =
  | { at: "all" | "favourites" | "trash" | "locked" }
  | { at: "shelf" } // all albums
  | { at: "folder"; folder: string }
  | { at: "automatic"; name: string }
  | { at: Shelf; id: number; name: string };

export type Ask =
  | { do: "pick"; kind: Shelf; ids: number[] }
  | { do: "private" }
  | { do: "album" }
  | { do: "keys" }
  | { do: "inlet"; link?: Inlet }
  | { do: "rename"; kind: Shelf; id: number; name: string }
  | { do: "remove"; kind: Shelf; id: number; name: string }
  | { do: "erase"; ids: number[]; /** The whole trash. */ all?: boolean }
  | { do: "join"; ids: number[] }
  | { do: "convert"; ids: number[] }
  | { do: "compress"; ids: number[] }
  | { do: "name"; id: number; name: string }
  | { do: "final"; id: number; name: string }
  | { do: "date"; ids: number[] }
  | { do: "lock"; ids: number[] }
  | { do: "share"; ids?: number[]; album?: number; name?: string; link?: Share }
  | { do: "zip"; ids: number[]; name: string }
  | { do: "settings" }
  | { do: "backup" }
  | { do: "twins"; id?: number };

const none: ReadonlySet<number> = new Set();
const unread: Record<Shelf, Group[]> = { albums: [], tags: [], private: [] };
const kinds: [string, string][] = [["0", "All"], ["1", "Photos"], ["2", "Videos"]];
const AT_ONCE = 50; // files the studio is asked to open together

export function App({ user }: { user: User }) {
  const [begin] = useState(() => here(user.id)); // where a reload, a link or the studio brings you
  const [lib, setLib] = useState<Library | null>(null);
  const [trash, setTrash] = useState<Library | null>(null);
  const [status, setStatus] = useState<Status | null>(null);
  const [projects, setProjects] = useState<Project[]>([]);
  const [groups, setGroups] = useState<Record<Shelf, Group[]>>(unread);
  const [automatic, setAutomatic] = useState<Automatic | null>(null);
  const [hearts, setHearts] = useState<ReadonlySet<number> | null>(null), favourites = hearts ?? none;
  const [members, setMembers] = useState<{ of: string; ids: Set<number> } | null>(null);
  const [gone, setGone] = useState<ReadonlySet<number>>(none); // hidden at once, before the server has answered
  const [twins, setTwins] = useState<Twins>({ checking: true, groups: [] });
  const [changes, setChanges] = useState(0); // counts edits to albums and tags
  const [error, setError] = useState("");
  const [trouble, setTrouble] = useState<Record<string, string>>({}); // why something is not there: the trash, favourites, a search or a group
  const [goal, setView] = useState<View>(begin.view);
  const named = "id" in goal ? groups[goal.at].find((g) => g.id === goal.id)?.name ?? goal.name : "";
  const view = useMemo<View>(() => ("id" in goal && goal.name !== named ? { ...goal, name: named } : goal), [goal, named]);
  const [kind, setKind] = useState(begin.kind); // as in Library.k; 0 is both
  const [sort, setSort] = useState<Sort>(begin.sort);
  const [filters, setFilters] = useState<Filters>(begin.filters);
  const [query, setQuery] = useState(begin.query);
  const vault = useVault(), locked = view.at === "locked", shelf = view.at === "shelf", own = view.at === "private" ? view.id : 0;
  /** Where the files on the screen are kept, if nobody else sees them, and what that is called. */
  const apart: Apart | "" = locked ? "locked" : own ? `private/${own}` : "", home = locked ? "locked album" : own ? named || "private album" : "";
  const [mine, setMine] = useState<{ of: number; lib: Library } | null>(null); // the private album that is open
  const [zoom, setZoom] = useState(zoomKept);
  const toZoom = useCallback((n: number) => { if (n in SIZES) { setZoom(n); keepZoom(n); } }, []);
  const [hits, setHits] = useState<{ of: string; ids: Set<number> } | null>(null);
  const [start, setStart] = useState<Top | null>(begin.top); // where the list begins, going back to one
  const [current, setCurrent] = useState(begin.viewer); // a file id; 0 is none
  const [picked, setPicked] = useState<ReadonlySet<number>>(none);
  const [selecting, setSelecting] = useState(false);
  const [viewing, setViewing] = useState(begin.viewer > 0);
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

  const again = useRef(() => {}), warned = useRef(-Infinity);
  /** What is shown may be old now. Said once in a while, as much can fail together. */
  const missed = useCallback((title: string, e: Failed) => {
    if (e.status === 401 || performance.now() - warned.current < 60_000) return;
    warned.current = performance.now();
    say({ type: "error", title, description: e.message, action: { label: "Try again", onClick: () => { warned.current = -Infinity; again.current(); } } });
  }, []);
  const lose = useCallback((what: string, why = "") => setTrouble((t) => ((t[what] ?? "") === why ? t : { ...t, [what]: why })), []);
  const loaded = useRef(false), asked = useRef(0), answered = useRef(0);
  /** Fetches the library. An older answer never takes the place of a newer one. */
  const fetchLibrary = useCallback(async () => {
    const n = ++asked.current, l = await api.library();
    if (n < answered.current) return;
    answered.current = n;
    setLib(l);
  }, []);
  const album = useRef(0), leave = useRef(() => {});
  album.current = own;
  const loadPrivate = useCallback(async () => {
    const of = album.current;
    if (!of) return;
    try {
      const lib = await api.filesIn(`private/${of}`);
      if (album.current === of) { setMine({ of, lib }); lose("private"); }
    } catch (e) {
      if (album.current !== of) return;
      if ((e as Failed).status !== 404) { lose("private", (e as Error).message); return; }
      leave.current();
    }
  }, [lose]);
  useEffect(() => { setMine(null); void loadPrivate(); }, [own, loadPrivate]);
  const loadLibrary = useCallback(() => Promise.all([
    fetchLibrary().then(() => { loaded.current = true; setGone(none); setError(""); }, (e) => { setError(e.message); if (loaded.current) missed("The library was not refreshed", e); }),
    loadLocked(),
    loadPrivate(),
    api.trashed().then((l) => { setTrash(l); lose("trash"); }, (e) => lose("trash", e.message)),
  ]), [missed, lose, loadPrivate, fetchLibrary]);
  const loadFavourites = useCallback(() => void api.favourites().then((l) => { setHearts(new Set(l)); lose("favourites"); }, (e) => { lose("favourites", e.message); missed("Your favourites did not load", e); }), [missed, lose]);
  const loadGroups = useCallback(() => {
    setChanges((n) => n + 1);
    void Promise.all([api.groups("albums"), api.groups("tags"), api.groups("private")]).then(([albums, tags, own]) => setGroups({ albums, tags, private: own }), (e) => missed("Albums and tags did not load", e));
  }, [missed]);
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
      if (a.left) reading.current = window.setTimeout(loadAutomatic, 10_000); // it goes on in the server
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

  again.current = () => { refresh(); loadFavourites(); };

  useEffect(() => {
    refresh();
    loadFavourites();
    // The last known library shows at once; a scan that is still running is followed to its end.
    let timer = 0, was = false, checked = -1;
    const follow = () => {
      clearTimeout(timer);
      void api.status().then((s) => {
        setStatus(s);
        clearTimeout(timer);
        if (!s.zone && user.admin) void api.zone(hereZone(), true).then(() => setStatus((s) => s && { ...s, zone: hereZone() }), () => {}); // the server cannot know where it is
        if (s.scanning) timer = window.setTimeout(follow, 500);
        else if (was || checked >= 0 && checked !== s.checked) refresh(); // it looked for new files
        was = s.scanning;
        checked = s.checked;
      }, () => {});
    };
    follow();
    const load = () => void api.projects().then(setProjects, () => {});
    load();
    const back = () => { load(); makes(); follow(); }; // from the studio, or after a while
    makes();
    addEventListener("focus", back);
    // Many jobs can end in a second; the library is fetched at most every two.
    let due = 0;
    const soon = () => { due ||= window.setTimeout(() => { due = 0; refresh(); }, 2000); };
    let last = 0;
    onReady(() => { if (Date.now() - last > 2000) { last = Date.now(); refresh(); } else soon(); });
    onArrival((all) => { if (all) { refresh(); makes(); } else news(); });
    // New files show as they arrive, wherever they come from. Albums, tags and the rest follow once it is quiet.
    let calm = 0;
    const news = () => {
      void loadLocked();
      void loadPrivate();
      void fetchLibrary().catch(() => {}); // the next change tries again
      clearTimeout(calm);
      calm = window.setTimeout(refresh, 4000);
    };
    const deaf = live(news);
    return () => { deaf(); clearTimeout(calm); clearTimeout(timer); clearTimeout(due); clearTimeout(later.current); clearTimeout(reading.current); removeEventListener("focus", back); };
  }, [refresh, loadFavourites, loadPrivate, fetchLibrary, user.admin]);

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
    if (!q || shelf || locked && !vault.open) { setHits(null); lose("search"); return; }
    const c = new AbortController();
    const t = setTimeout(() => {
      (apart ? api.searchIn(apart, q, c.signal) : api.search(q, c.signal)).then((ids) => { setHits({ of: q, ids: new Set(ids) }); lose("search"); }, (e) => { if (!c.signal.aborted) { setHits({ of: q, ids: new Set() }); lose("search", e.message); } });
    }, 80);
    return () => { clearTimeout(t); c.abort(); };
  }, [query, changes, lose, apart, locked, shelf, vault.open]);

  const group = view.at === "albums" || view.at === "tags" ? `${view.at}/${view.id}` : view.at === "automatic" ? `${view.at}/${view.name}` : "";
  useEffect(() => {
    if (!group) return;
    const c = new AbortController(), [kind, id] = group.split("/");
    (kind === "automatic" ? api.automaticFiles(id, c.signal) : api.members(kind as Kind, Number(id), c.signal)).then((ids) => { setMembers({ of: group, ids: new Set(ids) }); lose(group); }, (e: Failed) => {
      if (c.signal.aborted) return;
      if (e.status !== 404) { lose(group, e.message); return; }
      go({ at: "all" }, true);
      say(`That ${kind === "albums" ? "album" : "tag"} is no longer there`);
    });
    return () => c.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [group, changes]);

  // One made on another device since the list was read: its address is known here, but not its name.
  const sought = useRef("");
  useEffect(() => {
    if (!("id" in view) || view.name || groups === unread || sought.current === group) return;
    sought.current = group;
    loadGroups();
  }, [view, groups, group, loadGroups]);

  // What is shown

  const shown = view.at === "trash" ? trash : locked ? vault.lib : own ? (mine?.of === own ? mine.lib : null) : lib;
  const within = group ? (members?.of === group ? members.ids : undefined) : view.at === "favourites" ? hearts ?? undefined : null;
  // Sizes, types and names are only fetched to sort or filter by them, and again when the library has changed since.
  const [known, setKnown] = useState<{ of: Library | null; d: Details; at: string } | null>(null), whole = apart ? shown : lib;
  const need = browse === "sort" || needsDetails(sort, filters), weigh = phone && picked.size > 1;
  useEffect(() => {
    if (!(need || weigh) || !whole || known?.of === whole) return;
    let on = true;
    (apart ? api.detailsIn(apart) : api.details()).then((d) => { if (on) setKnown({ of: whole, d, at: apart }); }, (e) => { if (on) fail(e); });
    return () => { on = false; };
  }, [need, weigh, whole, known, apart]);
  const extra = useMemo(() => (need && shown && known?.at === apart ? align(shown, known.d) : null), [need, shown, known, apart]);

  const headings = useMemo(() => shown && heads(shown, sort, extra), [shown, sort, extra]);
  const order = useMemo(() => {
    if (!shown || within === undefined || view.at === "shelf") return new Int32Array(0);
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
      if (hits && !hits.ids.has(id)) continue;
      if (gone.has(id)) continue;
      if (passing && !passing(i)) continue;
      out[n++] = i;
    }
    return arrange(shown, out.slice(0, n), sort, extra);
  }, [shown, view, kind, within, hits, gone, sort, filters, extra]);
  const ready = within !== undefined && !(need && !extra) && (!query.trim() || hits?.of === query.trim());
  const narrowed = filtering(filters);
  const total = useMemo(() => (extra ? order.reduce((n, i) => n + extra.size[i], 0) * 1000 : 0), [order, extra]);

  const doubled = useMemo(() => (view.at === "trash" || apart ? none : new Set(twins.groups.flatMap((g) => g.files))), [twins, view.at, apart]);
  const at = useMemo(() => (shown && current ? placeOf(shown, current) : -1), [shown, current]);

  // Going places. See place.ts.

  const where = useRef<(() => Top | null) | null>(null);
  const now = useRef<Place>(begin);
  now.current = { view, kind, sort, filters, query, viewer: viewing ? current : 0, top: start };
  const place = () => ({ ...now.current, top: where.current ? where.current() : now.current.top });
  const writing = useRef(0);
  const note = useCallback(() => {
    clearTimeout(writing.current);
    writing.current = window.setTimeout(() => keep(user.id, place()), 300);
  }, [user.id]);
  useEffect(note, [note, view, kind, sort, filters, query, viewing, current]);
  useEffect(() => () => clearTimeout(writing.current), []);
  /** Puts a new entry in the history. The one before remembers how far the list was scrolled. */
  const step = useCallback((p: Partial<Place>) => {
    clearTimeout(writing.current);
    const was = place();
    keep(user.id, was);
    keep(user.id, { ...was, ...p }, true);
  }, [user.id]);

  /** Shows something else. Back returns, unless it goes in place of what is shown now. */
  const go = useCallback((v: View, instead = false) => {
    const p = now.current, next = { ...p, view: v, query: "" };
    if (p.viewer) {
      if (leaving.current && !leaving.current()) return; // unsaved changes: ask first
      setViewing(false);
      setInfo(false);
      setEditing(false);
    } else if (!instead && listOf(next) !== listOf(p)) step({ view: v, query: "", top: null });
    setView(v);
    setQuery("");
    setHits(null);
    setStart(null);
    setPicked(none);
    setCurrent(0);
    setSelecting(false);
  }, [step]);

  // Picking and opening

  const open = useCallback((i: number) => {
    if (!shown) return;
    const id = shown.id[i];
    if (!now.current.viewer) { step({ viewer: id }); now.current.viewer = id; } // so Back closes it
    setCurrent(id);
    setViewing(true);
  }, [shown, step]);
  const close = useCallback(() => history.back(), []);
  useEffect(() => {
    const back = () => {
      clearTimeout(writing.current);
      if (elsewhere()) return;
      if (leaving.current && !leaving.current()) { keep(user.id, place(), true); return; } // unsaved changes: ask first
      const p = here(user.id);
      if (listOf(p) !== listOf(now.current)) {
        setView(p.view);
        setKind(p.kind);
        setSort(p.sort);
        setFilters(p.filters);
        setQuery(p.query);
        setHits(null);
        setStart(p.top);
        setPicked(none);
        setSelecting(false);
        setCurrent(p.viewer);
      } else if (p.viewer) setCurrent(p.viewer);
      looking.current = p.viewer > 0;
      setViewing(p.viewer > 0);
      setInfo(false);
      setEditing(false);
      note();
    };
    addEventListener("popstate", back);
    return () => removeEventListener("popstate", back);
  }, [user.id, note]);
  // The file that was open here before may be gone by now.
  const looking = useRef(begin.viewer > 0);
  useEffect(() => {
    if (!looking.current || !shown) return;
    looking.current = false;
    if (viewing && at < 0) { setViewing(false); setCurrent(0); }
  }, [shown, viewing, at]);

  const picking = selecting || picked.size > 0;
  const pick = useCallback((i: number, how: How) => {
    if (!shown) return;
    const id = shown.id[i];
    const a = how === "range" && anchor.current ? order.indexOf(placeOf(shown, anchor.current)) : -1, b = order.indexOf(i);
    setCurrent(id);
    if (a >= 0) {
      setPicked((p) => { const n = new Set(p); for (const k of order.subarray(Math.min(a, b), Math.max(a, b) + 1)) n.add(shown.id[k]); return n; });
      return;
    }
    anchor.current = id;
    setPicked((p) => { const n = new Set(p); if (!n.delete(id)) n.add(id); return n; });
  }, [shown, order]);
  const many = useCallback((l: Iterable<number>, on: boolean) => {
    if (!shown) return;
    setPicked((p) => { const n = new Set(p); for (const i of l) if (on) n.add(shown.id[i]); else n.delete(shown.id[i]); return n; });
  }, [shown]);
  const all = useMemo(() => picking && !!shown && order.length > 0 && picked.size >= order.length && order.every((i) => picked.has(shown.id[i])), [picking, shown, order, picked]);
  const press = useCallback((i: number) => { if (picking) pick(i, "toggle"); else open(i); }, [picking, pick, open]);
  const compare = useCallback((i: number) => { if (picking) pick(i, "toggle"); else if (shown) setAsk({ do: "twins", id: shown.id[i] }); }, [picking, pick, shown]);
  const move = useCallback((i: number) => { if (shown) setCurrent(shown.id[i]); }, [shown]);

  // The locked album closes by itself too. Then nothing of it stays on the screen.
  useEffect(() => { onScreen(locked && vault.open); return () => onScreen(false); }, [locked, vault.open]);
  const wasOpen = useRef(false);
  useEffect(() => {
    if (wasOpen.current && !vault.open) {
      setKnown((k) => (k?.at === "locked" ? null : k));
      if (locked) {
        setViewing(false);
        setInfo(false);
        setEditing(false);
        setPicked(none);
        setSelecting(false);
        setCurrent(0);
        setQuery("");
        setMenuFor(null);
        setBrowse(null);
        setAsk((a) => (a?.do === "settings" ? a : null));
      }
    }
    wasOpen.current = vault.open;
  }, [vault.open, locked]);

  const clear = useCallback(() => { setPicked(none); setCurrent(0); setSelecting(false); }, []);

  // Changing things

  const favourite = useCallback((ids: number[], on: boolean) => {
    const change = (on: boolean) => setHearts((f) => { const n = new Set(f); for (const id of ids) if (on) n.add(id); else n.delete(id); return n; });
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

  leave.current = () => { go({ at: "all" }, true); say("That album is no longer there"); };

  /** They are in the locked or a private album now. */
  const away = (ids: number[]) => {
    if (viewing && ids.includes(current)) onward();
    hide(ids);
    setPicked(none);
    setSelecting(false);
    refresh();
  };
  const unlock = async (ids: number[]) => {
    hide(ids);
    setPicked(none);
    setSelecting(false);
    try {
      const { removed } = await api.takeOut(apart as Apart, ids);
      if (removed) say({ title: `Took ${files(removed)} out of ${locked ? "the locked album" : home}`, description: `Everyone can see ${removed === 1 ? "it" : "them"} in the library again` });
    } catch (e) { fail(e); }
    refresh();
  };

  // Moved to the trash because another copy stays.
  const doubles = (ids: number[], left = 0) => {
    const kept = left ? `${files(left)} stayed: edited, or not quite the same` : undefined;
    if (!ids.length) { if (kept) say({ title: "Nothing was moved to the trash", description: kept }); return; }
    hide(ids);
    const away = new Set(ids);
    setPicked((p) => new Set([...p].filter((id) => !away.has(id))));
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

  const turn = async (ids: number[], turn: 1 | 3) => {
    try {
      const { before, making } = await api.turn(ids, turn);
      if (making) makes();
      await loadLibrary();
      if (!before.length) { say("These files cannot be turned"); return; }
      say({ title: `Turned ${files(before.length)}`, description: making ? `${making === 1 ? "The video shows" : "Videos show"} it once the new version is made` : undefined, duration: 10_000, action: { label: "Undo", onClick: () => void choose(before) } });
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
      if (mod && e.key === "a" && shown) { e.preventDefault(); many(order, true); }
      else if (mod || e.altKey) return;
      else if (e.key === "/") { e.preventDefault(); search.current?.focus(); }
      else if (e.key === "?") setAsk({ do: "keys" });
      else if (e.key === "+" || e.key === "=") toZoom(zoom + 1);
      else if (e.key === "-") toZoom(zoom - 1);
      else if (e.key === "Escape") clear();
      else if (e.key === "F2" && view.at !== "trash" && (picked.size === 1 || !picked.size && current)) { e.preventDefault(); rename(picked.size ? [...picked][0] : current); }
      else if (e.key.toLowerCase() === "r" && picked.size && view.at !== "trash") void turn([...picked], e.shiftKey ? 3 : 1);
      else if (e.key === "Delete" && apart) { if (picked.size) setAsk({ do: "erase", ids: [...picked] }); }
      else if (e.key === "Delete" && view.at !== "trash") void discard([...picked]);
      else if (e.key === "f" && picked.size && view.at !== "trash" && !apart) favourite([...picked], ![...picked].every((id) => favourites.has(id)));
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, [viewing, ask, shown, order, picked, current, favourites, view, apart, clear, discard, favourite, many, zoom, toZoom]);

  // Uploading

  const into = view.at === "albums" ? view.name : "";
  const upload = (l: File[]) => {
    if (view.at === "albums" && !into) say("This album is still loading. Try again in a moment."); // or they would not get into it
    else if (locked && vault.pin === false) say("Choose a PIN first");
    else add(l, into, { locked, own });
  };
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
      void dropped(e.dataTransfer).then((l) => { if (l.length) upload(l); else say("There were no photos or videos in that"); }, fail);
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
    lib: shown!, i, studio: studio && view.at !== "trash" && !apart, changes, trashed: view.at === "trash", apart: home,
    onHide: () => setAsk({ do: "pick", kind: "private", ids: [current] }),
    onLock: () => { if (apart) { onward(); void unlock([current]); } else setAsk({ do: "lock", ids: [current] }); },
    favourite: favourites.has(current), onFavourite: () => favourite([current], !favourites.has(current)),
    onAdd: (kind: Kind) => setAsk({ do: "pick", kind, ids: [current] }),
    onTake: (kind: Kind, id: number) => void take(kind, id, [current]),
    onGo: (kind: Kind, g: Group) => { leave(); go({ at: kind, id: g.id, name: g.name }); },
    onAutomatic: (name: string) => { leave(); go({ at: "automatic", name }); },
    copied, onCopyLook: (r: Recipe) => { setCopied(r); say("Copied. Open or select other photos to paste it."); }, onPaste: () => void paste([current]), onTurn: (way: 1 | 3) => void turn([current], way),
    onDate: () => setAsk({ do: "date", ids: [current] }),
    onVersion: (edit: number) => void choose([{ file: current, edit }]),
    onFinal: user.admin && !apart ? (name: string) => setAsk({ do: "final", id: current, name }) : undefined,
    onTrash: () => { if (apart) { setAsk({ do: "erase", ids: [current] }); return; } onward(); void discard([current]); },
    onRestore: () => { onward(); hide([current]); void restore([current]); },
    onShare: () => setAsk({ do: "share", ids: [current] }), onConvert: () => setAsk({ do: "convert", ids: [current] }),
    onFile: (id: number) => {
      if (apart && placeOf(shown!, id) >= 0) { setCurrent(id); if (!viewing) setPicked(new Set([id])); return; }
      const i = placeOf(lib!, id);
      if (i < 0) { say("That file is no longer in the library"); refresh(); return; }
      if (apart || !order.includes(i)) { // leave what hides it
        if (viewing) { setView({ at: "all" }); setQuery(""); } else go({ at: "all" });
        setKind("0");
        setFilters(everything);
        setPicked(none);
      }
      setCurrent(id);
      if (!viewing) setPicked(new Set([id]));
    },
  });
  const details = shown && at >= 0 && detailsOf(at, current, () => {}, onward);
  const one = phone && !viewing && shown && picked.size === 1 ? placeOf(shown, chosen[0]) : -1;
  const shut = () => setInfo(false);
  if (info && !viewing && one < 0) setInfo(false); // the file went away

  const inOrder = (ids: number[]) => { const s = new Set(ids); return ids.length > 1 ? Array.from(order, (i) => shown!.id[i]).filter((id) => s.has(id)) : ids; };
  const act = (what: Act, ids: number[]) => {
    const i = placeOf(shown!, ids[0]);
    if (what === "open") open(i);
    else if (what === "edit") { clear(); open(i); setEditing(true); }
    else if (what === "share" || what === "convert" || what === "compress" || what === "lock") setAsk({ do: what, ids: inOrder(ids) });
    else if (what === "name") rename(ids[0]);
    else if (what === "date") setAsk({ do: "date", ids });
    else if (what === "zip") void zip(inOrder(ids));
    else if (what === "favourite") favourite(ids, !ids.every((id) => favourites.has(id)));
    else if (what === "album" || what === "tag") setAsk({ do: "pick", kind: `${what}s`, ids });
    else if (what === "select") { anchor.current = ids[0]; setPicked(new Set(ids)); }
    else if (what === "join" || what === "erase") setAsk({ do: what, ids });
    else if (what === "paste") void paste(ids);
    else if (what === "left" || what === "right") void turn(ids, what === "right" ? 1 : 3);
    else if (what === "twins") setAsk({ do: "twins", id: ids[0] });
    else if (what === "hide") setAsk({ do: "pick", kind: "private", ids });
    else if (what === "take" && (view.at === "albums" || view.at === "tags")) { setPicked(none); void take(view.at, view.id, ids); }
    else if (what === "trash") void discard(ids);
    else if (what === "unlock") void unlock(ids);
    else if (what === "restore") { hide(ids); setPicked(none); void restore(ids); }
  };
  const showMenu = (ids: number[], at: { x: number; y: number; width?: number; height?: number }, from: HTMLElement) =>
    setMenuFor((m) => ({ n: (m?.n ?? 0) + 1, ids, at: { x: at.x, y: at.y, width: at.width ?? 0, height: at.height ?? 0 }, from })); // a DOMRect cannot be spread
  const fileMenu = () => {
    const { ids } = menuFor!, kinds = ids.slice(0, 500).map((id) => shown!.k[placeOf(shown!, id)]); // enough to know what fits
    return (
      <Suspense>
        <FileMenu key={menuFor!.n} {...menuFor!} kinds={kinds} liked={ids.every((id) => favourites.has(id))} trashed={view.at === "trash"} apart={home} admin={user.admin}
          pastes={!!copied && kinds.includes(1)} joins={ids.length > 1 && ids.length <= AT_ONCE && kinds.every((k) => k === 2)} twin={ids.length === 1 && doubled.has(ids[0])} group={view.at === "albums" || view.at === "tags" ? view.name : ""} clips={!!status?.convert}
          studio={studio && !apart && ids.length <= AT_ONCE} onAct={act} onClose={(n) => setMenuFor((m) => (m?.n === n ? null : m))} />
      </Suspense>
    );
  };

  // Pressing the button of an open menu closes it on the way down. It must not open again on the way up.
  const was = useRef<typeof browse>(null);

  const searching = !!query.trim(), waste = trash && view.at === "trash" ? trash.id.filter((id) => !gone.has(id)) : [], bare = view.at === "all" && !searching && !narrowed;
  const name = searching ? `“${query.trim()}”` : "name" in view ? view.name : view.at === "folder" ? view.folder.split("/").pop() : view.at === "trash" ? "Trash" : view.at === "favourites" ? "Favourites" : locked ? "Locked album" : "All files";
  const zooms = (
    <div className="zoom" role="group" aria-label="Picture size">
      <Button look="icon" aria-label="Smaller pictures" title="Smaller pictures (-)" disabled={!zoom} onClick={() => toZoom(zoom - 1)}><MagnifyingGlassMinusIcon /></Button>
      <Button look="icon" aria-label="Larger pictures" title="Larger pictures (+)" disabled={zoom === SIZES.length - 1} onClick={() => toZoom(zoom + 1)}><MagnifyingGlassPlusIcon /></Button>
    </div>
  );
  const title = (!!lib?.id.length || view.at === "trash" || apart) && (
    <div className={bare ? "title bare" : "title"}>
      {!bare && <><h1>{own > 0 && <EyeSlashIcon aria-label="Private" />}{name}</h1><p>{files(order.length)}{total > 0 && `, ${bytes(total)}`}</p></>}
      {!bare && <div className="does">
        {view.at !== "trash" && order.length > 0 && <Button look="small soft" onClick={() => setAsk({ do: "zip", ids: Array.from(order, (i) => shown!.id[i]), name: searching ? query.trim() : name! })}><DownloadSimpleIcon />Download all</Button>}
        {view.at === "trash" && user.admin && waste.length > 0 && <Button look="small soft" onClick={() => setAsk({ do: "erase", ids: waste, all: true })}><TrashIcon />Empty trash</Button>}
        {locked && <Button look="small soft" onClick={closeLocked}><LockIcon />Lock</Button>}
        {"id" in view && !searching && <>
          {view.at === "albums" && <Button look="small" onClick={() => setAsk({ do: "share", album: view.id, name: view.name })}>Share</Button>}
          <Button look="small" onClick={() => setAsk({ do: "rename", kind: view.at, id: view.id, name: view.name })}>Rename</Button>
          {groups[view.at].find((g) => g.id === view.id)?.mine && <Button look="small" onClick={() => setAsk({ do: "remove", kind: view.at, id: view.id, name: view.name })}>Delete {view.at === "tags" ? "tag" : "album"}</Button>}
        </>}
      </div>}
      <div className="kinds">
        <Switch label="Show" value={kind} onChange={setKind} items={kinds} />
        {!phone && zooms}
        <button id="rail-sort" className="btn sort" data-on={narrowed > 0 || undefined} aria-haspopup="dialog" aria-expanded={browse === "sort"} aria-label={`Sort and filter. ${ways[sort.by].name}, ${ways[sort.by].said[Number(sort.up)].toLowerCase()}${narrowed ? `, ${narrowed === 1 ? "1 filter" : `${narrowed} filters`}` : ""}`}
          onPointerDown={() => { was.current = browse; }} onClick={() => { if (was.current !== "sort") setBrowse("sort"); was.current = null; }}>
          <FunnelSimpleIcon /><span>{ways[sort.by].said[Number(sort.up)]}</span>{narrowed > 0 && <b>{narrowed}</b>}
        </button>
      </div>
    </div>
  );

  const retry = () => again.current();
  const empty = !shown ? null
    : searching && trouble.search ? <Lost title="The search did not work" why={trouble.search} onAgain={retry} />
    : within === undefined ? trouble[group || view.at] ? <Lost title="This did not load" why={trouble[group || view.at]} onAgain={retry} /> : null
    : searching ? <Note title="Nothing matches">Try part of a file name, a description, a folder or a tag, or a date such as March 2021.</Note>
    : locked && !vault.lib?.id.length ? <Note title="Your locked album is empty">Upload here, or choose Move to locked album in the menu of a file.</Note>
    : own && !shown.id.length ? <Note title="This private album is empty">Upload here, or choose Move to private album in the menu of a file. Only you see it.</Note>
    : lib?.id.length === 0 && !apart && status?.scanning ? <Note title="Scanning your folder">{status.found.toLocaleString("en")} files so far</Note>
    : view.at === "trash" && !trash?.id.length ? <Note title="The trash is empty" />
    : lib?.id.length === 0 && !apart ? <Note title="No photos or videos yet">Drop some here, or put them in your media folder.</Note>
    : narrowed ? <Note title="No file fits your filters"><Button look="soft" onClick={() => setFilters(everything)}>Clear filters</Button></Note>
    : kind !== "0" ? <Note title={kind === "1" ? "No photos here" : "No videos here"}>Choose All to see everything.</Note>
    : view.at === "favourites" ? <Note title="No favourites yet">Press the heart on a file.</Note>
    : view.at === "albums" ? <Note title="This album is empty">Upload here, or select files in the library and choose Album.</Note>
    : <Note title="Nothing here" />;

  const lists = { view, groups, automatic, lib, projects, onGo: go, onLink: (link: Share) => setAsk({ do: "share", link }), onInlet: (link?: Inlet) => setAsk({ do: "inlet", link }), onPrivate: () => setAsk({ do: "private" }), onAlbum: () => setAsk({ do: "album" }) };
  const tab = (label: string, icon: ReactNode, v: "all" | "favourites" | "trash" | "locked") => (
    <button className="tab" aria-label={label} aria-current={view.at === v || undefined} onClick={() => go({ at: v })}>{icon}</button>
  );
  const menu = (label: string, icon: ReactNode, what: NonNullable<typeof browse>, here = false) => (
    <button id={`rail-${what}`} className="tab" aria-label={label} aria-haspopup="dialog" aria-expanded={browse === what} aria-current={here || undefined}
      onPointerDown={() => { was.current = browse; }} onClick={() => { if (was.current !== what) setBrowse(what); was.current = null; }}>{icon}</button>
  );

  const dialogs = ask && (
    <Suspense>
      <Dialogs ask={ask} user={user} lib={shown!} groups={groups} status={status} onClose={() => setAsk(null)} onBackup={() => setAsk({ do: "backup" })} onKeys={() => setAsk({ do: "keys" })}
        phone={phone} all={lib ?? shown!} twins={twins} onReview={() => setAsk({ do: "twins" })} onLook={loadTwins} onAutomatic={loadAutomatic} onTrashed={doubles} onCompressed={clear} onFinal={finalized} onDated={() => { loadGroups(); return loadLibrary(); }}
        onChanged={loadGroups} onScanned={(s) => { setStatus(s); refresh(); }}
        onRenamed={(name) => { setView((v) => ("id" in v ? { ...v, name } : v)); loadGroups(); }}
        onRemoved={() => { go({ at: view.at === "tags" ? "all" : "shelf" }, true); refresh(); }}
        apart={apart} onMade={(at, g) => { loadGroups(); go({ at, id: g.id, name: g.name }); }} onLocked={away}
        onErased={(ids) => {
          const next = viewing && ids.includes(current);
          if (next) onward();
          hide(ids);
          setPicked(none);
          if (!next && !viewing) setCurrent(0);
          refresh();
        }} />
    </Suspense>
  );

  const lost = !shown && (view.at === "trash" ? trouble.trash : locked ? vault.why : own ? trouble.private : error);
  const more = <Button look="icon" aria-label="More" aria-haspopup="menu" disabled={!picked.size} onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); showMenu(chosen, r, e.currentTarget); }}><DotsThreeIcon /></Button>;
  const selectAll = picking && order.length > 0 && <Button className="every" look="small" aria-label={all ? "Unselect all" : "Select all"} title={all ? "Unselect all" : "Select all"} onClick={() => many(order, !all)}><ListChecksIcon /><span>{all ? "Unselect all" : "Select all"}</span></Button>;

  return (
    <>
      <div className={picking ? "app selecting" : "app"} {...drag}>
        <main>
          {locked && !vault.open ? <Suspense><Door /></Suspense>
            : shelf && lib ? <Suspense><Albums groups={groups} read={groups !== unread} lib={lib} find={query.trim()} onGo={go} onAlbum={() => setAsk({ do: "album" })} onPrivate={() => setAsk({ do: "private" })} /></Suspense>
            : lost ? <Lost title={view.at === "trash" ? "The trash did not load" : locked ? "The locked album did not load" : own ? "The album did not load" : "The library did not load"} why={lost} onAgain={retry} />
            : shown && <Grid lib={shown} order={order} heads={headings} current={at} picked={picked} favourites={favourites} twins={doubled} zoom={zoom} onZoom={toZoom} place={listOf(now.current)} start={start} ready={ready} where={where} onRest={note} onMany={many}
                onPress={press} onPick={pick} onTwin={compare} onOpen={open} onMove={move}
                onMenu={(i, at, from) => { const id = shown.id[i]; showMenu(picked.has(id) ? chosen : [id], at, from); }} tags={view.at !== "trash" && !apart} onTag={(g) => go({ at: "tags", id: g.id, name: g.name })} onAutomatic={(name) => go({ at: "automatic", name })} empty={empty} title={title} beside={bare && !phone} />}
        </main>
        <header className="head">
          <strong className="brand"><Mark /><span>Storedit</span></strong>
          <label className="search float">
            <MagnifyingGlassIcon aria-hidden />
            <input ref={search} type="search" aria-label={shelf ? "Find an album" : "Search names, descriptions, folders, tags and dates"} placeholder={shelf ? "Find an album" : apart ? "Search" : lib ? `Search ${files(lib.id.length)}` : "Search"} value={query} onChange={(e) => setQuery(e.target.value)} />
            {query ? <Button look="small icon" aria-label="Clear search" onClick={() => { setQuery(""); search.current?.focus(); }}><XIcon /></Button> : <kbd aria-hidden>/</kbd>}
          </label>
          <div className="mine">
            {status?.scanning && !!lib?.id.length && <span className="spin" role="status" aria-label="Checking for changes" title="Checking for changes" />}
            <Button look="solid" onClick={() => chooser.current?.click()}><UploadSimpleIcon />Upload</Button>
            <Button className="me" aria-label="Settings" title="Settings" onClick={() => setAsk({ do: "settings" })}>{user.name.slice(0, 1)}</Button>
          </div>
          <Chooser input={chooser} accept={ACCEPT} onFiles={upload} />
        </header>
        {!phone && (
          <nav className="rail float" aria-label="Library">
            {tab("All files", <ImagesIcon />, "all")}
            {tab("Favourites", <HeartStraightIcon />, "favourites")}
            <button className="tab" aria-label="Albums" aria-current={shelf || view.at === "albums" || own > 0 || undefined} onClick={() => go({ at: "shelf" })}><FolderStarIcon /></button>
            {menu("Folders", <FolderIcon />, "folders", view.at === "folder")}
            {menu("Tags", <TagIcon />, "tags", view.at === "tags" || view.at === "automatic")}
            {menu("Links", <LinkIcon />, "links")}
            {studio && menu("Studio", <FilmStripIcon />, "studio")}
            <hr />
            {tab("Locked album", <LockIcon />, "locked")}
            {tab("Trash", <TrashIcon />, "trash")}
            <StorageRing fresh={lib} />
          </nav>
        )}
        {phone && !picking && (
          <Dock>
            <nav className="float" aria-label="Library">
              {tab("All files", <ImagesIcon />, "all")}
              {tab("Favourites", <HeartStraightIcon />, "favourites")}
              {menu("Albums, folders and tags", <FolderStarIcon />, "lists", shelf || "id" in view || view.at === "folder" || view.at === "automatic")}
              {menu("More", <ListIcon />, "more", view.at === "trash" || locked)}
            </nav>
            <Button look="solid" aria-label="Upload" onClick={() => chooser.current?.click()}><PlusIcon /></Button>
          </Dock>
        )}
        {picking && (
          <div className="actions float" role="toolbar" aria-label="Selected files">
            {phone ? <Chosen lib={shown!} one={one} picked={picked} sizes={known?.d ?? null} onInfo={() => setInfo(true)} all={selectAll} /> : <strong>
              <span className="pile">{chosen.slice(-3).map((id) => { const i = placeOf(shown!, id); return i >= 0 && <img key={id} src={thumb(shown!, i)} alt="" />; })}</span>
              {picked.size.toLocaleString("en")} selected
            </strong>}
            {!phone && selectAll}
            {view.at === "trash" ? <>
              <Button aria-label="Restore" disabled={!picked.size} onClick={() => { hide(chosen); setPicked(none); void restore(chosen); }}><ArrowCounterClockwiseIcon /><span>Restore</span></Button>
              {user.admin && <Button aria-label="Delete forever" disabled={!picked.size} onClick={() => setAsk({ do: "erase", ids: chosen })}><TrashIcon /><span>Delete forever</span></Button>}
            </> : apart ? <>
              <Button aria-label="Take out" disabled={!picked.size} onClick={() => act("unlock", chosen)}><LockOpenIcon /><span>Take out</span></Button>
              <Button aria-label="Convert" disabled={!picked.size} onClick={() => act("convert", chosen)}><ArrowsClockwiseIcon /><span>Convert</span></Button>
              <Button aria-label="Delete forever" disabled={!picked.size} onClick={() => act("erase", chosen)}><TrashIcon /><span>Delete</span></Button>
              {more}
            </> : <>
              <Button aria-label={allLiked ? "Unfavourite" : "Favourite"} data-liked={allLiked || undefined} disabled={!picked.size} onClick={() => act("favourite", chosen)}><HeartStraightIcon /><span>Favourite</span></Button>
              <Button aria-label="Album" disabled={!picked.size} onClick={() => act("album", chosen)}><FolderStarIcon /><span>Album</span></Button>
              <Button aria-label="Share" disabled={!picked.size} onClick={() => act("share", chosen)}><LinkIcon /><span>Share</span></Button>
              {!phone && <Button aria-label="Convert" disabled={!picked.size} onClick={() => act("convert", chosen)}><ArrowsClockwiseIcon /><span>Convert</span></Button>}
              <Button aria-label="Trash" disabled={!picked.size} onClick={() => act("trash", chosen)}><TrashIcon /><span>Trash</span></Button>
              {more}
              {picked.size === 1 && !phone && (status?.convert || shown!.k[placeOf(shown!, chosen[0])] === 1) && <Button look="solid" onClick={() => act("edit", chosen)}><SlidersHorizontalIcon />Edit</Button>}
              {studio && picked.size > 1 && picked.size <= AT_ONCE && <Button asChild look="solid"><a href={`#/studio/new?media=${chosen.join()}`}><FilmStripIcon />Studio</a></Button>}
            </>}
            <Button look="icon" aria-label="Stop selecting" onClick={clear}><XIcon /></Button>
          </div>
        )}
        <div className={picking ? "trays up" : "trays"}><Working admin={user.admin} /><Uploads /></div>
        {over && <div className="drop" aria-hidden>Drop to upload{locked ? " to your locked album" : (into || own > 0) && ` to ${into || home}`}</div>}
      </div>
      {browse && (
        <Suspense>
          {phone && (browse === "lists" || browse === "more" || browse === "links")
            ? <PhoneBrowse key={browse} what={browse} {...lists} onClose={() => setBrowse((b) => (b === browse ? null : b))} more={{ onLinks: () => setBrowse("links"), trash: trash?.id.length ?? 0, onSelect: () => setSelecting(true), onSettings: () => setAsk({ do: "settings" }), onBackup: () => setAsk({ do: "backup" }) }} />
            : browse === "sort" ? <Sorting sort={sort} onSort={setSort} filters={filters} onFilters={setFilters} extra={extra} count={order.length} phone={phone} zoom={zooms} onClose={() => setBrowse((b) => (b === "sort" ? null : b))} />
            : browse !== "lists" && browse !== "more" && <Browse key={browse} section={browse} {...lists} onClose={() => setBrowse((b) => (b === browse ? null : b))} />}
        </Suspense>
      )}
      {viewing && details && (
        <Suspense>
          <Viewer {...details} order={order} phone={phone} onMove={move} onClose={close} onInfo={() => setInfo(true)} onKeys={() => setAsk({ do: "keys" })}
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
function Chosen({ lib, one, picked, sizes, onInfo, all }: { lib: Library; one: number; picked: ReadonlySet<number>; sizes: Details | null; onInfo: () => void; all: ReactNode }) {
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
      {all}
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

function Working({ admin }: { admin: boolean }) {
  const q = useJobs();
  return q.jobs.length > 0 && <Suspense><Work {...q} admin={admin} /></Suspense>;
}
