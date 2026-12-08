// Package conhecimento é o RAG do professor: guarda o perfil do aluno e os
// materiais que ele já estudou, quebrados em trechos com embeddings, e devolve
// os trechos mais parecidos com o que está sendo conversado.
//
// Onde tudo fica guardado é um Armazem: um arquivo JSON (padrão) ou o
// Postgres com pgvector (Docker e servidor). Os números da busca (limiar e
// margem) são calibrados com exemplos pelo comando "professor calibrar".
package conhecimento

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
)

// Embedder gera vetores de significado.
type Embedder interface {
	Embed(ctx context.Context, textos []string) ([][]float32, error)
	Model() string
}

// Resumidor lê um material e diz o que ele ensina (resposta em JSON).
type Resumidor interface {
	ChatJSON(ctx context.Context, msgs []llm.Message) (string, error)
}

// Perfil é o que o aluno conta sobre si.
type Perfil struct {
	TempoEstudo string `json:"tempoEstudo"` // ex.: "2 anos"
	Nivel       string `json:"nivel"`       // A1..C2 ou vazio
	Objetivo    string `json:"objetivo"`
	Observacoes string `json:"observacoes"`
}

// Material é um arquivo estudado.
type Material struct {
	ID       string    `json:"id"`
	Nome     string    `json:"nome"`
	Arquivo  string    `json:"arquivo"` // nome dentro da pasta de materiais
	Hash     string    `json:"hash"`
	Resumo   string    `json:"resumo"`
	Palavras []string  `json:"palavras"`
	Trechos  int       `json:"trechos"`
	Criado   time.Time `json:"criado"`
}

// Resultado é um trecho encontrado na busca.
type Resultado struct {
	Material string  `json:"material"`
	Texto    string  `json:"texto"`
	Score    float64 `json:"score"`
}

// Opções de divisão.
const (
	TamanhoTrecho = 900
	Sobreposicao  = 150
	lote          = 16
)

// Base é o conhecimento do aluno. Perfil, ajustes e a lista de materiais
// ficam em memória (são pequenos); os trechos ficam no armazém.
type Base struct {
	arm       Armazem
	materiais string // pasta onde ficam os arquivos dos materiais
	emb       Embedder
	llm       Resumidor

	mu      sync.RWMutex
	perfil  Perfil
	ajustes Ajustes
	lista   []Material
	limiar  float64 // > 0: escolhido à mão (flag), vale mais que a calibração
}

// Abrir usa o arquivo dados/conhecimento.json (sem banco).
func Abrir(dados, materiais string, emb Embedder, resumidor Resumidor) (*Base, error) {
	arm, err := AbrirArmazemJSON(dados)
	if err != nil {
		return nil, err
	}
	return AbrirCom(context.Background(), arm, materiais, emb, resumidor)
}

// AbrirCom usa um armazém qualquer (por exemplo, o Postgres).
func AbrirCom(ctx context.Context, arm Armazem, materiais string, emb Embedder, resumidor Resumidor) (*Base, error) {
	if err := os.MkdirAll(materiais, 0o755); err != nil {
		return nil, err
	}
	e, err := arm.Carregar(ctx)
	if err != nil {
		return nil, err
	}
	if e.Modelo != emb.Model() {
		// Vetores de modelos diferentes não se comparam: começa do zero e a
		// sincronização reindexa a pasta de materiais.
		if err := arm.TrocarModelo(ctx, emb.Model()); err != nil {
			return nil, err
		}
		e.Materiais = nil
	}
	return &Base{arm: arm, materiais: materiais, emb: emb, llm: resumidor,
		perfil: e.Perfil, ajustes: e.Ajustes, lista: e.Materiais}, nil
}

// Close fecha o armazém.
func (b *Base) Close() error { return b.arm.Close() }

// Armazem devolve onde a base guarda os dados.
func (b *Base) Armazem() Armazem { return b.arm }

// Modelo é o modelo de embeddings.
func (b *Base) Modelo() string { return b.emb.Model() }

// PastaMateriais devolve a pasta dos arquivos estudados.
func (b *Base) PastaMateriais() string { return b.materiais }

// ComLimiar fixa o limiar à mão (0 = usar o calibrado).
func (b *Base) ComLimiar(v float64) *Base {
	b.mu.Lock()
	b.limiar = v
	b.mu.Unlock()
	return b
}

// Ajustes devolve os números da busca em uso e se vieram de uma calibração.
func (b *Base) Ajustes() (Ajustes, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	a := b.ajustes
	calibrado := a.Modelo == b.emb.Model() && a.Limiar > 0
	if !calibrado {
		a = Ajustes{Modelo: b.emb.Model(), Limiar: LimiarPadrao, Margem: MargemPadrao}
	}
	if b.limiar > 0 {
		a.Limiar = b.limiar
	}
	if a.Margem <= 0 {
		a.Margem = MargemPadrao
	}
	return a, calibrado
}

