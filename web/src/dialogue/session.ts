import { api, errorMessage, wsURL } from "../lib/api";
import { savedSpeed, saveSpeed } from "../lib/storage";
import type { Character, DialogueMsg, Line } from "../protocol";

export interface LineItem {
  line: Line;
  gen: number;
  audio: Blob | null;
  revealed: boolean;
  translation?: { text: string; hidden: boolean };
  translating?: boolean;
}

/** The dialogue page: a script written line by line and played with one voice per character. */
export class DialogueSession {
  // ---- state the components read
  connected = false;
  statusText = "conectando…";
  stage: "setup" | "playing" = "setup";
  topic = "";
  cast: Character[] = [];
  lines: (LineItem | undefined)[] = [];
  paused = false;
  playingIndex = -1;
  writing: string | null = null;
  errors: { id: number; text: string }[] = [];
  speed = savedSpeed();
  hideText = false;

  // ---- internals
  private version = 0;
  private listeners = new Set<() => void>();
  private ws: WebSocket | null = null;
  private closed = false;
  private gen = 0;
  private next = 0; // next line to play in continuous mode
  private current: HTMLAudioElement | null = null;
  private pendingMeta: DialogueMsg | null = null;
  private ended = false;
  private serverAudio = false;
  private errorId = 0;

  subscribe = (fn: () => void): (() => void) => {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  };
  snapshot = (): number => this.version;
  private changed(): void {
    this.version++;
    for (const fn of this.listeners) fn();
  }

  // ----------------------------------------------------------------- connection
  connect(): void {
    this.closed = false;
    const ws = new WebSocket(wsURL("/dialogo/ws"));
    ws.binaryType = "blob";
    this.ws = ws;
    ws.onopen = () => { this.connected = true; this.statusText = "conectado"; this.changed(); };
    ws.onclose = () => {
      this.connected = false;
      this.statusText = "desconectado";
      this.changed();
      if (!this.closed) setTimeout(() => this.connect(), 1500);
    };
    ws.onmessage = (ev: MessageEvent<string | Blob>) => {
      if (typeof ev.data !== "string") { this.receiveAudio(ev.data); return; }
      const m = JSON.parse(ev.data) as DialogueMsg;
      if (m.gen && m.gen !== this.gen && m.type !== "audio") return;
      switch (m.type) {
        case "ready":
          this.serverAudio = !!m.audio;
          this.statusText = m.vozes ? "conectado · uma voz por personagem" : "conectado";
          break;
        case "cast":
          this.cast = m.elenco ?? [];
          this.topic = m.tema ?? "";
          break;
        case "line":
          if (m.fala) this.newLine(m.fala);
          break;
        case "audio":
          this.pendingMeta = m;
          break;
        case "done":
          this.ended = true;
          this.writing = null;
          if (!this.lines.length) this.error("Não veio nenhuma fala. Tente de novo.");
          break;
        case "error":
          this.writing = null;
          this.error(m.message ?? "erro");
          break;
      }
      this.changed();
    };
  }

  /** Called when the page goes away. */
  close(): void {
    this.closed = true;
    this.stopAudio();
    this.ws?.close();
  }

