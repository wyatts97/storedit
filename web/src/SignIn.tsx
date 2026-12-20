import { useState, type FormEvent } from "react";
import { api, type User } from "./api.ts";
import { PasswordField, TextField } from "./fields.tsx";
import { Button, Mark } from "./ui.tsx";

/** Signing in, or making the first account. */
export default function SignIn({ setup, onDone }: { setup: boolean; onDone: (u: User) => void }) {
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
  return (
    <main className="signin">
      <form onSubmit={submit}>
        <strong className="brand"><Mark />Storedit</strong>
        <h1>{setup ? "Create your account" : "Sign in"}</h1>
        {setup && <p>This first account runs Storedit and can add other people.</p>}
        {setup && !given && <TextField label="Setup code" help="Storedit printed it in the server log when it started." name="code" required autoComplete="off" />}
        <TextField label="Name" name="name" required autoComplete="username" autoCapitalize="none" autoFocus maxLength={60} />
        <PasswordField label="Password" help={setup ? "At least 10 characters." : undefined} name="password" required minLength={setup ? 10 : undefined} autoComplete={setup ? "new-password" : "current-password"} />
        {error && <p className="error" role="alert">{error}</p>}
        <Button type="submit" look="solid" busy={busy}>{setup ? "Create account" : "Sign in"}</Button>
      </form>
    </main>
  );
}
