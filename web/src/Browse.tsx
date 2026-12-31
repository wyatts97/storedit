import { Popover } from "@ark-ui/react/popover";
import { Portal } from "@ark-ui/react/portal";
import { useState } from "react";
import { List, type ListsProps, type Section } from "./Lists.tsx";

const names = { albums: "Albums", folders: "Folders", tags: "Tags", studio: "Videos and designs", links: "Links" };

/** The menu beside the rail. Loaded the first time one is opened. */
export default function Browse({ section, onClose, ...lists }: ListsProps & { section: Section; onClose: () => void }) {
  const [open, setOpen] = useState(true);
  const button = () => document.getElementById(`rail-${section}`);
  return (
    <Popover.Root open={open} onOpenChange={(d) => setOpen(d.open)} onExitComplete={onClose} lazyMount unmountOnExit
      positioning={{ placement: "right", gutter: 16, getAnchorElement: button }} finalFocusEl={button}>
      <Portal>
        <Popover.Positioner>
          <Popover.Content className="float">
            <Popover.Title>{names[section]}</Popover.Title>
            <List section={section} {...lists} onGo={(v) => { setOpen(false); lists.onGo(v); }} onLink={(x) => { setOpen(false); lists.onLink(x); }} onInlet={(x) => { setOpen(false); lists.onInlet(x); }} onPrivate={() => { setOpen(false); lists.onPrivate(); }} onAlbum={() => { setOpen(false); lists.onAlbum(); }} />
          </Popover.Content>
        </Popover.Positioner>
      </Portal>
    </Popover.Root>
  );
}