// SalvarAjustes guarda o resultado de uma calibração.
func (b *Base) SalvarAjustes(ctx context.Context, a Ajustes) error {
	a.Modelo = b.emb.Model()
	if err := b.arm.SalvarAjustes(ctx, a); err != nil {
		return err
	}
	b.mu.Lock()
	b.ajustes = a
	b.mu.Unlock()
	return nil
}

// Perfil devolve o perfil do aluno.
func (b *Base) Perfil() Perfil {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.perfil
}

// SalvarPerfil troca o perfil do aluno.
func (b *Base) SalvarPerfil(p Perfil) error {
	p.TempoEstudo = corta(strings.TrimSpace(p.TempoEstudo), 100)
	p.Nivel = corta(strings.TrimSpace(p.Nivel), 20)
	p.Objetivo = corta(strings.TrimSpace(p.Objetivo), 300)
	p.Observacoes = corta(strings.TrimSpace(p.Observacoes), 1000)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.arm.SalvarPerfil(ctx, p); err != nil {
		return err
	}
	b.mu.Lock()
	b.perfil = p
	b.mu.Unlock()
	return nil
}

// Materiais lista os materiais, do mais novo para o mais antigo.
func (b *Base) Materiais() []Material {
	b.mu.RLock()
	out := append([]Material(nil), b.lista...)
	b.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Criado.After(out[j].Criado) })
	return out
}

// Adicionar lê um material, gera os trechos com embeddings e o resumo, e grava
// o arquivo na pasta de materiais. Se o mesmo arquivo já existir, não repete.
func (b *Base) Adicionar(ctx context.Context, nome string, dados []byte) (Material, error) {
	return b.AdicionarCom(ctx, nome, dados, nil)
}

// Progresso conta em que etapa a leitura de um material está (para a página
// e o terminal mostrarem que está andando).
type Progresso func(etapa string)

// AdicionarCom é o Adicionar avisando cada etapa: ler o texto, dividir,
// gerar os vetores (com a contagem), resumir e guardar.
func (b *Base) AdicionarCom(ctx context.Context, nome string, dados []byte, prog Progresso) (Material, error) {
	avisar := func(format string, args ...any) {
		if prog != nil {
			prog(fmt.Sprintf(format, args...))
		}
	}
	nome = filepath.Base(strings.TrimSpace(nome))
	if nome == "" || nome == "." || nome == string(filepath.Separator) {
		return Material{}, errors.New("nome de arquivo inválido")
	}
	soma := sha256.Sum256(dados)
	hash := hex.EncodeToString(soma[:])
	if m, ok := b.porHash(hash); ok {
		avisar("este arquivo já estava nos seus estudos")
		return m, nil
	}

	avisar("lendo o texto do arquivo")
	texto, err := ExtrairTexto(nome, dados)
	if err != nil {
		return Material{}, err
	}
	pedacos := Dividir(texto, TamanhoTrecho, Sobreposicao)
	if len(pedacos) == 0 {
		return Material{}, errors.New("não achei texto no arquivo (PDF escaneado, só com imagens? exporte como texto)")
	}
	avisar("texto lido: %d trechos para indexar", len(pedacos))

	vetores, err := b.vetoresCom(ctx, pedacos, "search_document: ", func(feitos, total int) {
		avisar("gerando os vetores da busca: %d de %d trechos", feitos, total)
	})
	if err != nil {
		return Material{}, err
	}
	avisar("a IA está resumindo o que o material ensina")
	resumo, palavras := b.resumir(ctx, nome, texto)
	if m, ok := b.porHash(hash); ok { // enviado duas vezes ao mesmo tempo: fica o primeiro
		avisar("este arquivo já estava nos seus estudos")
		return m, nil
	}
	avisar("guardando")

	arquivo, err := b.gravarArquivo(nome, hash, dados)
	if err != nil {
		return Material{}, err
	}
	m := Material{
		ID: hash[:12], Nome: nome, Arquivo: arquivo, Hash: hash,
		Resumo: resumo, Palavras: palavras, Trechos: len(pedacos), Criado: time.Now().UTC().Truncate(time.Microsecond),
	}
	trechos := make([]Trecho, len(pedacos))
	for i, p := range pedacos {
		trechos[i] = Trecho{Material: m.ID, Ordem: i, Texto: p, Vetor: vetores[i]}
	}
	if err := b.arm.AdicionarMaterial(ctx, m, trechos); err != nil {
		return Material{}, err
	}
	b.mu.Lock()
	b.lista = append(b.lista, m)
	b.mu.Unlock()
	return m, nil
}

func (b *Base) porHash(hash string) (Material, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, m := range b.lista {
		if m.Hash == hash {
			return m, true
		}
	}
	return Material{}, false
}

