import { Portal } from "@ark-ui/react/portal";
import { Tooltip } from "@ark-ui/react/tooltip";
import { useEffect, useRef, useState, type ReactNode } from "react";

/** A ? that explains a setting on hover, focus or tap. */
export function Help({ about, children }: { about: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const own = useRef<HTMLButtonElement>(null);
  useEffect(() => { // a tap elsewhere closes it: fingers do not hover away
    if (!open) return;
    const shut = (e: PointerEvent) => { if (!own.current?.contains(e.target as Node)) setOpen(false); };
    addEventListener("pointerdown", shut, true);
    return () => removeEventListener("pointerdown", shut, true);
  }, [open]);
  return (
    <Tooltip.Root lazyMount unmountOnExit open={open} onOpenChange={(d) => setOpen(d.open)} openDelay={150} closeDelay={50} closeOnPointerDown={false} closeOnClick={false} positioning={{ placement: "top" }}>
      <Tooltip.Trigger asChild><button ref={own} type="button" className="help" aria-label={`About ${about}`} onClick={() => setOpen(true)}>?</button></Tooltip.Trigger>
      <Portal><Tooltip.Positioner><Tooltip.Content>{children}</Tooltip.Content></Tooltip.Positioner></Portal>
    </Tooltip.Root>
  );
}

/** A name with its ?. The ? stands beside the label, so that pressing it does not reach the field. */
export const Named = ({ help, about, children }: { help?: ReactNode; about: string; children: ReactNode }) => (help ? <div className="named">{children}<Help about={about}>{help}</Help></div> : <>{children}</>);
