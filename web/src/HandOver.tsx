import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { Progress } from "@ark-ui/react/progress";
import { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { api, bytes } from "./api.ts";
import { nameIn, type Wanted } from "./downloads.ts";
import { ArrowSquareOutIcon, DownloadSimpleIcon } from "./icons.tsx";
import { Button } from "./ui.tsx";

const LARGEST = 400e6; // Safari holds all of a shared file in memory, more than once, and ends the app when that is too much
const PIECE = 8e6; // gathered here before the browser may put it elsewhere

/** Gets the file. Undefined if it is too large. */
async function bring(url: string, signal: AbortSignal, onStep: (name: string, got: number, size: number) => void): Promise<File | undefined> {
  const r = await api.download(url, signal), name = nameIn(r.headers.get("Content-Disposition"));
  const size = Number(r.headers.get("Content-Length")); // 0 for a zip with photos that are still to be drawn
  const parts: Blob[] = [], from = r.body!.getReader();
  let held: Uint8Array<ArrayBuffer>[] = [], weight = 0, got = 0, told = 0;
  onStep(name, 0, size);
  while (size <= LARGEST && got <= LARGEST) {
    const { done, value } = await from.read();
    if (value) { held.push(value); weight += value.length; got += value.length; }
    if (done || weight > PIECE) { parts.push(new Blob(held)); held = []; weight = 0; }
    if (done) return new File(parts, name, { type: r.headers.get("Content-Type") ?? "" });
    if (Date.now() - told > 100) { told = Date.now(); onStep(name, got, size); }
  }
  void from.cancel().catch(() => {});
}

/** Quick files go straight to the share sheet. For others a window tells how far it is, and has the button that sharing then needs. */
function HandOver({ want, onGone }: { want: Wanted; onGone: () => void }) {
  const [view, setView] = useState<"none" | "open" | "closing">("none"), seen = useRef(false);
  const [is, setIs] = useState({ name: "", got: 0, size: 0 });
  const [file, setFile] = useState<File>(), [error, setError] = useState(""), [elsewhere, setElsewhere] = useState("");
  const stop = useRef<AbortController>(null);
  const show = () => { seen.current = true; setView("open"); };
  const close = () => { stop.current?.abort(); if (seen.current) setView("closing"); else onGone(); };

  const share = async (f: File) => {
    try {
      await navigator.share({ files: [f] });
      close();
    } catch (e) {
      const why = (e as Error).name;
      if (why === "AbortError") { if (!seen.current) onGone(); return; } // put away: the window, if there is one, still has the file
      if (why !== "NotAllowedError") setError("The phone did not take the file. Close the app and try again."); // that one only needs a new tap
      show();
    }
  };

  useEffect(() => {
    const c = stop.current = new AbortController(), can = "canShare" in navigator; // only over https
    const soon = window.setTimeout(show, 400);
    void (async () => {
      try {
        const f = "file" in want ? want.file : can ? await bring(want.url, c.signal, (name, got, size) => { if (!c.signal.aborted) setIs({ name, got, size }); }) : undefined;
        if (c.signal.aborted) return;
        clearTimeout(soon);
        if (f && can) {
          setIs({ name: f.name, got: f.size, size: f.size });
          setFile(f);
          await share(f);
          return;
        }
        if ("file" in want) setError("Saving from the home screen needs an https address. You can save it to the library instead.");
        else setElsewhere(can ? "It is too large to save from the app on the home screen." : "Saving from the home screen needs an https address.");
      } catch (e) {
        if (c.signal.aborted) return;
        clearTimeout(soon);
        setError((e as Error).name === "Error" ? (e as Error).message : "The connection was lost. Try again, and keep Storedit open until it is done.");
      }
      show();
    })();
    return () => { clearTimeout(soon); c.abort(); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  if (view === "none") return null;
  return (
    <Dialog.Root open={view === "open"} closeOnInteractOutside={false} onOpenChange={(d) => { if (!d.open) close(); }} onExitComplete={onGone} lazyMount unmountOnExit>
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner>
          <Dialog.Content className="float pop">
            <Dialog.Title>{error ? "The file was not saved" : elsewhere ? "Download it in the browser" : file ? "Ready to save" : "Getting the file"}</Dialog.Title>
            <Dialog.Description>{error || elsewhere || (file ? "To Photos, to Files or to another app." : "Keep Storedit open until it is done.")}</Dialog.Description>
            <div className="body stack">
              {is.name && <div className="parcel">
                <DownloadSimpleIcon />
                <span><strong>{is.name}</strong><small>{file || !is.got ? is.size > 0 && bytes(is.size) : `${bytes(is.got)}${is.size ? ` of ${bytes(is.size)}` : ""}`}</small></span>
              </div>}
              {!error && !elsewhere && !file && <Progress.Root value={is.size ? Math.floor((100 * is.got) / is.size) : null} aria-label="Download"><Progress.Track><Progress.Range /></Progress.Track></Progress.Root>}
              {elsewhere && <p>If you are asked to sign in, open Storedit in Safari and download it there.</p>}
            </div>
            <div className="foot">
              <Dialog.CloseTrigger className="btn">{file || error || elsewhere ? "Close" : "Cancel"}</Dialog.CloseTrigger>
              {elsewhere && "url" in want ? <Button asChild look="solid"><a href={want.url} target="_blank" onClick={close}><ArrowSquareOutIcon />Open</a></Button>
                : !error && <Button look="solid" disabled={!file} onClick={() => void share(file!)}>Save</Button>}
            </div>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}

const root = createRoot(document.body.appendChild(document.createElement("div")));
let turn = 0;
/** One at a time: a new one takes the place of what was still coming in. */
export function show(want: Wanted) {
  const mine = ++turn;
  root.render(<HandOver key={mine} want={want} onGone={() => { if (mine === turn) root.render(null); }} />);
}
