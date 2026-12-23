import { Dialog } from "@ark-ui/react/dialog";
import { Portal } from "@ark-ui/react/portal";
import { Slider } from "@ark-ui/react/slider";
import { ArrowArcLeftIcon, ArrowArcRightIcon, CopySimpleIcon } from "../icons.tsx";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { Button } from "../ui.tsx";
import { useZoom, zoomKey, type Zoom } from "../zoom.tsx";
import { equal, tidy, type Box, type Recipe } from "./recipe.ts";

interface SlideProps { label: string; value: number; min?: number; max?: number; step?: number; from?: "start" | "center"; text?: (v: number) => string; onStart?: () => void; onChange: (v: number) => void }

/** A slider with its name and value. Pressing the value puts it back to 0. */
export function Slide({ label, value, min = -100, max = 100, step = 1, from = "center", text = (v) => (v > 0 && min < 0 ? `+${v}` : `${v}`), onStart, onChange }: SlideProps) {
  return (
    <Slider.Root min={min} max={max} step={step} value={[value]} origin={from} thumbAlignment="center" onValueChange={(d) => { onStart?.(); onChange(d.value[0]); }}>
      <div className="name">
        <Slider.Label>{label}</Slider.Label>
        {from === "center" && value !== 0
          ? <button title="Put back to 0" aria-label={`Put ${label} back to 0`} onClick={() => { onStart?.(); onChange(0); }}>{text(value)}</button>
          : <span>{text(value)}</span>}
      </div>
      <Slider.Control onDoubleClick={() => { if (from === "center") { onStart?.(); onChange(0); } }}>
        <Slider.Track><Slider.Range /></Slider.Track>
        <Slider.Thumb index={0}><Slider.HiddenInput /></Slider.Thumb>
      </Slider.Control>
    </Slider.Root>
  );
}

export interface Edits {
  r: Recipe;
  /** Changes with the same name in a row, such as one slider moving, are undone together. */
  set: (r: Recipe, name?: string) => void;
  undo?: () => void;
  redo?: () => void;
  changed: boolean;
}

export function useEdits(first: Recipe): Edits {
  const [s, setS] = useState(() => ({ list: [tidy(first)], at: 0, name: "", when: 0 }));
  const set = useCallback((r: Recipe, name = "") => setS((s) => {
    const now = performance.now(), same = name && name === s.name && now - s.when < 900 && s.at > 0;
    const list = [...s.list.slice(0, same ? s.at : s.at + 1), tidy(r)];
    return { list, at: list.length - 1, name, when: now };
  }), []);
  const go = (by: number) => () => setS((s) => ({ ...s, at: Math.min(s.list.length - 1, Math.max(0, s.at + by)), name: "" }));
  const r = s.list[s.at];
  return { r, set, undo: s.at > 0 ? go(-1) : undefined, redo: s.at < s.list.length - 1 ? go(1) : undefined, changed: !equal(r, first) };
}

/** How much room an element has. */
export function useRoom(el: RefObject<HTMLElement | null>): [number, number] {
  const [room, setRoom] = useState<[number, number]>([0, 0]);
  useLayoutEffect(() => {
    const o = new ResizeObserver(() => setRoom([el.current!.clientWidth, el.current!.clientHeight]));
    o.observe(el.current!);
    return () => o.disconnect();
  }, [el]);
  return room;
}

/** Keys that work anywhere in the editor. */
export function useKeys(f: (e: KeyboardEvent) => void) {
  const heard = useRef(f);
  useEffect(() => { heard.current = f; });
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (!document.querySelector(".pop")) heard.current(e); };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, []);
}

/** Whether someone is typing there, when letters and numbers are not for keys. */
export const typing = (t: EventTarget | null) => t instanceof Element && !!t.closest("input:not([type=range]):not([type=checkbox]):not([type=radio]), textarea");

