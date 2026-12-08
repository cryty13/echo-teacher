// Shapes exchanged with the Go server. Keys are the ones on the wire today;
// several are still in Portuguese (they are shared with saved data and with
// what the language model fills in).

export interface Mode { id: string; nome: string; descricao?: string }
export interface Toggles { correcoes?: boolean; filtroIA?: boolean; adiantar?: boolean }
export interface Mistake { errado: string; certo: string; tipo?: string; explicacao?: string }
export interface Correction { original?: string; corrigida: string; erros?: Mistake[] }
export interface Suggestion { ingles: string; portugues?: string }
export interface DrillDiff { expected: string; heard?: string }
export interface DrillResult {
  sentence?: string; heard?: string; score?: number; passed?: boolean;
  errors?: DrillDiff[]; suspects?: string[]; tip?: string;
  attempt?: number; max?: number; finished?: boolean;
}
export interface Timing {
  ouvir?: number; pensar?: number; frase?: number; voz?: number;
  ateAVoz?: number; escrita?: number; resposta?: number; corrigir?: number;
}

/** Server → page, lesson socket (/ws). */
export interface ServerMsg {
  type: string;
  turn?: number; stage?: string; text?: string; language?: string; suspects?: string[];
  lang?: string; speed?: number; attempt?: number; max?: number; result?: DrillResult;
  inDrill?: boolean; voice?: string; sources?: string[]; timing?: Timing; on?: boolean;
  modes?: Mode[]; id?: string; suggestions?: Suggestion[]; mode?: string; state?: string;
  correction?: Correction; message?: string; prepare?: boolean; options?: Toggles;
  ms?: number; index?: number;
  memory?: boolean; report?: LessonReport;
}

/** Page → server, lesson socket. */
export type ClientMsg =
  | { type: "audio_start" | "listen_start"; sampleRate: number }
  | { type: "audio_end" | "listen_stop" | "cancel" | "drill" | "drill_stop" | "end_lesson" }
  | { type: "text"; text: string }
  | { type: "mode"; mode: string }
  | { type: "repeat"; speed: number }
  | { type: "speak"; text: string; speed: number }
  | { type: "suggest"; text: string; id: string }
  | { type: "settings"; speed: number; corrections?: boolean; filterAI?: boolean; prepare?: boolean; level?: string };

export interface Profile { tempoEstudo?: string; nivel?: string; objetivo?: string; observacoes?: string }
export interface Material {
  id: string; nome: string; resumo?: string; palavras?: string[]; trechos: number; criado: string;
}
export interface Studies { ativo: boolean; motivo?: string; perfil?: Profile; materiais?: Material[] }
export interface WordTranslation { texto: string; traducao: string; explicacao?: string }

/** Dialogue socket (/dialogo/ws). */
export interface Character { nome: string; papel?: string; genero?: string; voz?: string }
export interface Line { indice: number; quem: string; texto: string }
export interface DialogueMsg {
  type: string; gen?: number; tema?: string; elenco?: Character[]; fala?: Line;
  voz?: string; index?: number; replay?: boolean; vozes?: boolean; audio?: boolean;
  nivel?: string; message?: string; ms?: number;
}

// ---- memory between lessons (new API: keys in English)
export interface RememberedMistake {
  wrong: string; right: string; kind?: string; explanation?: string; sentence?: string; at: string; count?: number;
}
export interface RememberedWord { text: string; translation: string; at: string }
export interface Fact { id: number; text: string; at: string }
export interface PastLesson { id: number; startedAt: string; endedAt: string; mode?: string; turns: number; summary: string }
export interface LessonReport {
  minutes: number; turns: number; summary: string; saved: boolean;
  mistakes: RememberedMistake[]; words: RememberedWord[]; review: string[];
}
export interface MemoryOverview { enabled: boolean; facts: Fact[] | null; lessons: PastLesson[] | null; mistakes: RememberedMistake[] | null; reviews?: number }
export interface ReviewItem {
  id: number; kind: "mistake" | "word"; front: string; back: string; detail?: string; sentence?: string;
  dueAt: string; stage: number; reviews: number; lapses: number;
}
export interface Reviews { due: ReviewItem[]; total: number }
export interface ProgressWeek { start: string; lessons: number; minutes: number; turns: number; mistakes: number }
export interface Progress {
  lessons: number; minutes: number; turns: number; mistakes: number; streak: number;
  weeks: ProgressWeek[]; kinds: Record<string, number>;
  reviews: { total: number; due: number; learned: number };
}
export interface ModelsInfo { current: string; provider: string; remote: boolean; models: string[] }
