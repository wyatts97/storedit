import { Dialog } from "@ark-ui/react/dialog";
import { createListCollection, Listbox } from "@ark-ui/react/listbox";
import { Portal } from "@ark-ui/react/portal";
import { ArrowDownIcon, ArrowUpIcon, DownloadSimpleIcon, EyeSlashIcon, FolderStarIcon, PlusIcon, TagIcon, XIcon } from "./icons.tsx";
import { useEffect, useMemo, useState, type CSSProperties, type FormEvent } from "react";
import { api, bytes, clock, dayShort, files, placeOf, thumb, type Apart, type Group, type Library, type Shelf, type Status, type Twins, type User } from "./api.ts";
import type { Ask } from "./App.tsx";
import Compress from "./Compress.tsx";
import Dates from "./Dates.tsx";
import Convert from "./Convert.tsx";
import Duplicates from "./Duplicates.tsx";
import InletWindow from "./Inlet.tsx";
import { LockFiles } from "./Locked.tsx";
import { menuFirst } from "./player/index.tsx";
import { useAction } from "./forms.tsx";
import { follow } from "./jobs.ts";
import Keys from "./Keys.tsx";
import Backup from "./Backup.tsx";
import ShareWindow from "./Share.tsx";
import Settings from "./Settings.tsx";
import { Button, say } from "./ui.tsx";

interface Props {
  ask: Ask;
  user: User;
  groups: Record<Shelf, Group[]>;
  status: Status | null;
  lib: Library;
  phone: boolean;
  onClose: () => void;
  onChanged: () => void;
  onScanned: (s: Status) => void;
  onRenamed: (name: string) => void;
  onRemoved: () => void;
  onErased: (ids: number[]) => void;
  onLocked: (ids: number[]) => void;
  /** Where the files of lib are, if nobody else sees them. */
  apart: Apart | "";
  /** Shows an album that was just made. */
  onMade: (at: "albums" | "private", g: Group) => void;
  onBackup: () => void;
  onKeys: () => void;
  /** The whole library, whatever is shown. */
  all: Library;
  twins: Twins;
  onReview: () => void;
  onLook: () => void;
  onAutomatic: () => void;
  onCompressed: () => void;
  onFinal: (was: number, id: number) => Promise<void>;
  onDated: () => Promise<unknown>;
  /** Left is how many turned out not to be the same after all. */
  onTrashed: (ids: number[], left?: number) => void;
}

const wide: Partial<Record<Ask["do"], string>> = { settings: "880px", twins: "960px", keys: "760px" };
const word = { albums: "album", tags: "tag", private: "album" };

