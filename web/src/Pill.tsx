import { useState } from "react";
import { CaretDownIcon } from "./icons.tsx";
import { Button } from "./ui.tsx";

/**
 * Whether one of the boxes in the corner is folded into a pill. Each device
 * remembers it. A phone starts with a pill, as there is no room to spare.
 */
export function useFold(what: "work" | "uploads") {
  const [chosen, setChosen] = useState(() => { try { return localStorage.getItem(`fold-${what}`); } catch { return null; } });
  const folded = chosen ? chosen === "1" : matchMedia("(max-width: 800px)").matches; // the same width as in style.css
  const [pressed, setPressed] = useState(false); // then the button that takes its place gets the focus
  const fold = (on: boolean) => {
    const v = on ? "1" : "0";
    setChosen(v);
    setPressed(true);
    try { localStorage.setItem(`fold-${what}`, v); } catch { /* private window: lasts until closed */ }
  };
  return { folded, pressed, fold };
}

type Fold = ReturnType<typeof useFold>;

/** Part goes from 0 to 1. Without it there is no bar. */
export function Pill({ text, part, bad, pressed, fold }: Pick<Fold, "pressed" | "fold"> & { text: string; part?: number; bad?: boolean }) {
  return (
    <button className="pill float" data-bad={bad || undefined} aria-expanded={false} aria-label={`${text}. Show more`} autoFocus={pressed} onClick={() => fold(false)}>
      <span>{text}</span><CaretDownIcon />
      {part !== undefined && <i style={{ width: `${100 * part}%` }} />}
    </button>
  );
}

export const FoldButton = ({ pressed, fold }: Pick<Fold, "pressed" | "fold">) => (
  <Button look="small icon" aria-label="Minimise" title="Minimise" aria-expanded autoFocus={pressed} onClick={() => fold(true)}><CaretDownIcon /></Button>
);
