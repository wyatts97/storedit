import { Checkbox } from "@ark-ui/react/checkbox";
import { Dialog } from "@ark-ui/react/dialog";
import { Progress } from "@ark-ui/react/progress";
import { ArrowSquareOutIcon, CheckIcon, CopyIcon, LockIcon, LockOpenIcon, PaperPlaneRightIcon } from "./icons.tsx";
import { useEffect, useRef, useState } from "react";
import { api, dayHere, files, type Share, type Terms } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { PasswordField, TextField } from "./fields.tsx";
import { Fold, useAction } from "./forms.tsx";
import { follow, quiet, useJobs } from "./jobs.ts";
import { Button, say, Tip } from "./ui.tsx";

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
      <Dialog.Description>Anyone with the link can view{album ? " the album, as it changes" : ""}.</Dialog.Description>
      <div className="body stack">
        <Fold title="Options"><div className="stack fields"><Fields /></div></Fold>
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
      <Choice label="Ends" name="ends" items={[...(x?.ends ? [["keep", `On ${dayHere(x.ends)}`] as [string, string]] : []), ["0", "Never"], ["1", "In 1 day"], ["7", "In 7 days"], ["30", "In 30 days"]]} />
      <Tick name="originals" on={x?.originals}>Allow downloading originals</Tick>
    </>
  );
}

/** Green for an https link, which opens anywhere and plays in Discord; red otherwise. */
export function Secure({ url, upload }: { url: string; /** Files are sent with it, not shown. */ upload?: boolean }) {
  const on = url.startsWith("https:");
  return (
    <Tip tip={upload ? (on ? "Secure. Opens anywhere." : "Not https: only people who can reach this address can open it, and what they send is not encrypted on its way.") : on ? "Secure. Opens anywhere and previews in Discord."
      : "Not https: Discord will not play videos, and only people who can reach this address can open it."}>
      <button type="button" className="secure" data-off={on ? undefined : ""}>{on ? <LockIcon /> : <LockOpenIcon />}{on ? "HTTPS" : "HTTP"}</button>
    </Tip>
  );
}

export function Tick({ name, on, children }: { name: string; on?: boolean; children: React.ReactNode }) {
  return (
    <Checkbox.Root name={name} defaultChecked={on}>
      <Checkbox.Control><Checkbox.Indicator><CheckIcon /></Checkbox.Indicator></Checkbox.Control>
      <Checkbox.Label>{children}</Checkbox.Label>
      <Checkbox.HiddenInput />
    </Checkbox.Root>
  );
}

export const fullAddress = (url: string) => (url.startsWith("/") ? location.origin + url : url);

/** A link and the button that copies it. */
export function Address({ url }: { url: string }) {
  const field = useRef<HTMLInputElement>(null);
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try { await navigator.clipboard.writeText(url); } catch { // browsers offer it on https only
      field.current!.select();
      if (!document.execCommand("copy")) return;
    }
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };
  return (
    <div className="linked">
      <input ref={field} className="input" readOnly value={url} aria-label="Link" onFocus={(e) => e.currentTarget.select()} />
      <Button look="solid" onClick={() => void copy()}>{copied ? <CheckIcon /> : <CopyIcon />}{copied ? "Copied" : "Copy"}</Button>
    </div>
  );
}

/** Removing a link, sending it on and looking at it. */
export function LinkButtons({ url, onRemove }: { url: string; onRemove?: () => void }) {
  const [sure, setSure] = useState(false);
  return (
    <div className="row2">
      {onRemove && (sure ? <Button look="danger" onClick={onRemove}>Remove it for everyone</Button> : <Button onClick={() => setSure(true)}>Remove link</Button>)}
      {"share" in navigator && matchMedia("(pointer: coarse)").matches && <Button look="soft" onClick={() => void navigator.share({ url }).catch(() => {})}><PaperPlaneRightIcon />Send</Button>}
      <Button asChild look="soft"><a href={url} target="_blank"><ArrowSquareOutIcon />Open</a></Button>
    </div>
  );
}

function Link({ x, fresh, onChange, onClose }: { x: Share; fresh: boolean; onChange: (x: Share) => void; onClose: () => void }) {
  const url = fullAddress(x.url);
  const { busy, run, error } = useAction();
  const { jobs, paused, made } = useJobs();

  // Videos get a copy that plays everywhere first.
  const most = useRef(0), left = x.waiting.length;
  most.current = Math.max(most.current, left);
  const mine = jobs.filter((j) => j.kind === "share" && x.waiting.includes(j.file));
  const failed = mine.find((j) => j.error)?.error, going = mine.find((j) => j.progress >= 0)?.progress ?? 0;
  const done = most.current ? Math.round((100 * (most.current - left + going)) / most.current) : 100;
  useEffect(() => {
    if (!left) return;
    for (const f of x.waiting) quiet.add(f);
    follow();
  }, [left, x.id]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { // one more may be ready
    if (left) void api.oneShare(x.id).then(onChange, () => {});
  }, [made, x.id]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <>
      <Dialog.Title>{fresh ? "Your link" : x.title || "Shared link"}</Dialog.Title>
      {(x.locked || x.ends > 0) && <Dialog.Description>{[x.locked && "Password", x.ends && `Until ${dayHere(x.ends)}`].filter(Boolean).join(", ")}</Dialog.Description>}
      <div className="body stack">
        <div className="linked-head">
          <span className="hint">{files(x.count)}{x.views ? `, opened ${x.views === 1 ? "once" : `${x.views.toLocaleString("en")} times`}` : ""}</span>
          <Secure url={url} />
        </div>
        <Address url={url} />
        {failed ? <p className="error" role="alert">A video could not be made ready. {failed}</p> : left > 0 && (
          <Progress.Root value={done} aria-label="Getting ready">
            <p role="status">{paused ? "Waiting: the queue is paused" : `Preparing ${most.current === 1 ? "video" : "videos"}, ${done}%`}</p>
            <Progress.Track><Progress.Range /></Progress.Track>
          </Progress.Root>
        )}
        {!x.mine && <p className="hint">{x.by ? `Made by ${x.by}. ` : ""}Only an admin or whoever made it can change it.</p>}
        {x.mine && <Fold title="Options">
          <form className="stack" key={`${x.name}${x.locked}${x.ends}${x.originals}`} onSubmit={(e) => {
            e.preventDefault();
            const t = terms(new FormData(e.currentTarget));
            void run(async () => { onChange(await api.changeShare(x.id, t)); say("Link saved"); });
          }}>
            <Fields x={x} />
            <div><Button type="submit" look="soft" busy={busy}>Save</Button></div>
          </form>
        </Fold>}
        {error}
        <LinkButtons url={url} onRemove={x.mine ? () => void run(async () => { await api.removeShare(x.id); say("Link removed"); onClose(); }) : undefined} />
      </div>
    </>
  );
}
