import { useLayoutEffect, useRef, type ReactNode } from "react";
import { files, type Group, type Library, type Shelf } from "./api.ts";
import type { View } from "./App.tsx";
import { EyeSlashIcon, FolderStarIcon, PlusIcon } from "./icons.tsx";
import { coverOf } from "./Lists.tsx";
import { Button, Note } from "./ui.tsx";

let top = 0; // how far it was scrolled, for coming back from an album

interface Props {
  groups: Record<Shelf, Group[]>;
  /** Whether the server has answered. */
  read: boolean;
  lib: Library;
  /** Only albums with this in their name. */
  find: string;
  onGo: (v: View) => void;
  onAlbum: () => void;
  onPrivate: () => void;
}

/** All albums, each with its newest picture. */
export default function Albums({ groups, read, lib, find, onGo, onAlbum, onPrivate }: Props) {
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => { box.current!.scrollTop = top; }, []);
  const fits = (l: Group[]) => l.filter((g) => g.name.toLowerCase().includes(find.toLowerCase()));
  const albums = fits(groups.albums), own = fits(groups.private);
  const shelf = (kind: "albums" | "private", l: Group[], icon: ReactNode) => (
    <ul className="shelf">
      {l.map((g) => (
        <li key={g.id}>
          <button onClick={() => onGo({ at: kind, id: g.id, name: g.name })}>
            <span className="front">{icon}{!!g.cover && <img src={coverOf(g, lib)} alt="" loading="lazy" draggable={false} onError={(e) => { e.currentTarget.hidden = true; }} />}</span>
            <strong>{g.name}</strong><small>{files(g.count)}</small>
          </button>
        </li>
      ))}
    </ul>
  );
  return (
    <div className="scroller bar albums" ref={box} onScroll={(e) => { top = e.currentTarget.scrollTop; }}>
      <div className="title">
        <h1>Albums</h1>
        <div className="does"><Button look="small soft" onClick={onAlbum}><PlusIcon />New album</Button></div>
      </div>
      {albums.length > 0 && shelf("albums", albums, <FolderStarIcon />)}
      {read && !albums.length && (!find ? <Note title="No albums yet">Make one here, or select files in the library and choose Album.</Note> : !own.length && <Note title="No album has that name" />)}
      {(!find || own.length > 0) && <>
        <div className="title"><h2>Private, only for you</h2><div className="does"><Button look="small soft" onClick={onPrivate}><PlusIcon />New private album</Button></div></div>
        {shelf("private", own, <EyeSlashIcon />)}
      </>}
    </div>
  );
}
