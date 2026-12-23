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

/** The app icon's three drawers, without its background (see scripts/make-icons.mjs). */
export function Mark() {
  return (
    <svg viewBox="104 104 304 304" aria-hidden>
      {[[110, 312], [212, 212], [314, 272]].map(([y, knob]) => (
        <g key={y}>
          <rect x="104" y={y} width="304" height="88" rx="26" fill="#e58360" />
          <rect x="142" y={y + 35} width="228" height="18" rx="9" fill="#a9502f" />
          <rect x="142" y={y + 35} width={knob - 142} height="18" rx="9" fill="#161618" />
          <circle cx={knob} cy={y + 44} r="31" fill="#f6f0e7" stroke="#161618" strokeWidth="8" />
        </g>
      ))}
    </svg>
  );
}

export function Note({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="note" role="status"><strong>{title}</strong>{children && <p>{children}</p>}</div>;
}

/** In place of something that could not be fetched. */
export function Lost({ title, why, onAgain }: { title: string; why: string; onAgain: () => void }) {
  return <div className="note" role="alert"><strong>{title}</strong><p>{why}</p><Button look="soft" onClick={onAgain}>Try again</Button></div>;
}

export interface Message { title: string; description?: string; type?: "error"; duration?: number; action?: { label: string; onClick: () => void } }
/** Shows a short message. What draws it is loaded with the first one. */
export const say = (m: Message | string) => void import("./Toasts.tsx").then((t) => t.show(typeof m === "string" ? { title: m } : m), () => {});
export const fail = (e: unknown) => say({ type: "error", title: (e as Error).message });

// The colour theme is this device's choice: dark unless changed.
export type Theme = "dark" | "light" | "device";
export const theme = (): Theme => { try { return (localStorage.getItem("theme") as Theme) || "dark"; } catch { return "dark"; } };
export function setTheme(t: Theme) {
  document.documentElement.dataset.theme = t; // style.css has the rest
  try { if (t === "dark") localStorage.removeItem("theme"); else localStorage.setItem("theme", t); } catch { /* private window: lasts until closed */ }
}
