import { Collapsible } from "@ark-ui/react/collapsible";
import { Progress } from "@ark-ui/react/progress";
import { ChevronDownIcon, XIcon } from "lucide-react";
import { bytes, files } from "./api.ts";
import { Button } from "./ui.tsx";
import { cancel, clear, retry, type Progress as Uploads } from "./uploads.ts";

/** How uploads are going. Loaded with the first upload. */
export default function Tray({ u }: { u: Uploads }) {
  const n = u.failed.length;
  const title = u.active ? `Uploading ${Math.min(u.done + 1, u.total - n)} of ${u.total - n}`
    : u.done ? `Uploaded ${files(u.done - u.duplicates)}` : "Nothing was uploaded";
  return (
    <div className="tray float" role="status">
      <div>
        <strong>{title}</strong>
        {u.active ? <Button look="small" onClick={cancel}>Cancel</Button>
          : <Button look="small icon" aria-label="Close" onClick={clear}><XIcon /></Button>}
      </div>
      {u.active && (
        <Progress.Root value={u.sent} max={u.bytes || 1} aria-label="Upload progress">
          <Progress.Track><Progress.Range /></Progress.Track>
        </Progress.Root>
      )}
      {u.active && <p>{u.waiting ? "The connection dropped. Trying again, nothing is lost." : `${bytes(u.sent)} of ${bytes(u.bytes)}`}</p>}
      {!u.active && u.duplicates > 0 && <p>{files(u.duplicates)} {u.duplicates === 1 ? "was" : "were"} already in your library.</p>}
      {n > 0 && (
        <Collapsible.Root lazyMount>
          <Collapsible.Trigger>{files(n)} could not be uploaded<ChevronDownIcon /></Collapsible.Trigger>
          <Collapsible.Content><ul>{u.failed.slice(0, 100).map((f, i) => <li key={i}><b>{f.name}</b> {f.error}</li>)}</ul></Collapsible.Content>
        </Collapsible.Root>
      )}
      {u.again && !u.active && <Button look="soft small" onClick={retry}>Try again</Button>}
    </div>
  );
}
