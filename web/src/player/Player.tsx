import { useCreateTextTrack } from "@videojs/react";
import { Video, VideoPlayer, VideoSkin } from "@videojs/react/video";
import "@videojs/react/video/skin.css";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type RefObject } from "react";
import { Button, say } from "../ui.tsx";
import { watch, type Trouble } from "./watch.ts";

const BOX = 192; // longest side of each picture in a sheet, as the server makes them

export interface PlayerProps {
  src: string;
  poster: string;
  /** Small pictures of the whole video, for above the seekbar. */
  sheet: string;
  download: string;
  style?: CSSProperties;
  /** Without it, nothing is fetched until someone presses play. */
  autoPlay?: boolean;
}

/** Give it a key, so that each video gets a player of its own. */
export default function Player({ src, poster, sheet, download, style, autoPlay = false }: PlayerProps) {
  const video = useRef<HTMLVideoElement>(null), at = useRef(0);
  const [trouble, setTrouble] = useState<Trouble | null>(null);
  const [waiting, setWaiting] = useState(false);
  const [go, setGo] = useState(0);
  useEffect(() => watch(video.current!, src, at.current, { onWait: setWaiting, onTrouble: setTrouble, onNote: say }), [src, go]);
  return (
    <div className="player" style={style}>
      <VideoPlayer>
        <VideoSkin>
          <Video ref={video} poster={poster} autoPlay={autoPlay} preload={autoPlay ? "auto" : "none"} playsInline />
          {waiting && !trouble && <span className="spin" role="status" aria-label="Loading" />}
          {trouble && (
            <div className="trouble" role="alert">
              <p>{trouble.text}</p>
              <div>
                {trouble.again && <Button look="soft" onClick={() => { at.current = video.current!.currentTime; video.current!.autoplay = true; setGo(go + 1); }}>Try again</Button>}
                <Button asChild look="soft"><a href={download} download>Download</a></Button>
              </div>
            </div>
          )}
        </VideoSkin>
        <Pictures video={video} src={sheet} />
      </VideoPlayer>
    </div>
  );
}

/** Gets the pictures for the seekbar once someone is really watching, as the server may have to make them. */
function Pictures({ video, src }: { video: RefObject<HTMLVideoElement | null>; src: string }) {
  const [size, setSize] = useState<{ w: number; h: number; across: number } | null>(null);
  const [length, setLength] = useState(0);
  useEffect(() => {
    const v = video.current!, img = new Image();
    let soon = 0;
    img.onload = () => { // a long video has more pictures, with as many across as down
      const w = img.naturalWidth, h = img.naturalHeight, across = Math.round(Math.max(w, h) / BOX);
      setSize({ w: w / across, h: h / across, across });
    };
    const start = () => { soon = window.setTimeout(() => { img.src = src; }, 800); };
    v.addEventListener("playing", start, { once: true });
    return () => { v.removeEventListener("playing", start); clearTimeout(soon); img.onload = null; img.src = ""; };
  }, [video, src]);
  useEffect(() => {
    const v = video.current!, f = () => { if (Number.isFinite(v.duration) && v.duration > 0) setLength(v.duration); };
    f();
    v.addEventListener("durationchange", f);
    return () => v.removeEventListener("durationchange", f);
  }, [video]);
  return size && length > 0 && <Track key={length} src={src} length={length} {...size} />;
}

function Track({ src, length, w, h, across }: { src: string; length: number; w: number; h: number; across: number }) {
  const cues = useMemo(() => Array.from({ length: across * across }, (_, i) => ({
    startTime: i * length / across ** 2, endTime: (i + 1) * length / across ** 2,
    value: { url: src, width: w, height: h, coords: { x: i % across * w, y: Math.floor(i / across) * h } },
  })), [src, length, w, h, across]);
  useCreateTextTrack({ kind: "metadata", label: "thumbnails", cues });
  return null;
}
