import { Menu } from "@ark-ui/react/menu";
import { Portal } from "@ark-ui/react/portal";
import { ArrowClockwiseIcon, ArrowCounterClockwiseIcon, ArrowsClockwiseIcon, ArrowsInSimpleIcon, ArrowsMergeIcon, CalendarBlankIcon, ClipboardTextIcon, CopySimpleIcon, DownloadSimpleIcon, EyeIcon, EyeSlashIcon, FilmStripIcon, FolderMinusIcon, FolderStarIcon, HeartStraightIcon, LinkIcon, ListChecksIcon, LockIcon, LockOpenIcon, PaintBrushIcon, PencilSimpleIcon, SlidersHorizontalIcon, TagIcon, TrashIcon } from "./icons.tsx";
import { useEffect, useState, type ReactNode } from "react";
import { files } from "./api.ts";

export type Act = "open" | "edit" | "share" | "convert" | "compress" | "name" | "date" | "zip" | "favourite" | "album" | "tag" | "select" | "join" | "paste" | "left" | "right" | "take" | "trash" | "restore" | "erase" | "twins" | "lock" | "hide" | "unlock";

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
  /** What these are in if nobody else sees them: "locked album", or the name of a private one. */
  apart: string;
  /** Whether light and colour were copied, to paste on these. */
  pastes: boolean;
  joins: boolean;
  /** Whether it may be a duplicate. */
  twin: boolean;
  /** The album or tag that is open. */
  group: string;
  studio: boolean;
  /** Whether the server can edit videos. */
  clips: boolean;
  admin: boolean;
  onAct: (what: Act, ids: number[]) => void;
  onClose: (n: number) => void;
}

/** What can be done with some files. Opens with a right click on a picture, or from the bar under a selection. */
export default function FileMenu({ n, ids, at, from, kinds, liked, trashed, apart, pastes, joins, twin, group, studio, clips, admin, onAct, onClose }: Props) {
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
  const turns = clips || kinds.includes(1);
  const download = one ? link("download", <DownloadSimpleIcon />, "Download", `/api/file/${ids[0]}?download=1`, { download: true }) : item("zip", <DownloadSimpleIcon />, "Download");
  const groups: ReactNode[][] = trashed ? [
    [one && item("open", <EyeIcon />, "Open"), download],
    [item("restore", <ArrowCounterClockwiseIcon />, "Restore"), admin && item("erase", <TrashIcon />, "Delete forever")],
  ] : [
    [one && item("open", <EyeIcon />, "Open"), one && (clips || kinds[0] === 1) && item("edit", <SlidersHorizontalIcon />, "Edit"), one && item("name", <PencilSimpleIcon />, "Rename", "F2")],
    [!apart && item("share", <LinkIcon />, "Share"), item("convert", <ArrowsClockwiseIcon />, "Convert"), admin && item("compress", <ArrowsInSimpleIcon />, "Compress"), download, joins && item("join", <ArrowsMergeIcon />, "Join"),
      studio && link("studio", <FilmStripIcon />, "Open in studio", `#/studio/new?media=${ids.join()}`, {}),
      studio && kinds.some((k) => k === 1) && link("design", <PaintBrushIcon />, "Use in a design", `#/design/new?media=${ids.filter((_, k) => kinds[k] === 1).join()}`, {}),
      pastes && item("paste", <ClipboardTextIcon />, "Paste edits")],
    [!apart && item("favourite", <HeartStraightIcon />, liked ? "Unfavourite" : "Favourite", "F"), !apart && item("album", <FolderStarIcon />, "Add to album"), !apart && item("tag", <TagIcon />, "Add tag"), item("date", <CalendarBlankIcon />, "Change date"),
      turns && item("right", <ArrowClockwiseIcon />, "Turn right", "R"), turns && item("left", <ArrowCounterClockwiseIcon />, "Turn left", "Shift+R"),
      one && from.matches(".tile") && item("select", <ListChecksIcon />, "Select"), one && twin && item("twins", <CopySimpleIcon />, "Compare duplicates"), group && item("take", <FolderMinusIcon />, `Take out of ${group}`)],
    apart ? [item("unlock", <LockOpenIcon />, `Take out of ${apart}`), item("hide", <EyeSlashIcon />, apart === "locked album" ? "Move to private album" : "Move to another private album"), item("erase", <TrashIcon />, "Delete forever", "Del")]
      : [item("hide", <EyeSlashIcon />, "Move to private album"), item("lock", <LockIcon />, "Move to locked album"), item("trash", <TrashIcon />, "Move to trash", "Del")],
  ];
  return (
    <Menu.Root open={open} onOpenChange={(d) => setOpen(d.open)} onExitComplete={() => onClose(n)} lazyMount unmountOnExit
      aria-label={one ? (kinds[0] === 2 ? "Video" : "Photo") : files(ids.length)} finalFocusEl={() => from}
      positioning={{ placement: "bottom-start", gutter: 4, overlap: true, getAnchorRect: () => at }}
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
