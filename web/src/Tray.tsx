import { Progress } from "@ark-ui/react/progress";
import { XIcon } from "./icons.tsx";
import { Button } from "./ui.tsx";
import { heading, summary } from "./UploadScreen.tsx";
import { cancel, clear, retry, show, type Progress as Uploads } from "./uploads.ts";

/** The upload screen when it is minimised. Pressing it brings the screen back. */
export default function Tray({ u }: { u: Uploads }) {
  return (
    <div className="tray float" role="status">
      <div>
        <button className="more" onClick={() => show(true)} aria-label={`${heading(u)}. Show every file`}><strong>{heading(u)}</strong></button>
        {u.active ? <Button look="small" onClick={cancel}>Cancel</Button>
          : <Button look="small icon" aria-label="Close" onClick={clear}><XIcon /></Button>}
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
