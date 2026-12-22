import { Dialog } from "@ark-ui/react/dialog";
import { useEffect, useState } from "react";
import { api, bytes, clock, dayShort, type Item, original, placeOf, sheet, thumb, type Library, type Twins } from "./api.ts";
import { useAction } from "./forms.tsx";
import { CaretLeftIcon, CaretRightIcon } from "./icons.tsx";
import { Player } from "./player/index.tsx";
import { Button, say } from "./ui.tsx";
import { Card, Row } from "./Rows.tsx";

type Group = Twins["groups"][number];

/** Whether every file in it is the same one. */
const identical = (g: Group) => g.sets.every((s) => s === g.sets[0]);

/** Files that are the same as another, which can go without a look: for each, the one to keep and the others. */
export function extras(groups: Group[]) {
  const out: { keep: number; drop: number[] }[] = [];
  for (const g of groups) {
    const by = new Map<number, number[]>();
    g.files.forEach((id, k) => by.set(g.sets[k], [...(by.get(g.sets[k]) ?? []), id]));
    for (const [keep, ...drop] of by.values()) if (drop.length) out.push({ keep, drop });
  }
  return out;
}

interface Props {
  /** The file whose badge was pressed. Without one, all groups are shown one after another. */
  id?: number;
  lib: Library;
  twins: Twins;
  onTrashed: (ids: number[]) => void;
  onChanged: () => void;
  onClose: () => void;
}

/** Shows files that may be the same side by side, to keep one or all of them. */
export default function Duplicates({ id, lib, twins, onTrashed, onChanged, onClose }: Props) {
  // As they were when this opened, so that nothing moves while someone is choosing.
  const [groups, setGroups] = useState(() => (id ? twins.groups.filter((g) => g.files.includes(id)) : twins.groups));
  const [at, setAt] = useState(0);
  const { busy, run, error } = useAction();
  const g = groups[Math.min(at, groups.length - 1)];
  if (!g) {
    return (
      <>
        <Dialog.Title>No duplicates left</Dialog.Title>
        <div className="foot"><Button look="solid" onClick={onClose}>Done</Button></div>
      </>
    );
  }
  const here = Math.min(at, groups.length - 1), same = identical(g);
  const next = () => { if (id) onClose(); else setGroups((l) => l.filter((x) => x !== g)); };
  const keep = (one: number) => void run(async () => {
    const { trashed } = await api.keepOne(one, g.files.filter((x) => x !== one));
    onTrashed(trashed);
    next();
  });
  const keepAll = () => void run(async () => {
    await api.apart(g.files);
    say({ title: `Kept all ${g.files.length}`, description: "They will not be shown as duplicates again.", duration: 10_000, action: { label: "Undo", onClick: () => void api.together(g.files).then(onChanged, () => {}) } });
    onChanged();
    next();
  });
  return (
    <>
      <Dialog.Title>{same ? "Same file" : "These look the same"}</Dialog.Title>
      <Dialog.Description>Keep one and the others go to the trash. It takes over their albums, tags, favourites and share links.</Dialog.Description>
      <div className="body stack">
        <ul className="twins" key={g.files.join()}>
          {g.files.map((f, k) => <Twin key={f} id={f} lib={lib} best={k === 0 && !same} busy={busy} onKeep={() => keep(f)} />)}
        </ul>
        {error}
      </div>
      <div className="foot twin-foot">
        {groups.length > 1 && (
          <div className="pager">
            <Button look="icon" aria-label="Previous" disabled={here === 0} onClick={() => setAt(here - 1)}><CaretLeftIcon /></Button>
            <span>{here + 1} of {groups.length.toLocaleString("en")}</span>
            <Button look="icon" aria-label="Next" disabled={here === groups.length - 1} onClick={() => setAt(here + 1)}><CaretRightIcon /></Button>
          </div>
        )}
        <Button look="soft" disabled={busy} onClick={keepAll}>Keep {g.files.length === 2 ? "both" : "all"}</Button>
      </div>
    </>
  );
}

