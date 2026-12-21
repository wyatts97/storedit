import { Dialog } from "@ark-ui/react/dialog";
import { useEffect, useRef, useState } from "react";
import { files } from "./api.ts";
import { backUp } from "./backup.ts";
import { ADVICE, Chooser, iphone, NOTHING } from "./Chooser.tsx";
import { lastRun, type Run } from "./saved.ts";
import { Button } from "./ui.tsx";
import { ACCEPT, canSend } from "./uploads.ts";

const day = (ms: number) => new Date(ms).toLocaleDateString(undefined, { day: "numeric", month: "long", hour: "numeric", minute: "2-digit" });

/** Where a backup starts. How it goes is shown by the upload screen. */
export default function Backup({ onClose }: { onClose: () => void }) {
  const [last, setLast] = useState<Run | null>(null);
  const [error, setError] = useState("");
  const chooser = useRef<HTMLInputElement>(null);
  useEffect(() => { void lastRun().then((r) => setLast(r ?? null), () => {}); }, []);
  const start = (picked: File[]) => {
    const list = picked.filter((f) => canSend(f.name));
    if (!list.length) { setError("There were no photos or videos in that."); return; }
    onClose();
    backUp(list);
  };
  return (
    <>
      <Dialog.Title>Back up</Dialog.Title>
      <Dialog.Description>Pick everything. Only what is not in Storedit yet is sent.</Dialog.Description>
      <div className="body stack backup">
        <Chooser input={chooser} accept={ACCEPT} onFiles={start} onNothing={() => setError(`${NOTHING}. ${ADVICE}`)} />
        {iphone() && <p className="callout"><strong>In the photo picker, tap Options and set Format to Current.</strong> Otherwise your iPhone may convert everything first, which can take minutes.</p>}
        {error && <p className="error" role="alert">{error}</p>}
        <div><Button look="solid" onClick={() => chooser.current?.click()}>Choose photos and videos</Button></div>
        {last && <p className="hint">{day(last.started)}: {last.left.length > 0 ? `stopped with ${files(last.left.length)} left. Pick the same files again to finish.` : "everything was backed up."}</p>}
        {!isSecureContext && <p className="hint">This address is not https, so the screen cannot be kept on while sending.</p>}
      </div>
    </>
  );
}
