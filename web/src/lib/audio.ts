export const TARGET_RATE = 16000;

const WORKLET = `
class Captura extends AudioWorkletProcessor {
  process(inputs) {
    const ch = inputs[0] && inputs[0][0];
    if (ch) this.port.postMessage(ch.slice(0));
    return true;
  }
}
registerProcessor("captura", Captura);`;

/** Converts microphone audio (44.1/48 kHz float) to 16 kHz PCM16, averaging each window. */
export class Resampler {
  private ratio: number;
  private rest: Float32Array = new Float32Array(0);

  constructor(inRate: number) {
    this.ratio = inRate / TARGET_RATE;
  }

  push(chunk: Float32Array): Int16Array {
    const data = new Float32Array(this.rest.length + chunk.length);
    data.set(this.rest);
    data.set(chunk, this.rest.length);
    const n = Math.floor(data.length / this.ratio);
    const out = new Int16Array(n);
    for (let i = 0; i < n; i++) {
      const a = Math.floor(i * this.ratio);
      const b = Math.min(data.length, Math.floor((i + 1) * this.ratio));
      let sum = 0;
      for (let j = a; j < b; j++) sum += data[j];
      const v = Math.max(-1, Math.min(1, sum / Math.max(1, b - a)));
      out[i] = v < 0 ? v * 0x8000 : v * 0x7fff;
    }
    this.rest = data.slice(Math.floor(n * this.ratio));
    return out;
  }
}

/** Opens the microphone and calls onChunk with every raw block (float, device rate). */
export async function openMicrophone(onChunk: (samples: Float32Array) => void): Promise<AudioContext> {
  const Ctor = window.AudioContext ?? (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
  const ctx = new Ctor();
  await ctx.resume();
  const constraints: MediaStreamConstraints = {
    audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true },
  };
  let stream = await navigator.mediaDevices.getUserMedia(constraints);
  const url = URL.createObjectURL(new Blob([WORKLET], { type: "application/javascript" }));
  await ctx.audioWorklet.addModule(url);
  const node = new AudioWorkletNode(ctx, "captura");
  const mute = ctx.createGain();
  mute.gain.value = 0;
  node.connect(mute).connect(ctx.destination);
  node.port.onmessage = (ev: MessageEvent<Float32Array>) => onChunk(ev.data);

  let source = ctx.createMediaStreamSource(stream);
  source.connect(node);

  // Plugging headphones in or out changes the microphone: the old stream goes
  // silent (or ends) and the page would keep "hearing" nothing. Open the
  // current default microphone again and swap it in.
  let reopening = false;
  let timer: number | undefined;
  const reopen = async (): Promise<void> => {
    if (reopening || ctx.state === "closed") return;
    reopening = true;
    try {
      const next = await navigator.mediaDevices.getUserMedia(constraints);
      source.disconnect();
      for (const t of stream.getTracks()) t.stop();
      stream = next;
      source = ctx.createMediaStreamSource(stream);
      source.connect(node);
      watch();
      if (ctx.state !== "running") await ctx.resume();
    } catch {
      /* no microphone right now: the next device change tries again */
    } finally {
      reopening = false;
    }
  };
  const soon = (): void => {
    window.clearTimeout(timer);
    timer = window.setTimeout(() => void reopen(), 400); // devices settle in a moment
  };
  function watch(): void {
    for (const t of stream.getAudioTracks()) t.addEventListener("ended", soon);
  }
  watch();
  navigator.mediaDevices.addEventListener("devicechange", soon);
  return ctx;
}

/** Root mean square of a block, scaled to 0..1 for the microphone halo. */
export function level(samples: Float32Array): number {
  let sum = 0;
  for (const v of samples) sum += v * v;
  return Math.min(1, Math.sqrt(sum / samples.length) * 6);
}

/**
 * Plays the teacher's WAVs back to back. Each stop() starts a new "epoch", so
 * audio still being decoded for an interrupted answer is dropped.
 */
export class VoicePlayer {
  private sources: AudioBufferSourceNode[] = [];
  private nextTime = 0;
  private chain: Promise<void> = Promise.resolve();
  epoch = 0;

  constructor(private ctx: AudioContext) {}

  stop(): void {
    this.epoch++;
    for (const s of this.sources) {
      try { s.stop(); } catch { /* already stopped */ }
    }
    this.sources = [];
    this.nextTime = 0;
    this.chain = Promise.resolve();
    if ("speechSynthesis" in window) speechSynthesis.cancel();
  }

  /** Decodes and queues a WAV. onDecoded receives the buffer (to replay later); onScheduled the delay in ms until it is heard. */
  enqueue(wav: ArrayBuffer, onDecoded?: (b: AudioBuffer) => void, onScheduled?: (delayMs: number) => void): void {
    const epoch = this.epoch;
    this.chain = this.chain.then(async () => {
      if (epoch !== this.epoch) return;
      let audio: AudioBuffer;
      try {
        audio = await this.ctx.decodeAudioData(wav);
      } catch (e) {
        console.warn("áudio inválido", e);
        return;
      }
      onDecoded?.(audio);
      if (epoch !== this.epoch) return;
      this.schedule(audio, onScheduled);
    });
  }

  schedule(audio: AudioBuffer, onScheduled?: (delayMs: number) => void): void {
    const src = this.ctx.createBufferSource();
    src.buffer = audio;
    src.connect(this.ctx.destination);
    const at = Math.max(this.ctx.currentTime + 0.02, this.nextTime);
    onScheduled?.((at - this.ctx.currentTime) * 1000);
    src.start(at);
    this.nextTime = at + audio.duration;
    this.sources.push(src);
    src.onended = () => {
      this.sources = this.sources.filter((s) => s !== src);
    };
  }

  /** Is the teacher speaking right now? */
  get playing(): boolean {
    return this.ctx.currentTime < this.nextTime - 0.05 || ("speechSynthesis" in window && speechSynthesis.speaking);
  }
}

/** Fallback when the server has no voice: the browser's own speech synthesis. */
export function browserSpeak(text: string, lang: string | undefined, rate: number): void {
  if (!("speechSynthesis" in window)) return;
  const u = new SpeechSynthesisUtterance(text);
  u.lang = lang === "pt" ? "pt-BR" : "en-US";
  u.rate = rate || 1;
  speechSynthesis.speak(u);
}
