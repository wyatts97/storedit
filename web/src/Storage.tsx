import { Portal } from "@ark-ui/react/portal";
import { Tooltip } from "@ark-ui/react/tooltip";
import { useCallback, useEffect, useState } from "react";
import { api, bytes, type Disk } from "./api.ts";
import { HardDrivesIcon } from "./icons.tsx";

let last: Disk[] = []; // shown while the next answer is on its way

/** Asks again whenever `fresh` changes, and when told to. */
function useDisks(fresh: unknown) {
  const [disks, setDisks] = useState(last), [error, setError] = useState("");
  const look = useCallback(() => void api.storage().then((d) => { last = d; setDisks(d); setError(""); }, (e) => setError(e.message)), []);
  useEffect(look, [look, fresh]);
  return { disks, error: disks.length ? "" : error, look };
}

/** Storedit's part of a disk and what else is on it, from 0 to 1. A little of Storedit still shows. */
function parts(d: Disk) {
  const taken = Math.max(0, d.total - d.free), used = Math.min(d.used, taken); // a file can count here and take less room on disk
  return { used, other: taken - used, mine: d.total && used ? Math.max(0.015, used / d.total) : 0, taken: d.total ? taken / d.total : 0, low: d.free < d.total * 0.05 };
}

function Legend({ d }: { d: Disk }) {
  const p = parts(d);
  return (
    <ul>
      <li data-part="mine">Storedit <b>{bytes(p.used)}</b></li>
      <li data-part="other">Other files <b>{bytes(p.other)}</b></li>
      <li data-part="free">Free <b>{bytes(d.free)}</b></li>
    </ul>
  );
}

const name = (d: Disk, all: Disk[]) => (all.length === 1 ? "Storage" : d.media ? "Media folder" : "Storedit's own folder");
const words = (d: Disk) => `${bytes(d.free)} free of ${bytes(d.total)}`;

const ROUND = 2 * Math.PI * 17;

/** The circle at the end of the rail. Its numbers show on hover, on focus, or when it is tapped. */
export function StorageRing({ fresh }: { fresh: unknown }) {
  const { disks, error, look } = useDisks(fresh);
  const [open, setOpen] = useState(false);
  const d = disks[0], p = d && parts(d); // new files go to the first
  const arc = (part: number) => ({ strokeDasharray: `${part * ROUND} ${ROUND}` });
  return (
    <Tooltip.Root open={open} onOpenChange={(e) => { setOpen(e.open); if (e.open) look(); }} openDelay={150} closeDelay={50} closeOnClick={false} closeOnPointerDown={false}
      positioning={{ placement: "right", gutter: 16 }}>
      <Tooltip.Trigger asChild>
        <button className="ring" data-low={p?.low || undefined} aria-label={d ? `Storage: ${words(d)}. Storedit uses ${bytes(p.used)}` : "Storage"}
          onClick={(e) => { const touch = (e.nativeEvent as PointerEvent).pointerType === "touch"; setOpen((o) => !(touch && o)); }}>
          <svg viewBox="0 0 40 40" aria-hidden>
            <circle cx="20" cy="20" r="17" />
            {p && <><circle data-part="other" cx="20" cy="20" r="17" style={arc(Math.max(p.taken, p.mine))} /><circle data-part="mine" cx="20" cy="20" r="17" style={arc(p.mine)} /></>}
          </svg>
          <HardDrivesIcon />
        </button>
      </Tooltip.Trigger>
      <Portal>
        <Tooltip.Positioner>
          <Tooltip.Content className="float disks">
            {disks.map((d, n) => <section key={n} className="disk"><h3>{name(d, disks)}</h3><p>{words(d)}</p><Legend d={d} /></section>)}
            {!disks.length && <p>{error || "Measuring…"}</p>}
          </Tooltip.Content>
        </Tooltip.Positioner>
      </Portal>
    </Tooltip.Root>
  );
}

/** The bars at the end of the phone's menu. */
export function StorageBars() {
  const { disks, error } = useDisks(null);
  return (
    <div className="disks">
      {disks.map((d, n) => {
        const p = parts(d);
        return (
          <section key={n} className="disk" data-low={p.low || undefined}>
            <h3>{name(d, disks)}</h3><p>{words(d)}</p>
            <div className="fill" aria-hidden><i data-part="other" style={{ width: `${100 * Math.max(p.taken, p.mine)}%` }} /><i data-part="mine" style={{ width: `${100 * p.mine}%` }} /></div>
            <Legend d={d} />
          </section>
        );
      })}
      {!disks.length && <section className="disk"><h3>Storage</h3><p>{error || "Measuring…"}</p><div className="fill" aria-hidden /></section>}
    </div>
  );
}
