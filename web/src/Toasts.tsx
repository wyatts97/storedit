import { createToaster, Toast, Toaster } from "@ark-ui/react/toast";
import { XIcon } from "lucide-react";
import { useEffect } from "react";
import { createRoot } from "react-dom/client";
import type { Message } from "./ui.tsx";

const toaster = createToaster({ placement: "top", duration: 5000, gap: 10, max: 4, offsets: { top: "84px", bottom: "16px", left: "16px", right: "16px" } });
let ready: () => void;
const drawn = new Promise<void>((r) => { ready = r; });

function Toasts() {
  useEffect(() => ready(), []);
  return (
    <Toaster toaster={toaster}>
      {(t) => (
        <Toast.Root key={t.id} className="float">
          <div>
            <Toast.Title>{t.title}</Toast.Title>
            {t.description && <Toast.Description>{t.description}</Toast.Description>}
          </div>
          {t.action && <Toast.ActionTrigger className="btn small act">{t.action.label}</Toast.ActionTrigger>}
          <Toast.CloseTrigger className="btn small icon" aria-label="Close"><XIcon /></Toast.CloseTrigger>
        </Toast.Root>
      )}
    </Toaster>
  );
}
createRoot(document.body.appendChild(document.createElement("div"))).render(<Toasts />);

export const show = (m: Message) => void drawn.then(() => toaster.create(m));
