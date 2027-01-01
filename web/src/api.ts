import { withChanges, type Changes } from "./changes.ts";
import type { Recipe } from "./edit/recipe.ts";
import type { Settings } from "./squeeze.ts";
import type { Project as Timeline } from "./studio/project.ts";
import type { Medium } from "./studio/state.ts";

export interface Library {
  id: number[];
  /** Taken, unix seconds. Newest first. */
  t: number[];
  /** Width / height x 1000. */
  r: number[];
  /** 1 photo, 2 video. */
  k: number[];
  /** Tenths of a second. */
  d: number[];
  /** Position in dirs. */
  f: number[];
  v: number[];
  dirs: string[];
}

/** What sorting and filtering need beyond the library, in an order of its own. */
export interface Details {
  id: number[];
  /** Size in thousands of bytes. */
  s: number[];
  /** Position in types. */
  x: number[];
  /** Place among all names, in alphabetical order. */
  n: number[];
  types: string[];
  /** Each first letter, and the place of the first name that has it. */
  starts: { letter: string; at: number }[];
  /** Automatic tags: a bit for each of autos, which is empty while they are off. */
  a: number[];
  autos: string[];
}

/** Mine says whether this person may delete it. */
export interface Group { id: number; name: string; count: number; mine: boolean; /** The newest file of an album, for its picture, and what belongs in v of its address. */ cover?: number; v?: number }
/** Tags the server works out by itself. Left is how many videos it still has to read for them. */
export interface Automatic { on: boolean; left: number; tags: { name: string; count: number }[] }
export interface Version { id: number; by: string; made: number; recipe: Recipe }
export interface Choice { file: number; edit: number }
/** What a copy should be. The format sdr is H.264 made from HDR, at a quality of its own. Level goes from 1, high, to 3, small. Side is the short side of a video and the long side of a photo. Fit is in bytes. */
export interface Want { format: string; level?: number; side?: number; fit?: number }
export interface Conversion { video?: Want; photo?: Want; album?: string }
export interface Rule { id: number; kind: 1 | 2; over: number; make: Conversion }
/** A share link. Waiting lists the videos that are still being made ready. */
export interface Share { id: number; url: string; name: string; title: string; album: number; locked: boolean; ends: number; originals: boolean; by: string; made: number; views: number; count: number; first: number; waiting: number[]; /** Whether this person may change it. */ mine: boolean }
export interface Terms { name?: string; password?: string; ends?: number; originals?: boolean }
/** A link others send files with. They go to the library and album, or only to a private album. Into is the name of either. Most is in bytes, 0 for no limit. Files and bytes are what arrived. */
export interface Inlet { id: number; url: string; name: string; album: number; private: number; into: string; locked: boolean; ends: number; most: number; by: string; made: number; files: number; bytes: number; last: number; /** Whether this person made it. */ mine: boolean }
export interface InletTerms { name?: string; password?: string; ends?: number; most?: number; album?: number; private?: number }
/** What a passkey was made on, and the address it works at. */
export interface Passkey { id: number; name: string; site: string; made: number; used: number }
/** Something the server is making. Progress goes from 0 to 1 and is -1 while waiting. */
export interface Job { id: number; kind: "edit" | "copy" | "join" | "convert" | "compress" | "share" | "standin" | "studio"; file: number; edit: number; name: string; error?: string; progress: number; /** quick: frozen while a quick job runs. same: waits until its own video is compressed. */ held?: "quick" | "same" }
/** Waiting counts every job that has not failed. Only the first few are listed. Made goes up with each one that ends. */
export interface Queue { jobs: Job[]; waiting: number; paused: boolean; made: number }
/** How a file would come out. Like is 1 when it is the same. Lost says what it would not have any more. Why says what stands in the way. Picture is a JPEG with a piece of it before on the left and after on the right. */
export interface Trial { name: string; size: number; after?: number; seconds?: number; like?: number; lost?: string[]; why?: string }
export interface Related { id: number; name: string; size: number }
export interface Item {
  id: number; dir: string; name: string; size: number; kind: 1 | 2;
  w: number; h: number; durationMs: number; taken: number; type: string;
  favourite: boolean; uploaded: boolean; albums: Group[]; tags: Group[]; automatic: string[];
  /** The edit that is shown, 0 for none. The sizes above are what it looks like with it. */
  edit: number; recipe: Recipe; editable: boolean;
  /** Every edit ever saved, newest first. */
  history: Version[];
  original: { w: number; h: number; durationMs: number };
  /** What this was made from, and what was made from this. */
  source: Related | null; copies: Related[];
  /** When it is deleted from the trash by itself, or 0. */
  until: number; /** Whether someone set its date. */ dated: boolean; /** Its description. */ note: string;
  /** Whether it is in the locked or a private album of whoever asks. dir is then the name of that. */
  locked: boolean;
}
/** What only the file itself says. size is of an edited video, bits are a second, and taken is on the clock where it was taken, or 0. */
export interface Facts { size: number; codec: string; fps: number; hdr: boolean; bits: number; camera: string; taken: number; /** A photo that moves. */ live: boolean }
/** Files that are the same, or look it. In each group the one most worth keeping comes first, and files with the same number in sets are the same file. */
export interface Twins { checking: boolean; groups: { files: number[]; sets: number[]; sizes: number[] }[] }
export interface Project { id: string; name: string; updated: number; kind: "video" | "design"; mine: boolean }
export interface Status { layout: Layout; /** The time zone of files without a date of their own, or nothing before anyone chose. */ zone: string; files: number; added: number; removed: number; unreadable: number; ms: number; /** When it last looked for files, in unix seconds, or 0. */ checked: number; convert: boolean; encoder: string; /** The codecs that the graphics card can make. */ cards: string[]; /** Whether that card can be told to go faster or slower. */ paced: boolean; scanning: boolean; found: number; mode: "sandboxed" | "live"; readOnly: boolean; saveTo: SaveTo; /** Empty when it was not built for a release. */ version: string }
/** A disk the server keeps files on, in bytes. The one new files go to comes first. */
export interface Disk { used: number; free: number; total: number; media: boolean }
export type SaveTo = "data" | "media";
export interface User { id: number; name: string; admin: boolean }
/** Where someone is signed in. Name is empty if it is not known. Here is the one that asks. */
export interface Device { id: string; name: string; used: number; here: boolean }
export interface Imported {
  version: string; listed: number; copied: number; already: number; before: number; bytes: number; albums: number; inAlbums: number;
  tags: number; tagged: number; favourites: number; trashed: number; archived: number; described: number; liveParts: number;
  skipped: string[]; failed: string[]; warnings: string[]; stopped: boolean;
}
export interface Importing { running: boolean; step: string; done: number; total: number; bytes: number; totalBytes: number; result?: Imported; error?: string }
/** The cloud of the library backup. The secret key only goes to the server, never back. */
export interface Cloud { endpoint: string; region: string; bucket: string; folder: string; key: string }
/** How a library backup went. good: when all of it was last copied. */
export interface Mirrored { at: number; files: number; bytes: number; copied: number; sent: number; failed: number; failures: string[]; error?: string; stopped?: boolean; good: number }
/** folder: the server has one for a disk. away: that disk is not there. same: it is the disk the files are on. */
export interface Mirror {
  folder: boolean; away: boolean; same: boolean; free: number; disk: boolean; cloud: Cloud | null; locked: boolean; every: "" | "day" | "week"; next: number;
  last: { disk?: Mirrored; cloud?: Mirrored }; now: { to: "disk" | "cloud"; step: string; done: number; total: number; bytes: number; totalBytes: number } | null;
}
export interface Cutout { ready: boolean; busy: boolean; bytes: number; size: number; error: string }
export type Layout = "month" | "year" | "day" | "none";
export interface Session { user: User | null; setup?: boolean; /** Whether anyone has one. */ passkeys?: boolean }

