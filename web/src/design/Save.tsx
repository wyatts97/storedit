import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { useState } from "react";
import { api } from "../api.ts";
import { Choice } from "../Choice.tsx";
import { handOver, trapped } from "../downloads.ts";
import type { Medium } from "../studio/state.ts";
import { Button, fail, say } from "../ui.tsx";
import { LARGEST, type Design } from "./design.ts";
import { blob, render, type Format } from "./draw.ts";

/** Makes the finished picture here, at full size, and keeps it in the library or downloads it. */
export default function Save({ d, name, media, open, onClose }: { d: Design; name: string; media: ReadonlyMap<number, Medium>; open: boolean; onClose: () => void }) {
  const [liked, setFormat] = useState<Format>("jpg"), format = !d.bg && liked === "jpg" ? "png" : liked; // a JPEG cannot be see-through
  const [times, setTimes] = useState("1"), [busy, setBusy] = useState("");
  const most = LARGEST / Math.max(d.w, d.h), scales = [0.5, 1, 2, 3].filter((k) => k <= most || k === 1);
  const missing = d.items.some((i) => i.file && media.get(i.file)?.missing), empty = !d.items.some((i) => !i.hidden);
  const problem = empty ? "There is nothing in the design yet." : missing ? "A photo in the design is no longer in the library. Remove it first." : "";
  const file = `${(name.trim() || "Design").replace(/[\\/:*?"<>|]+/g, " ")}.${format}`;
  const make = async (how: "keep" | "download") => {
    setBusy(how);
    try {
      const b = await blob(await render(d, Math.min(Number(times), most), media), format);
      if (how === "keep") {
        const r = await api.savePicture(file, b);
        say({ title: `${r.name} is in your library`, description: "In the folder Designs." });
      } else if (trapped) handOver({ file: new File([b], file, { type: b.type }) });
      else {
        const a = document.createElement("a");
        a.href = URL.createObjectURL(b);
        a.download = file;
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 60_000);
      }
      onClose();
    } catch (e) { fail(e); }
    setBusy("");
  };
  return (
    <Dialog.Root open={open} onOpenChange={(x) => { if (!x.open && !busy) onClose(); }} lazyMount unmountOnExit>
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner>
          <Dialog.Content className="float pop">
            <Dialog.Title>Save {name || "the design"} as a picture</Dialog.Title>
            <Dialog.Description>{problem || "Full size, from the original photos."}</Dialog.Description>
            <div className="body ways">
              <Choice label="Size" value={times} items={scales.map((k): [string, string] => [`${k}`, `${Math.round(d.w * Math.min(k, most))} × ${Math.round(d.h * Math.min(k, most))}${k === 1 ? "" : k < 1 ? ", half" : `, ${k} times`}`])} onChange={setTimes} />
              <Choice label="Kind of picture" value={format} items={[...(d.bg ? [["jpg", "JPEG, small files"] as [string, string]] : []), ["png", d.bg ? "PNG, sharpest" : "PNG, keeps what is see-through"], ["webp", "WebP, smallest"]]} onChange={(v) => setFormat(v as Format)} />
            </div>
            <div className="foot">
              <Button look="soft" disabled={!!busy} onClick={onClose}>Cancel</Button>
              <Button look="soft" disabled={!!problem || !!busy} busy={busy === "download"} onClick={() => void make("download")}>Download</Button>
              <Button look="solid" disabled={!!problem || !!busy} busy={busy === "keep"} onClick={() => void make("keep")}>Save to library</Button>
            </div>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}
