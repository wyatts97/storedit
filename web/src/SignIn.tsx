import { useState, type FormEvent } from "react";
import { api, type User } from "./api.ts";
import { PasswordField, TextField } from "./fields.tsx";
import { KeyIcon } from "./icons.tsx";
import { passkeysWork, signInWithPasskey } from "./passkeys.ts";
import { SOURCE } from "./source.ts";
import { Button, Mark } from "./ui.tsx";

/** Signing in, or making the first account. */
export default function SignIn({ setup, passkeys, onDone }: { setup: boolean; /** Whether anyone has one. */ passkeys: boolean; onDone: (u: User) => void }) {
  const [given] = useState(() => new URLSearchParams(location.hash.slice(1)).get("setup") ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const f = new FormData(e.currentTarget), v = (k: string) => String(f.get(k) ?? "");
    setBusy(true);
    setError("");
    try {
      const s = setup ? await api.setup(v("code") || given, v("name"), v("password")) : await api.signIn(v("name"), v("password"));
      if (given) history.replaceState(null, "", location.pathname + location.search);
      onDone(s.user!);
    } catch (x) {
      setError((x as Error).message);
      setBusy(false);
    }
  };
  const withPasskey = async () => {
    setBusy(true);
    setError("");
    try { onDone(await signInWithPasskey()); } catch (x) { setError((x as Error).message); setBusy(false); }
  };
  return (
    <main className="signin">
      <form onSubmit={submit}>
        <strong className="brand"><Mark />Storedit</strong>
        <h1>{setup ? "Create your account" : "Sign in"}</h1>
        {setup && !given && <TextField label="Setup code" help="It is in the server log." name="code" required autoComplete="off" />}
        <TextField label="Name" name="name" required autoComplete="username" autoCapitalize="none" autoFocus maxLength={60} />
        <PasswordField label="Password" help={setup ? "At least 10 characters." : undefined} name="password" required minLength={setup ? 10 : undefined} autoComplete={setup ? "new-password" : "current-password"} />
        {error && <p className="error" role="alert">{error}</p>}
        <div className="or">
          <Button type="submit" look="solid" busy={busy}>{setup ? "Create account" : "Sign in"}</Button>
          {!setup && passkeys && passkeysWork() && <Button look="soft" disabled={busy} onClick={() => void withPasskey()}><KeyIcon />Sign in with a passkey</Button>}
        </div>
        <a className="source" href={SOURCE} target="_blank" rel="noreferrer">Source code</a>
      </form>
    </main>
  );
}