// gravarArquivo guarda o material na pasta (se já não estiver lá).
func (b *Base) gravarArquivo(nome, hash string, dados []byte) (string, error) {
	destino := filepath.Join(b.materiais, nome)
	if atual, err := os.ReadFile(destino); err == nil {
		s := sha256.Sum256(atual)
		if hex.EncodeToString(s[:]) == hash {
			return nome, nil // é o próprio arquivo da pasta
		}
		ext := filepath.Ext(nome)
		nome = strings.TrimSuffix(nome, ext) + "-" + hash[:6] + ext
		destino = filepath.Join(b.materiais, nome)
	}
	return nome, os.WriteFile(destino, dados, 0o644)
}

// Remover tira o material da base e move o arquivo para materiais/.lixeira
// (nada é apagado de verdade: dá para recuperar).
func (b *Base) Remover(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b.mu.RLock()
	var m Material
	achou := false
	for _, x := range b.lista {
		if x.ID == id {
			m, achou = x, true
		}
	}
	b.mu.RUnlock()
	if !achou {
		return os.ErrNotExist
	}
	if err := b.arm.RemoverMaterial(ctx, id); err != nil {
		return err
	}
	b.mu.Lock()
	restantes := b.lista[:0]
	for _, x := range b.lista {
		if x.ID != id {
			restantes = append(restantes, x)
		}
	}
	b.lista = restantes
	b.mu.Unlock()
	if m.Arquivo != "" {
		origem := filepath.Join(b.materiais, m.Arquivo)
		if _, err := os.Stat(origem); err == nil {
			lixeira := filepath.Join(b.materiais, ".lixeira")
			if err := os.MkdirAll(lixeira, 0o755); err == nil {
				destino := filepath.Join(lixeira, time.Now().Format("20060102-150405-")+m.Arquivo)
				_ = os.Rename(origem, destino)
			}
		}
	}
	return nil
}

// Sincronizar indexa os arquivos novos da pasta de materiais e tira da base os
// que foram apagados de lá.
func (b *Base) Sincronizar(ctx context.Context, saida io.Writer) error {
	entradas, err := os.ReadDir(b.materiais)
	if err != nil {
		return err
	}
	naPasta := map[string]bool{}
	for _, e := range entradas {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !Aceita(e.Name()) {
			continue
		}
		naPasta[e.Name()] = true
		dados, err := os.ReadFile(filepath.Join(b.materiais, e.Name()))
		if err != nil {
			return err
		}
		soma := sha256.Sum256(dados)
		if _, ok := b.porHash(hex.EncodeToString(soma[:])); ok {
			continue
		}
		fmt.Fprintf(saida, "→ Lendo material novo: %s\n", e.Name())
		if _, err := b.Adicionar(ctx, e.Name(), dados); err != nil {
			fmt.Fprintf(saida, "  ✗ %s: %v\n", e.Name(), err)
		}
	}

	for _, m := range b.Materiais() {
		if m.Arquivo != "" && !naPasta[m.Arquivo] {
			fmt.Fprintf(saida, "→ Material apagado da pasta: %s\n", m.Nome)
			_ = b.Remover(m.ID)
		}
	}
	return nil
}

// Buscar devolve até k trechos que valem para a consulta, já com o corte
// calibrado. Monte a consulta com MontarConsulta.
func (b *Base) Buscar(ctx context.Context, consulta string, k int) ([]Resultado, error) {
	cands, err := b.Candidatos(ctx, consulta, max(k*4, candidatosMin))
	if err != nil || len(cands) == 0 {
		return nil, err
	}
	a, _ := b.Ajustes()
	escolhidos := selecionar(cands, k, a.Limiar, a.Margem)
	nomes := b.nomes()
	out := make([]Resultado, 0, len(escolhidos))
	for _, c := range escolhidos {
		out = append(out, Resultado{Material: nomes[c.Material], Texto: c.Texto, Score: c.Score})
	}
	return out, nil
}

// Candidatos devolve os n trechos mais parecidos, sem corte (para calibrar).
func (b *Base) Candidatos(ctx context.Context, consulta string, n int) ([]Candidato, error) {
	consulta = strings.TrimSpace(consulta)
	b.mu.RLock()
	vazio := len(b.lista) == 0
	b.mu.RUnlock()
	if consulta == "" || vazio {
		return nil, nil
	}
	v, err := b.vetores(ctx, []string{consulta}, "search_query: ")
	if err != nil {
		return nil, err
	}
	return b.arm.Candidatos(ctx, v[0], n)
}

func (b *Base) nomes() map[string]string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make(map[string]string, len(b.lista))
	for _, m := range b.lista {
		out[m.ID] = m.Nome
	}
	return out
}