/** What a request ends with when it fails. status is missing if there was no answer. */
export type Failed = Error & { status?: number };

/** Fired when the server no longer knows this visitor. */
export const SIGNED_OUT = "storedit-signed-out";

async function call(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
  let r: Response;
  try {
    r = await fetch(url, { method, signal, ...(body === undefined ? {} : typeof body === "string" || body instanceof Blob ? { body } : { body: JSON.stringify(body), headers: { "Content-Type": "application/json" } }) });
  } catch (e) {
    if (signal?.aborted) throw e;
    throw new Error("The server cannot be reached.");
  }
  if (r.ok) return r;
  if (r.status === 401) dispatchEvent(new Event(SIGNED_OUT));
  throw Object.assign(new Error((await r.text()).trim() || `The server answered ${r.status}.`), { status: r.status });
}
const get = async <T>(url: string, signal?: AbortSignal): Promise<T> => (await call("GET", url, undefined, signal)).json();
const post = async <T>(url: string, body: unknown = {}): Promise<T> => (await call("POST", url, body)).json();
const put = async <T>(url: string, body: unknown): Promise<T> => (await call("PUT", url, body)).json();
const run = async (method: string, url: string, body?: unknown): Promise<void> => { await call(method, url, body); };

/** Albums and tags work the same way. */
export type Kind = "albums" | "tags";
/** So do private albums, as far as their names go. */
export type Shelf = Kind | "private";
/** Where files are kept that only one person sees: the locked album, or a private one by its number. */
export type Apart = "locked" | `private/${number}`;

