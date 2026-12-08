import { api, errorMessage, wsURL } from "../lib/api";
import { browserSpeak, level, openMicrophone, Resampler, TARGET_RATE, VoicePlayer } from "../lib/audio";
import { savedLevel, savedSpeed, savedToggles, saveLevel, saveSpeed, saveToggles } from "../lib/storage";
import type { ModelsInfo, Reviews } from "../protocol";
import type { ClientMsg, Correction, DrillResult, LessonReport, Mode, ServerMsg, Suggestion, Timing, Toggles } from "../protocol";

// ----------------------------------------------------------------- what is on screen

export interface SuggestionCard {
  items: Suggestion[];
  /** Text shown while more ideas may arrive, or the final message when none came. */
  waiting: string | null;
  hidden: boolean;
  /** How many of the ideas are on screen: one at first, more when asked. */
  shown: number;
  /** Sentences the student wrote in Portuguese and got back in English. */
  own?: { portuguese: string; english: string }[];
  /** True while one of those is being worked out; a message when it failed. */
  asking?: boolean;
  askError?: string;
}

export interface MeItem {
  kind: "me"; key: number; text: string; suspects: string[]; language?: string;
  /** The student's own recording of this utterance (16 kHz), kept only in the browser. */
  voice?: Int16Array;
  partial?: boolean; noMistakes?: boolean; correction?: Correction;
}
export interface TeacherItem {
  kind: "teacher"; key: number; turn: number; text: string; done: boolean;
  sources?: string[]; timing?: string; prefetch?: string;
  translation?: { text: string; hidden: boolean }; translating?: boolean;
  card?: SuggestionCard;
}
export interface DrillSentenceItem { kind: "drillSentence"; key: number; text: string; attempt: number; max: number }
export interface DrillResultItem { kind: "drillResult"; key: number; result: DrillResult }
export interface ReportItem { kind: "report"; key: number; report: LessonReport }
export interface NoteItem { kind: "error" | "divider" | "timing"; key: number; text: string }
export type Item = MeItem | TeacherItem | DrillSentenceItem | DrillResultItem | ReportItem | NoteItem;

const STAGES: Record<string, string> = { transcribing: "Transcrevendo…", thinking: "Pensando…", speaking: "Falando…" };

interface Deferred<T> { promise: Promise<T>; resolve: (v: T) => void }
function deferred<T>(): Deferred<T> {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((ok) => { resolve = ok; });
  return { promise, resolve };
}

/** What the server prepared ahead for one answer (translation and suggestions). */
interface Prefetch {
  translation: Deferred<string | null>;
  list: Suggestion[];
  ended: boolean;
  card: SuggestionCard | null; // a card on screen waiting for these suggestions
  done: Record<string, string>;
}

const seconds = (ms: number) => (ms / 1000).toFixed(1).replace(".", ",") + " s";

/**
 * One lesson: the WebSocket, the microphone, the teacher's voice and everything
 * shown on the page. It lives outside React; components subscribe to changes.
 */
export class LessonSession {
  // ---- state the components read
  items: Item[] = [];
  status = "";
  connected = false;
  started = false;
  recording = false;
  handsFree = false;
  inDrill = false;
  voiceName = "—";
  modes: Mode[] = [];
  mode = "conversa";
  speed = savedSpeed();
  headphones = false;
  corrections = true;
  aiFilter = true;
  prefetch = true;
  prefetchAvailable = false;
  draft = "";
  /** The server remembers lessons: the "Encerrar aula" button is available. */
  memoryOn = false;
  /** How hard the teacher's English is ("" = follow the profile). */
  level = savedLevel();
  /** Where the conversation model runs and which ones can be chosen (null = not available). */
  models: ModelsInfo | null = null;
  /** How many items are waiting to be reviewed today. */
  dueReviews = 0;
  /** Waiting for the report of the lesson that was just ended. */
  ending = false;
  /** Bumped when the text box should take focus. */
  focusDraft = 0;

