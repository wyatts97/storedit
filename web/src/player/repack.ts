import {
  AppendOnlyStreamTarget, AudioSampleSink, AudioSampleSource, EncodedAudioPacketSource, EncodedPacketSink, EncodedVideoPacketSource, getFirstEncodableAudioCodec, Input,
  MATROSKA, MP4, Mp4OutputFormat, Output, QTFF, Quality, UrlSource, WEBM, type AudioCodec, type InputAudioTrack,
} from "mediabunny";
import { Room } from "./room.ts";

/** The browser can never play this one, so trying again is no use. */
export class Unplayable extends Error {}
const named = (name: string, e?: unknown) => Object.assign(new Error((e as Error)?.message ?? name), { name });

export interface Repack {
  /** lost means it has sound that cannot be played here. */
  sound: "none" | "copy" | "convert" | "lost";
  soundName: string;
  start: (v: HTMLVideoElement, at: number, onError: (e: unknown) => void) => Promise<void>;
  close: () => void;
}

type Media = typeof MediaSource;
// iPhones have only the managed kind.
const Source = () => window.MediaSource ?? (window as { ManagedMediaSource?: Media }).ManagedMediaSource;
const plays = (codecs: string) => !!Source()?.isTypeSupported(`video/mp4; codecs="${codecs}"`);

const names: Record<string, string> = { avc: "H.264", hevc: "HEVC (H.265)", vp8: "VP8", vp9: "VP9", av1: "AV1", prores: "ProRes", ac3: "Dolby Digital", eac3: "Dolby Digital Plus", dts: "DTS", truehd: "Dolby TrueHD", aac: "AAC", vorbis: "Vorbis", opus: "Opus", flac: "FLAC", mp3: "MP3" };

/** Browsers cannot read these themselves. Each is large, so it is fetched only when a file needs it. */
const decoders: Partial<Record<AudioCodec, () => Promise<void>>> = {
  ac3: async () => (await import("@mediabunny/ac3")).registerAc3Decoder(),
  eac3: async () => (await import("@mediabunny/ac3")).registerAc3Decoder(),
  dts: async () => (await import("@mediabunny/dts")).registerDtsDecoder(),
  truehd: async () => (await import("@mediabunny/truehd")).registerTrueHdDecoder(),
};
const added = new Set<AudioCodec>();

const quality = new Quality({ bitrate: 192e3 });

/** How the sound gets to the browser: as it is, or turned into a kind it knows. */
async function hear(a: InputAudioTrack | null, picture: string) {
  if (!a) return { sound: "none" as const, soundName: "" };
  const codec = await a.getCodec(), soundName = codec ? names[codec] ?? "this kind of sound" : "this kind of sound";
  const lost = { sound: "lost" as const, soundName };
  if (!codec) return lost;
  const as = codec === "mp3" ? "mp4a.6B" : await a.getCodecParameterString();
  if (as && plays(`${picture},${as}`)) return { sound: "copy" as const, soundName, codec, codecs: as };
  try {
    if (decoders[codec] && !added.has(codec)) { await decoders[codec]!(); added.add(codec); }
    if (!(await a.canDecode())) return lost;
    const had = await a.getSampleRate(), sampleRate = had === 44100 ? had : 48000, numberOfChannels = Math.min(2, await a.getNumberOfChannels());
    const kinds = { aac: "mp4a.40.2", opus: "opus" }, can = (["aac", "opus"] as const).filter((k) => plays(`${picture},${kinds[k]}`));
    const to = await getFirstEncodableAudioCodec(can, { numberOfChannels, sampleRate, quality }) as keyof typeof kinds | null;
    return to ? { sound: "convert" as const, soundName, codec: to, codecs: kinds[to], transform: { numberOfChannels, sampleRate } } : lost;
  } catch { return lost; }
}

/**
 * Reads a file the browser cannot play by itself. While it plays, its picture is
 * copied as it is into pieces of MP4, which every browser takes.
 */
