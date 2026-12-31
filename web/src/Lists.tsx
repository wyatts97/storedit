import { createTreeCollection, TreeView } from "@ark-ui/react/tree-view";
import { CaretRightIcon, EyeSlashIcon, FilmStripIcon, FolderIcon, FolderStarIcon, LockIcon, PaintBrushIcon, PlusIcon, TagIcon, UploadSimpleIcon } from "./icons.tsx";
import { useEffect, useMemo, useState } from "react";
import { api, bytes, dayHere, files, placeOf, thumb, thumbOf, type Automatic, type Group, type Inlet, type Kind, type Library, type Project, type Share, type Shelf } from "./api.ts";
import type { View } from "./App.tsx";
import { Button, Lost } from "./ui.tsx";

export type Section = Kind | "folders" | "studio" | "links";
export interface ListsProps {
  view: View;
  groups: Record<Shelf, Group[]>;
  automatic: Automatic | null;
  lib: Library | null;
  projects: Project[];
  onGo: (v: View) => void;
  onLink: (x: Share) => void;
  /** Opens an upload link, or makes one. */
  onInlet: (x?: Inlet) => void;
  /** Makes a private album. */
  onPrivate: () => void;
  onAlbum: () => void;
}

/** The albums, folders, tags or studio projects to choose from. */
export function List({ section, ...p }: ListsProps & { section: Section }) {
  if (section === "folders") return <Folders {...p} />;
  if (section === "studio") return <Projects {...p} />;
  if (section === "links") return <Links {...p} />;
  // The headers are only needed when there are tags of both sorts to tell apart.
  if (section === "tags" && p.automatic?.tags.length) return <><h3 className="kind">Automatic</h3><Autos {...p} /><h3 className="kind">User created</h3><Groups key={section} kind={section} {...p} /></>;
  if (section === "albums") return <>
    {p.groups.albums.length + p.groups.private.length > 0 && <div className="list"><button className="item" onClick={() => p.onGo({ at: "shelf" })}><FolderStarIcon /><span>All albums</span></button></div>}
    <Groups key={section} kind="albums" {...p} />
    <div className="list"><button className="item" onClick={p.onAlbum}><PlusIcon /><span>New album</span></button></div>
    <h3 className="kind">Private, only for you</h3>
    {p.groups.private.length > 0 && <Groups kind="private" {...p} />}
    <div className="list"><button className="item" onClick={p.onPrivate}><PlusIcon /><span>New private album</span></button></div>
  </>;
  return <Groups key={section} kind={section} {...p} />;
}

/** The picture of an album: its newest file. What the library says is newer than what came with the album. */
export function coverOf(g: Group, lib: Library | null) {
  const i = lib && g.cover ? placeOf(lib, g.cover) : -1;
  return i >= 0 ? thumb(lib!, i) : thumbOf(g.cover!, g.v!);
}

/** Tags Storedit gives by itself, apart from those people made. */
function Autos({ automatic, view, onGo }: ListsProps) {
  if (!automatic?.tags.length) return null;
  return (
    <div className="autos" role="group" aria-label="Automatic tags">
      {automatic.tags.map((t) => <Button key={t.name} look="small soft" aria-current={(view.at === "automatic" && view.name === t.name) || undefined} onClick={() => onGo({ at: "automatic", name: t.name })}>{t.name}<small>{t.count.toLocaleString("en")}</small></Button>)}
    </div>
  );
}

function Groups({ kind, groups, view, lib, onGo }: ListsProps & { kind: Shelf }) {
  const [find, setFind] = useState("");
  const all = groups[kind], Icon = kind === "private" ? EyeSlashIcon : kind === "albums" ? FolderStarIcon : TagIcon;
  if (!all.length) return <p className="hint">{kind === "albums" ? "No albums yet." : "No tags yet. Select some files and choose Tag."}</p>;
  return (
    <>
      {all.length > 10 && <input className="input find" type="search" aria-label={`Find in ${kind === "private" ? "private albums" : kind}`} placeholder="Find" value={find} onChange={(e) => setFind(e.target.value)} />}
      <div className="list">
        {all.filter((g) => g.name.toLowerCase().includes(find.trim().toLowerCase())).map((g) => (
          <button key={g.id} className="item" aria-current={(view.at === kind && view.id === g.id) || undefined} onClick={() => onGo({ at: kind, id: g.id, name: g.name })}>
            {g.cover ? <img className="cover" src={coverOf(g, lib)} alt="" loading="lazy" /> : <Icon />}<span>{g.name}</span><small>{g.count.toLocaleString("en")}</small>
          </button>
        ))}
      </div>
    </>
  );
}

