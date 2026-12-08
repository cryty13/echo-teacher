import type { Toggles } from "../protocol";

// Same keys as the previous page, so saved preferences carry over.
const SPEED_KEY = "professor.velocidade";
const TOGGLES_KEY = "professor.chaves";

export function savedSpeed(): number {
  try {
    const v = parseFloat(localStorage.getItem(SPEED_KEY) ?? "");
    return v >= 0.5 && v <= 1.5 ? v : 0.9;
  } catch {
    return 0.9;
  }
}

export function saveSpeed(v: number): void {
  try { localStorage.setItem(SPEED_KEY, String(v)); } catch { /* private mode */ }
}

export function savedToggles(): Toggles | null {
  try {
    const o = JSON.parse(localStorage.getItem(TOGGLES_KEY) ?? "null");
    return o && typeof o === "object" ? (o as Toggles) : null;
  } catch {
    return null;
  }
}

export function saveToggles(t: Toggles): void {
  try { localStorage.setItem(TOGGLES_KEY, JSON.stringify(t)); } catch { /* private mode */ }
}
