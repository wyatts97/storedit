import { Checkbox } from "@ark-ui/react/checkbox";
import { Dialog } from "@ark-ui/react/dialog";
import { Progress } from "@ark-ui/react/progress";
import { CheckIcon, CopyIcon, ExternalLinkIcon, SendIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, dayShort, files, type Share, type Terms } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { PasswordField, TextField } from "./fields.tsx";
import { Fold, useAction } from "./forms.tsx";
import { follow, quiet, useJobs } from "./jobs.ts";
import { Button, say } from "./ui.tsx";

const DAY = 86400;

/** Makes a link to some files or an album, then shows it. Also opens a link made before. */
export default function ShareWindow({ ids, album, name, link, onClose }: { ids?: number[]; album?: number; name?: string; link?: Share; onClose: () => void }) {
  const [x, setX] = useState<Share | null>(link ?? null);
  const { busy, run, error } = useAction();
  const what = name ? `“${name}”` : ids?.length === 1 ? "this file" : files(ids?.length ?? 0);
  const submit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const t = terms(new FormData(e.currentTarget));
    void run(async () => {
      const made = await api.share({ ...(album ? { album } : { ids }), ...t });
      setX(made);
      follow();
    });
  };
  if (x) return <Link x={x} fresh={!link} onChange={setX} onClose={onClose} />;
  return (
    <form onSubmit={submit}>
      <Dialog.Title>Share {what}</Dialog.Title>
      <Dialog.Description>Anyone with the link can look, without an account. {album ? "It always shows what is in the album." : ids?.length === 1 ? "It shows nothing else of your library." : "It shows only these files."}</Dialog.Description>
      <div className="body stack">
        <Fold title="Title, password and end date"><div className="stack fields"><Fields /></div></Fold>
        {error}
        <Button type="submit" look="solid" busy={busy} autoFocus>Create link</Button>
      </div>
    </form>
  );
}

function terms(f: FormData): Terms {
  const t: Terms = {}, get = (k: string) => f.get(k) as string | null;
  if (get("title") !== null) t.name = get("title")!;
  const ends = get("ends"), password = get("password");
  if (ends && ends !== "keep") t.ends = ends === "0" ? 0 : Math.round(Date.now() / 1000) + Number(ends) * DAY;
  if (password) t.password = password;
  if (get("open") === "on") t.password = "";
  if (f.has("title")) t.originals = get("originals") === "on";
  return t;
}

function Fields({ x }: { x?: Share }) {
  return (
    <>
      <TextField label="Title" name="title" maxLength={80} defaultValue={x?.name} placeholder="The file or album name" autoComplete="off" />
      <PasswordField label={x?.locked ? "New password" : "Password"} name="password" minLength={4} placeholder={x?.locked ? "Stays as it is" : "None"} autoComplete="new-password" />
      {x?.locked && <Tick name="open">Take the password off</Tick>}
      <Choice label="Ends" name="ends" items={[...(x?.ends ? [["keep", `On ${dayShort(x.ends)}`] as [string, string]] : []), ["0", "Never"], ["1", "In 1 day"], ["7", "In 7 days"], ["30", "In 30 days"]]} />
      <Tick name="originals" on={x?.originals}>Let people download the originals<small>An original can say where and with what it was taken. Everything else on the page does not.</small></Tick>
    </>
  );
}

function Tick({ name, on, children }: { name: string; on?: boolean; children: React.ReactNode }) {
  return (
    <Checkbox.Root name={name} defaultChecked={on}>
      <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
      <Checkbox.Label>{children}</Checkbox.Label>
      <Checkbox.HiddenInput />
    </Checkbox.Root>
  );
}

