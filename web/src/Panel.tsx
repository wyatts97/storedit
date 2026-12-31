import { Collapsible } from "@ark-ui/react/collapsible";
import { Editable } from "@ark-ui/react/editable";
import { ArrowCounterClockwiseIcon, ArrowsClockwiseIcon, CaretDownIcon, CheckIcon, ClipboardTextIcon, CopyIcon, EyeSlashIcon, FilmStripIcon, LinkIcon, LockIcon, LockOpenIcon, PaintBrushIcon, PencilSimpleIcon, PlusIcon, SlidersHorizontalIcon, XIcon } from "./icons.tsx";
import { About, useAbout } from "./About.tsx";
import { api, bytes, dayHere, type Group, type Item, type Kind, type Library } from "./api.ts";
import { lookOf, type Recipe } from "./edit/recipe.ts";
import { Description } from "./Description.tsx";
import { Button, fail } from "./ui.tsx";

export interface PanelProps {
  lib: Library;
  i: number;
  /** Whether there is a studio to open it in. */
  studio: boolean;
  /** Goes up when albums or tags have changed, so they are fetched again. */
  changes: number;
  favourite: boolean;
  trashed: boolean;
  /** What it is in if nobody else sees it: "locked album", or the name of a private one. */
  apart: string;
  /** Moves it to the locked album, or out of where it is. */
  onLock: () => void;
  /** Moves it to a private album. */
  onHide: () => void;
  onFavourite: () => void;
  onAdd: (kind: Kind) => void;
  onTake: (kind: Kind, id: number) => void;
  onGo: (kind: Kind, g: Group) => void;
  onAutomatic: (name: string) => void;
  onTrash: () => void;
  /** Light and colour waiting to be pasted. */
  copied: Recipe | null;
  onCopyLook: (r: Recipe) => void;
  onPaste: () => void;
  /** Quarter turns clockwise. */
  onTurn: (turn: 1 | 3) => void;
  /** Shows another version of this file, 0 for the original. */
  onVersion: (edit: number) => void;
  /** Asks whether to make the edit the only file. */
  onFinal?: (name: string) => void;
  onEdit?: () => void;
  onDate: () => void;
  onRestore: () => void;
  onShare: () => void;
  onConvert: () => void;
  /** Opens another file. */
  onFile: (id: number) => void;
}

/** A file's name. A double click changes it, without its ending. */
function Name({ item, onName }: { item: Item; onName: (name: string) => void }) {
  const dot = item.name.lastIndexOf("."), stem = dot > 0 ? item.name.slice(0, dot) : item.name, end = dot > 0 ? item.name.slice(dot) : "";
  return (
    <Editable.Root key={`${item.id} ${item.name}`} defaultValue={stem} activationMode="dblclick" selectOnFocus maxLength={145} onValueCommit={(d) => {
      const name = d.value.trim();
      if (!name || name === stem) return;
      onName(name + end); // at once; the server has the last word
      api.nameFile(item.id, name + end).then((r) => onName(r.name), (e) => { onName(item.name); fail(e); });
    }}>
      <h1><Editable.Area><Editable.Input aria-label="File name" /><Editable.Preview title="Double-click to rename">{item.name}</Editable.Preview></Editable.Area></h1>
      <Editable.EditTrigger className="btn small icon" aria-label="Rename" title="Rename (F2)"><PencilSimpleIcon /></Editable.EditTrigger>
      <Editable.CancelTrigger className="btn small icon" aria-label="Keep the old name"><XIcon /></Editable.CancelTrigger>
    </Editable.Root>
  );
}

