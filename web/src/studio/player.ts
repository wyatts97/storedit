// Plays a project. The time comes from one clock; every video and sound is kept
// in step with it. Only clips near the playhead hold a player of their own.
import { end, inside, layers, length, sounds, timed, type Clip, type Layer, type Project } from "./project.ts";
import { Stage, type Picture } from "./stage.ts";
import { ready, write } from "./words.ts";

const AHEAD = 1.5; // seconds in which the next clips are made ready
const FAR = 0.25, LAG = 0.12, CLOSE = 0.06, NEAR = 0.012; // seconds out of step: jump, wait, start anyway, or ignore

interface Deck { el: HTMLVideoElement; gain: GainNode | null; clip: string; src: string; stamp: number; want: number | null; level: number }

export interface Hooks { source: (c: Clip) => string; onFrame: (frame: number) => void; onPlay: (playing: boolean) => void; onWait: (waiting: boolean) => void }

export class Player {
  private stage: Stage;
  private sound: AudioContext | null = null;
  private decks = new Map<string, Deck>();
  private spare: Deck[] = [];
  private stills = new Map<string, { of: HTMLImageElement | HTMLCanvasElement; stamp: string; ok: boolean }>();
  private p: Project;
  private from = 0; // frame and moment playing started
  private since = 0;
  private late = 0; // when something was found not to be ready
  private loop = 0;
  private drawn = 0;
  private size: [number, number] = [2, 2];
  frame = 0;
  playing = false;
  waiting = false;

  constructor(canvas: HTMLCanvasElement, p: Project, private on: Hooks) {
    this.stage = new Stage(canvas);
    this.p = p;
  }

  set(p: Project) {
    const was = this.p;
    this.p = p;
    if (this.frame > length(p) && !this.playing) this.frame = length(p);
    if (p !== was) this.show();
  }

  /** The size of the canvas, in real pixels. */
  resize(w: number, h: number) { this.size = [Math.max(2, Math.round(w)), Math.max(2, Math.round(h))]; this.show(); }

  seek(frame: number) {
    this.frame = Math.max(0, Math.min(length(this.p), frame));
    if (this.playing) this.start(); else this.frame = Math.round(this.frame);
    this.on.onFrame(this.frame);
    this.show();
  }

  play() {
    if (this.playing || !length(this.p)) return;
    if (this.frame >= length(this.p)) this.frame = 0;
    this.sound ??= new AudioContext({ latencyHint: "playback" });
    void this.sound.resume();
    for (const d of this.decks.values()) this.wire(d);
    this.playing = true;
    this.start();
    this.on.onPlay(true);
    this.show();
  }

  pause() {
    if (!this.playing) return;
    this.playing = false;
    this.frame = Math.round(this.frame);
    for (const d of this.decks.values()) { d.el.pause(); this.volume(d, 0); }
    this.hold(false);
    this.on.onPlay(false);
    this.on.onFrame(this.frame);
    this.show();
  }

  close() {
    this.playing = false;
    cancelAnimationFrame(this.loop);
    for (const d of [...this.decks.values(), ...this.spare]) { d.el.pause(); d.el.removeAttribute("src"); d.el.load(); }
    this.decks.clear();
    void this.sound?.close();
    this.stage.close();
  }

  /** How far each playing clip is from where it should be, in seconds. For tests. */
  drift() {
    return this.active().map((c) => { const d = this.decks.get(c.id); return d ? d.el.currentTime - inside(c, this.frame, this.p.fps) : NaN; });
  }

  private start() { this.from = this.frame; this.since = performance.now(); this.late = 0; }
  private hold(on: boolean) { if (on !== this.waiting) { this.waiting = on; this.on.onWait(on); } }

  /** Draws again, such as when a file has become ready. */
  refresh() { this.show(); }

  /** Draws soon. While playing it draws all the time by itself. */
  private show() { this.loop ||= requestAnimationFrame(this.step); }

