import { useCallback, useEffect, useState } from "react";
import { api, errorMessage } from "../lib/api";
import type { MemoryOverview } from "../protocol";

const day = (iso: string) => new Date(iso).toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" });

/** What the teacher remembers between lessons, for the student to inspect and erase. */
export function MemorySection({ onReview }: { onReview: () => void }) {
  const [data, setData] = useState<MemoryOverview | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setData(await api<MemoryOverview>("GET", "/api/memory"));
      setError("");
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);
  useEffect(() => { void load(); }, [load]);

  const forget = async (id: number) => {
    try {
      await api("DELETE", "/api/memory/facts/" + id);
      void load();
    } catch (e) {
      setError(errorMessage(e));
    }
  };
  const eraseAll = async () => {
    if (!confirm("Apagar tudo o que o professor lembra de você? As aulas, os erros e os fatos somem de vez.")) return;
    try {
      await api("DELETE", "/api/memory");
      void load();
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  if (error) return <div className="error">{error}</div>;
  if (!data) return null;
  if (!data.enabled) {
    return (
      <>
        <h3>O que o professor lembra</h3>
        <div className="hint">A memória entre aulas está desligada (flag -memory=false).</div>
      </>
    );
  }
  const facts = data.facts ?? [];
  const lessons = data.lessons ?? [];
  const mistakes = data.mistakes ?? [];
  const empty = !facts.length && !lessons.length && !mistakes.length;

  return (
    <>
      <h3>O que o professor lembra</h3>
      <div className="hint">Fica só no seu computador. Clique em "Encerrar aula" para guardar uma aula.</div>
      {empty && <div className="hint" style={{ marginTop: 8 }}>Nada ainda: termine uma aula e ela aparece aqui.</div>}

      {!!facts.length && (
        <>
          <h3>Sobre você</h3>
          {facts.map((f) => (
            <div className="fato" key={f.id}>
              <span>{f.text}</span>
              <button type="button" onClick={() => void forget(f.id)}>esquecer</button>
            </div>
          ))}
        </>
      )}

      {!!mistakes.length && (
        <>
          <h3>Erros que mais se repetem (30 dias)</h3>
          {mistakes.map((e, i) => (
            <div className="erro-repetido" key={i}>
              <del>{e.wrong}</del> → <ins>{e.right}</ins>
              {(e.count ?? 1) > 1 && <span className="meta"> · {e.count} vezes</span>}
            </div>
          ))}
        </>
      )}

      {!!lessons.length && (
        <>
          <h3>Últimas aulas</h3>
          {lessons.map((l) => (
            <div className="aula-passada" key={l.id}>
              <div className="meta">{day(l.endedAt)} · {l.turns} falas{l.mode && l.mode !== "conversa" ? " · " + l.mode : ""}</div>
              <div>{l.summary || "(sem resumo)"}</div>
            </div>
          ))}
        </>
      )}

      {!!data.reviews && (
        <>
          <h3>Revisão espaçada</h3>
          <div className="hint">
            {data.reviews} {data.reviews === 1 ? "item agendado" : "itens agendados"}. Cada erro e cada palavra voltam em 1, 3, 7, 14, 30 e 60 dias;
            quando chega a hora aparece o botão 🔁 Revisar no topo.
          </div>
          <button className="apagar" style={{ color: "var(--brand)" }} type="button" onClick={onReview}>Revisar agora, sem esperar</button>
        </>
      )}

      {!empty && <button className="apagar" type="button" onClick={() => void eraseAll()}>Apagar tudo o que o professor lembra</button>}
    </>
  );
}