/** Bringing the picture in the editor closer. what is said when it should start anew, and size is the picture with all of it seen. drags says where dragging moves it. */
export function useCloser(stage: RefObject<HTMLElement | null>, what: string, size: [number, number], view: Box, drags?: (on: Element, e: PointerEvent) => boolean) {
  const room = useRoom(stage), letGo = useRef<(() => void) | null>(null);
  const zoom = useZoom(stage, what, {
    size: () => size, edge: 40, onTake: () => letGo.current?.(),
    // A crop that is larger than the screen stays where it is, or there would be nothing to move the picture by.
    drags: drags ?? ((on) => {
      const grip = on.closest<HTMLElement>("[data-grip]");
      if (grip?.dataset.grip !== "move") return !grip;
      const a = grip.getBoundingClientRect(), b = stage.current!.getBoundingClientRect();
      return a.left < b.left || a.top < b.top || a.right > b.right || a.bottom > b.bottom;
    }),
  });
  useKeys((e) => { if (!e.ctrlKey && !e.metaKey && !e.altKey && !typing(e.target) && zoomKey(zoom, e.key)) e.preventDefault(); });
  const w = size[0] * zoom.z, h = size[1] * zoom.z, left = (room[0] - w) / 2 + zoom.x, top = (room[1] - h) / 2 + zoom.y;
  const part = (v: number) => Math.min(1, Math.max(0, v)), near = zoom.z > 1;
  const x = near ? part(-left / w) : 0, y = near ? part(-top / h) : 0, x2 = near ? part((room[0] - left) / w) : 1, y2 = near ? part((room[1] - top) / h) : 1;
  return {
    zoom, letGo, w, h,
    box: { left, top, width: w, height: h },
    /** Only what is on screen gets drawn, or it would take far more memory the closer it is. */
    seen: { left: `${x * 100}%`, top: `${y * 100}%`, width: `${(x2 - x) * 100}%`, height: `${(y2 - y) * 100}%` },
    view: [view[0] + x * view[2], view[1] + y * view[3], (x2 - x) * view[2], (y2 - y) * view[3]] as Box,
    pixels: [(x2 - x) * w, (y2 - y) * h].map((v) => Math.max(1, Math.round(v * devicePixelRatio))) as [number, number],
  };
}
export type Closer = ReturnType<typeof useCloser>;
export type { Zoom };

interface FrameProps {
  edits: Edits;
  name: string;
  /** Answers whether the editor may close now. Asks first when there are changes. */
  leaving: RefObject<(() => boolean) | null>;
  onClose: () => void;
  onSave: () => Promise<unknown>;
  onCopy: () => Promise<unknown>;
  stage: ReactNode;
  tools: ReactNode;
  side: ReactNode;
  strip?: ReactNode;
}

/** The editor around the picture: cancelling, saving and undoing. */
export function Frame({ edits, name, leaving, onClose, onSave, onCopy, stage, tools, side, strip }: FrameProps) {
  const [busy, setBusy] = useState("");
  const [asking, setAsking] = useState(false);
  const run = (what: string, f: () => Promise<unknown>) => { setBusy(what); void f().finally(() => setBusy("")); };
  const leave = () => {
    if (busy) return false;
    if (edits.changed) { setAsking(true); return false; }
    return true;
  };
  useEffect(() => { leaving.current = leave; return () => { leaving.current = null; }; });
  useKeys((e) => {
    if (!(e.ctrlKey || e.metaKey)) return;
    const k = e.key.toLowerCase();
    if (k === "z" && !e.shiftKey) edits.undo?.();
    else if (k === "y" || (k === "z" && e.shiftKey)) edits.redo?.();
    else if (k === "s") { if (edits.changed && !busy) run("save", onSave); }
    else return;
    e.preventDefault();
  });
  return (
    <>
      <div className="top">
        <Button disabled={!!busy} onClick={() => { if (leave()) onClose(); }}>Cancel</Button>
        <strong>{name}</strong>
        <div>
          <Button aria-label="Save as a copy" title="Save as a new file" busy={busy === "copy"} disabled={!edits.changed || !!busy} onClick={() => run("copy", onCopy)}>{busy !== "copy" && <CopySimpleIcon />}<span>Save as a copy</span></Button>
          <Button look="solid" busy={busy === "save"} disabled={!edits.changed || !!busy} onClick={() => run("save", onSave)}>Save</Button>
        </div>
      </div>
      {stage}
      <div className="tools">
        <div>
          <Button look="icon" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!edits.undo} onClick={edits.undo}><ArrowArcLeftIcon /></Button>
          <Button look="icon" aria-label="Redo" title="Redo (Ctrl+Y)" disabled={!edits.redo} onClick={edits.redo}><ArrowArcRightIcon /></Button>
        </div>
        {tools}
      </div>
      {strip}
      <section className="side" aria-label="Edit">{side}</section>
      <Dialog.Root open={asking} onOpenChange={(d) => setAsking(d.open)} role="alertdialog" lazyMount unmountOnExit>
        <Portal>
          <Dialog.Backdrop />
          <Dialog.Positioner>
            <Dialog.Content className="float pop">
              <Dialog.Title>Leave without saving?</Dialog.Title>
              <Dialog.Description>Your changes to this file will be lost.</Dialog.Description>
              <div className="foot">
                <Button look="soft" onClick={() => setAsking(false)}>Keep editing</Button>
                <Button look="danger" onClick={() => { setAsking(false); onClose(); }}>Leave</Button>
              </div>
            </Dialog.Content>
          </Dialog.Positioner>
        </Portal>
      </Dialog.Root>
    </>
  );
}