export async function open(url: string, mute: boolean): Promise<Repack> {
  const input = new Input({ source: new UrlSource(url, { getRetryDelay: (n) => (n < 6 ? Math.min(4, 0.25 * 2 ** n) : null) }), formats: [MATROSKA, WEBM, MP4, QTFF] });
  try {
    const video = await input.getPrimaryVideoTrack();
    if (!video) throw named("NoPicture");
    const codec = await video.getCodec(), picture = (await video.getCodecParameterString())?.replace(/^hev1/, "hvc1");
    if (!codec || !picture || !plays(picture)) throw new Unplayable(`This browser cannot show ${codec ? names[codec] ?? codec : "this kind of"} video. Another browser may, or you can download it.`);
    const audio = await input.getPrimaryAudioTrack(), how = mute && audio ? { sound: "lost" as const, soundName: "" } : await hear(audio, picture);
    const codecs = "codecs" in how ? how.codecs : "";
    const [first, config, rotation] = await Promise.all([video.getFirstTimestamp(), video.getDecoderConfig(), video.getRotation()]);
    // Some recordings do not start at zero, where the player waits for them.
    const shift = first < 0 || first > 0.5 ? -first : 0;
    const length = (await input.getDurationFromMetadata() ?? await input.computeDuration()) + shift;

    let room: Room | null = null;
    return {
      sound: how.sound, soundName: how.soundName,
      close: () => { room?.close(); input.dispose(); },
      start: async (v, at, onError) => {
        const M = Source()!;
        room = await Room.open(v, M, `video/mp4; codecs="${codecs ? `${picture},${codecs}` : picture}"`, length, at);
        const r = room;
        const pictures = new EncodedPacketSink(video);

        /** Copies the file from the complete picture before a moment, until the end or the next jump. */
        r.fill = async (t, live) => {
          const key = await pictures.getKeyPacket(Math.max(first, t - shift)) ?? await pictures.getFirstKeyPacket();
          if (!key) throw new Error("no complete picture");
          if (!live()) return;
          await r.clear();
          if (!live()) return;
          const out = new Output({
            format: new Mp4OutputFormat({ fastStart: "fragmented", minimumFragmentDuration: 0.5 }),
            target: new AppendOnlyStreamTarget(new WritableStream<Uint8Array>({ write: (d) => r.put(d, live) })),
          });
          const pics = new EncodedVideoPacketSource(codec);
          out.addVideoTrack(pics, { rotation });
          const copied = how.sound === "copy" ? new EncodedAudioPacketSource(how.codec) : null;
          const made = how.sound === "convert" ? new AudioSampleSource({ codec: how.codec, quality, transform: how.transform }) : null;
          const sounds = copied ?? made;
          if (sounds) out.addAudioTrack(sounds);
          await out.start();

          const see = async () => {
            let meta = config ? { decoderConfig: config } : undefined;
            for await (const p of pictures.packets(key)) {
              if (!live()) return;
              const t = Math.max(0, p.timestamp + shift);
              if (p.type === "key") r.keys.push(t);
              await pics.add(shift ? p.clone({ timestamp: t }) : p, meta);
              meta = undefined;
            }
            pics.close();
          };
          const listen = async () => {
            if (!sounds || !audio) return;
            if (copied) {
              const sink = new EncodedPacketSink(audio), c = await audio.getDecoderConfig();
              let meta = c ? { decoderConfig: c } : undefined;
              for await (const p of sink.packets(await sink.getPacket(key.timestamp) ?? undefined)) {
                if (!live()) return;
                if (p.timestamp + shift < 0) continue;
                await copied.add(shift ? p.clone({ timestamp: p.timestamp + shift }) : p, meta);
                meta = undefined;
              }
            } else {
              for await (const s of new AudioSampleSink(audio).samples(key.timestamp)) {
                try {
                  if (!live()) return;
                  if (s.timestamp + shift < 0) continue;
                  if (shift) s.setTimestamp(s.timestamp + shift);
                  await made!.add(s);
                } finally { s.close(); }
              }
            }
            sounds.close();
          };
          await Promise.all([see(), listen().catch((e) => { throw made && !r.failed && !/fetch/i.test((e as Error).message) ? named("SoundFailed", e) : e; })]);
          if (live()) await out.finalize();
          else await out.cancel().catch(() => {});
        };
        r.onError = onError;
        r.go(at);
      },
    };
  } catch (e) {
    input.dispose();
    throw e;
  }
}