  // ---- internals
  private version = 0;
  private listeners = new Set<() => void>();
  private nextKey = 1;
  private ws: WebSocket | null = null;
  private ctx: AudioContext | null = null;
  private player: VoicePlayer | null = null;
  private resampler: Resampler | null = null;
  // The student's own voice, to listen to afterwards. It never leaves the page.
  private take: Int16Array[] | null = null; // push-to-talk recording in progress
  private ring: Int16Array[] = []; // hands-free: the last seconds heard
  private ringStart = 0; // absolute sample index of ring[0]
  private heard = 0; // samples heard so far in hands-free
  private speechFrom: number | null = null;
  private pendingVoice: Int16Array | null = null;
  private currentTurn = 0;
  private minTurn = 0;
  private teacherBubble: TeacherItem | null = null;
  private bubbles = new Map<number, TeacherItem>();
  private mine = new Map<number, MeItem>();
  private partial: MeItem | null = null;
  private pendingAudio: ServerMsg | null = null;
  private pendingSources: string[] | null = null;
  private audios = new Map<number, AudioBuffer[]>();
  private prefetches = new Map<number, Prefetch>();
  private cardsById = new Map<string, { card: SuggestionCard; item: TeacherItem }>();
  private suggestionId = 0;
  private releasedAt = 0;
  private speechTurn = 0;
  private heardIn = new Map<number, number>();
  /** Called with 0..1 while the microphone is sending (drives the halo). */
  onLevel: (v: number) => void = () => {};

  // ----------------------------------------------------------------- subscription
  subscribe = (fn: () => void): (() => void) => {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  };
  snapshot = (): number => this.version;
  private changed(): void {
    this.version++;
    for (const fn of this.listeners) fn();
  }
  private add<T extends Item>(item: Omit<T, "key">): T {
    const full = { ...item, key: this.nextKey++ } as T;
    this.items.push(full);
    return full;
  }
  /** Once the student has answered, the "how to answer" cards have done their job. */
  private hideSuggestions(): void {
    for (const item of this.items) {
      if (item.kind === "teacher" && item.card) item.card.hidden = true;
    }
  }
  private setStatus(text: string): void {
    this.status = text;
  }

  get micDisabled(): boolean {
    return !this.connected || this.handsFree;
  }

  // ----------------------------------------------------------------- start
  /** Asks for the microphone and connects. Throws if the microphone is refused. */
  async start(): Promise<void> {
    this.ctx = await openMicrophone((samples) => this.onMicrophone(samples));
    this.player = new VoicePlayer(this.ctx);
    this.started = true;
    this.changed();
    this.connect();
  }

  private connect(): void {
    const ws = new WebSocket(wsURL(`/ws?speed=${this.speed}`));
    ws.binaryType = "arraybuffer";
    this.ws = ws;
    ws.onopen = () => {
      this.connected = true;
      this.send({ type: "settings", speed: this.speed });
      if (this.handsFree) this.send({ type: "listen_start", sampleRate: TARGET_RATE }); // reconnected: listen again
      this.changed();
    };
    ws.onclose = () => {
      this.connected = false;
      this.changed();
      setTimeout(() => this.connect(), 2000);
    };
    ws.onmessage = (ev: MessageEvent<string | ArrayBuffer>) => {
      if (typeof ev.data !== "string") {
        const meta = this.pendingAudio;
        this.pendingAudio = null;
        if (meta && (meta.turn ?? 0) >= this.minTurn) this.playWav(ev.data, meta.turn && this.bubbles.has(meta.turn) ? meta.turn : null);
        return;
      }
      const m = JSON.parse(ev.data) as ServerMsg;
      const fromPrefetch = m.type === "preparing" || m.type === "translation" || m.type === "suggestion" || m.type === "suggestions";
      if (m.turn && m.turn < this.minTurn && !fromPrefetch) {
        if (m.type === "audio") this.pendingAudio = null;
        return;
      }
      this.handle(m);
      this.changed();
    };
  }

