import { Dialog } from "@ark-ui/react/dialog";
import { useEffect, useRef, useState } from "react";
import { api, files } from "./api.ts";
import { useAction } from "./forms.tsx";
import { LockIcon } from "./icons.tsx";
import { choose, enter, look, useVault } from "./locked.ts";
import { Button, Lost, say } from "./ui.tsx";

type Step = "old" | "new" | "again";

/** Asks for the PIN, or has someone choose one by typing it twice. One field, so a phone keeps its keyboard open. */
export function Pin({ how, stay = false, onDone }: { how: "open" | "choose" | "change"; /** Opens the album with the new PIN. */ stay?: boolean; onDone?: () => void }) {
  const first: Step = how === "choose" ? "new" : "old";
  const [step, setStep] = useState<Step>(first), [typed, setTyped] = useState("");
  const { busy, run, clear, error } = useAction();
  const old = useRef(""), fresh = useRef("");
  const next = async (pin: string) => {
    if (step === "old") {
      if (how === "open") { await enter(pin); onDone?.(); return; }
      old.current = pin;
      setStep("new");
    } else if (step === "new") {
      fresh.current = pin;
      setStep("again");
    } else {
      if (pin !== fresh.current) { setStep("new"); throw new Error("Those were two different PINs. Choose again."); }
      setStep(first);
      await choose(old.current, pin, stay);
      onDone?.();
    }
  };
  const label = step === "again" ? "Repeat it" : step === "new" ? (how === "change" ? "New PIN" : "Choose a PIN of 4 digits") : how === "change" ? "Current PIN" : "Enter your PIN";
  return (
    <div className="pin">
      <label>
        <span>{label}</span>
        <div aria-hidden data-busy={busy || undefined}>{[0, 1, 2, 3].map((k) => <i key={k} data-on={k < typed.length || undefined} data-next={k === typed.length || undefined} />)}</div>
        <input value={typed} inputMode="numeric" pattern="[0-9]*" autoComplete="off" autoFocus readOnly={busy} data-1p-ignore data-lpignore="true" onChange={(e) => {
          const pin = e.target.value.replace(/\D/g, "").slice(0, 4);
          setTyped(pin);
          if (pin) clear();
          if (pin.length === 4) void run(() => next(pin)).finally(() => setTyped(""));
        }} />
      </label>
      {error}
    </div>
  );
}

const about = "Only you can see what is in it. It is a lock in the app: the files on the server are not encrypted.";

/** In place of the pictures while the album is closed. */
export default function Door() {
  const { pin, why } = useVault();
  useEffect(() => { void look(); }, []);
  if (pin === null) return why ? <Lost title="The locked album did not load" why={why} onAgain={() => void look()} /> : null;
  return (
    <div className="note door">
      <LockIcon />
      <strong>Locked album</strong>
      <Pin key={String(pin)} how={pin ? "open" : "choose"} stay />
      <p>{pin ? "Forgot it? It can be reset on the server." : about}</p>
    </div>
  );
}

/** Asks before moving files into the locked album. The first time it has someone choose a PIN. */
export function LockFiles({ ids, sandboxed, onLocked, onClose }: { ids: number[]; sandboxed: boolean; onLocked: (ids: number[]) => void; onClose: () => void }) {
  const { pin, why } = useVault();
  const { busy, run, error } = useAction();
  useEffect(() => { void look(); }, []);
  const go = () => void run(async () => {
    const { locked } = await api.lock(ids);
    onLocked(ids);
    say({ title: `Moved ${files(ids.length)} to your locked album`, description: locked > ids.length ? `And ${files(locked - ids.length)} made from ${ids.length === 1 ? "it" : "them"}` : undefined });
    onClose();
  });
  return (
    <form onSubmit={(e) => { e.preventDefault(); if (pin) go(); }}>
      <Dialog.Title>{pin === false ? "Choose a PIN for your locked album" : `Move ${files(ids.length)} to your locked album?`}</Dialog.Title>
      <Dialog.Description>{pin === false ? about : `Only you will see ${ids.length === 1 ? "it" : "them"}, behind your PIN. ${ids.length === 1 ? "It leaves" : "They leave"} everyone’s library, albums and shared links.`}{sandboxed && " Files in your media folder stay there, and are only hidden in Storedit."}</Dialog.Description>
      {(pin === false || error || why) && <div className="body stack" style={{ paddingBottom: 0 }}>
        {pin === false && <Pin how="choose" onDone={go} />}
        {error}
        {pin === null && why && <p className="error" role="alert">{why}</p>}
      </div>}
      <div className="foot">
        <Dialog.CloseTrigger className="btn">Cancel</Dialog.CloseTrigger>
        {pin !== false && <Button type="submit" look="solid" busy={busy} disabled={!pin}>Move</Button>}
      </div>
    </form>
  );
}
