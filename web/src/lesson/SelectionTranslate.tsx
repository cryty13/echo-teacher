import { useEffect, useState } from "react";
import { api, errorMessage } from "../lib/api";
import type { WordTranslation } from "../protocol";

interface Selected { text: string; context: string; left: number; top: number }
type Result = { loading: true } | { error: string } | WordTranslation;

/** Select a word (or a short passage) of the teacher's and a "Traduzir" button appears above it. */
export function SelectionTranslate() {
  const [sel, setSel] = useState<Selected | null>(null);
  const [result, setResult] = useState<Result | null>(null);

  useEffect(() => {
    const hide = () => { setSel(null); setResult(null); };
    const onMouseUp = (e: MouseEvent) => {
      if ((e.target as Element | null)?.closest?.("#traduzirBtn, #traducao")) return;
      setTimeout(() => {
        const s = window.getSelection();
        const text = String(s ?? "").trim();
        const bubble = s?.anchorNode?.parentElement?.closest(".msg.prof, .correction, .card");
        if (!s || !text || text.length > 80 || !bubble || !s.rangeCount) { hide(); return; }
        const r = s.getRangeAt(0).getBoundingClientRect();
        setResult(null);
        setSel({ text, context: (bubble.textContent ?? "").slice(0, 400), left: Math.max(8, r.left), top: Math.max(8, r.top - 36) });
      }, 10);
    };
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") hide(); };
    document.addEventListener("mouseup", onMouseUp);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mouseup", onMouseUp);
      document.removeEventListener("keydown", onKey);
    };
  }, []);

  if (!sel) return null;
  const pos = { left: sel.left, top: sel.top };

  const translate = async () => {
    setResult({ loading: true });
    try {
      setResult(await api<WordTranslation>("POST", "/api/translate", { text: sel.text, context: sel.context }));
    } catch (e) {
      setResult({ error: errorMessage(e) });
    }
  };

  if (!result) {
    return <button id="translateBtn" type="button" style={pos} onClick={() => void translate()}>🇧🇷 Traduzir</button>;
  }
  return (
    <div id="translation" style={pos}>
      {"loading" in result ? "Traduzindo…" : "error" in result ? "✗ " + result.error : (
        <>
          {result.text} → <b>{result.translation}</b>
          {result.explanation && <div className="hint">{result.explanation}</div>}
        </>
      )}
    </div>
  );
}
