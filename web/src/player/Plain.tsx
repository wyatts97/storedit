import { useEffect, useRef, type ComponentProps } from "react";
import { say } from "../ui.tsx";
import { watch } from "./watch.ts";

/** A video with the browser's own controls, where the player is too much. It plays the same files. */
export function Plain({ src, ...p }: ComponentProps<"video"> & { src: string }) {
  const video = useRef<HTMLVideoElement>(null);
  useEffect(() => watch(video.current!, src, 0, { onWait: () => {}, onTrouble: (t) => t && say({ type: "error", title: t.text }), onNote: say }), [src]);
  return <video ref={video} controls playsInline {...p} />;
}
