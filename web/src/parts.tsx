import { Component, lazy, useSyncExternalStore, type ComponentType, type ReactNode } from "react";
import { Button, Note } from "./ui.tsx";

// Most of the app is fetched when it is first needed. After an update of the server, a page
// that was open already asks for parts that are not there any more.

let missing = false;
const heard = new Set<() => void>();
const miss = () => { missing = true; for (const f of heard) f(); };
addEventListener("vite:preloadError", miss);

/** Like React's lazy, but a part that cannot be fetched stays away, and the page says so instead of going blank. */
export const part = <T extends ComponentType<any>>(load: () => Promise<{ default: T }>) => lazy(() => load().catch(() => { miss(); return { default: (() => null) as unknown as T }; }));

const reload = <Button look="solid small" onClick={() => location.reload()}>Reload</Button>;

/** Shows once a part could not be fetched. */
export function Missing() {
  const on = useSyncExternalStore((f) => { heard.add(f); return () => { heard.delete(f); }; }, () => missing);
  return on ? <div className="missing float" role="alert"><p><strong>Part of Storedit did not load</strong>It was probably updated. Reload to go on.</p>{reload}</div> : null;
}

/** Shows what went wrong instead of an empty page. */
export class Safe extends Component<{ children: ReactNode }, { broken: boolean }> {
  state = { broken: false };
  static getDerivedStateFromError = () => ({ broken: true });
  render() {
    return this.state.broken ? <div className="broken"><Note title="Something went wrong">Your files are safe. Reload the page to go on.</Note>{reload}</div> : this.props.children;
  }
}
