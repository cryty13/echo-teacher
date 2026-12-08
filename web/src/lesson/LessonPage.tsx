import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from "react";
import { errorMessage } from "../lib/api";
import { Message } from "./Messages";
import { SelectionTranslate } from "./SelectionTranslate";
import { LessonSession } from "./session";
import { ProgressPanel } from "./ProgressPanel";
import { ReviewPanel } from "./ReviewPanel";
import { StudiesPanel } from "./StudiesPanel";
import "./lesson.css";

function speedLabel(v: number): string {
  const name = v < 0.75 ? "bem devagar" : v < 0.95 ? "devagar" : v <= 1.05 ? "normal" : "rápida";
  return `${v.toFixed(2)}× · ${name}`;
}

const typing = () => ["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement?.tagName ?? "");

export function LessonPage() {
  const [session] = useState(() => new LessonSession());
  const version = useSyncExternalStore(session.subscribe, session.snapshot);
  const [studiesOpen, setStudiesOpen] = useState(false);
  const [reviewOpen, setReviewOpen] = useState<false | "due" | "early">(false);
  const [progressOpen, setProgressOpen] = useState(false);
  const [startError, setStartError] = useState("");
  const log = useRef<HTMLElement>(null);
  const mic = useRef<HTMLButtonElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const settings = useRef<HTMLDetailsElement>(null);

  useEffect(() => { document.title = "Professor de inglês"; }, []);

  // Keep the newest message in view, but only while the student is at the
  // bottom: when they scroll up to read, new text must not pull them back.
  // Their own new message always brings the view down again.
  const atBottom = useRef(true);
  const seen = useRef(0);
  const onScroll = () => {
    const el = log.current;
    if (el) atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
  };
  useEffect(() => {
    const el = log.current;
    if (!el) return;
    const items = session.items;
    const mine = items.length > seen.current && items[items.length - 1]?.kind === "me";
    seen.current = items.length;
    if (atBottom.current || mine) {
      el.scrollTop = el.scrollHeight;
      atBottom.current = true;
    }
  }, [version, session]);

  // The halo around the microphone follows the input level without re-rendering.
  useEffect(() => {
    session.onLevel = (v) => mic.current?.style.setProperty("--lvl", v.toFixed(2));
  }, [session]);

  useEffect(() => { if (session.focusDraft) input.current?.focus(); }, [session, session.focusDraft]);

  // Hold the space bar to talk; Esc or a click outside closes the settings.
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (e.key === "Escape" && settings.current) settings.current.open = false;
      if (e.code === "Space" && !e.repeat && !typing()) { e.preventDefault(); session.startRecording(); }
    };
    const up = (e: KeyboardEvent) => {
      if (e.code === "Space" && !typing()) { e.preventDefault(); session.stopRecording(); }
    };
    const click = (e: MouseEvent) => {
      const el = settings.current;
      if (el?.open && !el.contains(e.target as Node)) el.open = false;
    };
    window.addEventListener("keydown", down);
    window.addEventListener("keyup", up);
    document.addEventListener("click", click);
    return () => {
      window.removeEventListener("keydown", down);
      window.removeEventListener("keyup", up);
      document.removeEventListener("click", click);
    };
  }, [session]);

  const start = async () => {
    try {
      await session.start();
    } catch (e) {
      setStartError("Não consegui acessar o microfone: " + errorMessage(e));
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    session.sendText(session.draft);
  };

  const s = session;
  return (
    <div className="lesson">
      <header>
        <h1><span className="brand" aria-hidden="true"><i /><i /><i /><i /><i /></span>Professor de inglês</h1>
        <select id="mode" title="Tipo de aula" aria-label="Tipo de aula" value={s.mode} onChange={(e) => s.setMode(e.target.value)}>
          {s.modes.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
        </select>
        <span className="spacer" />
        <span className="break" aria-hidden="true" />
        <a className="top-link" href="/dialogue" title="Escolha um tema e ouça duas pessoas conversando">🎧 Diálogos</a>
        {s.dueReviews > 0 && (
          <button className="sec review-btn" type="button" title="Erros e palavras das aulas passadas que estão na hora de rever" onClick={() => setReviewOpen("due")}>
            🔁 Revisar ({s.dueReviews})
          </button>
        )}
        {s.memoryOn && <button className="sec" type="button" onClick={() => setProgressOpen(true)}>Progresso</button>}
        <button className="sec" type="button" onClick={() => setStudiesOpen((o) => !o)}>Meus estudos</button>
        <span className="pill" title="Conexão com o professor">
          <span className={"dot" + (s.connected ? " on" : "")} />
          {s.connected ? "conectado" : s.started ? "reconectando…" : "desconectado"}
        </span>
      </header>

      <main ref={log} onScroll={onScroll} aria-live="polite">
        {s.items.map((item) => <Message key={item.key} item={item} session={s} />)}
      </main>

      <footer>
        <div className="dock">
          <div id="status" role="status">{s.status}</div>
          <div className="dock-row">
            <form id="form" autoComplete="off" onSubmit={submit}>
              <input ref={input} placeholder="Escreva em inglês…" aria-label="Sua mensagem" value={s.draft} onChange={(e) => s.setDraft(e.target.value)} />
              <button className="send" type="submit">Enviar</button>
            </form>
            <button
              id="mic" ref={mic} type="button" disabled={s.micDisabled} className={s.recording ? "rec" : ""}
              title="Segure para falar (ou segure a barra de espaço)"
              onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); s.startRecording(); }}
              onPointerUp={() => s.stopRecording()}
              onPointerCancel={() => s.stopRecording()}
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <rect x="9" y="2.5" width="6" height="12" rx="3" /><path d="M5 11a7 7 0 0 0 14 0M12 18v3.5" />
              </svg>
              <span className="sr">Segure e fale</span>
            </button>
          </div>
          <div className="dock-actions">
            <button
              id="handsfree" className={"sec" + (s.handsFree ? " active" : "")} type="button" disabled={!s.connected}
              title="O microfone fica aberto: fale quando quiser e faça uma pausa para enviar"
              onClick={() => s.toggleHandsFree()}
            >
              {s.handsFree ? "🎙 Mãos livres: ligado" : "🎙 Mãos livres"}
            </button>
            <button className={"sec" + (s.inDrill ? " active" : "")} type="button" onClick={() => s.toggleDrill()}>
              {s.inDrill ? "Sair do treino" : "Treino de pronúncia"}
            </button>
            <button className="sec" type="button" onClick={() => s.repeatSlowly()}>Repetir devagar</button>
            <button className="sec" type="button" onClick={() => s.stop()}>Parar</button>
            {s.memoryOn && (
              <button
                className="sec" type="button" disabled={s.ending || !s.connected}
                title="Fecha a aula, mostra o resumo e guarda o que você aprendeu para a próxima"
                onClick={() => s.endLesson()}
              >
                {s.ending ? "Fechando…" : "Encerrar aula"}
              </button>
            )}
            <span className="spacer" />
            <span className="shortcut">segure <kbd>espaço</kbd> para falar</span>
            <details id="settings" ref={settings}>
              <summary className="chip">Ajustes</summary>
              <div className="settings-panel">
                <div className="setting">
                  <h4><label htmlFor="speed" style={{ display: "inline", padding: 0 }}>Velocidade da voz</label></h4>
                  <div className="speed-row">
                    <input
                      id="speed" type="range" min="0.6" max="1.2" step="0.05" value={s.speed}
                      onChange={(e) => s.previewSpeed(parseFloat(e.target.value))}
                      onPointerUp={(e) => s.commitSpeed(parseFloat(e.currentTarget.value))}
                      onKeyUp={(e) => s.commitSpeed(parseFloat(e.currentTarget.value))}
                    />
                    <span id="speedVal">{speedLabel(s.speed)}</span>
                  </div>
                </div>
                <div className="setting">
                  <h4><label htmlFor="level" style={{ display: "inline", padding: 0 }}>Nível do inglês do professor</label></h4>
                  <select id="level" value={s.level} onChange={(e) => s.setLevel(e.target.value)}>
                    <option value="">Do meu perfil (Meus estudos)</option>
                    <option value="beginner">Iniciante: frases curtas, palavras comuns</option>
                    <option value="intermediate">Intermediário: conversa natural</option>
                    <option value="advanced">Avançado: expressões e sem português</option>
                  </select>
                </div>
                {s.models && (
                  <div className="setting">
                    <h4><label htmlFor="model" style={{ display: "inline", padding: 0 }}>Modelo da conversa · {s.models.provider}</label></h4>
                    <select id="model" value={s.models.current} onChange={(e) => void s.setModel(e.target.value)}>
                      {s.models.models.map((m) => <option key={m}>{m}</option>)}
                    </select>
                    {s.models.remote && <p className="notice">O texto das suas falas é enviado para {s.models.provider}. O áudio fica no seu computador.</p>}
                  </div>
                )}
                <div className="setting">
                  <h4>Microfone</h4>
                  <label><input type="checkbox" checked={s.headphones} onChange={(e) => s.setHeadphones(e.target.checked)} /> Estou de fones (posso interromper o professor)</label>
                </div>
                <div className="setting" title="Cada coisa ligada é mais um pedido ao Ollama por fala">
                  <h4>⚡ O que roda em cada fala</h4>
                  <label title="Cartão de correção (uma análise a mais por fala)">
                    <input type="checkbox" checked={s.corrections} onChange={(e) => s.setToggles({ corrections: e.target.checked })} /> Correções
                  </label>
                  <label title="Checagem de assunto por IA (a trava por regras continua sempre)">
                    <input type="checkbox" checked={s.aiFilter} onChange={(e) => s.setToggles({ aiFilter: e.target.checked })} /> Filtro de assunto (IA)
                  </label>
                  <label title="Prepara a tradução e as sugestões enquanto o professor fala">
                    <input type="checkbox" checked={s.prefetch} disabled={!s.prefetchAvailable} onChange={(e) => s.setToggles({ prefetch: e.target.checked })} /> Adiantar tradução e sugestões
                  </label>
                  <p>Desligar deixa a resposta mais rápida: ela roda sozinha no Ollama.</p>
                  <button className="chip" id="fast" type="button" onClick={() => s.setToggles({ corrections: false, aiFilter: false, prefetch: false })}>
                    Modo rápido: desligar as três
                  </button>
                </div>
                <div className="setting">
                  <h4>Voz do professor</h4>
                  <span id="voice">{s.voiceName}</span>
                </div>
              </div>
            </details>
          </div>
        </div>
      </footer>

      {studiesOpen && <StudiesPanel onClose={() => setStudiesOpen(false)} onReview={() => { setStudiesOpen(false); setReviewOpen("early"); }} />}
      {reviewOpen && <ReviewPanel session={s} early={reviewOpen === "early"} onClose={() => { setReviewOpen(false); void s.refreshDue(); }} />}
      {progressOpen && <ProgressPanel onClose={() => setProgressOpen(false)} />}
      <SelectionTranslate />

      {!s.started && (
        <div id="start">
          <div className="wave" aria-hidden="true">
            {[22, 44, 56, 36, 18].map((h, i) => <i key={i} style={{ height: h }} />)}
          </div>
          <h2>Pronto para conversar?</h2>
          <p>{startError || "O navegador vai pedir acesso ao microfone. Use fones de ouvido para o professor não ouvir a própria voz."}</p>
          <button type="button" onClick={() => void start()}>Começar</button>
        </div>
      )}
    </div>
  );
}