  private step = () => {
    this.loop = 0;
    if (this.playing) {
      if (!this.waiting) this.frame = this.from + ((performance.now() - this.since) / 1000) * this.p.fps;
      if (this.frame >= length(this.p)) { this.frame = length(this.p); this.pause(); }
    }
    this.follow();
    this.draw();
    if (this.playing) { this.on.onFrame(this.frame); this.show(); }
  };

  /** The videos and sounds that are running at the playhead, once each. */
  private active(): Clip[] {
    const f = Math.min(this.frame, Math.max(0, length(this.p) - 1)), out = new Map<string, Clip>();
    for (const l of layers(this.p, Math.floor(f))) if (l.clip.kind === "video") out.set(l.clip.id, l.clip);
    if (this.playing) for (const s of sounds(this.p, f)) out.set(s.clip.id, s.clip);
    return [...out.values()];
  }

  private follow() {
    const { p, frame } = this, now = this.active(), running = new Set(now.map((c) => c.id));
    const soon = p.tracks.flatMap((t) => t.off ? [] : t.clips.filter((c) => timed(c) && !running.has(c.id) && c.at > frame && c.at < frame + AHEAD * p.fps && (this.playing || c.kind === "video")));
    const keep = new Set([...running, ...soon.map((c) => c.id)]);
    for (const [k, d] of this.decks) if (!keep.has(k)) { d.el.pause(); this.volume(d, 0); this.decks.delete(k); this.spare.push(d); }
    // Photos and words are loaded well ahead, as they cost little.
    for (const t of p.tracks) for (const c of t.clips) if ((c.kind === "photo" || c.kind === "text") && c.at < frame + 10 * p.fps && end(c) > frame) this.still(c);

    // What comes next waits at its first picture.
    for (const c of soon) { const d = this.deck(c); if (!d.el.paused) d.el.pause(); this.point(d, inside(c, c.at, p.fps)); }
    const loud = new Map(this.playing && !this.waiting ? sounds(p, frame).map((s) => [s.clip.id, s.volume]) : []);
    let behind = false;
    for (const c of now) {
      const d = this.deck(c), last = (c.source ?? Infinity) - 0.5 / p.fps;
      const at = inside(c, frame, p.fps), over = at >= last;
      this.volume(d, over ? 0 : loud.get(c.id) ?? 0);
      if (!this.playing) { this.point(d, Math.min(last, inside(c, Math.floor(frame), p.fps))); continue; }
      if (over) { if (!d.el.paused) d.el.pause(); continue; }
      const off = d.el.currentTime - at, speed = c.speed ?? 1, unready = !d.el.error && !!d.src && (d.el.readyState < 3 || d.el.seeking);
      // Browsers often say for a moment that nothing more is decoded. That matters only once the clip falls behind.
      if (unready && (d.el.paused || this.waiting || off < -LAG * speed)) behind = true;
      if (this.waiting || d.el.paused) {
        // Little is made up while playing: going there first would hold up all the others.
        if (Math.abs(off) > CLOSE * speed) this.point(d, at);
        continue;
      }
      if (Math.abs(off) > FAR * Math.max(1, speed) && !unready) this.point(d, at);
      // A small difference is made up by playing a touch faster or slower.
      else d.el.playbackRate = Math.abs(off) < NEAR ? speed : speed * (1 - Math.max(-0.08, Math.min(0.08, off * 0.8)));
    }
    if (!this.playing) return;
    // A clip that is not ready holds up all of them, so that nothing runs ahead.
    const t = performance.now();
    if (behind) {
      this.late ||= t;
      if (!this.waiting && t - this.late > 90) { this.hold(true); for (const c of now) this.decks.get(c.id)!.el.pause(); }
    } else {
      this.late = 0;
      if (this.waiting) { this.hold(false); this.start(); }
      for (const c of now) {
        const d = this.decks.get(c.id)!, speed = c.speed ?? 1;
        if (d.el.paused && inside(c, this.frame, p.fps) < (c.source ?? Infinity) - 0.5 / p.fps) { d.el.playbackRate = speed; void d.el.play().catch(() => {}); }
      }
    }
  }

