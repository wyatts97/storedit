import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { Progress } from "@ark-ui/react/progress";
import { useLayoutEffect, useRef, useState, type CSSProperties } from "react";
import { bytes, files } from "./api.ts";
import { iphone } from "./Chooser.tsx";
import { CaretDownIcon, CheckIcon, FileIcon, PlayIcon, XIcon } from "./icons.tsx";
import { useVault } from "./locked.ts";
import { useSmallPicture } from "./smallPictures.ts";
import { Button } from "./ui.tsx";
import { cancel, clear, queue, retry, show, type Job, type Progress as Uploads } from "./uploads.ts";

const ROW = 66; // as in style.css
const n = (v: number) => v.toLocaleString("en");

/** How long is left, roughly. */
export function wait(seconds: number) {
  const m = Math.round(seconds / 60);
  if (m < 1) return "under a minute left";
  return m < 60 ? `${m} min left` : `${Math.floor(m / 60)} h ${m % 60} min left`;
}

/** How it went, or is going, in one line. */
export function summary(u: Uploads) {
  if (u.active) return u.waiting ? "Reconnecting…" : [`${n(u.done)} of ${n(u.total)}`, `${bytes(u.sent)} of ${bytes(u.bytes)}`, u.left !== null && wait(u.left)].filter(Boolean).join(" · ");
  return [u.done > u.already && `${files(u.done - u.already)} uploaded`, u.already > 0 && `${n(u.already)} already in Storedit`, u.failed.length > 0 && `${n(u.failed.length)} left out`, u.stray > 0 && `${n(u.stray)} not in the album`].filter(Boolean).join(" · ");
}
export const heading = (u: Uploads) => (u.active ? (u.checking && !u.sending ? "Checking" : "Uploading") : u.failed.length ? (u.done ? "Some files were left out" : "Nothing was uploaded") : u.stray ? "Uploaded, but not to the album" : "All uploaded");

/** Every file being sent. Loaded with the first upload. Minimised, it is the Tray. */
export default function UploadScreen({ u }: { u: Uploads }) {
  const away = () => (u.active ? show(false) : clear());
  return (
    <Dialog.Root open onOpenChange={(d) => { if (!d.open) away(); }}>
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner className="full">
          <Dialog.Content className="float pop" style={{ "--wide": "560px" } as CSSProperties}>
            <Dialog.Title>{heading(u)}</Dialog.Title>
            <div className="going">
              {u.active && (
                <Progress.Root value={u.sent} max={u.bytes || 1} aria-label="Upload progress">
                  <Progress.Track><Progress.Range /></Progress.Track>
                </Progress.Root>
              )}
              <p>{summary(u)}</p>
              {u.active && <p>Keep Storedit open. If it stops, pick the same files again to carry on.</p>}
              {u.active && iphone() && <Slow />}
            </div>
            <List />
            <div className="foot">
              {u.active ? <>
                <Button onClick={cancel}>Cancel</Button>
                <Button look="soft" onClick={() => show(false)}>Minimise</Button>
              </> : <>
                {u.again && <Button look="soft" onClick={retry}>Try again</Button>}
                <Button look="solid" onClick={clear}>Done</Button>
              </>}
            </div>
            <Dialog.CloseTrigger className="btn icon shut" aria-label={u.active ? "Minimise" : "Close"}>{u.active ? <CaretDownIcon /> : <XIcon />}</Dialog.CloseTrigger>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}

/** The one thing that makes an iPhone quick, until it has been read. */
function Slow() {
  const [read, setRead] = useState(() => { try { return !!localStorage.getItem("format-current"); } catch { return false; } });
  if (read) return null;
  return (
    <div className="callout">
      <p><strong>Slow to start?</strong> In the photo picker, tap Options and set Format to Current.</p>
      <Button look="small soft" onClick={() => { setRead(true); try { localStorage.setItem("format-current", "1"); } catch { /* private window */ } }}>Got it</Button>
    </div>
  );
}

/** Only the rows in view are drawn, so thousands of files are as quick as ten. */
function List() {
  const box = useRef<HTMLDivElement>(null);
  const [top, setTop] = useState(0);
  const [room, setRoom] = useState(0);
  useLayoutEffect(() => {
    const o = new ResizeObserver(() => setRoom(box.current!.clientHeight));
    o.observe(box.current!);
    return () => o.disconnect();
  }, []);
  const l = queue(), from = Math.max(0, Math.floor(top / ROW) - 2), to = Math.min(l.length, Math.ceil((top + room) / ROW) + 2);
  return (
    <div className="sending" ref={box} tabIndex={0} role="group" aria-label="Files" onScroll={(e) => setTop(e.currentTarget.scrollTop)}>
      <ul style={{ height: l.length * ROW }}>
        {l.slice(from, to).map((j, k) => <Row key={j.id} j={j} y={(from + k) * ROW} at={from + k + 1} of={l.length} />)}
      </ul>
    </div>
  );
}

function Row({ j, y, at, of }: { j: Job; y: number; at: number; of: number }) {
  const own = useSmallPicture(j.file), [broken, setBroken] = useState(false);
  const secret = !useVault().open && j.locked;
  const url = secret ? "" : own || (own === "" && j.got ? `/api/thumb/${j.got}` : ""); // such as HEIC outside Safari: the server's, once it has the file
  const video = /\.(mp4|mov|m4v|mkv|webm)$/i.test(j.file.name), part = Math.min(100, Math.floor((100 * j.sent) / Math.max(1, j.file.size)));
  return (
    <li style={{ translate: `0 ${y}px` }} data-state={j.state} data-stray={j.stray || undefined} aria-posinset={at} aria-setsize={of}>
      <span className="mini">{url && !broken ? <img src={url} alt="" onError={() => setBroken(true)} /> : video ? <PlayIcon /> : <FileIcon />}{url && !broken && video && <PlayIcon className="mark" />}</span>
      <div>
        <strong>{secret ? "A locked file" : j.file.name}</strong>
        {j.state === "sending" ? <i className="bit" aria-hidden><b style={{ width: `${part}%` }} /></i>
          : <small>{j.state === "failed" ? j.error : j.stray ? `Not in the album: ${j.error}` : j.state === "done" ? (j.already ? "Already in Storedit" : bytes(j.file.size)) : j.state === "checking" ? "Checking" : bytes(j.file.size)}</small>}
      </div>
      {j.state === "sending" ? <span>{part}%</span> : j.state === "done" && !j.stray ? <CheckIcon aria-label="Done" /> : null}
    </li>
  );
}
