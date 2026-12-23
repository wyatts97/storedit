import { useEffect, useRef, useState } from "react";
import { api, type Item } from "./api.ts";
import { fail } from "./ui.tsx";

/** What people wrote about a file. Leaving the field keeps it, and Escape brings back what was there. */
export function Description({ item, onNote }: { item: Item; onNote: (note: string) => void }) {
  const [text, setText] = useState(item.note), now = useRef({ text: item.note, was: item.note });
  const type = (v: string) => { now.current.text = v; setText(v); };
  const save = () => {
    const { text, was } = now.current, next = text.trim();
    if (next !== text) type(next);
    if (next === was) return;
    now.current.was = next;
    api.note(item.id, next).then((r) => onNote(r.note), (e) => { now.current.was = was; fail(e); });
  };
  const leave = useRef(save);
  useEffect(() => { leave.current = save; });
  useEffect(() => () => leave.current(), []); // the arrow keys and Back can take the field away
  return (
    <div className="words" data-text={text + " "}>{/* the box grows with what is behind it */}
      <textarea aria-label="Description" placeholder="Add a description" rows={1} maxLength={5000} value={text} onChange={(e) => type(e.target.value)} onBlur={save}
        onKeyDown={(e) => {
          if (e.key === "Escape") type(now.current.was);
          else if (e.key !== "Enter" || !e.ctrlKey && !e.metaKey) return;
          e.currentTarget.blur();
        }} />
    </div>
  );
}
