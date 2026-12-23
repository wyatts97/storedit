import "@fontsource-variable/hanken-grotesk";
import { Suspense, useEffect, useState, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { api, SIGNED_OUT, type Session } from "./api.ts";
import { App } from "./App.tsx";
import { catchDownloads } from "./downloads.ts";
import { Missing, part, Safe } from "./parts.tsx";
import { tapToTop } from "./top.ts";
import { Note, setTheme, theme } from "./ui.tsx";
import "./style.css";

const Studio = part(() => import("./studio/Studio.tsx"));
const Design = part(() => import("./design/Design.tsx"));
const SignIn = part(() => import("./SignIn.tsx"));
setTheme(theme());
tapToTop();
catchDownloads();

const watchHash = (f: () => void) => { addEventListener("hashchange", f); return () => removeEventListener("hashchange", f); };

function Root() {
  const [session, setSession] = useState<Session | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const ask = () => void api.session().then(setSession, (e) => setError(e.message));
    ask();
    const out = () => {
      setSession((s) => (s?.user ? { user: null } : s));
      void api.session().then((s) => { if (!s.user) setSession(s); }, () => {}); // whether there are passkeys
    };
    addEventListener(SIGNED_OUT, out);
    return () => removeEventListener(SIGNED_OUT, out);
  }, []);
  const hash = useSyncExternalStore(watchHash, () => location.hash);
  if (session?.user && hash.startsWith("#/studio/")) return <Suspense><Studio place={hash.slice(9)} /></Suspense>;
  if (session?.user && hash.startsWith("#/design/")) return <Suspense><Design place={hash.slice(9)} /></Suspense>;
  if (session?.user) return <App key={session.user.id} user={session.user} />;
  if (session) return <Suspense><SignIn setup={!!session.setup} passkeys={!!session.passkeys} onDone={(u) => setSession({ user: u })} /></Suspense>;
  return error ? <Note title="Storedit did not load">{error}</Note> : null;
}

createRoot(document.getElementById("root")!).render(<><Safe><Root /></Safe><Missing /></>);

// Keeps the app's own files and takes photos shared from a phone. Browsers offer it only over https.
if (import.meta.env.PROD && "serviceWorker" in navigator) addEventListener("load", () => void navigator.serviceWorker.register("/sw.js").catch(() => {}));
