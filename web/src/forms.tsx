import { Collapsible } from "@ark-ui/react/collapsible";
import { CaretDownIcon } from "./icons.tsx";
import { useState, type ReactNode } from "react";

/** Runs a form's action, showing what went wrong. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const run = async (f: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try { await f(); return true; } catch (e) { setError((e as Error).message); return false; } finally { setBusy(false); }
  };
  return { busy, run, clear: () => setError(""), error: error && <p className="error" role="alert">{error}</p> };
}

export function Fold({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Collapsible.Root lazyMount unmountOnExit>
      <Collapsible.Trigger>{title}<CaretDownIcon /></Collapsible.Trigger>
      <Collapsible.Content>{children}</Collapsible.Content>
    </Collapsible.Root>
  );
}
