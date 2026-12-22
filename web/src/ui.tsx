import { ark } from "@ark-ui/react/factory";
import { Portal } from "@ark-ui/react/portal";
import { Tooltip } from "@ark-ui/react/tooltip";
import { useId, type ComponentProps, type ReactNode } from "react";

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

/** The app icon's two drawers (see scripts/make-icons.mjs), with the handles cut out so the page shows through. */
export function Mark() {
  const id = useId();
  return (
    <svg viewBox="128 128 256 256" aria-hidden>
      <mask id={id}>
        <rect x="128" y="128" width="256" height="256" fill="#fff" />
        <rect x="184" y="184" width="144" height="20" rx="10" /><rect x="222" y="308" width="68" height="20" rx="10" />
      </mask>
      <g mask={`url(#${CSS.escape(id)})`}>
        <rect x="136" y="140" width="240" height="108" rx="28" fill="#d97757" />
        <rect x="136" y="264" width="240" height="108" rx="28" fill="#b45f3f" />
      </g>
      <circle cx="290" cy="194" r="25" fill="#f1ece4" />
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
