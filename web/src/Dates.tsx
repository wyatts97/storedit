import { Dialog } from "@ark-ui/react/dialog";
import { useState } from "react";
import { api, files, type Dated, type Library } from "./api.ts";
import { Choice } from "./Choice.tsx";
import { TextField } from "./fields.tsx";
import { useAction } from "./forms.tsx";
import { Button, fail, say } from "./ui.tsx";

type How = "at" | "day" | "by" | "name" | "own";
const hints: Record<How, string> = {
  at: "",
  day: "Each file keeps its time.",
  by: "The oldest file gets this date, and the rest move along with it.",
  name: "Finds dates such as the one in IMG-20240512-WA0003.jpg. Files without one stay as they are.",
  own: "The date the camera saved, or else when the file was last changed.",
};

/** Changes when files were taken, in the library only. The clock they show has no time zone, so it is handled as UTC. */
export default function Dates({ ids, lib, onDated, onClose }: { ids: number[]; lib: Library; onDated: () => Promise<unknown>; onClose: () => void }) {
  const one = ids.length === 1;
  const [first] = useState(() => { const s = new Set(ids); return lib.t.reduce((n, t, i) => (s.has(lib.id[i]) && t < n ? t : n), Infinity); });
  const [start] = useState(() => new Date(Number.isFinite(first) ? first * 1000 : Date.now()).toISOString());
  const [how, setHow] = useState<How>(one ? "at" : "day");
  const [day, setDay] = useState(start.slice(0, 10)), [time, setTime] = useState(start.slice(11, 19));
  const { busy, run, error } = useAction();
  const ways: [How, string][] = [...(one ? [["at", "Set the date"]] : [["day", "Put on one day"], ["by", "Move together"]]) as [How, string][], ["name", one ? "Read it from the name" : "Read them from the names"], ["own", "Back to the original"]];
  const timed = how === "at" || how === "by";
  const undo = async (before: Dated[]) => { try { await api.datesBack(before); } catch (e) { fail(e); } await onDated(); };
  return (
    <form onSubmit={(e) => {
      e.preventDefault();
      void run(async () => {
        const at = timed || how === "day" ? Date.parse(`${day}T${timed ? time : "00:00:00"}Z`) / 1000 : 0;
        const { changed, missed, before } = await api.dates(ids, how, how === "by" ? at - first : at);
        if (changed) await onDated();
        const left = missed ? `${files(missed)} had no date in the name` : undefined;
        say(changed ? { title: `Changed the date of ${files(changed)}`, description: left, duration: 10_000, action: { label: "Undo", onClick: () => void undo(before) } } : { title: "No dates were changed", description: left });
        onClose();
      });
    }}>
      <Dialog.Title>{one ? "Change the date" : `Change the date of ${files(ids.length)}`}</Dialog.Title>
      <Dialog.Description>Only in Storedit. The files stay as they are.</Dialog.Description>
      <div className="body stack">
        <Choice label="How" value={how} items={ways} onChange={(v) => setHow(v as How)} />
        {(timed || how === "day") && (
          <div className="when">
            <TextField label="Date" type="date" required min="1800-01-01" max="2199-12-31" value={day} onChange={(e) => setDay(e.target.value)} />
            {timed && <TextField label="Time" type="time" step={1} required value={time} onChange={(e) => setTime(e.target.value)} />}
          </div>
        )}
        {hints[how] && <p className="hint">{hints[how]}</p>}
        {error}
      </div>
      <div className="foot">
        <Dialog.CloseTrigger className="btn">Cancel</Dialog.CloseTrigger>
        <Button type="submit" look="solid" busy={busy}>Change</Button>
      </div>
    </form>
  );
}
