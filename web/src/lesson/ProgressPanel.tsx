import { useEffect, useState } from "react";
import { api, errorMessage } from "../lib/api";
import type { Progress, ProgressWeek } from "../protocol";

const KINDS: Record<string, string> = { gramatica: "gramática", vocabulario: "vocabulário", expressao: "expressão", outros: "outros" };
const weekLabel = (iso: string) => new Date(iso).toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" });

function Bars({ weeks, value, unit, className }: { weeks: ProgressWeek[]; value: (w: ProgressWeek) => number; unit: string; className?: string }) {
  const top = Math.max(1, ...weeks.map(value));
  return (
    <>
      <div className="barras">
        {weeks.map((w) => {
          const v = value(w);
          return (
            <div className="coluna" key={w.start} title={`semana de ${weekLabel(w.start)}: ${v} ${unit}`}>
              <span className="valor">{v || ""}</span>
              <div className={"barra " + (v ? className ?? "" : "vazia")} style={{ height: `${Math.max(2, (v / top) * 100)}%` }} />
            </div>
          );
        })}
      </div>
      <div className="rotulos">{weeks.map((w) => <span key={w.start}>{weekLabel(w.start)}</span>)}</div>
    </>
  );
}

/** How the student has been doing: totals, the last eight weeks and the review deck. */
export function ProgressPanel({ onClose }: { onClose: () => void }) {
  const [p, setP] = useState<Progress | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    api<Progress>("GET", "/api/memory/progress").then(setP).catch((e) => setError(errorMessage(e)));
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") onClose(); };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [onClose]);

  const hours = p ? (p.minutes >= 90 ? `${(p.minutes / 60).toFixed(1).replace(".", ",")} h` : `${p.minutes} min`) : "";
  const kinds = p ? Object.entries(p.kinds).sort((a, b) => b[1] - a[1]) : [];

  return (
    <div className="revisao-fundo" onClick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div className="revisao progresso" role="dialog" aria-label="Progresso">
        <div className="topo">
          <span>📈 Progresso</span>
          <button className="fechar" type="button" onClick={onClose}>Fechar</button>
        </div>
        {error && <div className="error">{error}</div>}
        {!p && !error && <div className="hint">Carregando…</div>}
        {p && p.lessons === 0 && <div className="hint">Nada ainda: termine uma aula (botão "Encerrar aula") e os números aparecem aqui.</div>}
        {p && p.lessons > 0 && (
          <>
            <div className="numeros">
              <div className="numero"><b>{p.streak}</b><span>{p.streak === 1 ? "dia seguido" : "dias seguidos"}</span></div>
              <div className="numero"><b>{p.lessons}</b><span>{p.lessons === 1 ? "aula" : "aulas"}</span></div>
              <div className="numero"><b>{hours}</b><span>de conversa</span></div>
              <div className="numero"><b>{p.turns}</b><span>falas suas</span></div>
            </div>

            <h4>Minutos por semana</h4>
            <Bars weeks={p.weeks} value={(w) => w.minutes} unit="min" />

            <h4>Correções por semana</h4>
            <Bars weeks={p.weeks} value={(w) => w.mistakes} unit="correções" className="erros" />
            <div className="hint">Mais correções não é ruim: quem fala mais erra mais. O que importa é o mesmo erro parar de voltar.</div>

            {!!kinds.length && (
              <>
                <h4>Onde você mais erra (8 semanas)</h4>
                <div className="tipos">{kinds.map(([k, n]) => <span key={k}>{KINDS[k] ?? k} · {n}</span>)}</div>
              </>
            )}

            <h4>Revisão espaçada</h4>
            <div className="tipos">
              <span>{p.reviews.total} {p.reviews.total === 1 ? "cartão" : "cartões"}</span>
              <span>{p.reviews.due} para hoje</span>
              <span>{p.reviews.learned} já firmes</span>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
