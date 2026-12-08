import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { api, errorMessage } from "../lib/api";
import type { Material, Profile, Studies } from "../protocol";
import { MemorySection } from "./MemorySection";

interface Upload { id: number; name: string; step: string; seconds: number; state: "running" | "done" | "failed" }

/** Reads the upload answer: one JSON line per step, then the stored material. */
async function upload(file: File, onStep: (text: string) => void): Promise<Material> {
  const fd = new FormData();
  fd.append("arquivo", file);
  const r = await fetch("/api/materiais", { method: "POST", body: fd, headers: { Accept: "application/x-ndjson" } });
  if (!r.ok || !r.body) {
    const d = (await r.json().catch(() => ({}))) as { erro?: string };
    throw new Error(d.erro || r.statusText);
  }
  const reader = r.body.getReader();
  const dec = new TextDecoder();
  let rest = "";
  let done: Material | null = null;
  for (;;) {
    const { value, done: end } = await reader.read();
    if (end) break;
    rest += dec.decode(value, { stream: true });
    let n: number;
    while ((n = rest.indexOf("\n")) >= 0) {
      const msg = JSON.parse(rest.slice(0, n)) as { etapa?: string; erro?: string; pronto?: Material };
      rest = rest.slice(n + 1);
      if (msg.etapa) onStep(msg.etapa);
      if (msg.erro) throw new Error(msg.erro);
      if (msg.pronto) done = msg.pronto;
    }
  }
  if (!done) throw new Error("a conexão caiu antes de terminar");
  return done;
}

