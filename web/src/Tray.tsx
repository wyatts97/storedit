import { Progress } from "@ark-ui/react/progress";
import { XIcon } from "./icons.tsx";
import { FoldButton, Pill, useFold } from "./Pill.tsx";
import { Button } from "./ui.tsx";
import { heading, summary } from "./UploadScreen.tsx";
import { cancel, clear, retry, show, type Progress as Uploads } from "./uploads.ts";

/** The upload screen when it is minimised. Pressing its name brings the screen back. It folds into a line. */
export default function Tray({ u }: { u: Uploads }) {
  const fold = useFold("uploads"), part = Math.min(1, u.sent / Math.max(1, u.bytes));
  if (fold.folded) return (
    <div className="pills">
      <Pill {...fold} bad={u.failed.length + u.stray > 0} part={u.active ? part : undefined} text={u.active ? (u.waiting ? "Reconnecting…" : `${heading(u)}, ${Math.floor(100 * part)}%`) : heading(u)} />
      {!u.active && <Button className="float" look="icon" aria-label="Close" onClick={clear}><XIcon /></Button>}
    </div>
  );
  return (
    <div className="tray float" role="status">
      <div>
        <button className="more" onClick={() => show(true)} aria-label={`${heading(u)}. Show every file`}><strong>{heading(u)}</strong></button>
        {u.active ? <Button look="small" onClick={cancel}>Cancel</Button>
          : <Button look="small icon" aria-label="Close" onClick={clear}><XIcon /></Button>}
        {u.active && <FoldButton {...fold} />}
      </div>
      {u.active && (
        <Progress.Root value={u.sent} max={u.bytes || 1} aria-label="Upload progress">
          <Progress.Track><Progress.Range /></Progress.Track>
        </Progress.Root>
      )}
      <p>{summary(u)}</p>
      {u.again && !u.active && <Button look="soft small" onClick={retry}>Try again</Button>}
    </div>
  );
}
