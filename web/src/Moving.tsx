import { useEffect, useRef, useState } from "react";
import { say } from "./ui.tsx";

/** The moving part of a live photo, over the photo. It is seen once it plays, and goes away at its end. */
export function Moving({ src, onEnd }: { src: string; onEnd: () => void }) {
  const [light, setLight] = useState(false), [on, setOn] = useState(false);
  const video = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    const v = video.current!;
    v.play().catch((e: Error) => { // a browser may not allow sound yet
      if (e.name !== "NotAllowedError") return;
      v.muted = true;
      v.play().catch(() => {});
    });
  }, [light]);
  // Not every browser can play what phones record. The server then makes something it can.
  const other = () => {
    if (!light) { setLight(true); return; }
    say("The moving part of this photo cannot be played");
    onEnd();
  };
  return (
    <video ref={video} className="moving" src={light ? `${src}&light` : src} data-on={on || undefined} playsInline disablePictureInPicture aria-hidden
      onLoadedMetadata={(e) => { if (!e.currentTarget.videoWidth) other(); /* only its sound */ }} onPlaying={() => setOn(true)} onEnded={onEnd} onError={other} />
  );
}
