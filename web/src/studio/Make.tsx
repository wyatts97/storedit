import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { useState } from "react";
import { api } from "../api.ts";
import { Choice } from "../Choice.tsx";
import { follow } from "../jobs.ts";
import { Button, fail, say } from "../ui.tsx";
import { length, type Project } from "./project.ts";
import { timecode, type Medium } from "./state.ts";
import { ready, write } from "./words.ts";

const even = (v: number) => Math.round(v / 2) * 2;
const base64 = async (c: HTMLCanvasElement) => {
  const blob = await new Promise<Blob | null>((ok) => c.toBlob(ok, "image/png"));
  if (!blob) throw new Error("The text could not be drawn.");
  return new Promise<string>((ok) => { const r = new FileReader(); r.onload = () => ok((r.result as string).split(",")[1]); r.readAsDataURL(blob); });
};

/** The server makes the video; the words are drawn here, so they come out as they look. */
export async function make(p: Project, name: string, side: number, codec: string) {
  const words: Record<string, string> = {}, short = side || Math.min(p.w, p.h);
  for (const t of p.tracks) for (const c of t.clips) if (c.kind === "text") {
    await ready(c.words!);
    words[c.id] = await base64(write(c.words!, short * Math.min(4, Math.max(1, c.scale ?? 1))));
  }
  await api.makeVideo({ name, project: p, words, side, codec });
}

export default function Make({ p, name, media, open, onClose }: { p: Project; name: string; media: ReadonlyMap<number, Medium>; open: boolean; onClose: () => void }) {
  const own = Math.min(p.w, p.h), [side, setSide] = useState(`${own}`), [codec, setCodec] = useState("h264"), [busy, setBusy] = useState(false);
  const missing = p.tracks.some((t) => t.clips.some((c) => c.file && media.get(c.file)?.missing)), files = p.tracks.some((t) => t.clips.some((c) => c.file));
  const dark = length(p) - length({ ...p, tracks: p.tracks.filter((t) => t.kind === "picture") });
  const problem = !length(p) ? "There is nothing on the timeline yet." : !files ? "Add a video, photo or sound from your library first." : missing ? "A file on the timeline is no longer in the library. Remove it first." : "";
  const go = async () => {
    setBusy(true);
    try {
      await make(p, name, Number(side) === own ? 0 : Number(side), codec);
      follow();
      say({ title: "Your video is being made", description: "It will be in your library, in the folder Studio. You can close this page." });
      onClose();
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const sizes: [string, string][] = [...new Set([720, 1080, 1440, 2160, own])].sort((a, b) => a - b).map((s) => [`${s}`, `${even((p.w * s) / own)} × ${even((p.h * s) / own)}${s === 2160 ? " (4K)" : ""}`]);
  return (
    <Dialog.Root open={open} onOpenChange={(d) => { if (!d.open) onClose(); }} lazyMount unmountOnExit>
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner>
          <Dialog.Content className="float pop">
            <Dialog.Title>Export {name}</Dialog.Title>
            <Dialog.Description>{problem || `${timecode(length(p), p.fps)} at ${p.fps} frames per second. The server makes it and puts it in your library.${dark > p.fps ? ` The last ${Math.round(dark / p.fps)} seconds have sound but no picture.` : ""}`}</Dialog.Description>
            <div className="body ways">
              <Choice label="Size" value={side} items={sizes} onChange={setSide} />
              <Choice label="Kind of video" value={codec} items={[["h264", "H.264, plays everywhere"], ["hevc", "HEVC, smaller files"]]} onChange={setCodec} />
            </div>
            <div className="foot">
              <Button look="soft" onClick={onClose}>Cancel</Button>
              <Button look="solid" disabled={!!problem} busy={busy} onClick={() => void go()}>Export</Button>
            </div>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}
