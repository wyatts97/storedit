// Backing up a phone: everything picked goes to the uploads, which skip what the
// server has. This only remembers how far it got, for the next visit. See docs/phase-6.md.
import { keepRun, type Run } from "./saved.ts";
import { add } from "./uploads.ts";

export function backUp(list: File[]) {
  const run: Run = { started: Date.now(), total: list.length, bytes: list.reduce((n, f) => n + f.size, 0), already: 0, sent: 0, failed: 0, left: [] };
  const left = new Map(list.map((f, k) => [f, { key: String(k), name: f.name, size: f.size }]));
  const failed = new Set<File>();
  let due = 0;
  const write = () => {
    due = 0;
    run.left = [...left.values()];
    run.failed = failed.size;
    void keepRun(run).catch(() => {});
  };
  write();
  add(list, "", {
    backup: true,
    then: (file, o) => {
      if ("error" in o) failed.add(file);
      else {
        failed.delete(file);
        left.delete(file);
        if (o.duplicate) run.already++; else run.sent++;
      }
      if (left.size === failed.size) { clearTimeout(due); write(); } // that was the last
      else due ||= window.setTimeout(write, 1500);
    },
  });
}
