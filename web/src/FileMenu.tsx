import { Menu } from "@ark-ui/react/menu";
import { Portal } from "@ark-ui/react/portal";
import { ClapperboardIcon, ClipboardPasteIcon, CombineIcon, DownloadIcon, EyeIcon, FolderHeartIcon, FolderXIcon, HeartIcon, LinkIcon, ListChecksIcon, PaletteIcon, PencilIcon, RefreshCwIcon, RotateCcwIcon, SlidersHorizontalIcon, TagIcon, Trash2Icon } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { files } from "./api.ts";

export type Act = "open" | "edit" | "share" | "convert" | "name" | "favourite" | "album" | "tag" | "select" | "join" | "paste" | "take" | "trash" | "restore" | "erase";

export interface MenuFor {
  /** Goes up with every menu, so a new one never takes over the place of the last. */
  n: number;
  ids: number[];
  /** Where it opens, in the window. */
  at: { x: number; y: number; width: number; height: number };
  /** The picture or button it belongs to. */
  from: HTMLElement;
}

interface Props extends MenuFor {
  /** For each file, as in Library.k. */
  kinds: (number | undefined)[];
  liked: boolean;
  trashed: boolean;
  /** Whether light and colour were copied, to paste on these. */
  pastes: boolean;
  joins: boolean;
  /** The album or tag that is open. */
  group: string;
  studio: boolean;
  admin: boolean;
  onAct: (what: Act, ids: number[]) => void;
  onClose: (n: number) => void;
}

/** What can be done with some files. Opens with a right click on a picture, or from the bar under a selection. */
export default function FileMenu({ n, ids, at, from, kinds, liked, trashed, pastes, joins, group, studio, admin, onAct, onClose }: Props) {
  const [open, setOpen] = useState(true);
  const one = ids.length === 1;
  useEffect(() => {
    from.dataset.menu = "";
    return () => { delete from.dataset.menu; };
  }, [from]);
  const item = (value: Act, icon: ReactNode, text: string, key?: string) => <Menu.Item key={value} value={value} className="item">{icon}<span>{text}</span>{key && <kbd>{key}</kbd>}</Menu.Item>;
  const link = (value: string, icon: ReactNode, text: string, href: string, p: { download?: boolean; target?: string }) => (
    <Menu.Item key={value} value={value} className="item" asChild><a href={href} {...p}>{icon}<span>{text}</span></a></Menu.Item>
  );
  const download = one && link("download", <DownloadIcon />, "Download", `/api/file/${ids[0]}?download=1`, { download: true });
  const groups: ReactNode[][] = trashed ? [
    [one && item("open", <EyeIcon />, "Open"), download],
    [item("restore", <RotateCcwIcon />, "Restore"), admin && item("erase", <Trash2Icon />, "Delete forever")],
  ] : [
    [one && item("open", <EyeIcon />, "Open"), one && item("edit", <SlidersHorizontalIcon />, "Edit"), one && item("name", <PencilIcon />, "Rename", "F2")],
    [item("share", <LinkIcon />, "Share"), item("convert", <RefreshCwIcon />, "Convert"), download, joins && item("join", <CombineIcon />, "Join"),
      studio && link("studio", <ClapperboardIcon />, "Open in studio", `#/studio/new?media=${ids.join()}`, {}),
      studio && kinds.some((k) => k === 1) && link("design", <PaletteIcon />, "Use in a design", `#/design/new?media=${ids.filter((_, k) => kinds[k] === 1).join()}`, {}),
      pastes && item("paste", <ClipboardPasteIcon />, "Paste edits")],
    [item("favourite", <HeartIcon />, liked ? "Unfavourite" : "Favourite", "F"), item("album", <FolderHeartIcon />, "Add to album"), item("tag", <TagIcon />, "Add tag"),
      one && from.matches(".tile") && item("select", <ListChecksIcon />, "Select"), group && item("take", <FolderXIcon />, `Take out of ${group}`)],
    [item("trash", <Trash2Icon />, "Move to trash", "Del")],
  ];
  return (
    <Menu.Root open={open} onOpenChange={(d) => setOpen(d.open)} onExitComplete={() => onClose(n)} lazyMount unmountOnExit
      aria-label={one ? (kinds[0] === 2 ? "Video" : "Photo") : files(ids.length)} finalFocusEl={() => from}
      positioning={{ placement: "bottom-start", gutter: 4, getAnchorRect: () => at }}
      onSelect={(d) => { if (d.value !== "download" && d.value !== "studio" && d.value !== "design") onAct(d.value as Act, ids); }}>
      <Portal>
        <Menu.Positioner>
          <Menu.Content className="float">
            {!one && <p>{files(ids.length)}</p>}
            {groups.map((g) => g.filter(Boolean)).filter((g) => g.length).map((g, k) => <div key={k}>{g}</div>)}
          </Menu.Content>
        </Menu.Positioner>
      </Portal>
    </Menu.Root>
  );
}