/** A file's name, description, details, albums and tags. */
export function Details({ lib, i, studio, changes, trashed, apart, copied, ...on }: PanelProps) {
  const id = lib.id[i];
  const { item: now, setItem, facts, why } = useAbout(lib, i, true, changes);
  const groups = (kind: Kind, name: string) => (
    <section className="chips">
      <h3>{name}</h3>
      <div>
        {now?.[kind].map((g) => (
          <span className="chip" key={g.id}>
            <button onClick={() => on.onGo(kind, g)}>{g.name}</button>
            <button aria-label={`Take out of ${g.name}`} onClick={() => on.onTake(kind, g.id)}><XIcon /></button>
          </span>
        ))}
        {kind === "tags" && now?.automatic.map((t) => <span className="chip" key={t}><button title="Automatic tag" onClick={() => on.onAutomatic(t)}>{t}</button></span>)}
        <Button look="small" onClick={() => on.onAdd(kind)}><PlusIcon />Add</Button>
      </div>
    </section>
  );
  return (
    <>
      {now && !trashed ? <Name item={now} onName={(name) => setItem((i) => (i?.id === id ? { ...i, name } : i))} /> : <h1>{now?.name ?? "\u00a0"}</h1>}
      {why && <p className="error" role="alert">The details did not load. {why}</p>}
      {now && (trashed ? now.note && <p className="said">{now.note}</p> : <Description key={id} item={now} onNote={(note) => setItem((i) => (i?.id === id ? { ...i, note } : i))} />)}
      <About lib={lib} i={i} item={now} facts={facts} onDate={trashed ? undefined : on.onDate} />
      {!trashed && !apart && <>{groups("albums", "Albums")}{groups("tags", "Tags")}</>}
      {now && (now.source || now.copies.length > 0) && (
        <section className="chips">
          <h3>{now.source ? "Made from" : "Copies"}</h3>
          <div>{(now.source ? [now.source] : now.copies).map((r) => <span className="chip" key={r.id}><button onClick={() => on.onFile(r.id)}>{r.name}<small>{bytes(r.size)}</small></button></span>)}</div>
        </section>
      )}
      {!trashed && now && <Edits item={now} copied={copied} {...on} />}
      {!trashed && <div className="two go">{!apart && <Button look="soft" onClick={on.onShare}><LinkIcon />Share</Button>}<Button look="soft" onClick={on.onConvert}><ArrowsClockwiseIcon />Convert</Button></div>}
      {!trashed && on.onEdit && now?.editable && <Button look="solid go edit" onClick={on.onEdit}><SlidersHorizontalIcon />Edit</Button>}
      {trashed && now && now.until > 0 && <p className="hint">A newer file took its place. This one is deleted for good on {dayHere(now.until)}, unless you restore it.</p>}
      {trashed && <Button look="soft go" onClick={on.onRestore}><ArrowCounterClockwiseIcon />Restore</Button>}
      {studio && lib.k[i] !== 1 && <Button asChild look="soft go"><a href={`#/studio/new?media=${id}`}><FilmStripIcon />Open in studio</a></Button>}
      {studio && lib.k[i] === 1 && <div className="two go"><Button asChild look="soft"><a href={`#/studio/new?media=${id}`}><FilmStripIcon />Studio</a></Button><Button asChild look="soft"><a href={`#/design/new?media=${id}`}><PaintBrushIcon />Design</a></Button></div>}
      {!trashed && (apart ? <Button look="soft go" onClick={on.onLock}><LockOpenIcon /><span>Take out of {apart}</span></Button>
        : <><Button look="soft go" onClick={on.onHide}><EyeSlashIcon />Move to private album</Button><Button look="soft go" onClick={on.onLock}><LockIcon />Move to locked album</Button></>)}
    </>
  );
}

const when = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });

/** Going back to the original or to any earlier version, and copying light and colour. */
function Edits({ item, copied, ...on }: Pick<PanelProps, "copied" | "onCopyLook" | "onPaste" | "onVersion" | "onFinal"> & { item: Item }) {
  const photo = item.kind === 1 && item.editable, look = lookOf(item.recipe), any = Object.keys(look).length > 0;
  if (!item.history.length && !(photo && copied)) return null;
  return (
    <section className="chips edits">
      <h3>Edits</h3>
      <div>
        {item.edit > 0 && <Button look="small soft" onClick={() => on.onVersion(0)}><ArrowCounterClockwiseIcon />Back to original</Button>}
        {item.edit > 0 && item.kind === 2 && on.onFinal && <Button look="small soft" title="Make this edit the only file" onClick={() => on.onFinal!(item.name)}><CheckIcon />Finalize</Button>}
        {photo && any && <Button look="small soft" title="Copy light and colour" onClick={() => on.onCopyLook(look)}><CopyIcon />Copy edits</Button>}
        {photo && copied && <Button look="small soft" title="Paste light and colour" onClick={on.onPaste}><ClipboardTextIcon />Paste edits</Button>}
      </div>
      {item.history.length > 0 && (
        <Collapsible.Root lazyMount unmountOnExit>
          <Collapsible.Trigger>{item.history.length === 1 ? "1 saved version" : `${item.history.length} saved versions`}<CaretDownIcon /></Collapsible.Trigger>
          <Collapsible.Content>
            <ul>
              {[...item.history, { id: 0, by: "", made: 0 }].map((h) => (
                <li key={h.id}><button className="item" aria-current={h.id === item.edit || undefined} onClick={() => { if (h.id !== item.edit) on.onVersion(h.id); }}>
                  <span>{h.id ? when.format(h.made * 1000) : "Original"}</span><small>{h.by}</small>
                </button></li>
              ))}
            </ul>
          </Collapsible.Content>
        </Collapsible.Root>
      )}
    </section>
  );
}
