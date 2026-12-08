import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { DialogueSession } from "./session";
import "./dialogue.css";

const EXAMPLES = [
  "Entrevista de emprego de TI (dev backend)",
  "Daily de um time ágil",
  "Pedir aumento para o chefe",
  "Check-in no hotel",
  "Pedir comida num restaurante",
  "Consulta médica",
  "Small talk no café do escritório",
  "Reclamar de uma cobrança no telefone",
];

const LEVELS = [
  { value: "", label: "do meu perfil" },
  { value: "beginner (A2): short simple sentences, very common words", label: "iniciante" },
  { value: "intermediate (B1-B2)", label: "intermediário" },
  { value: "advanced (C1): natural speed, idioms and phrasal verbs", label: "avançado" },
];

export function DialoguePage() {
  const [session] = useState(() => new DialogueSession());
  useSyncExternalStore(session.subscribe, session.snapshot);
  const [topic, setTopic] = useState("");
  const [level, setLevel] = useState("");
  const [size, setSize] = useState(12);
  const topicInput = useRef<HTMLInputElement>(null);
  const playing = useRef<HTMLDivElement>(null);
  const last = useRef<HTMLDivElement>(null);

  useEffect(() => {
    document.title = "Diálogos · Professor de inglês";
    session.connect();
    return () => session.close();
  }, [session]);

  const s = session;
  const count = s.lines.length;
  useEffect(() => { last.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }); }, [count]);
  useEffect(() => { playing.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }); }, [s.playingIndex]);

  const create = () => {
    if (!topic.trim()) { topicInput.current?.focus(); return; }
    s.create(topic, level, size);
  };

  return (
    <div className="dlg">
      <header>
        <h1>🎧 Diálogos</h1>
        <span className="pill">{s.statusText}</span>
        <a href="/">← Voltar para a aula</a>
      </header>

      <main>
        {s.stage === "setup" ? (
          <section id="inicio">
            <h2>Escolha um tema e só escute</h2>
            <p>Duas pessoas encenam uma conversa em inglês sobre o tema, cada uma com a sua voz. Você acompanha o texto, ouve de novo o que quiser, mais devagar, e vê a tradução de qualquer fala.</p>
            <label className="campo">Tema (pode ser em português)
              <input
                ref={topicInput} type="text" autoComplete="off" value={topic}
                placeholder="ex.: entrevista de emprego de TI para desenvolvedor backend"
                onChange={(e) => setTopic(e.target.value)}
                onKeyDown={(e) => { if (e.key === "Enter") create(); }}
              />
            </label>
            <div className="chips">
              {EXAMPLES.map((ex) => (
                <button key={ex} type="button" onClick={() => { setTopic(ex); topicInput.current?.focus(); }}>{ex}</button>
              ))}
            </div>
            <div className="linha">
              <label className="campo">Nível
                <select value={level} onChange={(e) => setLevel(e.target.value)}>
                  {LEVELS.map((l) => <option key={l.label} value={l.value}>{l.label}</option>)}
                </select>
              </label>
              <label className="campo">Tamanho
                <select value={size} onChange={(e) => setSize(parseInt(e.target.value, 10))}>
                  <option value={8}>curto (8 falas)</option>
                  <option value={12}>médio (12 falas)</option>
                  <option value={18}>longo (18 falas)</option>
                </select>
              </label>
            </div>
            <div><button className="pri" type="button" disabled={!s.connected} onClick={create}>Criar diálogo</button></div>
          </section>
        ) : (
          <section id="palco" className={s.hideText ? "escondido" : ""}>
            <div className="elenco">
              <span className="tema">{s.topic}</span>
              {s.cast.map((p, i) => (
                <span key={p.nome}>
                  {i > 0 && " · "}
                  <span className={"pessoa " + (i % 2 ? "b" : "a")}>{p.nome}</span>{p.papel ? " " + p.papel : ""}
                </span>
              ))}
            </div>
            <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
              {s.lines.map((item, i) => {
                if (!item) return null;
                const tr = item.translation;
                const isPlaying = s.playingIndex === i;
                return (
                  <div
                    key={i}
                    ref={isPlaying ? playing : i === count - 1 ? last : undefined}
                    className={`fala ${s.sideOf(item.line.quem)}${isPlaying ? " tocando" : ""}${item.revealed ? " revelada" : ""}`}
                  >
                    <div className="quem">{item.line.quem}</div>
                    <div className="texto" onClick={() => s.reveal(i)}>{item.line.texto}</div>
                    {tr && !tr.hidden && <div className="traducao">{tr.text}</div>}
                    <div className="acoes">
                      <button type="button" onClick={() => s.playOne(i, 1)}>▶ Ouvir</button>
                      <button type="button" onClick={() => s.playOne(i, 0.7)}>🐢 Devagar</button>
                      <button type="button" disabled={item.translating} onClick={() => void s.translate(i)}>
                        {item.translating ? "🇧🇷 Traduzindo…" : tr && !tr.hidden ? "🇧🇷 Esconder" : "🇧🇷 Tradução"}
                      </button>
                    </div>
                  </div>
                );
              })}
              {s.writing && <div className="escrevendo">{s.writing}</div>}
              {s.errors.map((e) => <div key={e.id} className="erro">{e.text}</div>)}
            </div>
          </section>
        )}
      </main>

      {s.stage === "playing" && (
        <div className="controles">
          <button className="pri" type="button" onClick={() => s.togglePlay()}>{s.paused ? "▶ Continuar" : "⏸ Pausar"}</button>
          <button className="sec" type="button" onClick={() => s.fromStart()}>⏮ Do começo</button>
          <label>Velocidade{" "}
            <input type="range" min="0.6" max="1.2" step="0.05" value={s.speed} onChange={(e) => s.setSpeed(parseFloat(e.target.value))} />
            <span>{s.speed.toFixed(2).replace(/0$/, "")}×</span>
          </label>
          <label><input type="checkbox" checked={s.hideText} onChange={(e) => s.setHideText(e.target.checked)} /> Esconder texto</label>
          <button className="sec" type="button" onClick={() => s.more()}>➕ Mais falas</button>
          <button className="sec" type="button" onClick={() => s.newTopic()}>Novo tema</button>
        </div>
      )}
    </div>
  );
}
