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
  if (u.pathname === "/api/studies") return json({ enabled: true, profile: { level: "B1", goal: "viajar" }, materials: [{ id: "a", name: "Aula 1.pdf", summary: "Past simple.", words: ["went", "saw"], chunks: 12, createdAt: "2026-12-07T10:00:00Z" }] });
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
  if (u.pathname === "/api/how-to-say") return setTimeout(() => json({ english: "I was at the beach and I swam in the sea." }), 900);
  if (u.pathname === "/api/translate-speech") return json({ translation: "Legal! A praia parece divertida. O que você fez lá?" });
  if (u.pathname === "/api/translate") return json({ text: "beach", translation: "praia", explanation: "lugar com areia" });
  if (u.pathname === "/api/profile") return json({});
  let f = u.pathname === "/" || u.pathname === "/dialogue" ? "/index.html" : u.pathname;
  const p = path.join(ROOT, f);
  if (!fs.existsSync(p)) { res.writeHead(404); return res.end("nope"); }
  res.writeHead(200, { "Content-Type": types[path.extname(p)] || "application/octet-stream" });
  res.end(fs.readFileSync(p));
});
const lesson = new WebSocketServer({ noServer: true }), dlg = new WebSocketServer({ noServer: true });
srv.on("upgrade", (req, sock, head) => {
  const w = req.url.startsWith("/dialogue/ws") ? dlg : lesson;
  w.handleUpgrade(req, sock, head, (c) => w.emit("connection", c, req));
});
lesson.on("connection", (c) => {
  // Scripted lesson for the demo GIF: one typed sentence with a mistake.
  let turn = 0;
  const s = (o) => c.send(JSON.stringify(o));
  const pause = (ms) => new Promise((r) => setTimeout(r, ms));
  const write = async (t, text) => { for (const w of text.split(/(?<= )/)) { s({ type: "delta", turn: t, text: w }); await pause(70); } };
  s({ type: "ready", memory: true, voice: "neural Kokoro (af_heart)", prefetch: false, options: { corrections: true, aiFilter: true, prefetch: false },
      modes: [{ id: "conversa", name: "Conversa livre" }, { id: "restaurante", name: "No restaurante" }], mode: "conversa" });
  (async () => {
    await pause(400); turn++;
    s({ type: "turn_start", turn });
    await write(turn, "Hi! I'm your English teacher. How was your weekend?");
    s({ type: "audio", turn }); c.send(wav());
    s({ type: "done", turn });
  })();
  const reply = async (text) => {
    turn++; const t = turn;
    s({ type: "turn_start", turn: t });
    s({ type: "transcript", turn: t, text });
    s({ type: "status", turn: t, stage: "thinking" });
    await pause(900);
    s({ type: "corrections", turn: t, correction: { corrected: "Yesterday I went to the beach with my friends.",
      mistakes: [{ wrong: "go", right: "went", explanation: "ontem pede o passado: go vira went" }] } });
    await pause(500);
    await write(t, "Nice! The beach sounds fun. What did you do there?");
    s({ type: "audio", turn: t }); c.send(wav());
    s({ type: "done", turn: t });
  };
  c.on("message", (data, bin) => {
    if (bin) return;
    const m = JSON.parse(data.toString());
    if (m.type === "text") void reply(m.text);
    if (m.type === "suggest") void (async () => {
      const ideas = [
        { english: "We played volleyball.", portuguese: "Nós jogamos vôlei." },
        { english: "We played volleyball and had lunch by the sea.", portuguese: "Jogamos vôlei e almoçamos à beira-mar." },
        { english: "We spent the whole day playing volleyball and soaking up the sun.", portuguese: "Passamos o dia todo jogando vôlei e curtindo o sol." },
      ];
      for (let i = 0; i < ideas.length; i++) { await pause(i ? 500 : 900); s({ type: "suggestion", id: m.id, index: i, suggestions: [ideas[i]] }); }
      s({ type: "suggestions", id: m.id });
    })();
  });
});
dlg.on("connection", (c) => {
  const s = (o) => c.send(JSON.stringify(o));
  s({ type: "ready", voices: true, audio: true });
  c.on("message", (data) => {
    const m = JSON.parse(data.toString()); log.push("dlg:" + m.type);
    if (m.type !== "start") return;
    s({ type: "cast", gen: m.gen, topic: m.topic, cast: [{ name: "Sarah", role: "interviewer" }, { name: "Lucas", role: "candidate" }] });
    [["Sarah", "Welcome, Lucas."], ["Lucas", "Thank you for having me."]].forEach(([who, text], i) => {
      s({ type: "line", gen: m.gen, index: i, line: { index: i, who, text } });
      s({ type: "audio", gen: m.gen, index: i }); c.send(wav());
    });
    s({ type: "done", gen: m.gen });
  });
});
export const ready = new Promise((ok) => srv.listen(8099, ok));
export const stop = () => srv.close();
