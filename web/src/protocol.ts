// Shapes exchanged with the Go server (JSON over the two WebSockets and the HTTP API).

export interface Mode { id: string; name: string; description?: string }
export interface Toggles { corrections?: boolean; aiFilter?: boolean; prefetch?: boolean }
export interface Mistake { wrong: string; right: string; kind?: string; explanation?: string }
export interface Correction { original?: string; corrected: string; mistakes?: Mistake[] }
export interface Suggestion { english: string; portuguese?: string }
export interface DrillDiff { expected: string; heard?: string }
export interface DrillResult {
  sentence?: string; heard?: string; score?: number; passed?: boolean;
  errors?: DrillDiff[]; suspects?: string[]; tip?: string;
  attempt?: number; max?: number; finished?: boolean;
}
export interface Timing {
  listen?: number; think?: number; sentence?: number; voice?: number;
  toVoice?: number; writing?: number; reply?: number; correct?: number;
}

/** Server → page, lesson socket (/ws). */
export interface ServerMsg {
  type: string;
  turn?: number; stage?: string; text?: string; language?: string; suspects?: string[];
  lang?: string; speed?: number; attempt?: number; max?: number; result?: DrillResult;
  inDrill?: boolean; voice?: string; sources?: string[]; timing?: Timing; on?: boolean;
  modes?: Mode[]; id?: string; suggestions?: Suggestion[]; mode?: string; state?: string;
  correction?: Correction; message?: string; prefetch?: boolean; options?: Toggles;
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
  | { type: "settings"; speed: number; corrections?: boolean; aiFilter?: boolean; prefetch?: boolean; level?: string };

export interface Profile { studyTime?: string; level?: string; goal?: string; notes?: string }
export interface Material { id: string; name: string; summary?: string; words?: string[]; chunks: number; createdAt: string }
export interface Studies { enabled: boolean; reason?: string; profile?: Profile; materials?: Material[] }
export interface WordTranslation { text: string; translation: string; explanation?: string }

/** Dialogue socket (/dialogue/ws). */
export interface Character { name: string; role?: string; gender?: string; voice?: string }
export interface Line { index: number; who: string; text: string }
export interface DialogueMsg {
  type: string; gen?: number; topic?: string; cast?: Character[]; line?: Line;
  voice?: string; index?: number; replay?: boolean; voices?: boolean; audio?: boolean;
  level?: string; message?: string; ms?: number;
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