function Links({ onLink, onInlet }: ListsProps) {
  const [both, setBoth] = useState<[Share[], Inlet[]] | null>(null);
  const [why, setWhy] = useState("");
  const load = () => { setWhy(""); void Promise.all([api.shares(), api.inlets()]).then(setBoth, (e) => setWhy(e.message)); };
  useEffect(load, []);
  if (why) return <Lost title="Your links did not load" why={why} onAgain={load} />;
  if (!both) return null;
  const [l, inlets] = both, until = (x: { ends: number }) => (x.ends ? `, until ${dayHere(x.ends)}` : "");
  return (<>
    {!l.length && <p className="hint">No links yet. Select some files and choose Share.</p>}
    {l.length > 0 && <div className="list links">
      {l.map((x) => (
        <button key={x.id} className="item" onClick={() => onLink(x)}>
          {x.first ? <img src={`/api/thumb/${x.first}`} alt="" /> : <i />}
          <span><b>{x.title || files(x.count)}</b><small>{x.views === 1 ? "Opened once" : x.views ? `Opened ${x.views.toLocaleString("en")} times` : "Not opened yet"}{until(x)}</small></span>
          {x.locked && <LockIcon aria-label="Has a password" />}
        </button>
      ))}
    </div>}
    <h3 className="kind">For sending you files</h3>
    <div className="list links">
      {inlets.map((x) => (
        <button key={x.id} className="item" onClick={() => onInlet(x)}>
          <i><UploadSimpleIcon /></i>
          <span><b>{x.name || (x.into ? `Into ${x.into}` : "Upload link")}</b><small>{x.files ? `${files(x.files)}, ${bytes(x.bytes)}` : "Nothing sent yet"}{until(x)}</small></span>
          {x.locked && <LockIcon aria-label="Has a password" />}
        </button>
      ))}
    </div>
    <div className="list"><button className="item" onClick={() => onInlet()}><PlusIcon /><span>New upload link</span></button></div>
  </>);
}

interface Node { path: string; name: string; count: number; children: Node[] }

/** Every folder that holds files, with those of its subfolders counted too. */
function tree(lib: Library | null): Node {
  const root: Node = { path: "", name: "", count: 0, children: [] }, at = new Map([["", root]]);
  const node = (path: string): Node => {
    let n = at.get(path);
    if (!n) {
      const cut = path.lastIndexOf("/");
      n = { path, name: path.slice(cut + 1), count: 0, children: [] };
      at.set(path, n);
      node(path.slice(0, Math.max(0, cut))).children.push(n);
    }
    return n;
  };
  if (lib) {
    const own = new Uint32Array(lib.dirs.length);
    for (const f of lib.f) own[f]++;
    lib.dirs.forEach((d, f) => { if (own[f]) for (let p = d; p; p = p.slice(0, Math.max(0, p.lastIndexOf("/")))) node(p).count += own[f]; });
  }
  for (const n of at.values()) n.children.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
  return root;
}

function Folders({ lib, view, onGo }: ListsProps) {
  const collection = useMemo(() => createTreeCollection<Node>({ nodeToValue: (n) => n.path, nodeToString: (n) => n.name, rootNode: tree(lib) }), [lib]);
  const here = view.at === "folder" ? view.folder : "";
  const top = collection.rootNode.children;
  if (!top.length) return <p className="hint">Your files are not in folders.</p>;
  return (
    <TreeView.Root className="list" collection={collection} selectedValue={here ? [here] : []} expandOnClick={false}
      defaultExpandedValue={[...(top.length === 1 ? [top[0].path] : []), ...here.split("/").map((_, i, a) => a.slice(0, i).join("/")).filter(Boolean)]}
      onSelectionChange={(d) => { if (d.selectedValue[0]) onGo({ at: "folder", folder: d.selectedValue[0] }); }} aria-label="Folders">
      <TreeView.Tree>{top.map((n, i) => <Branch key={n.path} node={n} path={[i]} />)}</TreeView.Tree>
    </TreeView.Root>
  );
}

function Branch({ node, path }: { node: Node; path: number[] }) {
  const label = <><FolderIcon /><span>{node.name}</span><small>{node.count.toLocaleString("en")}</small></>;
  return (
    <TreeView.NodeProvider node={node} indexPath={path}>
      {node.children.length ? (
        <TreeView.Branch>
          <TreeView.BranchControl className="item"><TreeView.BranchTrigger><CaretRightIcon /></TreeView.BranchTrigger>{label}</TreeView.BranchControl>
          <TreeView.NodeContext>
            {(n) => n.expanded && <TreeView.BranchContent>{node.children.map((c, i) => <Branch key={c.path} node={c} path={[...path, i]} />)}</TreeView.BranchContent>}
          </TreeView.NodeContext>
        </TreeView.Branch>
      ) : <TreeView.Item className="item"><i className="noarrow" />{label}</TreeView.Item>}
    </TreeView.NodeProvider>
  );
}

function Projects({ projects }: ListsProps) {
  return (
    <div className="list">
      <a className="item" href="#/studio/new"><PlusIcon /><span>New video</span></a>
      <a className="item" href="#/design/new"><PlusIcon /><span>New design</span></a>
      {projects.map((p) => p.kind === "design"
        ? <a key={p.id} className="item" href={`#/design/${p.id}`}><PaintBrushIcon /><span>{p.name}</span></a>
        : <a key={p.id} className="item" href={`#/studio/${p.id}`}><FilmStripIcon /><span>{p.name}</span></a>)}
    </div>
  );
}