function Twin({ id, lib, best, busy, onKeep }: { id: number; lib: Library; best: boolean; busy: boolean; onKeep: () => void }) {
  const [x, setX] = useState<Item | null>(null);
  useEffect(() => {
    const c = new AbortController();
    void api.item(id, c.signal).then(setX, () => {});
    return () => c.abort();
  }, [id]);
  const i = placeOf(lib, id), shape = { aspectRatio: i < 0 ? 1 : lib.r[i] / 1000 }, v = i < 0 ? "" : `?v=${lib.v[i]}`;
  return (
    <li>
      {i >= 0 && lib.k[i] === 2 ? <Player style={shape} src={original(lib, i)} poster={thumb(lib, i)} sheet={sheet(lib, i)} download={`/api/file/${id}?download=1`} />
        : <a href={`/api/file/${id}${v}`} target="_blank" rel="noreferrer" title="Open at full size"><img style={shape} src={`/api/preview/${id}${v}`} alt={x?.name ?? ""} /></a>}
      <strong>{x?.name ?? "\u00a0"}</strong>
      <small>{x ? x.dir || "Top folder" : "\u00a0"}</small>
      <p>{x ? <>{x.w > 0 && `${x.w} × ${x.h} · `}{bytes(x.size)}{x.durationMs > 0 && ` · ${clock(x.durationMs / 1000)}`}<br />{dayShort(x.taken)}{x.edit > 0 && " · Edited"}</> : <>&nbsp;<br />&nbsp;</>}</p>
      <Button look={best ? "solid" : "soft"} disabled={busy} aria-label={x ? `Keep ${x.name} in ${x.dir || "the top folder"}` : undefined} onClick={onKeep}>{best ? "Keep best" : "Keep this"}</Button>
    </li>
  );
}

/** In Settings: how many there are, and what to do about them. */
export function DuplicateSettings({ twins, onReview, onTrashed, onLook }: { twins: Twins; onReview: () => void; onTrashed: (ids: number[], left: number) => void; onLook: () => void }) {
  const { busy, run, error } = useAction();
  const [done, setDone] = useState(0);
  useEffect(onLook, []); // eslint-disable-line react-hooks/exhaustive-deps
  const { groups, checking } = twins, extra = extras(groups), sure = extra.length, like = groups.filter((g) => !identical(g)).length, count = extra.reduce((n, x) => n + x.drop.length, 0);
  const clean = () => void run(async () => {
    const gone: number[] = [];
    setDone(0);
    try {
      for (const x of extra) {
        gone.push(...(await api.keepOne(x.keep, x.drop, true)).trashed);
        setDone((n) => n + 1);
      }
    } finally { onTrashed(gone, count - gone.length); }
  });
  return (
    <Card>
      <Row under={groups.length > 0} name={!groups.length ? (checking ? "Looking for duplicates…" : "None found") : sure ? `${sure.toLocaleString("en")} ${sure === 1 ? "file" : "files"} you have more than once` : `${like.toLocaleString("en")} ${like === 1 ? "group" : "groups"} that look the same`}
        hint={groups.length ? [sure > 0 && like > 0 && `${like.toLocaleString("en")} more ${like === 1 ? "group looks" : "groups look"} the same.`, checking && "Still looking…"].filter(Boolean).join(" ") : "Checked after uploads and each look for new files."}>
        {groups.length > 0 && (
          <div className="buttons">
            <Button look="soft small" disabled={busy} onClick={onReview}>Compare side by side</Button>
            {count > 0 && <Button look="soft small" busy={busy} onClick={clean}>{busy ? `${done} of ${extra.length}` : count === 1 ? "Trash 1 identical copy" : `Trash ${count.toLocaleString("en")} identical copies`}</Button>}
          </div>
        )}
      </Row>
      {error}
    </Card>
  );
}
