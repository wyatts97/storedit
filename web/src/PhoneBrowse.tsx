import { Drawer } from "@ark-ui/react/drawer";
import { Portal } from "@ark-ui/react/portal";
import { GearIcon, LinkIcon, ListChecksIcon, LockIcon, TrashIcon, UploadSimpleIcon } from "./icons.tsx";
import { useState, type ReactNode } from "react";
import { List, type ListsProps, type Section } from "./Lists.tsx";
import { StorageBars } from "./Storage.tsx";
import { Switch } from "./Switch.tsx";

export interface More { trash: number; onLinks: () => void; onSelect: () => void; onSettings: () => void; onBackup: () => void }

/** What slides up from the bottom of a phone: the lists, or everything else. */
export default function PhoneBrowse({ what, more, onClose, ...lists }: ListsProps & { what: "lists" | "more" | "links"; more: More; onClose: () => void }) {
  const [open, setOpen] = useState(true);
  const [section, setSection] = useState<Section>(lists.view.at === "tags" || lists.view.at === "automatic" ? "tags" : lists.view.at === "folder" ? "folders" : "albums");
  const then = (f: () => void) => () => { setOpen(false); f(); };
  return (
    <Sheet open={open} onOpen={setOpen} onGone={onClose} label={what === "lists" ? "Albums, folders and tags" : what === "links" ? "Links" : "More"}>
      {what === "lists" ? (
        <>
          <Switch label="List" value={section} onChange={(v) => setSection(v as Section)} items={[["albums", "Albums"], ["folders", "Folders"], ["tags", "Tags"]]} />
          <List section={section} {...lists} onGo={(v) => { setOpen(false); lists.onGo(v); }} onPrivate={then(lists.onPrivate)} onAlbum={then(lists.onAlbum)} />
        </>
      ) : what === "links" ? <><h2>Links</h2><List section="links" {...lists} onLink={(x) => { setOpen(false); lists.onLink(x); }} onInlet={(x) => { setOpen(false); lists.onInlet(x); }} /></> : (
        <div className="list">
          <button className="item" onClick={then(more.onSelect)}><ListChecksIcon /><span>Select files</span></button>
          <button className="item" onClick={then(more.onBackup)}><UploadSimpleIcon /><span>Back up this phone</span></button>
          <button className="item" onClick={more.onLinks}><LinkIcon /><span>Links</span></button>
          <button className="item" aria-current={lists.view.at === "locked" || undefined} onClick={then(() => lists.onGo({ at: "locked" }))}><LockIcon /><span>Locked album</span></button>
          <button className="item" aria-current={lists.view.at === "trash" || undefined} onClick={then(() => lists.onGo({ at: "trash" }))}><TrashIcon /><span>Trash</span><small>{more.trash || ""}</small></button>
          <button className="item" onClick={then(more.onSettings)}><GearIcon /><span>Settings</span></button>
          <StorageBars />
        </div>
      )}
    </Sheet>
  );
}

export function Sheet({ open, onOpen, onGone, label, children }: { open: boolean; onOpen: (o: boolean) => void; onGone?: () => void; label: string; children: ReactNode }) {
  return (
    <Drawer.Root open={open} onOpenChange={(d) => onOpen(d.open)} onExitComplete={onGone} lazyMount unmountOnExit>
      <Portal>
        <Drawer.Backdrop />
        <Drawer.Positioner>
          <Drawer.Content aria-label={label}>
            <Drawer.Grabber><Drawer.GrabberIndicator /></Drawer.Grabber>
            {children}
          </Drawer.Content>
        </Drawer.Positioner>
      </Portal>
    </Drawer.Root>
  );
}
