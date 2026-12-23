import { Progress } from "@ark-ui/react/progress";
import { Switch as Toggle } from "@ark-ui/react/switch";
import { useEffect, useState } from "react";
import { api, bytes, files, type Cloud, type Mirror, type Mirrored } from "./api.ts";
import { PasswordField, TextField } from "./fields.tsx";
import { Fold, useAction } from "./forms.tsx";
import { Card, Row } from "./Rows.tsx";
import { Switch } from "./Switch.tsx";
import { Button, Lost, say } from "./ui.tsx";

export const moment = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
const when = (at: number) => moment.format(at * 1000);
const n = (v: number) => v.toLocaleString("en");

/** A second copy of the whole library on another disk, in a cloud, or both. */
export function LibraryBackup() {
  const [is, setIs] = useState<Mirror | null>(null), [why, setWhy] = useState(""), [again, setAgain] = useState(0), [change, setChange] = useState(false);
  const { busy, run, error } = useAction();
  const running = !!is?.now;
  useEffect(() => {
    let stop = false, timer = 0;
    const look = () => void api.mirror().then((s) => {
      if (stop) return;
      setIs(s);
      if (s.now) timer = window.setTimeout(look, 700);
    }, (e) => {
      if (stop) return;
      if (running) timer = window.setTimeout(look, 3000); // the server may be starting again
      else setWhy((e as Error).message);
    });
    look();
    return () => { stop = true; clearTimeout(timer); };
  }, [running, again]);
  if (!is) return why ? <Lost title="This did not load" why={why} onAgain={() => { setWhy(""); setAgain((k) => k + 1); }} /> : null;

  const set = (v: Parameters<typeof api.setMirror>[0]) => void run(async () => setIs(await api.setMirror(v)));
  const toggle = (label: string, on: boolean, turn: (on: boolean) => void, off = false) => (
    <Toggle.Root checked={on} disabled={busy || off} onCheckedChange={(d) => turn(d.checked)}><Toggle.Control><Toggle.Thumb /></Toggle.Control><Toggle.HiddenInput aria-label={label} /></Toggle.Root>
  );
  const some = is.disk || !!is.cloud, at = is.now;
  return (
    <>
      <Card pad>
        <p>A second copy of your photos, videos and database. Deleted files stay in it.</p>
        {at ? (
          <div className="stack" style={{ width: "100%" }}>
            <Progress.Root value={at.totalBytes ? Math.floor((100 * at.bytes) / at.totalBytes) : null} aria-label="Library backup">
              <Progress.Track><Progress.Range /></Progress.Track>
            </Progress.Root>
            <p>{at.to === "disk" ? "Disk" : "Cloud"}: {at.total ? `${n(at.done)} of ${n(at.total)} files, ${bytes(at.bytes)} of ${bytes(at.totalBytes)}` : "looking for what is new"}…</p>
            <div><Button look="soft small" onClick={() => void api.stopMirror().catch((e) => say((e as Error).message))}>Stop</Button></div>
          </div>
        ) : <Button look="soft" busy={busy} disabled={!some} onClick={() => void run(async () => setIs(await api.startMirror()))}>Back up now</Button>}
        {error}
      </Card>

      <h3>Where to</h3>
      <Card>
        <Row name="Another disk" hint={!is.folder && !is.disk ? "Needs a backup folder in the server's setup. The install guide shows how." : is.folder && `${bytes(is.free)} free`}>
          {(is.folder || is.disk) && toggle("Back up to another disk", is.disk, (disk) => set({ disk }), running)}
        </Row>
        {is.away && <p className="error" role="alert">The backup disk is not connected. Connect it and restart Storedit. If this is a new disk, turn this off and on.</p>}
        {is.folder && is.same && !is.away && <p className="error" role="note">This folder is on the same disk as your files. If that disk breaks, both are lost.</p>}
        {is.disk && <Result of={is.last.disk} told={is.away} />}
      </Card>
      <Card>
        <Row name="Cloud" hint={is.cloud ? `${is.cloud.bucket}/${is.cloud.folder} at ${is.cloud.endpoint.replace(/^https:\/\//, "")}` : "Any with S3, such as Backblaze B2, Cloudflare R2, Wasabi or Amazon."}>
          <Button look="soft small" disabled={running} aria-expanded={change} onClick={() => setChange(!change)}>{change ? "Close" : is.cloud ? "Change" : "Set up"}</Button>
        </Row>
        {change && <CloudForm was={is.cloud} onDone={(m) => { setIs(m); setChange(false); }} />}
        {is.cloud && !change && <Result of={is.last.cloud} />}
      </Card>

      <h3>Options</h3>
      <Card>
        <Row wide name="Repeat" hint={is.next > 0 && `Next on ${when(is.next)}`}>
          <Switch label="Repeat the backup" value={is.every || "never"} items={[["never", "Never"], ["day", "Every day"], ["week", "Every week"]]} onChange={(v) => set({ every: v === "never" ? "" : v as "day" | "week" })} />
        </Row>
        <Row name="Locked files" hint="They are not encrypted. Whoever opens the backup can see them.">
          {toggle("Back up locked files", is.locked, (locked) => set({ locked }), running)}
        </Row>
      </Card>
    </>
  );
}

