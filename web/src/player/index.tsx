import { lazy, Suspense } from "react";
import { Plain } from "./Plain.tsx";
import type { PlayerProps } from "./Player.tsx";

// Without the player, say because the app was updated meanwhile, the browser's own controls do.
const Loaded = lazy(() => import("./Player.tsx").catch(() => ({
  default: ({ src, poster, style, autoPlay }: PlayerProps) => <Plain src={src} poster={poster} style={style} autoPlay={autoPlay} preload={autoPlay ? "auto" : "none"} />,
})));

/** Plays one video. It is fetched when the first one is shown. */
export const Player = (p: PlayerProps) => <Suspense fallback={<img src={p.poster} style={p.style} alt="" />}><Loaded key={p.src} {...p} /></Suspense>;

const menu = () => document.querySelector(".player [role=menu][data-open]");

/**
 * For the window a player is in: Escape closes only an open menu of the player. The
 * player hears it after the window does, and passes over it once the window took it.
 */
export const menuFirst = {
  onEscapeKeyDown: (e: KeyboardEvent) => { if (menu()) Object.defineProperty(e, "defaultPrevented", { value: false }); },
  /** Whether the window should stay for now. */
  stays: () => !!menu(),
};
