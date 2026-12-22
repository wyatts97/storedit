import { Progress } from "@ark-ui/react/progress";
import { useRef } from "react";
import { PauseIcon, PlayIcon, XIcon } from "./icons.tsx";
import type { Queue } from "./api.ts";
import { drop, dropAll, pause } from "./jobs.ts";
import { FoldButton, Pill, useFold } from "./Pill.tsx";
import { Button } from "./ui.tsx";

const doing = { edit: "Editing", copy: "Copying", join: "Joining", convert: "Converting", compress: "Compressing", share: "Getting ready to share", standin: "Getting ready for the studio", studio: "Making" };
const SHOWN = 4;

/** What the server is making. Folded, it is a line that says how far it is. */
export default function Work({ jobs, waiting, paused, made, admin }: Queue & { admin: boolean }) {
  const fold = useFold("work"), first = useRef(made); // what was made since this showed counts towards the whole
  const l = jobs.slice(0, SHOWN), more = waiting - l.filter((j) => !j.error).length;
  const title = !waiting ? "Problems" : paused ? "Paused" : waiting === 1 ? "Making 1 file" : `Making ${waiting.toLocaleString("en")} files`;
  if (fold.folded) {
    const bad = jobs.filter((j) => j.error).length, trouble = bad === 1 ? "1 problem" : `${bad} problems`;
    const ended = Math.max(0, made - first.current), now = jobs.reduce((n, j) => n + Math.max(0, j.progress), 0);
    const part = Math.min(1, (ended + now) / Math.max(1, ended + waiting));
    return <Pill {...fold} bad={bad > 0} part={waiting ? part : undefined} text={!waiting ? trouble : `${title}${paused ? "" : `, ${Math.floor(100 * part)}%`}${bad ? `, ${trouble}` : ""}`} />;
  }
  return (
    <div className="tray float" role="status">
      <div>
        <strong>{title}</strong>
        {waiting > 0 && <Button look="small icon" aria-label={paused ? "Go on" : "Pause"} title={paused ? "Go on" : "Pause"} onClick={() => void pause(!paused)}>{paused ? <PlayIcon /> : <PauseIcon />}</Button>}
        {jobs.length > 1 && (admin || !waiting) && <Button look="small" onClick={() => { if (admin) void dropAll(); else for (const j of jobs) void drop(j.id); }}>{waiting ? "Cancel all" : "Clear"}</Button>}
        <FoldButton {...fold} />
      </div>
      <ul>
        {l.map((j) => (
          <li key={j.id} className="job">
            <span><b>{j.name}</b> {j.error ?? (j.held === "same" ? "Waiting until it is compressed" : j.progress < 0 ? "Waiting" : j.held && !paused ? `Waiting for a quick job, ${Math.round(100 * j.progress)}%` : `${doing[j.kind]}, ${Math.round(100 * j.progress)}%`)}</span>
            <Button look="small icon" aria-label={j.error ? `Clear ${j.name}` : `Cancel ${j.name}`} onClick={() => void drop(j.id)}><XIcon /></Button>
            {j.progress >= 0 && <Progress.Root value={Math.round(100 * j.progress)} aria-label={j.name}><Progress.Track><Progress.Range /></Progress.Track></Progress.Root>}
          </li>
        ))}
      </ul>
      {more > 0 && <p>and {more.toLocaleString("en")} more</p>}
    </div>
  );
}
