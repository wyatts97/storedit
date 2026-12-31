// Where someone is in the library. It is kept in the browser's history, so that Back,
// Forward and a reload return to it, and coming back from the studio does too.
import type { View } from "./App.tsx";
import { everything, newest, type Filters, type Sort } from "./sorting.ts";

/** How far a list was scrolled: a file near the top and how much of its row was above, or y if that file is gone. */
export interface Top { id: number; off: number; y: number }
export interface Place {
  view: View; kind: string; sort: Sort; filters: Filters; query: string; top: Top | null;
  /** The file that is open, or 0. */
  viewer: number;
}
const home: Place = { view: { at: "all" }, kind: "0", sort: newest, filters: everything, query: "", top: null, viewer: 0 };

/** The end of the address for a view. An album goes by its number, as its name can change. */
export function toHash(v: View): string {
  if (v.at === "all") return "";
  if (v.at === "shelf") return "#/albums";
  if (v.at === "folder") return `#/folder/${v.folder.split("/").map(encodeURIComponent).join("/")}`;
  if (v.at === "automatic") return `#/automatic/${encodeURIComponent(v.name)}`;
  return "id" in v ? `#/${v.at}/${v.id}` : `#/${v.at}`;
}

export function toView(hash: string): View {
  const [, at, ...rest] = hash.split("/");
  try {
    if ((at === "favourites" || at === "trash" || at === "locked") && !rest.length) return { at };
    if (at === "albums" && !rest.length) return { at: "shelf" };
    const of = rest.map(decodeURIComponent).join("/");
    if (at === "folder" && of) return { at, folder: of };
    if (at === "automatic" && of) return { at, name: of };
    if ((at === "albums" || at === "tags" || at === "private") && Number(of) > 0) return { at, id: Number(of), name: "" };
  } catch { /* not one of ours */ }
  return { at: "all" };
}

/** Says whether two places show the same list. */
export const listOf = (p: Pick<Place, "view" | "kind" | "sort" | "filters" | "query">) => JSON.stringify([toHash(p.view), p.kind, p.sort, p.filters, p.query]);

/** The studio and designs have the same page, but look after themselves. */
export const elsewhere = () => /^#\/(studio|design)\//.test(location.hash);

let last: { user: number; place: Place } | null = null;

/** The place this entry of the history is for. */
export function here(user: number): Place {
  const s = history.state as typeof last;
  if (s?.place && s.user === user) return { ...home, ...s.place, filters: { ...everything, ...s.place.filters } };
  if (location.hash === "#/" && last?.user === user) return { ...last.place, viewer: 0 }; // the link back to the library
  return { ...home, view: toView(location.hash) };
}

/** Writes the place into this entry of the history, or into a new one. */
export function keep(user: number, place: Place, fresh = false) {
  if (elsewhere()) return;
  last = { user, place };
  const at = location.pathname + location.search + toHash(place.view);
  if (fresh) history.pushState(last, "", at);
  else try { history.replaceState(last, "", at); } catch { /* Safari takes only so many in a while */ }
}
