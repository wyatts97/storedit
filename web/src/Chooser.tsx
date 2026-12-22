import { useEffect, useRef, type RefObject } from "react";
import { picker } from "./locked.ts";
import { say } from "./ui.tsx";

// On an iPhone the photo picker stays open, saying nothing, while iOS copies or
// converts what was picked, one file after another. The page hears of them only
// when the last one is ready. If one fails, all are dropped, and to the page that
// looks the same as pressing Cancel. See _processPickerResults in WebKit's
// WKFileUploadPanel.mm.
const LONG = 15_000; // someone who changes their mind is mostly quicker

/** An iPhone or iPad. An iPad says it is a Mac, but no Mac has a touch screen. */
export const iphone = () => /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Mac/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

export const NOTHING = "Your iPhone did not hand over any files";
export const ADVICE = "If you did not cancel, it could not prepare one of them, and then it drops them all. Tap Options in the photo picker and set Format to Current, or pick fewer at a time.";

interface Props {
  input: RefObject<HTMLInputElement | null>;
  accept: string;
  onFiles: (files: File[]) => void;
  /** Instead of a message, when an iPhone gave nothing after a long wait. */
  onNothing?: () => void;
}

/** The hidden field behind an upload button. Open it with input.current.click(). */
export function Chooser({ input, accept, onFiles, onNothing }: Props) {
  const nothing = useRef(onNothing);
  nothing.current = onNothing;
  useEffect(() => { // React does not listen for cancel on a field
    const el = input.current!;
    let opened = 0;
    const open = () => { opened = Date.now(); picker(true); };
    const cancel = () => {
      picker(false);
      if (!iphone() || Date.now() - opened < LONG) return;
      if (nothing.current) nothing.current();
      else say({ type: "error", title: NOTHING, description: ADVICE, duration: 20_000 });
    };
    el.addEventListener("click", open);
    el.addEventListener("cancel", cancel);
    return () => { el.removeEventListener("click", open); el.removeEventListener("cancel", cancel); };
  }, [input]);
  return <input ref={input} type="file" multiple accept={accept} hidden onChange={(e) => { picker(false); onFiles([...e.target.files!]); e.target.value = ""; }} />;
}
