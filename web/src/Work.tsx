import { Progress } from "@ark-ui/react/progress";
import { PauseIcon, PlayIcon, XIcon } from "./icons.tsx";
import type { Queue } from "./api.ts";
import { drop, dropAll, pause } from "./jobs.ts";
import { Button } from "./ui.tsx";

const doing = { edit: "Editing", copy: "Copying", join: "Joining", convert: "Converting", compress: "Compressing", share: "Getting ready to share", standin: "Getting ready for the studio", studio: "Making" };
const SHOWN = 4;

/** What the server is making. */
export default function Work({ jobs, waiting, paused }: Queue) {
  const l = jobs.slice(0, SHOWN), more = waiting - l.filter((j) => !j.error).length;
  return (
    <div className="tray float" role="status">
      <div>
        <strong>{!waiting ? "Problems" : paused ? "Paused" : waiting === 1 ? "Making 1 file" : `Making ${waiting.toLocaleString("en")} files`}</strong>
        {waiting > 0 && <Button look="small icon" aria-label={paused ? "Go on" : "Pause"} title={paused ? "Go on" : "Pause"} onClick={() => void pause(!paused)}>{paused ? <PlayIcon /> : <PauseIcon />}</Button>}
        {jobs.length > 1 && <Button look="small" onClick={() => void dropAll()}>{waiting ? "Cancel all" : "Clear"}</Button>}
      </div>
      <ul>
        {l.map((j) => (
          <li key={j.id} className="job">
            <span><b>{j.name}</b> {j.error ?? (j.progress < 0 ? "Waiting" : `${doing[j.kind]}, ${Math.round(100 * j.progress)}%`)}</span>
            <Button look="small icon" aria-label={j.error ? `Clear ${j.name}` : `Cancel ${j.name}`} onClick={() => void drop(j.id)}><XIcon /></Button>
            {j.progress >= 0 && <Progress.Root value={Math.round(100 * j.progress)} aria-label={j.name}><Progress.Track><Progress.Range /></Progress.Track></Progress.Root>}
          </li>
        ))}
      </ul>
      {more > 0 && <p>and {more.toLocaleString("en")} more</p>}
    </div>
  );
}
