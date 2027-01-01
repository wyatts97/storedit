import { Checkbox } from "@ark-ui/react/checkbox";
import { Dialog } from "@ark-ui/react/dialog";
import { Progress } from "@ark-ui/react/progress";
import { Switch as Toggle } from "@ark-ui/react/switch";
import { useEffect, useRef, useState, type FC, type ReactNode, type SVGProps } from "react";
import { api, bytes, dayHere, files, hereZone, type Automatic, type Copies, type Device, type Failed, type Importing, type Layout, type Passkey, type SaveTo, type Status, type Twins, type User } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { Rules } from "./Convert.tsx";
import { DuplicateSettings } from "./Duplicates.tsx";
import { PasswordField, TextField } from "./fields.tsx";
import { Fold, useAction } from "./forms.tsx";
import { InfoIcon, ArrowsClockwiseIcon, CaretLeftIcon, CaretRightIcon, CheckIcon, CopyIcon, DownloadSimpleIcon, HardDrivesIcon, ImagesIcon, LockIcon, MoonIcon, PencilSimpleIcon, TagIcon, UploadSimpleIcon, UserIcon, UsersIcon } from "./icons.tsx";
import { LibraryBackup, moment } from "./LibraryBackup.tsx";
import { Pin } from "./Locked.tsx";
import { look as lookLocked, useVault } from "./locked.ts";
import { addPasskey, passkeysWork } from "./passkeys.ts";
import { lastRun, type Run } from "./saved.ts";
import { Card, Row } from "./Rows.tsx";
import { StorageBars } from "./Storage.tsx";
import { SOURCE } from "./source.ts";
import { Switch } from "./Switch.tsx";
import { Button, Lost, say, setTheme, theme, Tip, type Theme } from "./ui.tsx";

interface Props {
  user: User; status: Status | null; twins: Twins;
  onScanned: (s: Status) => void;
  onBackup: () => void;
  onKeys: () => void;
  onReview: () => void;
  onTrashed: (ids: number[], left?: number) => void;
  onLook: () => void;
  onAutomatic: () => void;
}

type Page = "account" | "look" | "backup" | "files" | "tags" | "twins" | "convert" | "people" | "mirror" | "import" | "about";
const names: Record<Page, string> = { account: "Account", look: "Look", backup: "Back up", files: "Files and folders", tags: "Automatic tags", twins: "Duplicates", convert: "Converting", people: "People", mirror: "Library backup", import: "Import from Immich", about: "About" };
const icons: Record<Page, FC<SVGProps<SVGSVGElement>>> = { account: UserIcon, look: MoonIcon, backup: UploadSimpleIcon, files: ImagesIcon, tags: TagIcon, twins: CopyIcon, convert: ArrowsClockwiseIcon, people: UsersIcon, mirror: HardDrivesIcon, import: DownloadSimpleIcon, about: InfoIcon };
const looks: Record<Theme, string> = { dark: "Dark", light: "Light", device: "Same as device" };
let last: Page = "files"; // open again the next time