  private send(m: Record<string, unknown>): void {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(m));
  }

  private error(text: string): void {
    const id = ++this.errorId;
    this.errors.push({ id, text });
    setTimeout(() => {
      this.errors = this.errors.filter((e) => e.id !== id);
      this.changed();
    }, 6000);
  }

  // ----------------------------------------------------------------- start, continue, new
  create(topic: string, level: string, lines: number): void {
    const t = topic.trim();
    if (!t) return;
    this.stopAudio();
    this.gen++;
    this.lines = [];
    this.cast = [];
    this.next = 0;
    this.paused = false;
    this.ended = false;
    this.topic = t;
    this.stage = "playing";
    this.writing = "escrevendo o diálogo…";
    this.send({ type: "start", gen: this.gen, tema: t, nivel: level, linhas: lines, speed: this.speed });
    this.changed();
  }

  more(): void {
    if (!this.lines.length) return;
    this.ended = false;
    this.gen++;
    // the old lines stay valid: the new generation only appends
    this.writing = "continuando a conversa…";
    this.send({ type: "continue", gen: this.gen, linhas: 8 });
    if (this.paused && this.next >= this.lines.length) this.paused = false;
    this.changed();
  }

  newTopic(): void {
    this.stopAudio();
    this.paused = true;
    this.send({ type: "stop" });
    this.gen++;
    this.stage = "setup";
    this.changed();
  }

  setSpeed(v: number): void {
    this.speed = v;
    saveSpeed(v);
    this.send({ type: "settings", speed: v });
    this.changed();
  }

  setHideText(on: boolean): void {
    this.hideText = on;
    this.changed();
  }

  // ----------------------------------------------------------------- cast and lines
  /** Which side of the screen (and colour) a speaker gets. */
  sideOf(who: string): "a" | "b" {
    let i = this.cast.findIndex((p) => p.nome === who);
    if (i < 0) {
      this.cast.push({ nome: who });
      i = this.cast.length - 1;
    }
    return i % 2 ? "b" : "a";
  }

  private newLine(line: Line): void {
    if (this.lines[line.indice]) return;
    this.sideOf(line.quem);
    this.lines[line.indice] = { line, gen: this.gen, audio: null, revealed: false };
    if (!this.serverAudio) this.browserPlayNext();
  }

  async translate(i: number): Promise<void> {
    const item = this.lines[i];
    if (!item) return;
    if (item.translation) {
      item.translation.hidden = !item.translation.hidden;
      this.changed();
      return;
    }
    item.translating = true;
    this.changed();
    try {
      const d = await api<{ traducao: string }>("POST", "/api/traduzir-fala", { texto: item.line.texto });
      item.translation = { text: d.traducao, hidden: false };
    } catch (e) {
      this.error("Tradução: " + errorMessage(e));
    }
    item.translating = false;
    this.changed();
  }

  // ----------------------------------------------------------------- audio
  // The server sends {"type":"audio","index"} and the WAV right after it.
  private receiveAudio(blob: Blob): void {
    const meta = this.pendingMeta;
    this.pendingMeta = null;
    if (!meta) return;
    const index = meta.index ?? 0;
    if (meta.replay) { this.playBlob(blob, index, null); return; }
    if (meta.gen !== this.gen) return;
    const item = this.lines[index];
    if (!item) return;
    item.audio = blob;
    this.playNext();
  }

  /** Continuous mode: plays the lines in order as their audio arrives. */
  private playNext(): void {
    if (this.paused || this.current) return;
    const item = this.lines[this.next];
    if (item && !item.audio && item.gen !== this.gen) { // this one's voice is not coming any more
      this.next++;
      this.playNext();
      return;
    }
    if (!item?.audio) return;
    const i = this.next;
    this.playBlob(item.audio, i, () => { this.next = i + 1; this.playNext(); });
  }

  private playBlob(blob: Blob, i: number, onEnd: (() => void) | null): void {
    this.stopAudio();
    const a = new Audio(URL.createObjectURL(blob));
    this.current = a;
    this.mark(i);
    a.onended = () => {
      URL.revokeObjectURL(a.src);
      if (this.current === a) { this.current = null; this.mark(-1); }
      onEnd?.();
    };
    a.play().catch(() => { this.current = null; this.mark(-1); });
  }

  /** Listen to one line only: pauses continuous mode ("Continuar" resumes it). */
  playOne(i: number, speed: number): void {
    this.paused = true;
    const item = this.lines[i];
    if (!item) { this.changed(); return; }
    if (!this.serverAudio) this.browserSpeak(item.line, speed);
    else if (speed === 1 && item.audio) this.playBlob(item.audio, i, null);
    else {
      this.stopAudio();
      this.send({ type: "speak", index: i, speed: speed * this.speed });
    }
    this.changed();
  }

  reveal(i: number): void {
    const item = this.lines[i];
    if (item) item.revealed = !item.revealed;
    this.playOne(i, 1);
  }

  private stopAudio(): void {
    if (this.current) {
      this.current.pause();
      URL.revokeObjectURL(this.current.src);
      this.current = null;
    }
    if ("speechSynthesis" in window) speechSynthesis.cancel();
    this.playingIndex = -1;
  }

  private mark(i: number): void {
    this.playingIndex = i;
    this.changed();
  }

  // Without a voice on the server: the browser's voices, one per character.
  private browserSpeak(line: Line, speed: number, onEnd?: () => void): void {
    if (!("speechSynthesis" in window)) return;
    speechSynthesis.cancel();
    const u = new SpeechSynthesisUtterance(line.texto);
    u.lang = "en-US";
    const voices = speechSynthesis.getVoices().filter((v) => v.lang.startsWith("en"));
    const side = this.sideOf(line.quem) === "a" ? 0 : 1;
    if (voices.length) u.voice = voices[Math.min(side * 3, voices.length - 1)];
    u.rate = (speed || 1) * this.speed;
    u.onstart = () => this.mark(line.indice);
    u.onend = () => { this.mark(-1); onEnd?.(); };
    speechSynthesis.speak(u);
  }

  private browserPlayNext(): void {
    if (this.paused || !("speechSynthesis" in window) || speechSynthesis.speaking) return;
    const item = this.lines[this.next];
    if (!item) return;
    const i = this.next;
    this.browserSpeak(item.line, 1, () => { this.next = i + 1; this.browserPlayNext(); });
  }

  // ----------------------------------------------------------------- controls
  togglePlay(): void {
    if (this.paused) {
      this.paused = false;
      if (this.next >= this.lines.length && this.ended) this.next = 0; // finished: start over
      if (this.serverAudio) this.playNext(); else this.browserPlayNext();
    } else {
      this.paused = true;
      this.stopAudio();
    }
    this.changed();
  }

  fromStart(): void {
    this.stopAudio();
    this.next = 0;
    this.paused = false;
    if (this.serverAudio) this.playNext(); else this.browserPlayNext();
    this.changed();
  }
}