function Link({ x, fresh, onChange, onClose }: { x: Share; fresh: boolean; onChange: (x: Share) => void; onClose: () => void }) {
  const url = x.url.startsWith("/") ? location.origin + x.url : x.url;
  const field = useRef<HTMLInputElement>(null);
  const [copied, setCopied] = useState(false);
  const [sure, setSure] = useState(false);
  const { busy, run, error } = useAction();
  const { jobs, paused } = useJobs();

  const copy = async () => {
    try { await navigator.clipboard.writeText(url); } catch { // browsers offer it on https only
      field.current!.select();
      if (!document.execCommand("copy")) return;
    }
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  // Videos get a copy that plays everywhere first.
  const most = useRef(0), left = x.waiting.length;
  most.current = Math.max(most.current, left);
  const mine = jobs.filter((j) => j.kind === "share" && x.waiting.includes(j.file));
  const failed = mine.find((j) => j.error)?.error, going = mine.find((j) => j.progress >= 0)?.progress ?? 0;
  const done = most.current ? Math.round((100 * (most.current - left + going)) / most.current) : 100;
  useEffect(() => {
    if (!left) return;
    for (const f of x.waiting) quiet.add(f);
    const t = setInterval(() => void api.shares().then((l) => { const now = l.find((s) => s.id === x.id); if (now) onChange(now); }, () => {}), 1000);
    return () => clearInterval(t);
  }, [left, x.id]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <>
      <Dialog.Title>{fresh ? "Your link" : x.title || "Shared link"}</Dialog.Title>
      <Dialog.Description>{files(x.count)}{x.locked && ", with a password"}{x.ends ? `, until ${dayShort(x.ends)}` : ""}. {!fresh && (x.views === 1 ? "Opened once." : x.views ? `Opened ${x.views.toLocaleString("en")} times.` : "Not opened yet.")}</Dialog.Description>
      <div className="body stack">
        <div className="linked">
          <input ref={field} className="input" readOnly value={url} aria-label="Link" onFocus={(e) => e.currentTarget.select()} />
          <Button look="solid" onClick={() => void copy()}>{copied ? <CheckIcon /> : <CopyIcon />}{copied ? "Copied" : "Copy"}</Button>
        </div>
        {failed ? <p className="error" role="alert">A video could not be made ready. {failed}</p> : left > 0 && (
          <Progress.Root value={done} aria-label="Getting ready">
            <p role="status">{paused ? "The queue is paused, so the video is not ready yet." : `Getting the ${most.current === 1 ? "video" : "videos"} ready, ${done}%`}</p>
            <Progress.Track><Progress.Range /></Progress.Track>
          </Progress.Root>
        )}
        <p className="hint" role={left ? undefined : "status"}>
          {left > 0 ? "Post it on Discord once this is done. Discord keeps the first preview it finds."
            : !url.startsWith("https:") ? `${x.url.startsWith("/") ? "This works for people who can open Storedit at this address. " : ""}Discord plays videos only from an https address. The README shows how to set one up.`
            : most.current || fresh ? "Ready to post. Discord and others show a preview." : "Discord and others show a preview."}
        </p>
        <Fold title="Title, password and end date">
          <form className="stack" key={`${x.name}${x.locked}${x.ends}${x.originals}`} onSubmit={(e) => {
            e.preventDefault();
            const t = terms(new FormData(e.currentTarget));
            void run(async () => { onChange(await api.changeShare(x.id, t)); say("Link saved"); });
          }}>
            <Fields x={x} />
            <div><Button type="submit" look="soft" busy={busy}>Save</Button></div>
          </form>
        </Fold>
        {error}
        <div className="row2">
          {sure ? <Button look="danger" onClick={() => void run(async () => { await api.removeShare(x.id); say("Link removed. It no longer opens."); onClose(); })}>Remove it for everyone</Button>
            : <Button onClick={() => setSure(true)}>Remove link</Button>}
          {"share" in navigator && matchMedia("(pointer: coarse)").matches && <Button look="soft" onClick={() => void navigator.share({ url }).catch(() => {})}><SendIcon />Send</Button>}
          <Button asChild look="soft"><a href={url} target="_blank"><ExternalLinkIcon />Open</a></Button>
        </div>
      </div>
    </>
  );
}
