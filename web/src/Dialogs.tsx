import { Checkbox } from "@ark-ui/react/checkbox";
import { Dialog } from "@ark-ui/react/dialog";
import { createListCollection, Listbox } from "@ark-ui/react/listbox";
import { Portal } from "@ark-ui/react/portal";
import { Progress } from "@ark-ui/react/progress";
import { ArrowDownIcon, ArrowUpIcon, CheckIcon, FolderStarIcon, LockIcon, PencilSimpleIcon, PlusIcon, TagIcon, XIcon } from "./icons.tsx";
import { useEffect, useMemo, useState, type CSSProperties, type FormEvent, type ReactNode } from "react";
import { api, bytes, clock, dayShort, files, thumb, type Automatic, type Group, type Importing, type Kind, type Layout, type Library, type SaveTo, type Status, type Twins, type User } from "./api.ts";
import type { Ask } from "./App.tsx";
import { Choice } from "./Choice.tsx";
import Compress from "./Compress.tsx";
import Convert, { Rules } from "./Convert.tsx";
import Duplicates, { DuplicateSettings } from "./Duplicates.tsx";
import { PasswordField, TextField } from "./fields.tsx";
import { Fold, useAction } from "./forms.tsx";
import { follow } from "./jobs.ts";
import Backup from "./Backup.tsx";
import ShareWindow from "./Share.tsx";
import { Switch } from "./Switch.tsx";
import { Button, say, setTheme, theme, Tip, type Theme } from "./ui.tsx";

interface Props {
  ask: Ask;
  user: User;
  groups: Record<Kind, Group[]>;
  status: Status | null;
  lib: Library;
  onClose: () => void;
  onChanged: () => void;
  onScanned: (s: Status) => void;
  onRenamed: (name: string) => void;
  onRemoved: () => void;
  onErased: (ids: number[]) => void;
  onBackup: () => void;
  /** The whole library, whatever is shown. */
  all: Library;
  twins: Twins;
  onReview: () => void;
  onLook: () => void;
  onAutomatic: () => void;
  onCompressed: () => void;
  onFinal: (was: number, id: number) => Promise<void>;
  /** Left is how many turned out not to be the same after all. */
  onTrashed: (ids: number[], left?: number) => void;
}

const word = { albums: "album", tags: "tag" };