/** The date of a file before it was changed. own is the one the file itself gives, or null if it was still shown. */
export interface Dated { id: number; taken: number; own: number | null }

let held: { tag: string; lib: Library } | null = null; // the library as it was last fetched

/** Copies of the database, newest first. error: why the last try failed. */
export interface Copies { copies: { name: string; made: number; size: number; why: "" | "update" | "restore" }[]; error?: string }

export const api = {
  session: () => get<Session>("/api/session"),
  signIn: (name: string, password: string) => post<Session>("/api/session", { name, password }),
  setup: (code: string, name: string, password: string) => post<Session>("/api/setup", { code, name, password }),
  signOut: () => run("DELETE", "/api/session"),
  password: (old: string, next: string) => run("PUT", "/api/password", { old, new: next }),
  people: () => get<User[]>("/api/people"),
  addPerson: (name: string, password: string, admin: boolean) => post<User>("/api/people", { name, password, admin }),
  /** Fails with 409 if they have locked files, unless those may go too. */
  removePerson: (id: number, locked = false) => run("DELETE", `/api/people/${id}${locked ? "?locked=delete" : ""}`),
  changePerson: (id: number, name: string, admin: boolean) => run("PATCH", `/api/people/${id}`, { name, admin }),
  /** What signing in with a passkey starts with. */
  passkeyStart: () => post<{ challenge: string }>("/api/passkey/start"),
  passkeyIn: (answer: object) => post<Session>("/api/passkey", answer),
  passkeys: () => get<Passkey[]>("/api/passkeys"),
  newPasskey: (password: string) => post<{ challenge: string; user: string; have: string[] }>("/api/passkeys/start", { password }),
  addPasskey: (answer: object) => run("POST", "/api/passkeys", answer),
  removePasskey: (id: number) => run("DELETE", `/api/passkeys/${id}`),
  devices: () => get<Device[]>("/api/devices"),
  /** Signs out one device, or all but this one. */
  removeDevice: (id?: string) => run("DELETE", id ? `/api/devices/${id}` : "/api/devices"),
  resetPerson: (id: number, password: string) => run("PUT", `/api/people/${id}/password`, { password }),
  importing: () => get<Importing>("/api/import/immich"),
  importImmich: (url: string, key: string) => run("POST", "/api/import/immich", { url, key }),
  stopImport: () => run("DELETE", "/api/import/immich"),
  /** With first only if there is none yet. */
  zone: (zone: string, first = false) => run("PUT", "/api/zone", { zone, first }),
  layout: (layout: Layout) => run("PUT", "/api/layout", { layout }),
  saveTo: (saveTo: SaveTo) => run("PUT", "/api/save-to", { saveTo }),

  library: async () => {
    const had = held;
    // index.html asks for the whole of it early. An answer from before signing in is thrown away.
    let r = had ? null : await fetch("/api/library").catch(() => null);
    if (!r?.ok) r = await call("GET", had ? `/api/library?since=${encodeURIComponent(had.tag)}` : "/api/library");
    const got = (await r.json()) as Library | Changes, whole = "gone" in got ? null : got;
    const tag = whole ? r.headers.get("ETag") ?? "" : (got as Changes).tag;
    if (held && held.tag === tag) return held.lib; // the same object, so nothing is drawn again
    const lib = whole ?? withChanges(had!.lib, got as Changes);
    held = tag ? { tag, lib } : null;
    return lib;
  },
  trashed: () => get<Library>("/api/trash"),
  details: () => get<Details>("/api/library/details"),
  status: () => get<Status>("/api/status"),
  storage: () => get<Disk[]>("/api/storage"),
  scan: () => post<Status>("/api/scan"),
  copies: () => get<Copies>("/api/copies"),
  makeCopy: () => post<Copies>("/api/copies"),
  mirror: () => get<Mirror>("/api/mirror"),
  setMirror: (v: { disk?: boolean; locked?: boolean; every?: Mirror["every"] }) => put<Mirror>("/api/mirror", v),
  setMirrorCloud: (v: Cloud & { secret: string }) => put<Mirror>("/api/mirror/cloud", v),
  dropMirrorCloud: async (): Promise<Mirror> => (await call("DELETE", "/api/mirror/cloud")).json(),
  startMirror: () => post<Mirror>("/api/mirror"),
  stopMirror: () => run("DELETE", "/api/mirror"),
  projects: () => get<Project[]>("/api/projects"),
  project: <T = Timeline>(id: string) => get<{ name: string; rev: number; kind: Project["kind"]; mine: boolean; body: T }>(`/api/projects/${id}?with=name`),
  saveProject: async (id: string, name: string, rev: number, body: string, kind: Project["kind"] = "video"): Promise<{ rev: number }> => (await call("PUT", `/api/projects/${id}?name=${encodeURIComponent(name)}&rev=${rev}&kind=${kind}`, body)).json(),
  /** Keeps a finished design in the library, in the folder Designs. */
  savePicture: async (name: string, picture: Blob): Promise<{ name: string; file: number }> => (await call("POST", `/api/studio/picture?name=${encodeURIComponent(name)}`, picture)).json(),
  removeProject: (id: string) => run("DELETE", `/api/projects/${id}`),
  sounds: () => get<Medium[]>("/api/studio/sounds"),
  studioMedia: (ids: number[]) => get<Medium[]>(`/api/studio/media?ids=${ids.join()}`),
  makeVideo: (v: { name: string; project: Timeline; words: Record<string, string>; side: number; codec: string }) => post<{ job: number }>("/api/studio/export", v),
  /** The model for removing backgrounds, which the server downloads when it is first asked for. */
  cutout: (s?: AbortSignal) => get<Cutout>("/api/cutout", s),
  getCutout: () => post<Cutout>("/api/cutout"),
  item: (id: number, s?: AbortSignal) => get<Item>(`/api/items/${id}`, s),
  facts: (id: number, s?: AbortSignal) => get<Facts>(`/api/items/${id}/facts`, s),
  /** For each file, by size and sample, the library file it already is (0 for none), and how much of it was sent before. At most 2,000 at once. */
  have: (l: { size: number; sample: string }[]) => post<{ file: number[]; offset: number[] }>("/api/uploads/have", l),
  search: (q: string, s?: AbortSignal) => get<number[]>(`/api/search?q=${encodeURIComponent(q)}`, s),

  edit: (id: number, r: Recipe) => post<{ edit: number; job?: number }>(`/api/items/${id}/edits`, r),
  copy: (id: number, r: Recipe) => post<{ file?: number; job?: number }>(`/api/items/${id}/copy`, r),
  frame: (id: number, at: number) => post<{ file: number }>(`/api/items/${id}/frame`, { at }),
  /** A lighter copy of the original, for browsers that cannot show it. Asking for it has it made. */
  lighter: (id: number, ask = false) => (ask ? post : get)<{ ready: boolean; making: boolean; error: string }>(`/api/items/${id}/light`),
  keyframe: (id: number, at: number) => get<{ at: number }>(`/api/items/${id}/key?at=${at}`),
  /** Makes the edited video the only file. The answer is the new file. */
  finalize: (id: number) => post<{ file: number }>(`/api/items/${id}/final`),
  choose: (set: Choice[]) => run("POST", "/api/edits", { set }),
  /** Quarter turns clockwise. Making is how many videos the server has to make for it. */
  turn: (ids: number[], turn: 1 | 2 | 3) => post<{ before: Choice[]; making: number }>("/api/edits/turn", { ids, turn }),
  paste: (ids: number[], look: Recipe) => post<{ before: Choice[] }>("/api/edits/paste", { ids, look }),
  join: (ids: number[]) => post<{ job: number }>("/api/join", { ids }),
  convert: (ids: number[], c: Conversion) => post<{ jobs: number }>("/api/convert", { ids, ...c }),
  /** Encodes a few moments to see. Stopping the request stops the work. */
  tryCompress: async (id: number, how: Partial<Settings>, s?: AbortSignal): Promise<Trial> => (await call("POST", `/api/compress/${id}`, how, s)).json(),
  compress: (ids: number[], how: Partial<Settings>) => post<{ jobs: number; left: { name: string; why: string }[] }>("/api/compress", { ids, ...how }),
  nameFile: (id: number, name: string) => call("PATCH", `/api/items/${id}`, { name }).then((r) => r.json() as Promise<{ name: string }>),
  note: (id: number, note: string) => call("PUT", `/api/items/${id}/note`, { note }).then((r) => r.json() as Promise<{ note: string }>),
  jobs: () => get<Queue>("/api/jobs"),
  dropJobs: () => run("DELETE", "/api/jobs"),
  pause: (paused: boolean) => run("PUT", "/api/jobs/pause", { paused }),
  rules: () => get<Rule[]>("/api/rules"),
  addRule: (r: Conversion & { over: number; existing: boolean }) => run("POST", "/api/rules", r),
  removeRule: (id: number) => run("DELETE", `/api/rules/${id}`),
  shares: () => get<Share[]>("/api/shares"),
  oneShare: (id: number) => get<Share>(`/api/shares/${id}`),
  share: (s: Terms & { ids?: number[]; album?: number }) => post<Share>("/api/shares", s),
  changeShare: (id: number, t: Terms) => call("PATCH", `/api/shares/${id}`, t).then((r) => r.json() as Promise<Share>),
  removeShare: (id: number) => run("DELETE", `/api/shares/${id}`),
  inlets: () => get<Inlet[]>("/api/inlets"),
  addInlet: (t: InletTerms) => post<Inlet>("/api/inlets", t),
  changeInlet: (id: number, t: InletTerms) => call("PATCH", `/api/inlets/${id}`, t).then((r) => r.json() as Promise<Inlet>),
  removeInlet: (id: number) => run("DELETE", `/api/inlets/${id}`),
  dropJob: (id: number) => run("DELETE", `/api/jobs/${id}`),

  locked: () => get<{ pin: boolean; open: boolean }>("/api/locked"),
  setPin: (old: string, pin: string) => run("PUT", "/api/locked/pin", { old, pin }),
  openLocked: (pin: string) => run("POST", "/api/locked/open", { pin }),
  stayOpen: () => run("PUT", "/api/locked/open"),
  /** Also gets there while the page is closing. If not, the server closes it by itself. */
  closeLocked: () => void fetch("/api/locked/open", { method: "DELETE", keepalive: true }).catch(() => {}),
  filesIn: (at: Apart, s?: AbortSignal) => get<Library>(`/api/${at}/files`, s),
  detailsIn: (at: Apart) => get<Details>(`/api/${at}/details`),
  searchIn: (at: Apart, q: string, s?: AbortSignal) => get<number[]>(`/api/${at}/search?q=${encodeURIComponent(q)}`, s),
  /** The answer counts the copies made from them too. */
  lock: (ids: number[]) => post<{ locked: number }>("/api/locked/add", { ids }),
  /** Moves files into a private album. A name that is new makes one. */
  hide: (to: { id: number } | { name: string }, ids: number[]) => post<Group & { moved: number }>("/api/private", { ...to, ids }),
  /** Back to the library. */
  takeOut: (at: Apart, ids: number[]) => post<{ removed: number }>(`/api/${at}/remove`, { ids }),
  eraseIn: (at: Apart, ids: number[]) => post<{ deleted: number }>(`/api/${at}/delete`, { ids }),

  groups: (kind: Shelf) => get<Group[]>(`/api/${kind}`),
  automatic: () => get<Automatic>("/api/automatic"),
  setAutomatic: (on: boolean) => run("PUT", "/api/automatic", { on }),
  automaticFiles: (name: string, s?: AbortSignal) => get<number[]>(`/api/automatic/${encodeURIComponent(name)}/files`, s),
  members: (kind: Kind, id: number, s?: AbortSignal) => get<number[]>(`/api/${kind}/${id}/files`, s),
  put: (kind: Kind, name: string, ids: number[] = []) => post<Group>(`/api/${kind}`, { name, ids }),
  take: (kind: Kind, id: number, ids: number[]) => run("POST", `/api/${kind}/${id}/remove`, { ids }),
  rename: (kind: Shelf, id: number, name: string) => run("PATCH", `/api/${kind}/${id}`, { name }),
  remove: (kind: Shelf, id: number) => run("DELETE", `/api/${kind}/${id}`),

  favourites: () => get<number[]>("/api/favourites"),
  favourite: (ids: number[], on: boolean) => run("POST", `/api/favourites/${on ? "add" : "remove"}`, { ids }),
  /** how: at a time, on a day, by seconds, from the name, or the file's own. */
  dates: (ids: number[], how: "at" | "day" | "by" | "name" | "own", value: number) => post<{ changed: number; missed: number; before: Dated[] }>("/api/dates", { ids, how, value }),
  datesBack: async (before: Dated[]) => { for (let k = 0; k < before.length; k += 20_000) await run("PUT", "/api/dates", { before: before.slice(k, k + 20_000) }); },
  /** The answer itself, to follow how much has arrived. */
  download: (url: string, s?: AbortSignal) => call("GET", url, undefined, s),
  /** Gets a zip ready to be downloaded from url. left is how many files could not be found. about says that size is a guess. */
  zip: (ids: number[], name = "") => post<{ url: string; files: number; left: number; size: number; about: boolean }>("/api/zip", { ids, name }),
  trash: (ids: number[]) => run("POST", "/api/trash", { ids }),
  restore: (ids: number[]) => run("POST", "/api/trash/restore", { ids }),
  duplicates: () => get<Twins>("/api/duplicates"),
  /** Moves the others to the trash. With identical, only those that are the same to the last byte. */
  keepOne: (keep: number, drop: number[], identical = false) => post<{ trashed: number[] }>("/api/duplicates/keep", { keep, drop, identical }),
  apart: (ids: number[]) => run("POST", "/api/duplicates/apart", { ids }),
  together: (ids: number[]) => run("POST", "/api/duplicates/together", { ids }),
  erase: (ids: number[]) => post<{ deleted: number[]; removed: number[] }>("/api/trash/delete", { ids }),
};

