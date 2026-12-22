import { Popover } from "@ark-ui/react/popover";
import { Portal } from "@ark-ui/react/portal";
import { useState, type ComponentProps, type ReactNode } from "react";
import { files } from "./api.ts";
import { ArrowDownIcon, ArrowUpIcon } from "./icons.tsx";
import { Sheet } from "./PhoneBrowse.tsx";
import { everything, filtering, ways, type By, type Extra, type Filters, type Sort } from "./sorting.ts";
import { Button } from "./ui.tsx";

interface Props {
  sort: Sort; onSort: (s: Sort) => void;
  filters: Filters; onFilters: (f: Filters) => void;
  extra: Extra | null;
  /** How many files are shown. */
  count: number;
  phone: boolean; onClose: () => void;
  /** The buttons that make the pictures larger and smaller. A phone has no other room for them. */
  zoom: ReactNode;
}

/** Opens from the button above the pictures. Everything takes effect at once. */
export default function Sorting({ phone, onClose, zoom, ...p }: Props) {
  const [open, setOpen] = useState(true);
  const button = () => document.getElementById("rail-sort");
  if (phone) return (
    <Sheet open={open} onOpen={setOpen} onGone={onClose} label="Sort and filter">
      <div className="list sorter"><Fields {...p} /><div className="sizes"><h3>Picture size</h3>{zoom}</div></div>
      <div className="row2 sorter-foot"><Clear {...p} /><Button look="solid" onClick={() => setOpen(false)}>Show {files(p.count)}</Button></div>
    </Sheet>
  );
  return (
    <Popover.Root open={open} onOpenChange={(d) => setOpen(d.open)} onExitComplete={onClose} lazyMount unmountOnExit
      positioning={{ placement: "bottom-end", gutter: 10, getAnchorElement: button }} finalFocusEl={button}>
      <Portal>
        <Popover.Positioner>
          <Popover.Content className="float sorting" aria-label="Sort and filter">
            <div className="list sorter"><Fields {...p} /></div>
            {filtering(p.filters) > 0 && <div className="row2 sorter-foot"><span className="hint">{files(p.count)}</span><Clear {...p} /></div>}
          </Popover.Content>
        </Popover.Positioner>
      </Portal>
    </Popover.Root>
  );
}

type Inside = Omit<Props, "phone" | "onClose" | "zoom">;

const Clear = ({ filters, onFilters }: Inside) => <Button look="soft" disabled={!filtering(filters)} onClick={() => onFilters(everything)}>Clear filters</Button>;

function Fields({ sort, onSort, filters, onFilters, extra }: Inside) {
  const set = (k: keyof Filters) => (v: string) => onFilters({ ...filters, [k]: v });
  const number = { type: "number", inputMode: "decimal", min: 0, step: "any" } as const;
  return (
    <>
      <h3>Sort by</h3>
      <div role="group" aria-label="Sort by">
        {(Object.keys(ways) as By[]).map((by) => {
          const w = ways[by], on = sort.by === by, up = on ? sort.up : w.up;
          return ( // pressing the one in use turns it round
            <button key={by} className="item" aria-pressed={on} data-selected={on || undefined} onClick={() => onSort({ by, up: on ? !sort.up : w.up })}>
              <span>{w.name}</span>{on && <><small>{w.said[Number(up)]}</small>{up ? <ArrowUpIcon /> : <ArrowDownIcon />}</>}
            </button>
          );
        })}
      </div>
      <h3>Show only</h3>
      <Between label="Date" from={filters.after} to={filters.before} onFrom={set("after")} onTo={set("before")} type="date" />
      <Between label="Size in MB" from={filters.over} to={filters.under} onFrom={set("over")} onTo={set("under")} {...number} />
      <Between label="Length in minutes" from={filters.longer} to={filters.shorter} onFrom={set("longer")} onTo={set("shorter")} {...number} />
      {extra && extra.types.length > 1 && <Several label="Type" all={extra.types} on={filters.types} onSet={(types) => onFilters({ ...filters, types })} />}
      {extra && extra.autos.length > 0 && <Several label="Automatic tags" all={extra.autos} on={filters.autos} onSet={(autos) => onFilters({ ...filters, autos })} />}
    </>
  );
}

function Several({ label, all, on, onSet }: { label: string; all: string[]; on: string[]; onSet: (l: string[]) => void }) {
  return (
    <fieldset>
      <legend>{label}</legend>
      <div className="shapes">
        {all.map((t) => <Button key={t} look="soft small" aria-pressed={on.includes(t)} onClick={() => onSet(on.includes(t) ? on.filter((x) => x !== t) : [...on, t])}>{t}</Button>)}
      </div>
    </fieldset>
  );
}

function Between({ label, from, to, onFrom, onTo, ...p }: { label: string; from: string; to: string; onFrom: (v: string) => void; onTo: (v: string) => void } & Omit<ComponentProps<"input">, "ref">) {
  return (
    <fieldset>
      <legend>{label}</legend>
      <div className="between">
        <input {...p} className="input" aria-label={`${label}, from`} value={from} onChange={(e) => onFrom(e.target.value)} />
        <span aria-hidden>to</span>
        <input {...p} className="input" aria-label={`${label}, to`} value={to} onChange={(e) => onTo(e.target.value)} />
      </div>
    </fieldset>
  );
}