// Contexto é o texto que vai no system prompt: perfil e o que cada material ensina.
func (b *Base) Contexto() string {
	p := b.Perfil()
	materiais := b.Materiais()

	var sb strings.Builder
	if p != (Perfil{}) {
		sb.WriteString("About the student (use this to adapt the lesson; never read it aloud):\n")
		linha := func(rotulo, valor string) {
			if valor != "" {
				fmt.Fprintf(&sb, "- %s: %s\n", rotulo, valor)
			}
		}
		linha("Has been studying English for", p.TempoEstudo)
		linha("Level (CEFR)", p.Nivel)
		linha("Goal", p.Objetivo)
		linha("Notes from the student (may be in Portuguese)", p.Observacoes)
	}
	if len(materiais) > 0 {
		sb.WriteString("\nMaterials the student has already studied:\n")
		for _, m := range materiais {
			item := fmt.Sprintf("- %q: %s", m.Nome, m.Resumo)
			if len(m.Palavras) > 0 {
				item += " Key words: " + strings.Join(primeiras(m.Palavras, 15), ", ") + "."
			}
			if sb.Len()+len(item) > 3500 {
				sb.WriteString("- (and more)\n")
				break
			}
			sb.WriteString(item + "\n")
		}
	}
	if sb.Len() == 0 {
		return ""
	}
	sb.WriteString("\nBuild on what the student already knows: reuse this vocabulary and grammar, and introduce at most one new thing at a time.")
	return sb.String()
}

// Vocabulario devolve até n palavras estudadas, sorteadas.
func (b *Base) Vocabulario(n int) []string {
	var todas []string
	visto := map[string]bool{}
	for _, m := range b.Materiais() {
		for _, p := range m.Palavras {
			if k := strings.ToLower(p); !visto[k] {
				visto[k] = true
				todas = append(todas, p)
			}
		}
	}
	rand.Shuffle(len(todas), func(i, j int) { todas[i], todas[j] = todas[j], todas[i] })
	return primeiras(todas, n)
}

func (b *Base) vetores(ctx context.Context, textos []string, prefixo string) ([][]float32, error) {
	return b.vetoresCom(ctx, textos, prefixo, nil)
}

func (b *Base) vetoresCom(ctx context.Context, textos []string, prefixo string, feitos func(feitos, total int)) ([][]float32, error) {
	if !strings.Contains(b.emb.Model(), "nomic") {
		prefixo = "" // só os modelos nomic usam prefixo
	}
	out := make([][]float32, 0, len(textos))
	for i := 0; i < len(textos); i += lote {
		fim := min(i+lote, len(textos))
		entrada := make([]string, 0, fim-i)
		for _, t := range textos[i:fim] {
			entrada = append(entrada, prefixo+t)
		}
		vs, err := b.emb.Embed(ctx, entrada)
		if err != nil {
			return nil, fmt.Errorf("gerando embeddings (%s): %w", b.emb.Model(), err)
		}
		for _, v := range vs {
			out = append(out, normalizar(v))
		}
		if feitos != nil {
			feitos(len(out), len(textos))
		}
	}
	return out, nil
}

const promptResumo = `You read study materials of a Brazilian student learning English and describe what the student has learned from them.
Reply ONLY with JSON in this exact shape:
{"resumo": "one or two sentences in English listing the grammar topics and themes covered", "palavras": ["up to 30 key English words or expressions taught, most important first"]}`

func (b *Base) resumir(ctx context.Context, nome, texto string) (string, []string) {
	trecho := texto
	if r := []rune(trecho); len(r) > 6000 {
		trecho = string(r[:6000])
	}
	resp, err := b.llm.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptResumo},
		{Role: "user", Content: "File: " + nome + "\n\n" + trecho},
	})
	if err != nil {
		return "(sem resumo: " + err.Error() + ")", nil
	}
	var r struct {
		Resumo   string   `json:"resumo"`
		Palavras []string `json:"palavras"`
	}
	if i, j := strings.Index(resp, "{"), strings.LastIndex(resp, "}"); i >= 0 && j > i {
		resp = resp[i : j+1]
	}
	if err := json.Unmarshal([]byte(resp), &r); err != nil || r.Resumo == "" {
		return corta(resp, 400), nil
	}
	var palavras []string
	for _, p := range r.Palavras {
		if p = strings.TrimSpace(p); p != "" && len(p) <= 40 {
			palavras = append(palavras, p)
		}
	}
	return corta(strings.TrimSpace(r.Resumo), 400), primeiras(palavras, 30)
}

func normalizar(v []float32) []float32 {
	var soma float64
	for _, x := range v {
		soma += float64(x) * float64(x)
	}
	if soma == 0 {
		return v
	}
	n := float32(1 / math.Sqrt(soma))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * n
	}
	return out
}

func dot(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func primeiras(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func corta(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