  /** Moves a player to a second of its file. A move that is under way finishes first. */
  private point(d: Deck, to: number) {
    to = Math.max(0, to) + 0.001; // just inside the picture that begins there
    if (d.el.seeking) { d.want = to; return; }
    d.want = null;
    if (Math.abs(d.el.currentTime - to) > 0.002) d.el.currentTime = to;
  }

  private deck(c: Clip): Deck {
    let d = this.decks.get(c.id);
    const src = this.on.source(c);
    if (d && d.src === src) return d;
    if (d) { this.decks.delete(c.id); this.spare.push(d); }
    // One that has the file open already is ready sooner.
    const k = this.spare.findIndex((x) => x.src === src);
    d = k >= 0 ? this.spare.splice(k, 1)[0] : this.decks.size + this.spare.length > 10 ? this.spare.shift() : undefined;
    if (!d) {
      const el = document.createElement("video");
      el.preload = "auto";
      el.playsInline = true;
      const made: Deck = d = { el, gain: null, clip: "", src: "", stamp: 0, want: null, level: 0 };
      el.addEventListener("seeked", () => { made.stamp++; if (made.want !== null) this.point(made, made.want); this.show(); });
      el.addEventListener("loadeddata", () => { made.stamp++; this.show(); });
      const picture = () => { made.stamp++; el.requestVideoFrameCallback?.(picture); };
      el.requestVideoFrameCallback?.(picture);
      if (this.sound) this.wire(made);
    }
    if (d.src !== src) { d.src = src; d.want = null; if (src) d.el.src = src; else d.el.removeAttribute("src"); }
    d.clip = c.id;
    d.el.preservesPitch = true;
    this.decks.set(c.id, d);
    return d;
  }

  private wire(d: Deck) {
    if (d.gain || !this.sound) return;
    d.gain = this.sound.createGain();
    d.gain.gain.value = 0;
    this.sound.createMediaElementSource(d.el).connect(d.gain).connect(this.sound.destination);
  }

  private volume(d: Deck, v: number) {
    if (!d.gain || Math.abs(v - d.level) < 0.001) return;
    d.level = v;
    d.gain.gain.setTargetAtTime(v, this.sound!.currentTime, 0.008); // without a click
  }

  private still(c: Clip) {
    const stamp = c.kind === "text" ? JSON.stringify([c.words, this.size[1] * (c.scale ?? 1)]) : this.on.source(c);
    let s = this.stills.get(c.id);
    if (s?.stamp === stamp) return s;
    if (c.kind === "text") {
      const words = c.words!, of = write(words, Math.min(this.p.w, this.p.h) * Math.min(1, this.size[1] / this.p.h) * Math.min(4, Math.max(1, c.scale ?? 1)), document.createElement("canvas"));
      s = { of, stamp, ok: true };
      const fresh = s;
      if (!document.fonts.check(`${words.weight} 40px "${words.font}"`)) void ready(words).then(() => { if (this.stills.get(c.id) === fresh) { this.stills.delete(c.id); this.show(); } });
    } else {
      const of = new Image();
      s = { of, stamp, ok: false };
      const fresh = s;
      of.onload = () => { fresh.ok = true; this.show(); };
      of.src = stamp;
    }
    this.stills.set(c.id, s);
    return s;
  }

  private picture = (l: Layer): Picture | null => {
    const c = l.clip;
    if (c.kind !== "video") { const s = this.still(c); return s.ok ? { of: s.of, stamp: s.stamp, still: true } : null; }
    const d = this.decks.get(c.id);
    if (!d || d.el.readyState < 2) return null;
    const stamp = "requestVideoFrameCallback" in d.el ? d.stamp : this.drawn;
    return { of: d.el, stamp: `${d.src}${stamp}`, still: false };
  };

  private draw() {
    this.drawn++;
    const all = length(this.p), f = Math.min(Math.floor(this.frame + 1e-6), Math.max(0, all - 1));
    this.stage.draw(this.p, all ? layers(this.p, f) : [], this.picture, ...this.size);
  }
}
