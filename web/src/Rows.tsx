import type { ReactNode } from "react";

/** A box of settings that belong together. */
export const Card = ({ pad, children }: { pad?: boolean; children: ReactNode }) => <div className={pad ? "plate pad" : "plate"}>{children}</div>;

/**
 * One setting: its name on the left, what changes it on the right.
 * On a phone a wide control goes below the name; with under it always does.
 */
export function Row({ name, hint, face, wide, under, children }: { name: string; hint?: ReactNode; /** Whose first letter goes before it. */ face?: string; wide?: boolean; under?: boolean; children?: ReactNode }) {
  return (
    <div className="setting" data-wide={wide || undefined} data-under={under || undefined}>
      {face && <i className="face" aria-hidden>{face.slice(0, 1)}</i>}
      <div><b>{name}</b>{hint && <small>{hint}</small>}</div>
      {children}
    </div>
  );
}
