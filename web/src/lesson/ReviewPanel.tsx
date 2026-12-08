import { useEffect, useState } from "react";
import { api, errorMessage } from "../lib/api";
import type { ReviewItem, Reviews } from "../protocol";
import type { LessonSession } from "./session";

function nextTime(iso: string): string {
  const days = Math.round((new Date(iso).getTime() - Date.now()) / 86_400_000);
  return days <= 1 ? "amanhã" : `em ${days} dias`;
}

/** Flashcards for the mistakes and words that are due today (spaced repetition). */
export function ReviewPanel({ session, early, onClose }: { session: LessonSession; early?: boolean; onClose: () => void }) {
  const [items, setItems] = useState<ReviewItem[] | null>(null);
  const [index, setIndex] = useState(0);
  const [shown, setShown] = useState(false);
  const [right, setRight] = useState(0);
  const [last, setLast] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    api<Reviews>("GET", "/api/memory/reviews" + (early ? "?early=1" : ""))
      .then((r) => setItems(r.due))
      .catch((e) => setError(errorMessage(e)));
  }, [early]);

  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [onClose]);

  const item = items?.[index];
  const finished = items !== null && index >= items.length;

  const grade = async (remembered: boolean) => {
    if (!item) return;
    try {
      const updated = await api<ReviewItem>("POST", `/api/memory/reviews/${item.id}`, { remembered });
      setLast(remembered ? `Volta ${nextTime(updated.dueAt)}.` : "Volta amanhã.");
      if (remembered) setRight((n) => n + 1);
      setShown(false);
      setIndex((i) => i + 1);
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const listen = (text: string, speed: number) => session.sayAgain(text, speed);

  return (
    <div className="review-backdrop" onClick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="review" role="dialog" aria-label="Revisão">
        <div className="top">
          <span>🔁 Revisão{items && !finished ? ` · ${index + 1} de ${items.length}` : ""}</span>
          <button className="close" type="button" onClick={onClose}>Fechar</button>
        </div>
        {error && <div className="error">{error}</div>}
        {!items && !error && <div className="hint">Carregando…</div>}

        {item && (
          <>
            {item.kind === "mistake" ? (
              <>
                <div className="question">Você disse assim. Como é o certo?</div>
                <div className="front wrong">{item.front}</div>
              </>
            ) : (
              <>
                <div className="question">Como se diz em inglês?</div>
                <div className="front">{item.front}</div>
              </>
            )}

            {!shown ? (
              <>
                <div className="hint">Fale a resposta em voz alta e depois confira.</div>
                <div className="buttons"><button className="primary" type="button" onClick={() => setShown(true)}>Mostrar resposta</button></div>
              </>
            ) : (
              <>
                <div className="back">{item.back}</div>
                {item.sentence && <div className="phrase">{item.sentence}</div>}
                {item.detail && <div className="expl">{item.detail}</div>}
                <div className="actions">
                  <button type="button" onClick={() => listen(item.sentence || item.back, 1)}>▶ Ouvir</button>
                  <button type="button" onClick={() => listen(item.sentence || item.back, 0.7)}>🐢 Devagar</button>
                </div>
                <div className="buttons">
                  <button className="missed" type="button" onClick={() => void grade(false)}>Errei</button>
                  <button className="remembered" type="button" onClick={() => void grade(true)}>Lembrei</button>
                </div>
              </>
            )}
            {last && !shown && <div className="hint">{last}</div>}
          </>
        )}

        {finished && (
          <>
            <div className="front">{items.length ? "Revisão feita!" : "Nada para revisar agora."}</div>
            {items.length > 0 && <div className="hint">Você lembrou de {right} de {items.length}. O que errou volta amanhã; o resto, com intervalos cada vez maiores.</div>}
            <div className="buttons"><button className="primary" type="button" onClick={onClose}>Voltar para a aula</button></div>
          </>
        )}
      </div>
    </div>
  );
}
