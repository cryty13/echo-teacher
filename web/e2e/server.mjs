// Fake server for the smoke test: serves the built page and answers the two
// WebSockets and the JSON API with a fixed script.
import http from "node:http";
import fs from "node:fs";
import path from "node:path";
import { WebSocketServer } from "ws";
const ROOT = path.resolve(import.meta.dirname, "../../internal/server/web");
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css" };
function wav() { // 0.2 s de silêncio, 16 kHz mono
  const n = 3200, b = Buffer.alloc(44 + n * 2);
  b.write("RIFF", 0); b.writeUInt32LE(36 + n * 2, 4); b.write("WAVEfmt ", 8); b.writeUInt32LE(16, 16);
  b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22); b.writeUInt32LE(16000, 24); b.writeUInt32LE(32000, 28);
  b.writeUInt16LE(2, 32); b.writeUInt16LE(16, 34); b.write("data", 36); b.writeUInt32LE(n * 2, 40);
  return b;
}
export const log = [];
const srv = http.createServer((req, res) => {
  const u = new URL(req.url, "http://x");
  const json = (o, c = 200) => { res.writeHead(c, { "Content-Type": "application/json" }); res.end(JSON.stringify(o)); };
  if (u.pathname === "/api/estudos") return json({ ativo: true, perfil: { nivel: "B1", objetivo: "viajar" }, materiais: [{ id: "a", nome: "Aula 1.pdf", resumo: "Past simple.", palavras: ["went", "saw"], trechos: 12, criado: "2026-12-07T10:00:00Z" }] });
  if (u.pathname === "/api/models") return json({ current: "llama3.1:8b", provider: "Ollama", remote: false, models: ["llama3.1:8b", "qwen2.5:7b"] });
  if (u.pathname === "/api/model") { log.push("model"); return json({ current: "qwen2.5:7b", provider: "Ollama", remote: false, models: ["llama3.1:8b", "qwen2.5:7b"] }); }
  if (u.pathname === "/api/memory/progress") return json({ lessons: 9, minutes: 132, turns: 80, mistakes: 21, streak: 3,
    weeks: [0, 0, 10, 25, 0, 40, 22, 35].map((m, i) => ({ start: new Date(Date.UTC(2026, 9, 19 + 7 * i)).toISOString(), lessons: m ? 2 : 0, minutes: m, turns: m, mistakes: Math.round(m / 6) })),
    kinds: { gramatica: 12, vocabulario: 5 }, reviews: { total: 14, due: 2, learned: 4 } });
  if (u.pathname === "/api/memory/reviews") return json({ total: 5, due: [
    { id: 1, kind: "mistake", front: "I go yesterday", back: "I went yesterday", detail: "passado", sentence: "I went to the beach yesterday.", dueAt: "2026-12-08T09:00:00Z", stage: 0, reviews: 0, lapses: 0 },
    { id: 2, kind: "word", front: "praia", back: "beach", dueAt: "2026-12-08T09:00:00Z", stage: 0, reviews: 0, lapses: 0 }] });
  if (u.pathname.startsWith("/api/memory/reviews/")) { log.push("grade:" + u.pathname.split("/").pop()); return json({ id: 1, kind: "mistake", front: "", back: "", stage: 1, reviews: 1, lapses: 0, dueAt: new Date(Date.now() + 3 * 864e5).toISOString() }); }
  if (u.pathname === "/api/memory") return json({ enabled: true, facts: [{ id: 1, text: "The student works as a nurse.", at: "2026-12-07T10:00:00Z" }],
    lessons: [{ id: 1, startedAt: "2026-12-07T10:00:00Z", endedAt: "2026-12-07T10:12:00Z", mode: "conversa", turns: 8, summary: "Você contou da praia." }],
    mistakes: [{ wrong: "go", right: "went", at: "2026-12-07T10:00:00Z", count: 3 }] });
  if (u.pathname === "/api/traduzir-fala") return json({ traducao: "Tradução de teste." });
  if (u.pathname === "/api/traduzir") return json({ texto: "beach", traducao: "praia", explicacao: "lugar com areia" });
  if (u.pathname === "/api/perfil") return json({});
  let f = u.pathname === "/" || u.pathname === "/dialogo" ? "/index.html" : u.pathname;
  const p = path.join(ROOT, f);
  if (!fs.existsSync(p)) { res.writeHead(404); return res.end("nope"); }
  res.writeHead(200, { "Content-Type": types[path.extname(p)] || "application/octet-stream" });
  res.end(fs.readFileSync(p));
});
const lesson = new WebSocketServer({ noServer: true }), dlg = new WebSocketServer({ noServer: true });
srv.on("upgrade", (req, sock, head) => {
  const w = req.url.startsWith("/dialogo/ws") ? dlg : lesson;
  w.handleUpgrade(req, sock, head, (c) => w.emit("connection", c, req));
});
lesson.on("connection", (c) => {
  let turn = 0, pcm = 0;
  const s = (o) => c.send(JSON.stringify(o));
  s({ type: "ready", memory: true, voice: "neural Kokoro (af_heart)", prepare: true, options: { correcoes: true, filtroIA: true, adiantar: true },
      modes: [{ id: "conversa", nome: "Conversa livre" }, { id: "restaurante", nome: "No restaurante" }], mode: "conversa" });
  const reply = (spoken) => {
    turn++; const t = turn;
    s({ type: "turn_start", turn: t });
    if (spoken) s({ type: "transcript", turn: t, text: "Yesterday I go to the beach", language: "en", suspects: ["beach"] });
    s({ type: "status", turn: t, stage: "thinking" });
    s({ type: "sources", turn: t, sources: ["Aula 1.pdf"] });
    for (const d of ["Nice! ", "Did you swim? ", "Tell me more."]) s({ type: "delta", turn: t, text: d });
    s({ type: "corrections", turn: t, correction: { corrigida: "Yesterday I went to the beach", erros: [{ errado: "go", certo: "went", explicacao: "passado" }] } });
    s({ type: "audio", turn: t }); c.send(wav());
    s({ type: "timing", turn: t, timing: { ouvir: 400, pensar: 900, frase: 300, voz: 500, ateAVoz: 2100 } });
    s({ type: "done", turn: t });
    s({ type: "preparing", turn: t });
    s({ type: "translation", turn: t, text: "Legal! Você nadou? Conte mais.", ms: 1200 });
    s({ type: "suggestion", turn: t, index: 0, suggestions: [{ ingles: "Yes, I did.", portugues: "Sim." }], ms: 2000 });
    s({ type: "suggestion", turn: t, index: 1, suggestions: [{ ingles: "Yes, I swam a lot.", portugues: "Sim, nadei muito." }] });
    s({ type: "suggestions", turn: t, ms: 3000 });
  };
  c.on("message", (data, bin) => {
    if (bin) { pcm += data.length; return; }
    const m = JSON.parse(data.toString()); log.push(m.type);
    if (m.type === "settings" && m.level !== undefined) log.push("level:" + m.level);
    if (m.type === "text") reply(false);
    if (m.type === "audio_end") { log.push("pcm:" + (pcm > 0)); reply(true); }
    if (m.type === "end_lesson") s({ type: "lesson_report", report: { minutes: 12, turns: 2, saved: true, summary: "Você contou da praia e foi bem.",
      mistakes: [{ wrong: "go", right: "went", explanation: "passado", sentence: "Yesterday I went to the beach", at: "2026-12-08T10:00:00Z" }],
      words: [{ text: "beach", translation: "praia", at: "2026-12-08T10:00:00Z" }], review: ["Yesterday I went to the beach"] } });
    if (m.type === "listen_start") s({ type: "listening", on: true });
    if (m.type === "listen_stop") s({ type: "listening", on: false });
    if (m.type === "drill") { s({ type: "drill_sentence", text: "I would like a coffee.", attempt: 1, max: 3 }); s({ type: "done", inDrill: true }); }
    if (m.type === "settings" && m.corrections !== undefined) s({ type: "settings", options: { correcoes: m.corrections, filtroIA: m.filterAI, adiantar: m.prepare } });
  });
});
dlg.on("connection", (c) => {
  const s = (o) => c.send(JSON.stringify(o));
  s({ type: "ready", vozes: true, audio: true });
  c.on("message", (data) => {
    const m = JSON.parse(data.toString()); log.push("dlg:" + m.type);
    if (m.type !== "start") return;
    s({ type: "cast", gen: m.gen, tema: m.tema, elenco: [{ nome: "Sarah", papel: "interviewer" }, { nome: "Lucas", papel: "candidate" }] });
    [["Sarah", "Welcome, Lucas."], ["Lucas", "Thank you for having me."]].forEach(([quem, texto], i) => {
      s({ type: "line", gen: m.gen, index: i, fala: { indice: i, quem, texto } });
      s({ type: "audio", gen: m.gen, index: i }); c.send(wav());
    });
    s({ type: "done", gen: m.gen });
  });
});
export const ready = new Promise((ok) => srv.listen(8099, ok));
export const stop = () => srv.close();