export function StudiesPanel({ onClose, onReview }: { onClose: () => void; onReview: () => void }) {
  const [studies, setStudies] = useState<Studies | null>(null);
  const [loadError, setLoadError] = useState("");
  const [profile, setProfile] = useState<Profile>({});
  const [saved, setSaved] = useState("");
  const [uploads, setUploads] = useState<Upload[]>([]);
  const [over, setOver] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const sending = useRef(new Set<string>());
  const nextId = useRef(1);

  const load = useCallback(async () => {
    try {
      const d = await api<Studies>("GET", "/api/estudos");
      setStudies(d);
      setLoadError("");
      if (d.ativo) setProfile(d.perfil ?? {});
    } catch (e) {
      setLoadError(errorMessage(e));
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  const saveProfile = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await api("PUT", "/api/perfil", {
        tempoEstudo: profile.tempoEstudo ?? "", nivel: profile.nivel ?? "",
        objetivo: profile.objetivo ?? "", observacoes: profile.observacoes ?? "",
      });
      setSaved("✓ salvo");
      setTimeout(() => setSaved(""), 2500);
    } catch (err) {
      setSaved("✗ " + errorMessage(err));
    }
  };

  const sendFiles = async (files: File[]) => {
    for (const f of files) {
      if (sending.current.has(f.name)) continue; // already being read
      sending.current.add(f.name);
      const id = nextId.current++;
      const patch = (p: Partial<Upload>) => setUploads((list) => list.map((u) => (u.id === id ? { ...u, ...p } : u)));
      setUploads((list) => [...list, { id, name: f.name, step: "enviando…", seconds: 0, state: "running" }]);
      const start = Date.now();
      const elapsed = () => Math.round((Date.now() - start) / 1000);
      const clock = setInterval(() => patch({ seconds: elapsed() }), 1000);
      try {
        const m = await upload(f, (step) => patch({ step }));
        const words = m.palavras?.length ? " · " + m.palavras.slice(0, 6).join(", ") : "";
        patch({ state: "done", step: `pronto: ${m.trechos} trechos${words}` });
      } catch (e) {
        patch({ state: "failed", step: errorMessage(e) });
      } finally {
        clearInterval(clock);
        patch({ seconds: elapsed() });
        sending.current.delete(f.name);
      }
      void load();
    }
  };

  const remove = async (m: Material) => {
    if (!confirm(`Remover “${m.nome}”? O arquivo também sai da pasta materiais/.`)) return;
    try {
      await api("DELETE", "/api/materiais/" + encodeURIComponent(m.id));
      void load();
    } catch (e) {
      alert(errorMessage(e));
    }
  };

  const set = (k: keyof Profile) => (e: { target: { value: string } }) => setProfile((p) => ({ ...p, [k]: e.target.value }));
  const off = loadError || (studies && !studies.ativo ? "Seus estudos estão desligados: " + (studies.motivo ?? "") : "");
  const materials = studies?.materiais ?? [];

  return (
    <aside id="painel">
      <div className="painel-topo">
        <h2>Meus estudos</h2>
        <button className="sec" type="button" onClick={onClose}>Fechar</button>
      </div>
      <div className="hint">O professor usa isto para saber o que você já sabe e adaptar a aula.</div>
      {off && <div className="error">{off}</div>}
      {studies?.ativo && (
        <div>
          <h3>Sobre você</h3>
          <form autoComplete="off" onSubmit={(e) => void saveProfile(e)}>
            <label htmlFor="tempo">Há quanto tempo estuda inglês?</label>
            <input id="tempo" placeholder="ex.: 2 anos, desde 2023, 6 meses" value={profile.tempoEstudo ?? ""} onChange={set("tempoEstudo")} />
            <label htmlFor="nivel">Seu nível</label>
            <select id="nivel" value={profile.nivel ?? ""} onChange={set("nivel")}>
              <option value="">Não sei</option>
              {["A1", "A2", "B1", "B2", "C1", "C2"].map((n) => <option key={n}>{n}</option>)}
            </select>
            <label htmlFor="objetivo">Objetivo</label>
            <input id="objetivo" placeholder="ex.: viajar, entrevistas de emprego, conversar no trabalho" value={profile.objetivo ?? ""} onChange={set("objetivo")} />
            <label htmlFor="obs">Observações</label>
            <textarea id="obs" placeholder="ex.: tenho dificuldade com o som do th e com phrasal verbs" value={profile.observacoes ?? ""} onChange={set("observacoes")} />
            <div className="acoes"><button type="submit">Salvar</button><span className="ok">{saved}</span></div>
          </form>

          <h3>Materiais que já estudei</h3>
          <div
            id="soltar"
            className={over ? "sobre" : ""}
            onClick={() => fileInput.current?.click()}
            onDragOver={(e) => { e.preventDefault(); setOver(true); }}
            onDragLeave={() => setOver(false)}
            onDrop={(e) => { e.preventDefault(); setOver(false); void sendFiles([...e.dataTransfer.files]); }}
          >
            Arraste arquivos aqui ou clique para escolher<br />
            <span className="hint">.txt, .md ou .pdf · a IA lê e resume cada um</span>
          </div>
          <input
            ref={fileInput} type="file" multiple accept=".txt,.md,.pdf" hidden
            onChange={(e) => { void sendFiles([...(e.target.files ?? [])]); e.target.value = ""; }}
          />
          <div>
            {uploads.map((u) => (
              <div key={u.id} className={"envio" + (u.state === "done" ? " feito" : u.state === "failed" ? " falhou" : "")}>
                <b>{u.name}</b><span className="etapa">{u.step}</span><span className="seg">{u.seconds} s</span>
              </div>
            ))}
          </div>
          <div>
            {!materials.length && <div className="hint">Nenhum material ainda.</div>}
            {materials.map((m) => (
              <div className="material" key={m.id}>
                <button className="rm" type="button" onClick={() => void remove(m)}>remover</button>
                <b>{m.nome}</b>
                <div className="meta">{m.trechos} trechos · {new Date(m.criado).toLocaleDateString("pt-BR")}</div>
                <div>{m.resumo ?? ""}</div>
                {!!m.palavras?.length && <div className="meta">Palavras: {m.palavras.slice(0, 12).join(", ")}</div>}
              </div>
            ))}
          </div>
        </div>
      )}
      <MemorySection onReview={onReview} />
    </aside>
  );
}