const places = new WeakMap<Library, Map<number, number>>();
/** Where a file is in the library, or -1. Quick, also for thousands in a row. */
export function placeOf(lib: Library, id: number) {
  let m = places.get(lib);
  if (!m) places.set(lib, m = new Map(lib.id.map((x, i) => [x, i])));
  return m.get(id) ?? -1;
}

// Browsers keep these for a year. made goes up when Storedit makes them in another way.
const made = "&made=2";
export const thumbOf = (id: number, v: number) => `/api/thumb/${id}?v=${v}${made}`;
export const thumb = (lib: Library, i: number) => thumbOf(lib.id[i], lib.v[i]);
export const preview = (lib: Library, i: number) => `/api/preview/${lib.id[i]}?v=${lib.v[i]}&made=3`;
export const original = (lib: Library, i: number) => `/api/file/${lib.id[i]}?v=${lib.v[i]}`;
/** The moving part of a live photo. */
export const motion = (lib: Library, i: number) => `/api/motion/${lib.id[i]}?v=${lib.v[i]}`;
/** Frames of a video in rows, for its seekbar. */
export const sheet = (lib: Library, i: number) => `/api/items/${lib.id[i]}/sheet?v=${lib.v[i]}${made}`;

// The day a camera showed has no time zone, so it is stored and shown as UTC.
const day = new Intl.DateTimeFormat("en-GB", { weekday: "long", day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
export const dayName = (t: number) => day.format(t * 1000);
// Over a day's pictures, this year goes without saying.
const near = new Intl.DateTimeFormat("en-GB", { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" });
const thisYear = new Date().getFullYear();
export const year = (t: number) => new Date(t * 1000).getUTCFullYear();
export const dayHead = (t: number) => (year(t) === thisYear ? near : day).format(t * 1000);
// On a phone the whole day does not fit beside how many there are.
const [nearShort, dayShorter] = [undefined, "numeric" as const].map((year) => new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "long", year, timeZone: "UTC" }));
export const dayHeadShort = (t: number) => (year(t) === thisYear ? nearShort : dayShorter).format(t * 1000);
// Beside other days there is only room for the date.
const [nearBeside, besides] = [undefined, "numeric" as const].map((year) => new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short", year, timeZone: "UTC" }));
export const dayBeside = (t: number) => (year(t) === thisYear ? nearBeside : besides).format(t * 1000);
const brief = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });
export const dayMark = (t: number) => (year(t) === thisYear ? brief : short).format(t * 1000);
const month = new Intl.DateTimeFormat("en-GB", { month: "short", timeZone: "UTC" });
export const monthName = (t: number) => month.format(t * 1000);
const short = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
export const dayShort = (t: number) => short.format(t * 1000);
/** The time zone of this device, such as Europe/Paris. */
export const hereZone = () => new Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
/** The day of a moment, on the clock here. Pictures keep the clock of where they were taken instead. */
export const dayHere = (t: number) => dayShort(t - new Date(t * 1000).getTimezoneOffset() * 60);
export const clock = (s: number) => {
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(Math.floor(s % 60)).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${x}` : `${m}:${x}`;
};
export const bytes = (n: number) => {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < 4) { n /= 1000; i++; }
  return `${n < 10 && i ? n.toFixed(1) : Math.round(n)} ${u[i]}`;
};
export const files = (n: number) => (n === 1 ? "1 file" : `${n.toLocaleString("en")} files`);
