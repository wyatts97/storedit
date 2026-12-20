import { ark } from "@ark-ui/react/factory";
import { Portal } from "@ark-ui/react/portal";
import { Tooltip } from "@ark-ui/react/tooltip";
import type { ComponentProps, ReactNode } from "react";

/** A short explanation that shows on hover or focus, in place of text on the page. The child is one button. */
export function Tip({ tip, children }: { tip: ReactNode; children: ReactNode }) {
  return (
    <Tooltip.Root openDelay={150} closeDelay={50} positioning={{ placement: "top" }}>
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Portal>
        <Tooltip.Positioner><Tooltip.Content>{tip}</Tooltip.Content></Tooltip.Positioner>
      </Portal>
    </Tooltip.Root>
  );
}

/** A button, or a link that looks like one: <Button asChild><a href="…" /></Button>. Looks: "solid", "soft" or "danger", with "icon" and "small". */
export function Button({ look = "", busy, className = "", children, ...p }: ComponentProps<typeof ark.button> & { look?: string; busy?: boolean }) {
  return (
    <ark.button type={p.asChild ? undefined : "button"} {...p} disabled={p.disabled || busy} aria-busy={busy || undefined} className={`btn ${look} ${className}`}>
      {p.asChild ? children : <>{busy && <span className="spin" aria-hidden />}{children}</>}
    </ark.button>
  );
}

export const Mark = () => (
  <svg viewBox="0 0 24 24" aria-hidden fill="var(--accent)">
    <path d="M5 3h14a2 2 0 0 1 2 2v4.5H9.5a2.5 2.5 0 0 0 0 5H21V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z" /><circle cx="17.5" cy="12" r="2.2" />
  </svg>
);

export function Note({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="note" role="status"><strong>{title}</strong>{children && <p>{children}</p>}</div>;
}

export interface Message { title: string; description?: string; type?: "error"; duration?: number; action?: { label: string; onClick: () => void } }
/** Shows a short message. What draws it is loaded with the first one. */
export const say = (m: Message | string) => void import("./Toasts.tsx").then((t) => t.show(typeof m === "string" ? { title: m } : m));
export const fail = (e: unknown) => say({ type: "error", title: (e as Error).message });

// The colour theme is this device's choice: dark unless changed.
export type Theme = "dark" | "light" | "device";
export const theme = (): Theme => { try { return (localStorage.getItem("theme") as Theme) || "dark"; } catch { return "dark"; } };
export function setTheme(t: Theme) {
  document.documentElement.dataset.theme = t; // style.css has the rest
  try { if (t === "dark") localStorage.removeItem("theme"); else localStorage.setItem("theme", t); } catch { /* private window: lasts until closed */ }
}