/** A menu with the page it opens beside it. On a phone the page takes the menu's place. */
export default function Settings({ user, status: was, twins, onScanned, onBackup, onKeys, onReview, onTrashed, onLook, onAutomatic }: Props) {
  const [status, setStatus] = useState(was);
  const [page, setPage] = useState<Page | null>(null); // none: the menu on a phone, the last one elsewhere
  const [look, setLook] = useState<Theme>(theme);
  const [more, setMore] = useState<{ tags?: string; convert?: string; people?: string; mirror?: string }>({});
  const back = useRef<HTMLButtonElement>(null), menu = useRef<HTMLElement>(null);
  const at = page ?? last, admin = user.admin;
  useEffect(() => { void api.status().then(setStatus, () => {}); }, []);
  useEffect(() => { // what the menu says beside the names, looked at again after each page
    if (!admin) return;
    let on = true;
    const put = (m: typeof more) => { if (on) setMore((was) => ({ ...was, ...m })); };
    void api.automatic().then((a) => put({ tags: a.on ? "On" : "Off" }), () => {});
    void api.rules().then((l) => put({ convert: l.length ? (l.length === 1 ? "1 rule" : `${l.length} rules`) : "" }), () => {});
    void api.people().then((l) => put({ people: String(l.length) }), () => {});
    void api.mirror().then((m) => put({ mirror: m.disk || m.cloud ? "On" : "Off" }), () => {});
    return () => { on = false; };
  }, [admin, page]);
  const go = (to: Page | null) => {
    if (to) last = to;
    setPage(to);
    requestAnimationFrame(() => { // where the button that was pressed went away
      if (!back.current?.offsetParent && to) return;
      (to ? back.current : menu.current?.querySelector<HTMLElement>("[aria-current]"))?.focus();
    });
  };
  const item = (p: Page, value?: string, hot = false) => {
    const Icon = icons[p];
    return (
      <button className="item" aria-current={p === at ? "page" : undefined} onClick={() => go(p)}>
        <Icon />{p === "account" && <div className="who"><i className="face" aria-hidden>{user.name.slice(0, 1)}</i><div><b>{user.name}</b>{admin && <small>Admin</small>}</div></div>}<span>{names[p]}</span>{value && <small data-hot={hot || undefined}>{value}</small>}<CaretRightIcon />
      </button>
    );
  };
  return (
    <div className="prefs" data-open={page ? "" : undefined}>
      <nav ref={menu} aria-label="Settings">
        <Dialog.Title>Settings</Dialog.Title>
        <h3>You</h3>
        <div>{item("account")}</div>
        <div>{item("look", looks[look])}{item("backup")}{item("about")}</div>
        <h3>Library</h3>
        <div>{item("files", status ? status.files.toLocaleString("en") : "")}{admin && item("tags", more.tags)}{item("twins", twins.groups.length ? twins.groups.length.toLocaleString("en") : "", true)}</div>
        {admin && <><h3>Server</h3><div>{item("convert", more.convert)}{item("people", more.people)}{item("mirror", more.mirror)}{item("import")}</div></>}
      </nav>
      <section className="page" aria-label={names[at]}>
        <header>
          <Button ref={back} look="icon" aria-label="All settings" onClick={() => go(null)}><CaretLeftIcon /></Button>
          <h2>{names[at]}</h2>
          {at === "files" && status && <Mode status={status} />}
        </header>
        <div className="body settings" key={at}>
          {at === "account" ? <Account user={user} />
            : at === "look" ? <><Looks value={look} onChange={(v) => { setLook(v); setTheme(v); }} />{matchMedia("(hover: hover)").matches && <Card><Row name="Keyboard shortcuts" hint="Press ? in the library to see them"><Button look="soft small" onClick={onKeys}>Show</Button></Row></Card>}</>
            : at === "backup" ? <BackupPage onBackup={onBackup} />
            : at === "files" ? <Files status={status} setStatus={setStatus} admin={admin} onScanned={onScanned} />
            : at === "tags" ? <AutomaticTags onChange={onAutomatic} />
            : at === "twins" ? <DuplicateSettings twins={twins} onReview={onReview} onTrashed={onTrashed} onLook={onLook} />
            : at === "convert" ? <Converting status={status} />
            : at === "people" ? <People user={user} />
            : at === "about" ? <About status={status} />
            : at === "mirror" ? <LibraryBackup />
            : <FromImmich onDone={() => void api.status().then((s) => { setStatus(s); onScanned(s); }, () => {})} />}
        </div>
      </section>
    </div>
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

/** New York, for America/New_York. */
const zoneName = (z: string) => z.split("/").pop()!.replaceAll("_", " ");

/** 5 minutes ago, and so on. */
function ago(at: number) {
  const s = Math.max(0, Date.now() / 1000 - at), f = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
  return s < 60 ? "just now" : s < 3600 ? f.format(-Math.floor(s / 60), "minute") : s < 86400 ? f.format(-Math.floor(s / 3600), "hour") : f.format(-Math.floor(s / 86400), "day");
}

function Files({ status, setStatus, admin, onScanned }: { status: Status | null; setStatus: React.Dispatch<React.SetStateAction<Status | null>>; admin: boolean; onScanned: (s: Status) => void }) {
  const { busy, run, error } = useAction();
  if (!status) return null;
  // The choice shows at once, and goes back if the server refuses it.
  const keep = <K extends "layout" | "saveTo" | "zone">(k: K, v: Status[K], send: Promise<unknown>) => {
    const was = status[k];
    setStatus({ ...status, [k]: v });
    void send.catch((e) => { setStatus((s) => s && { ...s, [k]: was }); say((e as Error).message); });
  };
  return (
    <>
      <Card>
        <Row name={files(status.files)} hint={[status.scanning ? "Checking now" : status.checked > 0 && `Checked ${ago(status.checked)}`, status.unreadable > 0 && `${status.unreadable.toLocaleString("en")} unreadable`].filter(Boolean).join(", ")}>
          <Button look="soft small" busy={busy} onClick={() => void run(async () => {
            const s = await api.scan();
            setStatus(s);
            onScanned(s);
            say(s.added || s.removed ? `${s.added} added, ${s.removed} removed` : "Nothing has changed");
          })}>Look for new files</Button>
        </Row>
        {error}
        <StorageBars />
      </Card>
      {admin && <>
        <h3>New files</h3>
        <Card>
          <Row wide name="Folders" hint={<code>{({ month: "2024/05/", year: "2024/", day: "2024/05/06/", none: "" } as const)[status.layout]}IMG_1234.jpg</code>}>
            <Switch label="Folders for new files" value={status.layout} items={[["month", "Month"], ["year", "Year"], ["day", "Day"], ["none", "None"]]} onChange={(v) => keep("layout", v as Layout, api.layout(v as Layout))} />
          </Row>
          <Row wide name="Save in" hint={status.mode !== "live" && "The media folder needs live mode."}>
            <Switch label="Save new files in" value={status.saveTo} disabled={status.mode !== "live"} items={[["data", "Data folder"], ["media", "Media folder"]]} onChange={(v) => keep("saveTo", v as SaveTo, api.saveTo(v as SaveTo))} />
          </Row>
          <Row name="Time zone" hint={`${zoneName(status.zone || "UTC")}. For files without a date of their own, such as screenshots.`}>
            {hereZone() !== (status.zone || "UTC") && <Button look="soft small" onClick={() => keep("zone", hereZone(), api.zone(hereZone()).then(() => say("Dates are being corrected")))}>Use {zoneName(hereZone())}</Button>}
          </Row>
        </Card>
        <DatabaseCopies />
      </>}
    </>
  );
}

function DatabaseCopies() {
  const [is, setIs] = useState<Copies | null>(null), [all, setAll] = useState(false);
  const { busy, run, error } = useAction();
  useEffect(() => { void run(() => api.copies().then(setIs)); }, []);
  const l = is?.copies ?? [];
  return (
    <>
      <h3>Database copies</h3>
      <Card>
        <Row name="Once a day" hint="Your albums, tags, edits and accounts. Library backup also keeps the photos and videos.">
          <Button look="soft small" busy={busy} onClick={() => void run(async () => { setIs(await api.makeCopy()); say("Database copied"); })}>Copy now</Button>
        </Row>
        {error || (is?.error && <p className="error" role="alert">{is.error}</p>)}
        {(all ? l : l.slice(0, 3)).map((c) => (
          <Row key={c.name} name={moment.format(c.made * 1000)} hint={[bytes(c.size), c.why && `before ${c.why === "update" ? "an update" : "a restore"}`].filter(Boolean).join(", ")}>
            <Button asChild look="icon" aria-label={`Download the copy of ${moment.format(c.made * 1000)}`} title="Download"><a href={`/api/copies/${c.name}`} download><DownloadSimpleIcon /></a></Button>
          </Row>
        ))}
        {l.length > 3 && !all && <Row name={`${l.length - 3} older`}><Button look="soft small" onClick={() => setAll(true)}>Show</Button></Row>}
      </Card>
    </>
  );
}

function Account({ user }: { user: User }) {
  const [on, setOn] = useState<Device[]>([]);
  const { pin } = useVault(), [n, setN] = useState(0);
  const { run, error } = useAction();
  useEffect(() => { void lookLocked(); }, []);
  useEffect(() => { void run(() => api.devices().then(setOn)); /* once */ }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const out = (id?: string) => void run(async () => { await api.removeDevice(id); setOn(await api.devices()); });
  return (
    <>
      <Card>
        <Row name={user.name} hint={user.admin && "Admin"} face={user.name}>
          <Button look="soft small" onClick={() => void api.signOut().then(() => location.assign("/"), (e) => say(e.message))}>Sign out</Button>
        </Row>
      </Card>
      <Card pad>
        <Fold title="Change your password">
          <Form button="Change password" act={async (v) => { await api.password(v("old"), v("new")); say("Password changed. Your other devices were signed out."); }}>
            <PasswordField label="Current password" name="old" required autoComplete="current-password" />
            <PasswordField label="New password" help="At least 10 characters." name="new" required minLength={10} autoComplete="new-password" />
          </Form>
        </Fold>
        {pin !== null && <Fold key={n} title={pin ? "Change the PIN of your locked album" : "Choose a PIN for your locked album"}>
          <Pin how={pin ? "change" : "choose"} onDone={() => { setN(n + 1); say("PIN saved"); }} />
        </Fold>}
      </Card>
      <Passkeys user={user} />
      <h3>Signed in on</h3>
      {error}
      {on.length > 0 && <Card>
        {on.map((d) => (
          <Row key={d.id} name={d.name || "Unknown device"} hint={d.here ? "This device" : `Last used ${dayHere(d.used)}`}>
            {!d.here && <Button look="soft small" aria-label={`Sign out ${d.name || "unknown device"}, last used ${dayHere(d.used)}`} onClick={() => out(d.id)}>Sign out</Button>}
          </Row>
        ))}
        {on.length > 2 && <Row name="All other devices"><Button look="soft small" aria-label="Sign out all other devices" onClick={() => out()}>Sign out</Button></Row>}
      </Card>}
    </>
  );
}

/** Signing in with a fingerprint, a face or a security key. */
function Passkeys({ user }: { user: User }) {
  const [l, setL] = useState<Passkey[]>([]), [n, setN] = useState(0);
  const { run, error } = useAction();
  const load = () => api.passkeys().then(setL);
  useEffect(() => { void run(load); /* once */ }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <>
      <h3>Passkeys</h3>
      {error}
      {l.length > 0 && <Card>
        {l.map((k) => (
          <Row key={k.id} name={k.name || "Passkey"} hint={`Added ${dayHere(k.made)}${k.used ? `, last used ${dayHere(k.used)}` : ""}${k.site === location.hostname ? "" : `. Works at ${k.site}`}`}>
            <Button look="soft small" aria-label={`Remove the passkey ${k.name}, added ${dayHere(k.made)}`} onClick={() => void run(async () => { await api.removePasskey(k.id); await load(); say({ title: "Passkey removed", description: "You can delete it from your device too" }); })}>Remove</Button>
          </Row>
        ))}
      </Card>}
      {passkeysWork() ? <Card pad>
        <Fold key={n} title="Add a passkey">
          <Form button="Continue" act={async (v) => { await addPasskey(v("password"), user.name); await load(); setN(n + 1); say("Passkey added"); }}>
            <p>Sign in with your fingerprint, face or screen lock. Your password keeps working.</p>
            <PasswordField label="Current password" name="password" required autoComplete="current-password" />
          </Form>
        </Fold>
      </Card> : <p className="hint">Sign in with your fingerprint, face or screen lock. To add one, open Storedit at an https address with a name.</p>}
    </>
  );
}

/** Each choice is a small picture of the library in its colours. */
function Looks({ value, onChange }: { value: Theme; onChange: (t: Theme) => void }) {
  return (
    <div className="looks" role="radiogroup" aria-label="Look">
      {(Object.keys(looks) as Theme[]).map((t) => (
        <label key={t}>
          <input type="radio" name="look" checked={t === value} onChange={() => onChange(t)} />
          <span aria-hidden>{(t === "device" ? ["dark", "light"] : [t]).map((c) => <i key={c} data-look={c}><b /><b /><b /><b /></i>)}</span>
          {looks[t]}
        </label>
      ))}
    </div>
  );
}

const About = ({ status }: { status?: Status | null }) => (
  <Card>
    <Row name={`Version ${status?.version ?? ""}`.trim()} hint={status?.version === "" ? "Built from the source code, not from a release" : "What changed in each version"}><Button asChild look="soft small"><a href={`${SOURCE}/blob/main/CHANGELOG.md`} target="_blank" rel="noreferrer">Open</a></Button></Row>
    <Row name="Source code" hint="Storedit is free software, under the AGPL-3.0 licence"><Button asChild look="soft small"><a href={SOURCE} target="_blank" rel="noreferrer">Open</a></Button></Row>
    <Row name="Made with the work of others" hint="Everything Storedit uses, with its licences"><Button asChild look="soft small"><a href="/licences.txt" target="_blank">Read</a></Button></Row>
  </Card>
);

function BackupPage({ onBackup }: { onBackup: () => void }) {
  const [was, setWas] = useState<Run>();
  useEffect(() => { void lastRun().then(setWas, () => {}); }, []);
  return (
    <Card>
      <Row name="Photos and videos" hint={was ? `Last from this device on ${dayHere(was.started / 1000)}` : "Sends only what Storedit does not have yet."}>
        <Button look="soft small" onClick={onBackup}>Back up</Button>
      </Row>
    </Card>
  );
}

/** Turns automatic tags on and off, for everyone. */
function AutomaticTags({ onChange }: { onChange: () => void }) {
  const [now, setNow] = useState<Automatic | null>(null), [n, setN] = useState(0), [why, setWhy] = useState("");
  useEffect(() => {
    let timer = 0, on = true;
    const look = () => void api.automatic().then((a) => { if (on) { setNow(a); if (a.left) timer = window.setTimeout(look, 2000); } }, (e) => { if (on) setWhy(e.message); });
    look();
    return () => { on = false; clearTimeout(timer); };
  }, [n]);
  if (!now) return why ? <Lost title="This did not load" why={why} onAgain={() => { setWhy(""); setN((k) => k + 1); }} /> : null;
  const turn = (on: boolean) => {
    setNow({ ...now, on, left: 0 });
    void api.setAutomatic(on).then(onChange, (e) => say((e as Error).message)).finally(() => setN((k) => k + 1));
  };
  return (
    <Card>
      <Row name="Tag files automatically" hint="4K, 1080p, HDR, Edited, Finalized and Compressed, for everyone. Your own tags are not changed.">
        <Toggle.Root checked={now.on} onCheckedChange={(d) => turn(d.checked)}><Toggle.Control><Toggle.Thumb /></Toggle.Control><Toggle.HiddenInput aria-label="Tag files automatically" /></Toggle.Root>
      </Row>
      {now.on && (now.tags.length > 0 || now.left > 0) && (
        <Row name="In your library" hint={now.left > 0 && `Checking ${now.left === 1 ? "a video" : `${now.left.toLocaleString("en")} videos`} for HDR…`} under>
          <ul className="counts">{now.tags.map((t) => <li key={t.name}>{t.name}<small>{t.count.toLocaleString("en")}</small></li>)}</ul>
        </Row>
      )}
    </Card>
  );
}

function Converting({ status }: { status: Status | null }) {
  return (
    <>
      <Card><Row name="Encoder" hint={!status?.convert && "Needs ffmpeg on the server."}>{status?.convert && <span className="value">{status.encoder || "Processor"}</span>}</Row></Card>
      <h3>Rules</h3>
      <Card pad><p>Make a smaller copy of every new file over a size.</p><Rules status={status} /></Card>
    </>
  );
}

/** A form that empties itself when it has worked. */
function Form({ button, keep, beside, act, children }: { button: string; /** Leaves what was typed. */ keep?: boolean; /** Goes next to the button. */ beside?: ReactNode; act: (v: (k: string) => string) => Promise<unknown>; children: ReactNode }) {
  const { busy, run, error } = useAction();
  return (
    <form className="stack" onSubmit={(e) => {
      e.preventDefault();
      const form = e.currentTarget, f = new FormData(form);
      void run(() => act((k) => String(f.get(k) ?? ""))).then((ok) => { if (ok && !keep) form.reset(); });
    }}>
      {children}
      {error}
      <div className="row2"><Button type="submit" look="soft" busy={busy}>{button}</Button>{beside}</div>
    </form>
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
    <Card pad>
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
                {r.described > 0 && <li>{count(r.described, "description")}</li>}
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
    </Card>
  );
}

const Admin = ({ on }: { on?: boolean }) => (
  <Checkbox.Root name="admin" defaultChecked={on}>
    <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
    <Checkbox.Label>Admin: can manage people, delete for good and change what others made</Checkbox.Label>
    <Checkbox.HiddenInput />
  </Checkbox.Root>
);

function People({ user }: { user: User }) {
  const [people, setPeople] = useState<User[]>([]);
  const [open, setOpen] = useState(0), [sure, setSure] = useState<"" | "sure" | "locked">(""); // whose name and rights are being changed
  const { run, error } = useAction();
  const load = () => api.people().then(setPeople);
  useEffect(() => { void run(load); /* once */ }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <>
      {error}
      <Card pad>
      <ul className="people">
        {people.map((p) => (
          <li key={p.id}>
            <i className="face" aria-hidden>{p.name.slice(0, 1)}</i>
            <span><b>{p.name}</b>{p.admin && <small>Admin</small>}</span>
            <Button look="small" aria-label={`Change ${p.name}`} aria-expanded={open === p.id} onClick={() => { setSure(""); setOpen(open === p.id ? 0 : p.id); }}>{open === p.id ? "Close" : "Change"}</Button>
            {open === p.id && (
              <Form button="Save" keep beside={p.id !== user.id && (sure
                ? <Button look="danger" onClick={() => void run(async () => {
                  try { await api.removePerson(p.id, sure === "locked"); } catch (e) { if ((e as Failed).status === 409) setSure("locked"); throw e; }
                  await load();
                  setOpen(0);
                })}>Remove {p.name}{sure === "locked" && " and those files"}</Button>
                : <Button onClick={() => setSure("sure")}>Remove person</Button>)} act={async (v) => {
                await api.changePerson(p.id, v("name"), p.id === user.id ? p.admin : v("admin") === "on");
                if (p.id === user.id) location.reload(); // the name is shown all over
                await load();
                setOpen(0);
              }}>
                <TextField label="Name" name="name" required maxLength={60} autoComplete="off" defaultValue={p.name} />
                {p.id !== user.id && <Admin on={p.admin} />}
              </Form>
            )}
          </li>
        ))}
      </ul>
      </Card>
      <Card pad>
      {people.length > 1 && (
        <Fold title="Give someone a new password">
          <Form button="Set password" act={async (v) => { await api.resetPerson(Number(v("who")), v("password")); say("Password set. They were signed out everywhere, and their passkeys were removed."); }}>
            <Choice label="Person" name="who" items={people.filter((p) => p.id !== user.id).map((p) => [String(p.id), p.name])} />
            <PasswordField label="New password" help="At least 10 characters." name="password" required minLength={10} autoComplete="new-password" />
          </Form>
        </Fold>
      )}
      <Fold title="Add a person">
        <Form button="Add person" act={async (v) => { await api.addPerson(v("name"), v("password"), v("admin") === "on"); say(`Added ${v("name")}`); await load(); }}>
          <TextField label="Name" name="name" required maxLength={60} autoComplete="off" />
          <PasswordField label="Password" help="At least 10 characters." name="password" required minLength={10} autoComplete="new-password" />
          <Admin />
        </Form>
      </Fold>
      </Card>
    </>
  );
}
