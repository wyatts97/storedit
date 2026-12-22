import { hop, lastKey, ready, spans } from "./spans.ts";

const AHEAD = 30, BEHIND = 15; // seconds kept ready, and kept after they were shown

const once = (t: EventTarget, name: string) => new Promise<void>((r) => t.addEventListener(name, () => r(), { once: true }));

/**
 * The bit of a video around what is being shown. It holds one stretch at a time:
 * jumping out of it empties it and starts filling from there.
 */
export class Room {
  fill: (t: number, live: () => boolean) => Promise<void> = async () => {};
  onError: (e: unknown) => void = () => {};
  /** Moments of the complete pictures that were added. */
  keys: number[] = [];
  /** A piece was refused. */
  failed = false;
  private run = 0;
  private began = 0;
  private filling = false;
  private want = AHEAD;
  private wake: (() => void)[] = [];
  private off = new AbortController();
  private late = 0;
  private aim = -1;

  private constructor(private v: HTMLVideoElement, private ms: MediaSource, private buf: SourceBuffer) {
    const on = { signal: this.off.signal };
    v.addEventListener("timeupdate", () => this.rouse(), on);
    v.addEventListener("seeking", () => {
      const t = v.currentTime;
      if (this.ready() > 0.1 || this.ended() || this.filling && Math.abs(t - this.aim) < 0.05) return;
      this.go(t);
    }, on);
    v.addEventListener("waiting", () => this.look(), on);
  }

  static async open(v: HTMLVideoElement, M: typeof MediaSource, type: string, length: number, at: number): Promise<Room> {
    const ms = new M(), link = URL.createObjectURL(ms), opened = once(ms, "sourceopen");
    v.disableRemotePlayback = true; // the managed kind does not open without this
    v.preload = "auto";
    v.src = link;
    if (at > 0) v.currentTime = at;
    await opened;
    URL.revokeObjectURL(link);
    if (length > 0 && Number.isFinite(length)) ms.duration = length;
    return new Room(v, ms, ms.addSourceBuffer(type));
  }

  private has = () => (this.gone() ? [] : spans(this.buf.buffered));
  private gone = () => this.off.signal.aborted || ![...this.ms.sourceBuffers].includes(this.buf);
  private ready = () => ready(this.has(), this.v.currentTime);
  /** Everything up to the end is there. */
  private ended = () => !this.filling && this.ms.readyState === "ended" && this.v.currentTime >= this.ms.duration - 0.2;
  private rouse() { for (const f of this.wake.splice(0)) f(); }
  private sleep = () => new Promise<void>((r) => this.wake.push(r));
  private async quiet() { while (!this.gone() && this.buf.updating) await once(this.buf, "updateend"); }

  /** Fills from a moment on. An earlier fill stops. */
  go(t: number) {
    const me = ++this.run, live = () => me === this.run && !this.gone(), soon = performance.now() - this.began < 200;
    this.began = performance.now();
    this.aim = t;
    this.filling = true;
    this.rouse();
    void (async () => {
      if (soon) await new Promise((r) => setTimeout(r, 120)); // the seekbar is being dragged
      if (!live()) return;
      await this.fill(t, live);
      await this.quiet();
      if (!live()) return;
      this.filling = false;
      if (this.ms.readyState === "open") this.ms.endOfStream();
    })().catch((e) => { if (live()) { this.filling = false; this.onError(e); } });
  }

  async clear() {
    await this.quiet();
    if (this.gone()) return;
    if (this.ms.readyState === "open") this.buf.abort();
    await this.drop(Infinity);
    this.keys = [];
  }

  private async drop(to: number) {
    if (this.gone() || to <= 0 || !this.buf.buffered.length) return;
    this.buf.remove(0, to);
    await this.quiet();
  }

  /** Lets go of what was shown before a moment. Cut anywhere but at a complete picture, more would go with it. */
  private async forget(before: number) {
    const to = lastKey(this.keys, before);
    if (to === null) return;
    this.keys = this.keys.filter((k) => k >= to);
    await this.drop(to);
  }

  /** Adds a piece once there is room for it. */
  async put(d: Uint8Array, live: () => boolean) {
    for (let full = 0; ;) {
      while (live() && this.ready() > this.want) await this.sleep();
      await this.quiet();
      if (!live()) return;
      const now = this.v.currentTime;
      if (this.has()[0]?.[0] < now - 2 * BEHIND) await this.forget(now - BEHIND);
      if (!live()) return;
      try {
        this.buf.appendBuffer(d as BufferSource);
        await this.quiet();
        break;
      } catch (e) {
        if ((e as Error).name !== "QuotaExceededError" || full++ > 20) { this.failed = true; throw e; }
        // The browser holds no more than this. Drop what was shown, then keep less ready.
        await this.forget(now);
        if (full > 1) {
          this.want = Math.max(1, this.ready() * 0.8);
          if (!this.ready()) { this.failed = true; throw e; }
        }
      }
    }
    if (!live()) return;
    const to = hop(this.has(), this.v.currentTime);
    if (to !== null) this.v.currentTime = to;
  }

  /**
   * The browser may throw away pieces when it is short of memory, or leave a gap.
   * A slow connection looks the same at first, but then the next piece still fits.
   */
  private look() {
    clearTimeout(this.late);
    this.late = window.setTimeout(() => {
      const { v } = this, t = v.currentTime, list = this.has();
      if (this.gone() || v.paused || v.ended || this.ready() > 0.2) return;
      const to = hop(list, t);
      if (to !== null) v.currentTime = to;
      else if (!this.filling || this.wake.length || list.some(([a]) => a > t)) this.go(t);
      this.look();
    }, 1000);
  }

  close() {
    this.run++;
    clearTimeout(this.late);
    this.off.abort();
    this.rouse();
  }
}