  private send(msg: ClientMsg): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
  }

  /** Stops the teacher's voice and ignores what is left of the current answer. */
  private interrupt(): void {
    this.player?.stop();
    this.minTurn = this.currentTurn + 1;
  }

  // ----------------------------------------------------------------- voice
  private playWav(wav: ArrayBuffer, turn: number | null): void {
    this.player?.enqueue(
      wav,
      (audio) => {
        if (!turn) return;
        const list = this.audios.get(turn) ?? [];
        list.push(audio); // kept for "listen again"
        this.audios.set(turn, list);
      },
      (delayMs) => {
        // how long you waited between releasing the button and hearing the first voice
        if (turn && turn === this.speechTurn && !this.heardIn.has(turn) && this.releasedAt) {
          this.heardIn.set(turn, performance.now() + delayMs - this.releasedAt);
        }
      },
    );
  }

  /** Speaks a text again (a sentence, a correction, a suggestion). */
  sayAgain(text: string, speed: number): void {
    this.interrupt();
    this.send({ type: "speak", text, speed });
  }

  /** Replays a whole answer from the audio already received, or asks the server for it. */
  listenAgain(text: string, turn: number | null): void {
    const cache = turn ? this.audios.get(turn) : undefined;
    if (cache?.length && this.player) {
      this.interrupt();
      this.setStatus("");
      this.send({ type: "cancel" }); // stops whatever the server is still saying
      for (const b of cache) this.player.schedule(b);
      this.changed();
      return;
    }
    this.sayAgain(text, 1);
  }

  // ----------------------------------------------------------------- microphone
  private onMicrophone(samples: Float32Array): void {
    const free = this.handsFree && (!this.player?.playing || this.headphones);
    if (!this.recording && !free) return;
    this.onLevel(level(samples));
    if (!this.resampler && this.ctx) this.resampler = new Resampler(this.ctx.sampleRate);
    const pcm = this.resampler?.push(samples);
    if (pcm?.length && this.ws?.readyState === WebSocket.OPEN) this.ws.send(pcm.buffer as ArrayBuffer);
    if (pcm?.length) this.keepVoice(pcm, free);
  }

  private keepVoice(pcm: Int16Array, free: boolean): void {
    if (this.recording) {
      this.take?.push(pcm);
      return;
    }
    if (!free) return;
    this.ring.push(pcm);
    this.heard += pcm.length;
    while (this.ring.length > 1 && this.heard - this.ringStart - this.ring[0].length > MAX_VOICE) {
      this.ringStart += this.ring[0].length;
      this.ring.shift();
    }
  }

  /** The hands-free audio between two absolute sample positions. */
  private cutRing(from: number, to: number): Int16Array | null {
    from = Math.max(from, this.ringStart);
    if (to - from < TARGET_RATE / 5) return null;
    const out = new Int16Array(to - from);
    let at = this.ringStart;
    for (const chunk of this.ring) {
      const a = Math.max(from, at), b = Math.min(to, at + chunk.length);
      if (b > a) out.set(chunk.subarray(a - at, b - at), a - from);
      at += chunk.length;
    }
    return out;
  }

  /** Plays the student's own recording of an utterance. */
  playMine(item: MeItem): void {
    if (!item.voice || !this.ctx || !this.player) return;
    this.interrupt();
    const audio = this.ctx.createBuffer(1, item.voice.length, TARGET_RATE);
    const data = audio.getChannelData(0);
    for (let i = 0; i < item.voice.length; i++) data[i] = item.voice[i] / 0x8000;
    this.player.schedule(audio);
  }

  startRecording(): void {
    if (this.recording || this.micDisabled || !this.ctx) return;
    this.interrupt();
    this.recording = true;
    this.take = [];
    this.pendingVoice = null;
    this.resampler = new Resampler(this.ctx.sampleRate);
    this.send({ type: "audio_start", sampleRate: TARGET_RATE });
    this.setStatus("Ouvindo… solte para enviar");
    this.changed();
  }

  stopRecording(): void {
    if (!this.recording) return;
    this.recording = false;
    this.pendingVoice = join(this.take ?? []);
    this.take = null;
    this.onLevel(0);
    this.send({ type: "audio_end" });
    this.releasedAt = performance.now();
    this.speechTurn = this.currentTurn + 1; // the turn the server will open for this speech
    this.setStatus("Enviando…");
    this.changed();
  }

  toggleHandsFree(): void {
    if (this.handsFree) {
      this.send({ type: "listen_stop" });
      return;
    }
    if (this.ctx) this.resampler = new Resampler(this.ctx.sampleRate);
    this.send({ type: "listen_start", sampleRate: TARGET_RATE });
  }

  // ----------------------------------------------------------------- actions
  sendText(text: string): void {
    const t = text.trim();
    if (!t) return;
    this.interrupt();
    this.inDrill = false;
    this.send({ type: "text", text: t });
    this.pendingVoice = null;
    this.hideSuggestions();
    this.draft = "";
    this.changed();
  }

  setDraft(text: string): void {
    this.draft = text;
    this.changed();
  }

  useSuggestion(text: string): void {
    this.draft = text;
    this.focusDraft++;
    this.changed();
  }

  stop(): void {
    this.interrupt();
    this.send({ type: "cancel" });
    this.setStatus("");
    this.changed();
  }

  /** Ends the lesson: the server stores it and sends back the report. */
  endLesson(): void {
    if (this.ending) return;
    this.interrupt();
    this.inDrill = false;
    this.ending = true;
    this.send({ type: "end_lesson" });
    this.setStatus("Fechando a aula: escrevendo o resumo…");
    this.changed();
  }

  /** Changes the level; the voice speed follows unless the student moved it. */
  setLevel(level: string): void {
    this.level = level;
    saveLevel(level);
    const speeds: Record<string, number> = { beginner: 0.8, intermediate: 0.9, advanced: 1 };
    if (speeds[level]) {
      this.speed = speeds[level];
      saveSpeed(this.speed);
    }
    this.send({ type: "settings", speed: this.speed, level });
    const names: Record<string, string> = { beginner: "iniciante", intermediate: "intermediário", advanced: "avançado" };
    this.setStatus(level ? `Nível ${names[level]}: vale a partir da próxima fala.` : "Nível do seu perfil (Meus estudos).");
    this.changed();
  }

  async loadModels(): Promise<void> {
    try {
      this.models = await api<ModelsInfo>("GET", "/api/models");
      this.changed();
    } catch {
      this.models = null;
    }
  }

  /** Switches the conversation model. */
  async setModel(name: string): Promise<void> {
    try {
      this.models = await api<ModelsInfo>("PUT", "/api/model", { model: name });
      this.setStatus(`Modelo ${name}: carregando; a próxima resposta pode demorar um pouco.`);
    } catch (e) {
      this.setStatus("Modelo: " + errorMessage(e));
    }
    this.changed();
  }

  /** Asks the server how many review items are due. */
  async refreshDue(): Promise<void> {
    if (!this.memoryOn) return;
    try {
      this.dueReviews = (await api<Reviews>("GET", "/api/memory/reviews")).due.length;
      this.changed();
    } catch {
      /* the count is a convenience; the review panel reports real errors */
    }
  }

  repeatSlowly(): void {
    this.interrupt();
    this.send({ type: "repeat", speed: 0.75 });
  }

  toggleDrill(): void {
    this.interrupt();
    if (this.inDrill) {
      this.send({ type: "drill_stop" });
      this.inDrill = false;
      this.setStatus("");
    } else {
      this.send({ type: "drill" });
    }
    this.changed();
  }

  setMode(id: string): void {
    const mode = this.modes.find((m) => m.id === id);
    this.interrupt();
    this.inDrill = false;
    this.mode = id;
    this.add<NoteItem>({ kind: "divider", text: "Modo: " + (mode?.name ?? id) });
    this.send({ type: "mode", mode: id });
    this.changed();
  }

  /** While dragging the slider: only the label changes. */
  previewSpeed(v: number): void {
    this.speed = v;
    this.changed();
  }

  /** On release: saved and sent (applies from the next sentence). */
  commitSpeed(v: number): void {
    this.speed = v;
    saveSpeed(v);
    this.send({ type: "settings", speed: v });
    this.changed();
  }

  setHeadphones(on: boolean): void {
    this.headphones = on;
    this.changed();
  }

  setToggles(t: { corrections?: boolean; aiFilter?: boolean; prefetch?: boolean }): void {
    if (t.corrections !== undefined) this.corrections = t.corrections;
    if (t.aiFilter !== undefined) this.aiFilter = t.aiFilter;
    if (t.prefetch !== undefined) this.prefetch = t.prefetch;
    this.sendToggles(true);
    this.changed();
  }

  private applyToggles(o: Toggles): void {
    this.corrections = o.corrections !== false;
    this.aiFilter = o.aiFilter !== false;
    this.prefetch = o.prefetch !== false && this.prefetchAvailable;
  }

  private sendToggles(announce: boolean): void {
    const o = { corrections: this.corrections, aiFilter: this.aiFilter, prefetch: this.prefetch };
    saveToggles(o);
    this.send({ type: "settings", speed: this.speed, ...o });
    if (!announce) return;
    const on = [o.corrections && "correções", o.aiFilter && "filtro por IA", o.prefetch && "adiantar"].filter(Boolean);
    this.setStatus(
      on.length
        ? "Por fala: " + on.join(", ") + " (vale a partir da próxima fala)"
        : "Modo rápido: só a resposta, sem correção, filtro por IA nem adiantamento (a trava por regras continua)",
    );
  }

  // ----------------------------------------------------------------- translation and suggestions
  /** Shows or hides the Portuguese translation of a whole answer. */
  async toggleTranslation(item: TeacherItem): Promise<void> {
    if (item.translation) {
      item.translation.hidden = !item.translation.hidden;
      this.changed();
      return;
    }
    item.translating = true;
    this.changed();
    try {
      // If the server already prepared it (or is preparing), use that; otherwise ask now.
      const ahead = this.prefetches.get(item.turn);
      let text = ahead ? await ahead.translation.promise : null;
      if (!text) text = (await api<{ translation: string }>("POST", "/api/translate-speech", { text: item.text.trim() })).translation;
      item.translation = { text, hidden: false };
    } catch (e) {
      this.setStatus("Tradução: " + errorMessage(e));
    }
    item.translating = false;
    this.changed();
  }

  /** Shows (or hides) three ways to answer what the teacher said. */
  requestSuggestions(item: TeacherItem): void {
    if (item.card) {
      item.card.hidden = !item.card.hidden;
      this.changed();
      return;
    }
    const card: SuggestionCard = { items: [], waiting: "pensando em ideias…", hidden: false, shown: 1 };
    item.card = card;
    const ahead = this.prefetches.get(item.turn);
    if (ahead) {
      // The server is already working on them: show what arrived, the rest will follow.
      card.items.push(...ahead.list);
      if (!ahead.ended) {
        ahead.card = card;
        this.changed();
        return;
      }
      if (card.items.length) {
        this.finishCard(card, item);
        this.changed();
        return;
      }
    }
    this.askSuggestions(card, item);
    this.changed();
  }

  /** Shows one more idea of the card. */
  moreSuggestions(card: SuggestionCard): void {
    card.shown++;
    this.changed();
  }

  /** "How do I say this?": the student writes in Portuguese and gets English to say. */
  async howToSay(card: SuggestionCard, item: TeacherItem, portuguese: string): Promise<boolean> {
    const text = portuguese.trim();
    if (!text || card.asking) return false;
    card.asking = true;
    card.askError = undefined;
    this.changed();
    try {
      const r = await api<{ english: string }>("POST", "/api/how-to-say", { text, context: item.text.trim() });
      (card.own ??= []).push({ portuguese: text, english: r.english });
      return true;
    } catch (e) {
      card.askError = errorMessage(e);
      return false;
    } finally {
      card.asking = false;
      this.changed();
    }
  }

  private askSuggestions(card: SuggestionCard, item: TeacherItem): void {
    const id = "s" + ++this.suggestionId;
    this.cardsById.set(id, { card, item });
    this.send({ type: "suggest", text: item.text.trim(), id });
  }

  private finishCard(card: SuggestionCard, item: TeacherItem, message?: string): void {
    if (card.items.length) {
      card.waiting = null;
      return;
    }
    card.waiting = message || "sem ideias agora";
    setTimeout(() => {
      if (item.card === card) {
        item.card = undefined;
        this.changed();
      }
    }, 4000);
  }

  /** The "⚡ adiantado: tradução 2,1 s · sugestões 5,8 s" line under the bubble. */
  private notePrefetch(turn: number, name: string, m: ServerMsg): void {
    const p = this.prefetches.get(turn);
    if (!p) return;
    p.done[name] = !m.message ? seconds(m.ms ?? 0) : m.message === "cancelado" ? "cancelado (você falou antes)" : "falhou";
    const bubble = this.bubbles.get(turn);
    if (bubble) bubble.prefetch = "⚡ adiantado: " + Object.entries(p.done).map(([k, v]) => `${k} ${v}`).join(" · ");
  }

  // ----------------------------------------------------------------- messages from the server
  private handle(m: ServerMsg): void {
    switch (m.type) {
      case "ready": {
        this.voiceName = m.voice || "a do navegador";
        this.memoryOn = !!m.memory;
        void this.refreshDue();
        void this.loadModels();
        if (this.level) this.send({ type: "settings", speed: this.speed, level: this.level });
        this.ending = false;
        this.prefetchAvailable = !!m.prefetch;
        const saved = savedToggles();
        if (saved) {
          this.applyToggles(saved);
          this.sendToggles(false);
        } else if (m.options) {
          this.applyToggles(m.options);
        }
        if (m.modes && !this.modes.length) {
          this.modes = m.modes;
          this.mode = m.mode || "conversa";
        }
        break;
      }
      case "timing":
        this.showTiming(m.turn ?? 0, m.timing ?? {});
        break;
      case "turn_start":
        if (this.teacherBubble) this.teacherBubble.done = true; // interrupted answer
        this.currentTurn = m.turn ?? 0;
        this.minTurn = this.currentTurn;
        this.teacherBubble = null;
        this.pendingSources = null;
        break;
      case "settings":
        if (m.options) this.applyToggles(m.options);
        break;
      case "status":
        this.setStatus(STAGES[m.stage ?? ""] || "");
        break;
      case "transcript":
        this.removePartial();
        this.hideSuggestions();
        {
          const mine = this.add<MeItem>({ kind: "me", text: m.text ?? "", suspects: m.suspects ?? [], language: m.language, voice: this.pendingVoice ?? undefined });
          this.pendingVoice = null;
          if (m.turn) this.mine.set(m.turn, mine);
        }
        break;
      case "listening":
        this.handsFree = !!m.on;
        this.setStatus(this.handsFree ? "Pode falar: faço uma pausa curta e eu respondo." : "");
        break;
      case "vad":
        if (m.state === "speech") {
          this.interrupt();
          this.setStatus("Ouvindo você…");
          this.ensurePartial("…");
          this.speechFrom = this.heard - TARGET_RATE; // the server noticed a little after the first word
          this.pendingVoice = null;
        } else {
          if (this.speechFrom !== null) this.pendingVoice = this.cutRing(this.speechFrom, this.heard);
          this.speechFrom = null;
          this.releasedAt = performance.now();
          this.speechTurn = this.currentTurn + 1;
          this.setStatus("Pensando…");
        }
        break;
      case "partial":
        this.ensurePartial("").text = m.text ?? "";
        break;
      case "corrections":
        this.showCorrection(m);
        break;
      case "sources":
        this.pendingSources = m.sources ?? [];
        break;
      case "delta":
        if (!this.teacherBubble) {
          this.teacherBubble = this.add<TeacherItem>({ kind: "teacher", turn: m.turn ?? 0, text: "", done: false });
          if (m.turn) this.bubbles.set(m.turn, this.teacherBubble);
          if (this.pendingSources) {
            this.teacherBubble.sources = this.pendingSources;
            this.pendingSources = null;
          }
        }
        this.teacherBubble.text += m.text ?? "";
        break;
      case "audio":
        this.pendingAudio = m; // the next binary frame is this sentence's WAV
        break;
      case "speak_text":
        browserSpeak(m.text ?? "", m.lang, m.speed ?? 1);
        break;
      case "drill_sentence":
        this.inDrill = true;
        this.teacherBubble = null;
        this.add<DrillSentenceItem>({ kind: "drillSentence", text: m.text ?? "", attempt: m.attempt ?? 1, max: m.max ?? 1 });
        break;
      case "drill_result":
        this.teacherBubble = null;
        if (m.result) this.add<DrillResultItem>({ kind: "drillResult", result: m.result });
        break;
      case "preparing":
        if (m.turn) this.prefetches.set(m.turn, { translation: deferred(), list: [], ended: false, card: null, done: {} });
        break;
      case "translation": {
        const p = m.turn ? this.prefetches.get(m.turn) : undefined;
        if (p && m.turn) {
          p.translation.resolve(m.text || null);
          this.notePrefetch(m.turn, "tradução", m);
        }
        break;
      }
      case "suggestion":
        this.onSuggestion(m);
        break;
      case "suggestions":
        this.onSuggestionsEnd(m);
        break;
      case "done": {
        const bubble = m.turn ? this.bubbles.get(m.turn) : undefined;
        if (bubble) bubble.done = true;
        this.inDrill = !!m.inDrill;
        this.setStatus(m.inDrill ? "Sua vez: segure o botão e repita a frase." : "");
        break;
      }
      case "lesson_report":
        this.ending = false;
        this.teacherBubble = null;
        if (m.report) this.add<ReportItem>({ kind: "report", report: m.report });
        void this.refreshDue();
        this.setStatus("Aula encerrada. Fale ou escreva para começar outra.");
        break;
      case "error":
        this.add<NoteItem>({ kind: "error", text: m.message ?? "erro" });
        this.pendingVoice = null;
        this.ending = false;
        this.setStatus("");
        break;
    }
  }

  private ensurePartial(text: string): MeItem {
    if (!this.partial) this.partial = this.add<MeItem>({ kind: "me", text, suspects: [], partial: true });
    return this.partial;
  }

  private removePartial(): void {
    if (!this.partial) return;
    this.items = this.items.filter((i) => i !== this.partial);
    this.partial = null;
  }

  private showTiming(turn: number, t: Timing): void {
    const parts: string[] = [];
    if (t.listen) parts.push("ouvir " + seconds(t.listen));
    if (t.think) parts.push("pensar " + seconds(t.think));
    if (t.correct) parts.push("corrigir " + seconds(t.correct));
    if (t.sentence) parts.push("frase " + seconds(t.sentence));
    if (t.voice) parts.push("voz " + seconds(t.voice));
    const heard = this.heardIn.get(turn);
    if (heard) parts.push("você ouviu em " + seconds(heard));
    else if (t.toVoice) parts.push("até a voz " + seconds(t.toVoice));
    const text = "⏱ " + parts.join(" · ");
    const bubble = this.bubbles.get(turn);
    if (bubble) bubble.timing = text;
    else this.add<NoteItem>({ kind: "timing", text });
  }

  private showCorrection(m: ServerMsg): void {
    const c = m.correction;
    if (!c) return;
    const mine = m.turn ? this.mine.get(m.turn) : undefined;
    if (!c.mistakes?.length) {
      if (mine) mine.noMistakes = true;
      return;
    }
    if (mine) {
      mine.correction = c;
      return;
    }
    // No bubble of yours for this turn (typed text shows none): show the correction on its own.
    this.add<MeItem>({ kind: "me", text: "", suspects: [], correction: c });
  }

  private onSuggestion(m: ServerMsg): void {
    const sg = m.suggestions?.[0];
    if (!sg) return;
    if (m.id) {
      this.cardsById.get(m.id)?.card.items.push(sg);
      return;
    }
    const p = m.turn ? this.prefetches.get(m.turn) : undefined;
    if (!p || !m.turn) return;
    p.list.push(sg);
    if (p.list.length === 1) this.notePrefetch(m.turn, "1ª sugestão", m);
    p.card?.items.push(sg);
  }

  private onSuggestionsEnd(m: ServerMsg): void {
    if (m.id) {
      const entry = this.cardsById.get(m.id);
      if (!entry) return;
      this.cardsById.delete(m.id);
      if (!entry.card.items.length) entry.card.items.push(...(m.suggestions ?? []));
      this.finishCard(entry.card, entry.item, m.message);
      return;
    }
    const p = m.turn ? this.prefetches.get(m.turn) : undefined;
    if (!p || !m.turn) return;
    p.ended = true;
    if (!p.list.length && m.suggestions) p.list = m.suggestions.slice();
    this.notePrefetch(m.turn, "sugestões", m);
    if (!p.card) return;
    const card = p.card;
    p.card = null;
    const item = this.bubbles.get(m.turn);
    if (!item) return;
    if (card.items.length) this.finishCard(card, item);
    else this.askSuggestions(card, item); // the prefetch did not make it (cancelled or failed): ask now
  }
}

/** Longest recording of the student's own voice kept per utterance. */
const MAX_VOICE = TARGET_RATE * 60;

function join(chunks: Int16Array[]): Int16Array | null {
  const n = Math.min(MAX_VOICE, chunks.reduce((sum, c) => sum + c.length, 0));
  if (n < TARGET_RATE / 5) return null;
  const out = new Int16Array(n);
  let at = 0;
  for (const c of chunks) {
    if (at >= n) break;
    out.set(c.subarray(0, Math.min(c.length, n - at)), at);
    at += c.length;
  }
  return out;
}
