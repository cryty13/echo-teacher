import { useState, type FormEvent, type ReactNode } from "react";
import type { Correction, DrillResult, LessonReport } from "../protocol";
import type { Item, LessonSession, MeItem, SuggestionCard, TeacherItem } from "./session";

const SENTENCES = /[^.!?]+[.!?]+["')\]]*|[^.!?]+$/g;
const SUGGESTION_NAMES = ["Simples", "Natural", "Mais rica"];
const MAX_SUGGESTIONS = SUGGESTION_NAMES.length;

function ListenButtons({ session, text, turn, children }: { session: LessonSession; text: string; turn: number | null; children?: ReactNode }) {
  return (
    <div className="actions">
      <button type="button" onClick={() => session.listenAgain(text, turn)}>▶ Ouvir de novo</button>
      <button type="button" onClick={() => session.sayAgain(text, 0.7)}>🐢 Devagar</button>
      {children}
    </div>
  );
}

function Mine({ item, session }: { item: MeItem; session: LessonSession }) {
  const marked = new Set(item.suspects.map((w) => w.toLowerCase()));
  return (
    <>
      {(item.text || item.partial) && (
        <div className={"msg me" + (item.partial ? " partial" : "")}>
          {item.text.split(/(\s+)/).map((w, i) => {
            const clean = w.toLowerCase().replace(/[^\p{L}\p{N}']/gu, "");
            return marked.has(clean) ? <span key={i} className="suspect" title="pronúncia a conferir">{w}</span> : w;
          })}
          {item.language && item.language !== "en" && <span className="lang">idioma detectado: {item.language}</span>}
          {item.noMistakes && <span className="no-mistake">✓ sem erros</span>}
          {item.voice && (
            <button type="button" className="my-voice" title="Ouvir a sua gravação desta fala" onClick={() => session.playMine(item)}>▶ Minha voz</button>
          )}
        </div>
      )}
      {item.correction && <CorrectionBox c={item.correction} session={session} />}
    </>
  );
}

function CorrectionBox({ c, session }: { c: Correction; session: LessonSession }) {
  return (
    <div className="correction">
      {(c.mistakes ?? []).map((e, i) => (
        <div className="item" key={i}>
          <del>{e.wrong}</del> → <ins>{e.right}</ins>
          {e.explanation && <span className="expl"> · {e.explanation}</span>}
        </div>
      ))}
      <div className="expl" style={{ marginTop: 6 }}>Frase corrigida: <b>{c.corrected}</b></div>
      <ListenButtons session={session} text={c.corrected} turn={null} />
    </div>
  );
}

function Teacher({ item, session }: { item: TeacherItem; session: LessonSession }) {
  if (!item.done) return <div className="msg prof">{item.text}</div>;
  const text = item.text;
  const whole = text.trim();
  const tr = item.translation;
  return (
    <>
      <div className="msg prof">
        <div>
          {(text.match(SENTENCES) ?? [text]).map((s, i) =>
            s.trim() ? (
              <span
                key={i}
                className="phrase"
                title="Clique para ouvir esta frase de novo"
                onClick={() => { if (!String(window.getSelection()).trim()) session.sayAgain(s.trim(), 1); }}
              >
                {s}
              </span>
            ) : s,
          )}
        </div>
        <ListenButtons session={session} text={whole} turn={item.turn || null}>
          <button type="button" disabled={item.translating} onClick={() => void session.toggleTranslation(item)}>
            {item.translating ? "🇧🇷 Traduzindo…" : tr && !tr.hidden ? "🇧🇷 Esconder" : "🇧🇷 Tradução"}
          </button>
          <button type="button" onClick={() => session.requestSuggestions(item)}>💡 Como responder?</button>
        </ListenButtons>
        {tr && !tr.hidden && <div className="translation">{tr.text}</div>}
        {item.sources && <div className="sources">📚 com base em: {item.sources.join(", ")}</div>}
        {item.timing && (
          <div className="timings" title="ouvir = Whisper · pensar = Llama até o 1º pedaço · frase = até a 1ª frase completa · voz = Kokoro">
            {item.timing}
          </div>
        )}
        {item.prefetch && <div className="timings">{item.prefetch}</div>}
      </div>
      {item.card && !item.card.hidden && <Suggestions card={item.card} item={item} session={session} />}
    </>
  );
}

function Suggestions({ card, item, session }: { card: SuggestionCard; item: TeacherItem; session: LessonSession }) {
  return (
    <div className="suggestions">
      <div className="label">💡 Como responder</div>
      {card.items.slice(0, card.shown).map((sg, i) => (
        <div className="option" key={i}>
          <div className="en">{sg.english}</div>
          <div className="pt">{SUGGESTION_NAMES[i] ? SUGGESTION_NAMES[i] + " · " : ""}{sg.portuguese ?? ""}</div>
          <div className="actions">
            <button type="button" onClick={() => session.sayAgain(sg.english, 1)}>▶ Ouvir</button>
            <button type="button" onClick={() => session.sayAgain(sg.english, 0.7)}>🐢 Devagar</button>
            <button type="button" onClick={() => session.useSuggestion(sg.english)}>✍️ Usar</button>
          </div>
        </div>
      ))}
      {card.waiting && card.items.length < card.shown && <div className="hint">{card.waiting}</div>}
      {card.shown < MAX_SUGGESTIONS && (card.items.length > card.shown || (card.waiting !== null && card.items.length >= card.shown)) && (
        <div className="actions">
          <button type="button" className="more" onClick={() => session.moreSuggestions(card)}>➕ Mais uma sugestão</button>
        </div>
      )}
      {(card.own ?? []).map((own, i) => (
        <div className="option own" key={"own" + i}>
          <div className="en">{own.english}</div>
          <div className="pt">Sua frase · {own.portuguese}</div>
          <div className="actions">
            <button type="button" onClick={() => session.sayAgain(own.english, 1)}>▶ Ouvir</button>
            <button type="button" onClick={() => session.sayAgain(own.english, 0.7)}>🐢 Devagar</button>
            <button type="button" onClick={() => session.useSuggestion(own.english)}>✍️ Usar</button>
          </div>
        </div>
      ))}
      <HowToSay card={card} item={item} session={session} />
    </div>
  );
}

/** The student writes what they want to say in Portuguese and gets it in English. */
function HowToSay({ card, item, session }: { card: SuggestionCard; item: TeacherItem; session: LessonSession }) {
  const [text, setText] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (await session.howToSay(card, item, text)) setText("");
  };
  return (
    <form className="how-to-say" onSubmit={(e) => void submit(e)}>
      <label htmlFor={"say" + item.key}>Quer dizer outra coisa? Escreva em português:</label>
      <div className="how-to-say-row">
        <input
          id={"say" + item.key} value={text} onChange={(e) => setText(e.target.value)} maxLength={400}
          placeholder="ex.: eu estava na praia e nadei" autoComplete="off" disabled={card.asking}
        />
        <button type="submit" disabled={card.asking || !text.trim()}>{card.asking ? "pensando…" : "Como digo em inglês?"}</button>
      </div>
      {card.askError && <div className="hint">{card.askError}</div>}
    </form>
  );
}

function DrillResultCard({ r }: { r: DrillResult }) {
  const pct = Math.round((r.score ?? 0) * 100);
  const suspects = r.suspects ?? [];
  return (
    <div className="card">
      <div className="label">Resultado</div>
      <div className={"score " + (r.passed ? "ok" : "bad")}>{pct}%</div>
      <div className="hint">ouvi: “{r.heard ?? ""}”</div>
      {!!r.errors?.length && (
        <ul>
          {r.errors.map((e, i) => (
            <li className="bad" key={i}>✗ {e.expected} {e.heard ? `→ ouvi “${e.heard}”` : "(não ouvi)"}</li>
          ))}
        </ul>
      )}
      {!!suspects.length && <div className="tip">Certo, mas capriche em: {suspects.join(", ")}</div>}
      {r.tip && <div className="tip">{r.tip}</div>}
      {r.passed && !suspects.length && <div className="tip">Perfeito!</div>}
    </div>
  );
}

function ReportCard({ r, session }: { r: LessonReport; session: LessonSession }) {
  const numbers = [
    r.minutes > 0 ? `${r.minutes} min` : "menos de 1 min",
    `${r.turns} ${r.turns === 1 ? "fala sua" : "falas suas"}`,
    `${r.mistakes.length} ${r.mistakes.length === 1 ? "correção" : "correções"}`,
    r.words.length ? `${r.words.length} ${r.words.length === 1 ? "palavra nova" : "palavras novas"}` : "",
  ].filter(Boolean);
  return (
    <div className="card report">
      <div className="label">Resumo da aula</div>
      <div className="numbers">{numbers.join(" · ")}</div>
      {r.summary && <p className="summary">{r.summary}</p>}
      {!!r.mistakes.length && (
        <>
          <h4>O que corrigimos</h4>
          <ul>
            {r.mistakes.map((e, i) => (
              <li key={i}><del>{e.wrong}</del> → <ins>{e.right}</ins>{e.explanation && <span className="expl"> · {e.explanation}</span>}</li>
            ))}
          </ul>
        </>
      )}
      {!!r.words.length && (
        <>
          <h4>Palavras que você procurou</h4>
          <ul>{r.words.map((w, i) => <li key={i}><b>{w.text}</b> · {w.translation}</li>)}</ul>
        </>
      )}
      {!!r.review.length && (
        <>
          <h4>Para repetir em voz alta</h4>
          {r.review.map((sentence, i) => (
            <div className="to-review" key={i}>
              <span>{sentence}</span>
              <span className="actions">
                <button type="button" onClick={() => session.sayAgain(sentence, 1)}>▶ Ouvir</button>
                <button type="button" onClick={() => session.sayAgain(sentence, 0.7)}>🐢 Devagar</button>
              </span>
            </div>
          ))}
        </>
      )}
      <div className="hint">
        {r.saved
          ? "Guardei esta aula: na próxima eu lembro do que conversamos e do que você errou."
          : "Você ainda não falou nesta aula, então não há o que guardar."}
      </div>
    </div>
  );
}

export function Message({ item, session }: { item: Item; session: LessonSession }) {
  switch (item.kind) {
    case "me":
      return <Mine item={item} session={session} />;
    case "teacher":
      return <Teacher item={item} session={session} />;
    case "drillSentence":
      return (
        <div className="card">
          <div className="label">Repita · tentativa {item.attempt} de {item.max}</div>
          <div className="sentence">{item.text}</div>
          <ListenButtons session={session} text={item.text} turn={null} />
        </div>
      );
    case "drillResult":
      return <DrillResultCard r={item.result} />;
    case "report":
      return <ReportCard r={item.report} session={session} />;
    case "error":
      return <div className="error">{item.text}</div>;
    case "divider":
      return <div className="divider">{item.text}</div>;
    case "timing":
      return <div className="timings">{item.text}</div>;
  }
}