function Result({ of: r, told }: { of?: Mirrored; /** What went wrong is already on the page. */ told?: boolean }) {
  if (!r) return <Row name="No backup yet" />;
  const bad = r.error || r.failed > 0;
  return (
    <>
      <Row name={r.error ? "The last backup did not work" : r.stopped ? "The last backup was stopped" : r.failed ? "The last backup is not complete" : `${files(r.files)}, ${bytes(r.bytes)}`}
        hint={[when(r.at), r.copied ? `${n(r.copied)} copied (${bytes(r.sent)})` : !bad && !r.stopped && "nothing new", (bad || r.stopped) && r.good > 0 && `last complete one on ${when(r.good)}`].filter(Boolean).join(", ")} />
      {r.error && !told && <p className="error" role="alert">{r.error}</p>}
      {r.failed > 0 && (
        <Fold title={r.failed === 1 ? "1 problem" : `${n(r.failed)} problems`}>
          <ul className="imported missed">{r.failures.map((f) => <li key={f}>{f}</li>)}{r.failed > r.failures.length && <li>And {n(r.failed - r.failures.length)} more.</li>}</ul>
        </Fold>
      )}
    </>
  );
}

function CloudForm({ was, onDone }: { was: Cloud | null; onDone: (m: Mirror) => void }) {
  const { busy, run, error } = useAction();
  const drop = useAction();
  return (
    <form className="stack cloud" onSubmit={(e) => {
      e.preventDefault();
      const f = new FormData(e.currentTarget), v = (k: string) => String(f.get(k) ?? "");
      void run(async () => {
        onDone(await api.setMirrorCloud({ endpoint: v("endpoint"), region: v("region"), bucket: v("bucket"), folder: v("folder"), key: v("key"), secret: v("secret") }));
        say("The cloud works");
      });
    }}>
      <TextField label="Address" name="endpoint" required autoComplete="off" spellCheck={false} defaultValue={was?.endpoint} placeholder="https://s3.eu-central-1.amazonaws.com" help="Your cloud calls it the endpoint." />
      <TextField label="Bucket" name="bucket" required autoComplete="off" spellCheck={false} defaultValue={was?.bucket} help="Make a private one for this in your cloud." />
      <TextField label="Folder" name="folder" autoComplete="off" spellCheck={false} defaultValue={was?.folder ?? "storedit"} />
      <TextField label="Region" name="region" autoComplete="off" spellCheck={false} defaultValue={was?.region} placeholder="Leave empty if you are not sure" />
      <TextField label="Key ID" name="key" required autoComplete="off" spellCheck={false} defaultValue={was?.key} />
      <PasswordField label="Secret key" name="secret" required={!was} autoComplete="new-password" placeholder={was ? "Not changed" : undefined} />
      {error || drop.error}
      <div className="row2">
        <Button type="submit" look="soft" busy={busy}>Check and save</Button>
        {was && <Button busy={drop.busy} onClick={() => void drop.run(async () => onDone(await api.dropMirrorCloud()))}>Stop using it</Button>}
      </div>
    </form>
  );
}