/** The small windows, loaded the first time one is opened. */
export default function Dialogs({ onClose, ...rest }: Props) {
  const { ask } = rest;
  const [open, setOpen] = useState(true);
  const p = { ...rest, onClose: () => setOpen(false) }; // taken away once it has faded out
  return (
    <Dialog.Root open={open} onEscapeKeyDown={menuFirst.onEscapeKeyDown} onOpenChange={(d) => { if (d.open || !menuFirst.stays()) setOpen(d.open); }} onExitComplete={onClose} initialFocusEl={ask.do === "settings" || ask.do === "compress" ? () => document.querySelector<HTMLElement>(".prefs [aria-current]") : undefined} lazyMount unmountOnExit>
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner className={ask.do === "settings" || ask.do === "compress" ? "full" : undefined}>
          <Dialog.Content className="float pop" style={ask.do in wide ? { "--wide": wide[ask.do] } as CSSProperties : undefined}>
            {ask.do === "pick" ? <Pick {...p} ask={ask} /> : ask.do === "settings" ? <Settings {...p} /> : ask.do === "backup" ? <Backup onClose={p.onClose} /> : ask.do === "keys" ? <Keys /> : ask.do === "twins" ? <Duplicates id={ask.id} lib={p.all} twins={p.twins} onTrashed={p.onTrashed} onChanged={p.onLook} onClose={p.onClose} /> : ask.do === "join" ? <Join {...p} ask={ask} />
              : ask.do === "convert" ? <Convert {...p} ids={ask.ids} /> : ask.do === "compress" ? <Compress ids={ask.ids} lib={p.lib} encoder={p.status?.encoder} cards={p.status?.cards} paced={p.status?.paced} phone={p.phone} locked={!!p.apart} onStarted={p.onCompressed} onClose={p.onClose} /> : ask.do === "zip" ? <Zip {...p} ask={ask} /> : ask.do === "date" ? <Dates ids={ask.ids} lib={p.lib} onDated={p.onDated} onClose={p.onClose} /> : ask.do === "lock" ? <LockFiles ids={ask.ids} sandboxed={p.status?.mode !== "live"} onLocked={p.onLocked} onClose={p.onClose} /> : ask.do === "share" ? <ShareWindow {...ask} onClose={p.onClose} /> : ask.do === "inlet" ? <InletWindow {...ask} groups={p.groups} onClose={p.onClose} /> : <Sure {...p} ask={ask} />}
            <Dialog.CloseTrigger className="btn icon shut" aria-label="Close"><XIcon /></Dialog.CloseTrigger>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}

/** Says how large the zip will be before it is downloaded. */
function Zip({ ask, onClose }: Props & { ask: Extract<Ask, { do: "zip" }> }) {
  const [z, setZ] = useState<Awaited<ReturnType<typeof api.zip>>>();
  const { run, error } = useAction();
  useEffect(() => { void run(async () => setZ(await api.zip(ask.ids, ask.name))); }, [ask]);
  const n = z?.files ?? ask.ids.length;
  return (
    <>
      <Dialog.Title>Download {n === 1 ? "1 file" : `all ${files(n)}`}?</Dialog.Title>
      <Dialog.Description>As one zip file. Edited files come as you see them.</Dialog.Description>
      <div className="body stack">
        <div className="parcel" role="status">
          <DownloadSimpleIcon />
          <span><strong>{ask.name}.zip</strong><small>{z ? `${z.about ? "About " : ""}${bytes(z.size)}` : error ? "" : "Working out the size…"}</small></span>
        </div>
        {!!z?.left && <p>{files(z.left)} could not be found and {z.left === 1 ? "is" : "are"} left out.</p>}
        {error}
      </div>
      <div className="foot">
        <Dialog.CloseTrigger className="btn">Cancel</Dialog.CloseTrigger>
        {z ? <Button asChild look="solid"><a href={z.url} download onClick={onClose}><DownloadSimpleIcon />Download</a></Button> : <Button look="solid" disabled>Download</Button>}
      </div>
    </>
  );
}

/** Puts videos in order and joins them. They start from oldest to newest. */
function Join({ ask, lib, onClose }: Props & { ask: Extract<Ask, { do: "join" }> }) {
  const [l, setL] = useState(() => ask.ids.map((id) => placeOf(lib, id)).filter((i) => i >= 0).sort((a, b) => lib.t[a] - lib.t[b] || lib.id[a] - lib.id[b]));
  const { busy, run, error } = useAction();
  const swap = (k: number, to: number) => setL((l) => { const n = [...l]; [n[k], n[to]] = [n[to], n[k]]; return n; });
  return (
    <>
      <Dialog.Title>Join {l.length} videos</Dialog.Title>
      <Dialog.Description>Makes a new video, in this order.</Dialog.Description>
      <div className="body stack">
        <ol className="order">
          {l.map((i, k) => (
            <li key={lib.id[i]}>
              <img src={thumb(lib, i)} alt="" />
              <span>{dayShort(lib.t[i])}{lib.d[i] > 0 && <small>{clock(lib.d[i] / 10)}</small>}</span>
              <Button look="small icon" aria-label={`Move video ${k + 1} up`} disabled={k === 0} onClick={() => swap(k, k - 1)}><ArrowUpIcon /></Button>
              <Button look="small icon" aria-label={`Move video ${k + 1} down`} disabled={k === l.length - 1} onClick={() => swap(k, k + 1)}><ArrowDownIcon /></Button>
            </li>
          ))}
        </ol>
        {error}
        <Button look="solid" busy={busy} onClick={async () => { if (await run(() => api.join(l.map((i) => lib.id[i])))) { follow(); onClose(); } }}>Join</Button>
      </div>
    </>
  );
}

function Pick({ ask, groups, status, onClose, onChanged, onLocked }: Props & { ask: Extract<Ask, { do: "pick" }> }) {
  const [name, setName] = useState("");
  const { busy, run, error } = useAction();
  const typed = name.trim().replace(/\s+/g, " ");
  const own = ask.kind === "private", Icon = own ? EyeSlashIcon : ask.kind === "albums" ? FolderStarIcon : TagIcon;
  const collection = useMemo(() => {
    const low = typed.toLowerCase(), found = groups[ask.kind].filter((g) => g.name.toLowerCase().includes(low));
    const items: (Group & { fresh?: boolean })[] = typed && !found.some((g) => g.name.toLowerCase() === low) ? [...found, { id: 0, name: typed, count: 0, mine: true, fresh: true }] : found;
    return createListCollection({ items, itemToValue: (g) => g.name, itemToString: (g) => g.name });
  }, [groups, ask.kind, typed]);
  const put = async (to: string) => {
    if (!to) return;
    if (ask.kind === "private") {
      await run(async () => {
        const { name, moved } = await api.hide({ name: to }, ask.ids);
        onLocked(ask.ids);
        say({ title: `Moved ${files(ask.ids.length)} to ${name}`, description: moved > ask.ids.length ? `And ${files(moved - ask.ids.length)} made from ${ask.ids.length === 1 ? "it" : "them"}` : undefined });
        onClose();
      });
      return;
    }
    const kind = ask.kind;
    if (await run(() => api.put(kind, to, ask.ids))) {
      say(ask.kind === "albums" ? `Added ${files(ask.ids.length)} to ${to}` : `Tagged ${files(ask.ids.length)} “${to}”`);
      onChanged();
      onClose();
    }
  };
  return (
    <>
      <Dialog.Title>{own ? `Move ${files(ask.ids.length)} to a private album` : ask.kind === "albums" ? "Add to an album" : "Add a tag"}</Dialog.Title>
      {own && <Dialog.Description>Only you will see {ask.ids.length === 1 ? "it" : "them"}. {ask.ids.length === 1 ? "It leaves" : "They leave"} everyone’s library, albums and shared links.{status?.mode !== "live" && " Files in your media folder stay there, and are only hidden in Storedit."}</Dialog.Description>}
      <Listbox.Root className="body stack" collection={collection} value={[]} disabled={busy} onSelect={(d) => void put(d.value)}>
        <Listbox.Input className="input" autoFocus autoHighlight maxLength={80} value={name} onChange={(e) => setName(e.target.value)} aria-label={`Name of the ${word[ask.kind]}`} placeholder={groups[ask.kind].length ? "Find one, or name a new one" : `Name your first ${word[ask.kind]}`} />
        {error}
        <Listbox.Content className="list choices">
          {collection.items.map((g) => (
            <Listbox.Item key={g.name} item={g} className="item">
              {g.fresh ? <PlusIcon /> : <Icon />}<Listbox.ItemText>{g.fresh ? `Create “${g.name}”` : g.name}</Listbox.ItemText>{!g.fresh && <small>{g.count.toLocaleString("en")}</small>}
            </Listbox.Item>
          ))}
        </Listbox.Content>
      </Listbox.Root>
    </>
  );
}

function Sure({ ask, user, status, groups, apart, onClose, onChanged, onRenamed, onRemoved, onErased, onFinal, onMade }: Props & { ask: Extract<Ask, { do: "private" | "album" | "rename" | "remove" | "erase" | "name" | "final" }> }) {
  const { busy, run, error } = useAction();
  const fresh = ask.do === "private" || ask.do === "album";
  const dot = ask.do === "name" ? ask.name.lastIndexOf(".") : 0, names = ask.do === "rename" || ask.do === "name" || fresh;
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const name = String(new FormData(e.currentTarget).get("name") ?? "").trim();
    void run(async () => {
      if (ask.do === "private") {
        onMade("private", await api.hide({ name }, []));
      } else if (ask.do === "album") {
        const same = name.replace(/\s+/g, " ").toLowerCase();
        if (groups.albums.some((g) => g.name.toLowerCase() === same)) throw new Error("There is an album with that name already.");
        onMade("albums", await api.put("albums", name, []));
      } else if (ask.do === "rename") {
        await api.rename(ask.kind, ask.id, name);
        onRenamed(name);
      } else if (ask.do === "name") {
        await api.nameFile(ask.id, name + ask.name.slice(dot));
        onChanged();
      } else if (ask.do === "remove") {
        await api.remove(ask.kind, ask.id);
        onRemoved();
      } else if (ask.do === "final") {
        await onFinal(ask.id, (await api.finalize(ask.id)).file);
        say({ title: "The edit is now the only file", description: "The original is in the trash for 30 days" });
      } else if (apart) {
        const { deleted } = await api.eraseIn(apart, ask.ids), left = ask.ids.length - deleted;
        if (left > 0) say({ type: "error", title: `${files(left)} could not be deleted`, description: user.admin ? "The server log says why" : "Only an admin can delete files that came from the library. You can take them out instead.", duration: 10_000 });
        if (deleted) say(`Deleted ${files(deleted)}`);
        onErased(left ? [] : ask.ids);
      } else {
        const { deleted, removed } = await api.erase(ask.ids), left = ask.ids.length - deleted.length - removed.length;
        if (left > 0) say({ type: "error", title: `${files(left)} could not be deleted`, description: "The server log says why", duration: 10_000 });
        if (deleted.length || removed.length) say(deleted.length ? { title: `Deleted ${files(deleted.length)}`, description: removed.length ? `${files(removed.length)} removed from Storedit, still in the media folder` : undefined }
          : { title: `Removed ${files(removed.length)} from Storedit`, description: "Still in the media folder" });
        onErased([...deleted, ...removed]);
      }
      onClose();
    });
  };
  const text = ask.do === "private" ? { title: "New private album", about: "Only you can see it and what is in it. It has no PIN, and the files on the server are not encrypted.", yes: "Create" } : ask.do === "album" ? { title: "New album", about: "Everyone with an account here can see it.", yes: "Create" } : ask.do === "name" ? { title: "Rename file", yes: "Rename" } : ask.do === "rename" ? { title: `Rename ${word[ask.kind]}`, yes: "Rename" }
    : ask.do === "remove" ? { title: `Delete “${ask.name}”?`, about: ask.kind === "private" ? "Its files go back to the library, where everyone sees them. Upload links to it end." : "The files in it stay in your library.", yes: `Delete ${word[ask.kind]}` }
    : ask.do === "final" ? { title: "Finalize this edit?", about: `The edit you see becomes ${ask.name}. Other saved versions are deleted, and the original is deleted after 30 days in the trash.`, yes: "Finalize" }
    : { title: ask.all ? `Empty the trash?` : `Delete ${files(ask.ids.length)} forever?`, about: (ask.all ? `${ask.ids.length === 1 ? "The only file in it is" : `All ${files(ask.ids.length)} in it are`} deleted forever, including originals kept after compressing or finalizing. ` : "") + (apart && status?.mode === "live" ? "This cannot be undone. Files in here do not go to the trash." : status?.mode === "live" ? "This cannot be undone. Files in your media folder are deleted there too."
      : "This cannot be undone. Files in your media folder are only removed from Storedit."), yes: ask.all ? "Empty trash" : "Delete forever" };
  return (
    <form onSubmit={submit}>
      <Dialog.Title>{text.title}</Dialog.Title>
      {text.about && <Dialog.Description>{text.about}</Dialog.Description>}
      {(names || error) && (
        <div className="body stack" style={{ paddingBottom: 0 }}>
          {names && <input className="input" name="name" aria-label={fresh ? "Name" : "New name"} defaultValue={fresh ? "" : ask.do === "name" ? ask.name.slice(0, dot) : ask.name} required maxLength={ask.do === "name" ? 145 : 80} autoFocus onFocus={(e) => e.currentTarget.select()} />}
          {error}
        </div>
      )}
      <div className="foot">
        <Dialog.CloseTrigger className="btn">Cancel</Dialog.CloseTrigger>
        <Button type="submit" look={ask.do === "erase" ? "danger" : "solid"} busy={busy}>{text.yes}</Button>
      </div>
    </form>
  );
}