/** The small windows, loaded the first time one is opened. */
export default function Dialogs({ onClose, ...rest }: Props) {
  const { ask } = rest;
  const [open, setOpen] = useState(true);
  const p = { ...rest, onClose: () => setOpen(false) }; // taken away once it has faded out
  return (
    <Dialog.Root open={open} onOpenChange={(d) => setOpen(d.open)} onExitComplete={onClose} lazyMount unmountOnExit>
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner>
          <Dialog.Content className="float pop" style={ask.do === "settings" || ask.do === "twins" ? { "--wide": ask.do === "twins" ? "960px" : "560px" } as CSSProperties : undefined}>
            {ask.do === "pick" ? <Pick {...p} ask={ask} /> : ask.do === "settings" ? <Settings {...p} /> : ask.do === "backup" ? <Backup onClose={p.onClose} /> : ask.do === "twins" ? <Duplicates id={ask.id} lib={p.all} twins={p.twins} onTrashed={p.onTrashed} onChanged={p.onLook} onClose={p.onClose} /> : ask.do === "join" ? <Join {...p} ask={ask} />
              : ask.do === "convert" ? <Convert {...p} ids={ask.ids} /> : ask.do === "compress" ? <Compress ids={ask.ids} lib={p.lib} encoder={p.status?.encoder} onStarted={p.onCompressed} onClose={p.onClose} /> : ask.do === "share" ? <ShareWindow {...ask} onClose={p.onClose} /> : <Sure {...p} ask={ask} />}
            <Dialog.CloseTrigger className="btn icon shut" aria-label="Close"><XIcon /></Dialog.CloseTrigger>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}

/** Puts videos in order and joins them. They start from oldest to newest. */
function Join({ ask, lib, onClose }: Props & { ask: Extract<Ask, { do: "join" }> }) {
  const [l, setL] = useState(() => ask.ids.map((id) => lib.id.indexOf(id)).filter((i) => i >= 0).sort((a, b) => lib.t[a] - lib.t[b] || lib.id[a] - lib.id[b]));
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
              <span>{dayShort(lib.t[i])}<small>{clock(lib.d[i] / 10)}</small></span>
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

function Pick({ ask, groups, onClose, onChanged }: Props & { ask: Extract<Ask, { do: "pick" }> }) {
  const [name, setName] = useState("");
  const { busy, run, error } = useAction();
  const typed = name.trim().replace(/\s+/g, " ");
  const Icon = ask.kind === "albums" ? FolderStarIcon : TagIcon;
  const collection = useMemo(() => {
    const low = typed.toLowerCase(), found = groups[ask.kind].filter((g) => g.name.toLowerCase().includes(low));
    const items: (Group & { fresh?: boolean })[] = typed && !found.some((g) => g.name.toLowerCase() === low) ? [...found, { id: 0, name: typed, count: 0, fresh: true }] : found;
    return createListCollection({ items, itemToValue: (g) => g.name, itemToString: (g) => g.name });
  }, [groups, ask.kind, typed]);
  const put = async (to: string) => {
    if (to && await run(() => api.put(ask.kind, to, ask.ids))) {
      say(ask.kind === "albums" ? `Added ${files(ask.ids.length)} to ${to}` : `Tagged ${files(ask.ids.length)} “${to}”`);
      onChanged();
      onClose();
    }
  };
  return (
    <>
      <Dialog.Title>{ask.kind === "albums" ? "Add to an album" : "Add a tag"}</Dialog.Title>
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

function Sure({ ask, status, onClose, onChanged, onRenamed, onRemoved, onErased, onFinal }: Props & { ask: Extract<Ask, { do: "rename" | "remove" | "erase" | "name" | "final" }> }) {
  const { busy, run, error } = useAction();
  const dot = ask.do === "name" ? ask.name.lastIndexOf(".") : 0, names = ask.do === "rename" || ask.do === "name";
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const name = String(new FormData(e.currentTarget).get("name") ?? "").trim();
    void run(async () => {
      if (ask.do === "rename") {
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
      } else {
        const { deleted, removed } = await api.erase(ask.ids);
        say(deleted.length ? { title: `Deleted ${files(deleted.length)}`, description: removed.length ? `${files(removed.length)} removed from Storedit, still in the media folder` : undefined }
          : { title: `Removed ${files(removed.length)} from Storedit`, description: "Still in the media folder" });
        onErased([...deleted, ...removed]);
      }
      onClose();
    });
  };
  const text = ask.do === "name" ? { title: "Rename file", yes: "Rename" } : ask.do === "rename" ? { title: `Rename ${word[ask.kind]}`, yes: "Rename" }
    : ask.do === "remove" ? { title: `Delete “${ask.name}”?`, about: "The files in it stay in your library.", yes: `Delete ${word[ask.kind]}` }
    : ask.do === "final" ? { title: "Finalize this edit?", about: `The edit you see becomes ${ask.name}. Other saved versions are deleted, and the original is deleted after 30 days in the trash.`, yes: "Finalize" }
    : { title: `Delete ${files(ask.ids.length)} forever?`, about: status?.mode === "live" ? "This cannot be undone. Files in your media folder are deleted there too."
      : "This cannot be undone. Files in your media folder are only removed from Storedit.", yes: "Delete forever" };
  return (
    <form onSubmit={submit}>
      <Dialog.Title>{text.title}</Dialog.Title>
      {text.about && <Dialog.Description>{text.about}</Dialog.Description>}
      {(names || error) && (
        <div className="body stack" style={{ paddingBottom: 0 }}>
          {names && <input className="input" name="name" aria-label="New name" defaultValue={ask.do === "name" ? ask.name.slice(0, dot) : ask.name} required maxLength={ask.do === "name" ? 145 : 80} autoFocus onFocus={(e) => e.currentTarget.select()} />}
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

function Mode({ status }: { status: Status }) {
  const live = status.mode === "live";
  return (
    <Tip tip={live ? "Live: deleting and renaming here change your media folder."
      : status.readOnly ? "Sandboxed: the media folder is mounted read-only, so live mode is off."
      : "Sandboxed: your media folder is never changed."}>
      <button type="button" className="secure" data-live={live || undefined}>{live ? <PencilSimpleIcon /> : <LockIcon />}{live ? "Live" : "Sandboxed"}</button>
    </Tip>
  );
}

function Settings({ user, status: was, onScanned, onBackup, twins, onReview, onTrashed, onLook, onAutomatic }: Props) {
  const [status, setStatus] = useState(was);
  useEffect(() => { void api.status().then(setStatus, () => {}); }, []);
  const scan = useAction();
  const [look, setLook] = useState<Theme>(theme);
  return (
    <>
      <Dialog.Title>Settings</Dialog.Title>
      <div className="body settings">
        <section>
          <div className="linked-head"><h2>Library</h2>{status && <Mode status={status} />}</div>
          <p>{status ? `${files(status.files)}${status.unreadable ? `, ${status.unreadable} unreadable` : ""}` : ""}</p>
          {scan.error}
          <Button look="soft" busy={scan.busy} onClick={() => void scan.run(async () => {
            const s = await api.scan();
            setStatus(s);
            onScanned(s);
            say(s.added || s.removed ? `${s.added} added, ${s.removed} removed` : "Nothing has changed");
          })}>Look for new files now</Button>
        </section>
        <DuplicateSettings twins={twins} onReview={onReview} onTrashed={onTrashed} onLook={onLook} />
        {user.admin && <AutomaticTags onChange={onAutomatic} />}
        {user.admin && status && (
          <section>
            <h2>Folders for new files</h2>
            <p><code>{({ month: "2024/05/", year: "2024/", day: "2024/05/06/", none: "" } as const)[status.layout]}IMG_1234.jpg</code></p>
            <Switch label="Folders for new files" value={status.layout} items={[["month", "Year and month"], ["year", "Year"], ["day", "Day"], ["none", "One folder"]]}
              onChange={(v) => { const was = status.layout; setStatus({ ...status, layout: v as Layout }); void api.layout(v as Layout).catch((e) => { setStatus((s) => s && { ...s, layout: was }); say((e as Error).message); }); }} />
            <h3>Save new files in</h3>
            <Switch label="Save new files in" value={status.saveTo} disabled={status.mode !== "live"} items={[["data", "Data folder"], ["media", "Media folder"]]}
              onChange={(v) => { const was = status.saveTo; setStatus({ ...status, saveTo: v as SaveTo }); void api.saveTo(v as SaveTo).catch((e) => { setStatus((s) => s && { ...s, saveTo: was }); say((e as Error).message); }); }} />
            {status.mode !== "live" && <p className="hint">The media folder needs live mode.</p>}
          </section>
        )}
        <section>
          <h2>Back up</h2>
          <p>Sends only what Storedit does not have yet.</p>
          <Button look="soft" onClick={onBackup}>Back up photos and videos</Button>
        </section>
        <section>
          <h2>Look</h2>
          <Switch label="Look" value={look} items={[["dark", "Dark"], ["light", "Light"], ["device", "Same as device"]]} onChange={(v) => { setLook(v as Theme); setTheme(v as Theme); }} />
        </section>
        <section>
          <h2>Converting</h2>
          <p>{status?.convert ? `Encoder: ${status.encoder || "processor"}` : "Needs ffmpeg on the server."}</p>
          {user.admin && <Rules status={status} />}
        </section>
        {user.admin && <People user={user} />}
        {user.admin && <FromImmich onDone={() => void api.status().then((s) => { setStatus(s); onScanned(s); }, () => {})} />}
        <section>
          <h2>Signed in as {user.name}</h2>
          <Password />
          <Button look="soft" onClick={() => void api.signOut().then(() => location.assign("/"), (e) => say(e.message))}>Sign out</Button>
        </section>
      </div>
    </>
  );
}

/** Turns automatic tags on and off, for everyone. */
function AutomaticTags({ onChange }: { onChange: () => void }) {
  const [now, setNow] = useState<Automatic | null>(null), [n, setN] = useState(0);
  useEffect(() => {
    let timer = 0, on = true;
    const look = () => void api.automatic().then((a) => { if (on) { setNow(a); if (a.left) timer = window.setTimeout(look, 2000); } }, () => {});
    look();
    return () => { on = false; clearTimeout(timer); };
  }, [n]);
  if (!now) return null;
  return (
    <section>
      <h2>Automatic tags</h2>
      <p>4K, 1080p, HDR, Edited, Finalized and Compressed. Your own tags are not changed.</p>
      <Switch label="Automatic tags" value={now.on ? "on" : "off"} items={[["off", "Off"], ["on", "On"]]}
        onChange={(v) => { setNow({ ...now, on: v === "on", left: 0 }); void api.setAutomatic(v === "on").then(onChange, (e) => say((e as Error).message)).finally(() => setN((k) => k + 1)); }} />
      {now.on && now.left > 0 && <p className="hint" role="status">Checking {now.left === 1 ? "a video" : `${now.left.toLocaleString("en")} videos`} for HDR…</p>}
    </section>
  );
}

/** A form that empties itself when it has worked. */
function Form({ button, act, children }: { button: string; act: (v: (k: string) => string) => Promise<unknown>; children: ReactNode }) {
  const { busy, run, error } = useAction();
  return (
    <form className="stack" onSubmit={(e) => {
      e.preventDefault();
      const form = e.currentTarget, f = new FormData(form);
      void run(() => act((k) => String(f.get(k) ?? ""))).then((ok) => { if (ok) form.reset(); });
    }}>
      {children}
      {error}
      <div><Button type="submit" look="soft" busy={busy}>{button}</Button></div>
    </form>
  );
}

function Password() {
  return (
    <Fold title="Change your password">
      <Form button="Change password" act={async (v) => { await api.password(v("old"), v("new")); say("Password changed. Your other devices were signed out."); }}>
        <PasswordField label="Current password" name="old" required autoComplete="current-password" />
        <PasswordField label="New password" help="At least 10 characters." name="new" required minLength={10} autoComplete="new-password" />
      </Form>
    </Fold>
  );
}

/** Copies everything from Immich into immich-import, with its albums, tags, favourites, archive and trash. */
function FromImmich({ onDone }: { onDone: () => void }) {
  const [at, setAt] = useState<Importing | null>(null);
  const { busy, run, error } = useAction();
  useEffect(() => {
    let stop = false, timer = 0;
    const look = () => void api.importing().then((s) => {
      if (stop) return;
      setAt((was) => { if (was?.running && !s.running) onDone(); return s; });
      if (s.running) timer = window.setTimeout(look, 700);
    }, () => {});
    if (at === null || at.running) look();
    return () => { stop = true; clearTimeout(timer); };
  }, [at?.running]); // eslint-disable-line react-hooks/exhaustive-deps
  const r = at?.result;
  const n = (v: number) => v.toLocaleString("en");
  const count = (v: number, one: string, many = one + "s") => `${n(v)} ${v === 1 ? one : many}`;
  const copying = at?.running && at.totalBytes > 0;
  return (
    <section>
      <h2>Import from Immich</h2>
      <p>Copies photos, videos, albums and tags into <code>immich-import</code>.</p>
      {at?.running ? (
        <div className="stack" style={{ width: "100%" }}>
          <Progress.Root value={copying ? Math.round((100 * at.bytes) / at.totalBytes) : at.total ? Math.round((100 * at.done) / at.total) : null} aria-label="Import">
            <Progress.Track><Progress.Range /></Progress.Track>
          </Progress.Root>
          <p>{at.step}{at.total ? `: ${n(at.done)} of ${n(at.total)}` : at.done ? ` (${n(at.done)})` : ""}{copying ? `, ${bytes(at.bytes)} of ${bytes(at.totalBytes)}` : ""}…</p>
          <div><Button look="soft small" onClick={() => void api.stopImport()}>Stop</Button></div>
        </div>
      ) : (
        <>
          {at?.error && <p className="error" role="alert">{at.error}</p>}
          {r && (
            <div className="imported">
              <p>{r.stopped ? "Stopped. " : ""}From Immich {r.version}: {count(r.copied, "photo or video", "photos and videos")} copied ({bytes(r.bytes)}){r.before ? `, ${n(r.before)} copied before` : ""}{r.already ? `, ${n(r.already)} you had already` : ""}, of {n(r.listed)}.</p>
              <ul>
                {r.albums > 0 && <li>{count(r.albums, "album")}, {count(r.inAlbums, "file")} added to them</li>}
                {r.tags > 0 && <li>{count(r.tags, "tag")}, {count(r.tagged, "file")} tagged{r.archived ? `, ${n(r.archived)} from the archive tagged Archived` : ""}</li>}
                {r.favourites + r.trashed > 0 && <li>{count(r.favourites, "favourite")}, {count(r.trashed, "file")} put in the trash</li>}
                {r.liveParts > 0 && <li>{count(r.liveParts, "live photo")} kept with the video part hidden</li>}
              </ul>
              {r.warnings.map((w) => <p key={w} className="error">{w}</p>)}
              {r.failed.length > 0 && (
                <Fold title={`${count(r.failed.length, "file")} could not be copied`}>
                  <ul className="missing">{r.failed.map((m) => <li key={m}>{m}</li>)}</ul>
                </Fold>
              )}
              {r.skipped.length > 0 && (
                <Fold title={`${count(r.skipped.length, "file")} left in Immich`}>
                  <p>Not supported yet.</p>
                  <ul className="missing">{r.skipped.map((m) => <li key={m}>{m}</li>)}</ul>
                </Fold>
              )}
            </div>
          )}
          <Fold title={r ? "Import again" : "Import"}>
            <form className="stack" onSubmit={(e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              void run(async () => {
                await api.importImmich(String(f.get("url")), String(f.get("key")));
                setAt({ running: true, step: "Starting", done: 0, total: 0, bytes: 0, totalBytes: 0 });
              });
            }}>
              <TextField label="Immich address" name="url" type="url" required autoComplete="off" placeholder="http://192.168.1.20:2283" />
              <PasswordField label="API key" help="Immich: Account settings, API keys. One import per person." name="key" required autoComplete="new-password" />
              {error}
              <div><Button type="submit" look="soft" busy={busy}>Import from Immich</Button></div>
            </form>
          </Fold>
        </>
      )}
    </section>
  );
}

function People({ user }: { user: User }) {
  const [people, setPeople] = useState<User[]>([]);
  const [sure, setSure] = useState(0);
  const { run, error } = useAction();
  const load = () => api.people().then(setPeople);
  useEffect(() => { void run(load); /* once */ }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <section>
      <h2>People</h2>
      {error}
      <ul className="people">
        {people.map((p) => (
          <li key={p.id}>
            <span>{p.name}{p.admin && <small> admin</small>}</span>
            {p.id !== user.id && (sure === p.id
              ? <Button look="danger small" onClick={() => void run(async () => { await api.removePerson(p.id); await load(); })}>Remove {p.name}</Button>
              : <Button look="small" onClick={() => setSure(p.id)}>Remove</Button>)}
          </li>
        ))}
      </ul>
      {people.length > 1 && (
        <Fold title="Give someone a new password">
          <Form button="Set password" act={async (v) => { await api.resetPerson(Number(v("who")), v("password")); say("Password set. They were signed out everywhere."); }}>
            <Choice label="Person" name="who" items={people.filter((p) => p.id !== user.id).map((p) => [String(p.id), p.name])} />
            <PasswordField label="New password" help="At least 10 characters." name="password" required minLength={10} autoComplete="new-password" />
          </Form>
        </Fold>
      )}
      <Fold title="Add a person">
        <Form button="Add person" act={async (v) => { await api.addPerson(v("name"), v("password"), v("admin") === "on"); say(`Added ${v("name")}`); await load(); }}>
          <TextField label="Name" name="name" required maxLength={60} autoComplete="off" />
          <PasswordField label="Password" help="At least 10 characters." name="password" required minLength={10} autoComplete="new-password" />
          <Checkbox.Root name="admin">
            <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
            <Checkbox.Label>Admin: can manage people and delete uploads forever</Checkbox.Label>
            <Checkbox.HiddenInput />
          </Checkbox.Root>
        </Form>
      </Fold>
    </section>
  );
}
