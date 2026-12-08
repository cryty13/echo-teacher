package knowledge

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cryty13/echo-teacher/internal/llm"
)

// fakeEmb gera vetores por "saco de palavras": textos com palavras em comum
// ficam parecidos. Basta para testar a busca sem o Ollama.
type fakeEmb struct{ chamadas int }

func (f *fakeEmb) Model() string { return "nomic-embed-text" }
func (f *fakeEmb) Embed(_ context.Context, textos []string) ([][]float32, error) {
	f.chamadas++
	out := make([][]float32, len(textos))
	for i, t := range textos {
		v := make([]float32, 256)
		t = strings.TrimPrefix(strings.TrimPrefix(t, "search_document: "), "search_query: ")
		for _, w := range strings.Fields(strings.ToLower(t)) {
			w = strings.Trim(w, ".,!?;:\"'()")
			if len(w) < 3 {
				continue
			}
			h := fnv.New32a()
			h.Write([]byte(w))
			v[h.Sum32()%256]++
		}
		out[i] = v
	}
	return out, nil
}

type fakeResumo struct{}

func (fakeResumo) ChatJSON(_ context.Context, msgs []llm.Message) (string, error) {
	if strings.Contains(msgs[1].Content, "past simple") {
		return `{"resumo": "Past simple of regular and irregular verbs.", "palavras": ["went", "saw", "yesterday"]}`, nil
	}
	return `{"resumo": "Food vocabulary and ordering at a restaurant.", "palavras": ["menu", "bill", "waiter"]}`, nil
}

const materialPassado = `Unit 3 - The past simple

We use the past simple for finished actions. Yesterday I went to the beach. Last week she saw a movie.

Irregular verbs: go - went, see - saw, eat - ate, buy - bought.`

const materialComida = `Unit 5 - At the restaurant

Can I see the menu, please? Could we have the bill? The waiter brought our food.`

func novaBase(t *testing.T) (*Base, string) {
	t.Helper()
	dir := t.TempDir()
	b, err := Open(filepath.Join(dir, "dados"), filepath.Join(dir, "materiais"), &fakeEmb{}, fakeResumo{})
	if err != nil {
		t.Fatal(err)
	}
	return b, dir
}

func TestAdicionarBuscarERemover(t *testing.T) {
	b, dir := novaBase(t)
	ctx := context.Background()

	m1, err := b.Add(ctx, "unit3.txt", []byte(materialPassado))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add(ctx, "unit5.md", []byte(materialComida)); err != nil {
		t.Fatal(err)
	}
	if m1.Summary != "Past simple of regular and irregular verbs." || len(m1.Words) != 3 || m1.Chunks == 0 {
		t.Fatalf("material: %+v", m1)
	}
	if _, err := os.Stat(filepath.Join(dir, "materiais", "unit3.txt")); err != nil {
		t.Fatal("o arquivo deveria ter ido para a pasta de materiais")
	}

	// O mesmo arquivo de novo não duplica.
	denovo, _ := b.Add(ctx, "copia.txt", []byte(materialPassado))
	if denovo.ID != m1.ID || len(b.Materials()) != 2 {
		t.Fatalf("duplicou: %+v", b.Materials())
	}

	res, err := b.Search(ctx, "yesterday I went to the beach", 2)
	if err != nil || len(res) == 0 || res[0].Material != "unit3.txt" {
		t.Fatalf("busca: %+v %v", res, err)
	}
	res, _ = b.Search(ctx, "can I see the menu and the bill", 2)
	if len(res) == 0 || res[0].Material != "unit5.md" {
		t.Fatalf("busca restaurante: %+v", res)
	}

	ctxTxt := b.Context()
	for _, esperado := range []string{"unit3.txt", "Past simple", "went", "unit5.md", "Build on what the student already knows"} {
		if !strings.Contains(ctxTxt, esperado) {
			t.Fatalf("contexto sem %q:\n%s", esperado, ctxTxt)
		}
	}

	if err := b.Remove(m1.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) > 0 && res[0].Material == "unit3.txt" {
		t.Fatal("trechos do material removido continuam na busca")
	}
	if _, err := os.Stat(filepath.Join(dir, "materiais", "unit3.txt")); err == nil {
		t.Fatal("o arquivo removido continua na pasta")
	}
}

func TestPerfilEPersistencia(t *testing.T) {
	b, dir := novaBase(t)
	if b.Context() != "" {
		t.Fatal("base vazia não deveria ter contexto")
	}
	if err := b.SaveProfile(Profile{StudyTime: "2 anos", Level: "B1", Goal: "viajar", Notes: "tenho dificuldade com th"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add(context.Background(), "unit3.txt", []byte(materialPassado)); err != nil {
		t.Fatal(err)
	}

	// Reabre do disco.
	b2, err := Open(filepath.Join(dir, "dados"), filepath.Join(dir, "materiais"), &fakeEmb{}, fakeResumo{})
	if err != nil {
		t.Fatal(err)
	}
	if b2.Profile().StudyTime != "2 anos" || len(b2.Materials()) != 1 {
		t.Fatalf("não persistiu: %+v %+v", b2.Profile(), b2.Materials())
	}
	c := b2.Context()
	if !strings.Contains(c, "Has been studying English for: 2 anos") || !strings.Contains(c, "Level (CEFR): B1") {
		t.Fatalf("contexto: %s", c)
	}
	if res, _ := b2.Search(context.Background(), "went to the beach yesterday", 1); len(res) != 1 {
		t.Fatal("os vetores não voltaram do disco")
	}
}

func TestSincronizarPasta(t *testing.T) {
	b, dir := novaBase(t)
	pasta := filepath.Join(dir, "materiais")
	_ = os.WriteFile(filepath.Join(pasta, "unit5.md"), []byte(materialComida), 0o644)
	_ = os.WriteFile(filepath.Join(pasta, "foto.jpg"), []byte("não é texto"), 0o644)

	var log bytes.Buffer
	if err := b.Sync(context.Background(), &log); err != nil {
		t.Fatal(err)
	}
	if ms := b.Materials(); len(ms) != 1 || ms[0].File != "unit5.md" {
		t.Fatalf("sincronização: %+v\n%s", ms, log.String())
	}
	// Rodar de novo não reindexa.
	emb := b.emb.(*fakeEmb)
	antes := emb.chamadas
	_ = b.Sync(context.Background(), io.Discard)
	if emb.chamadas != antes {
		t.Fatal("reindexou um arquivo que não mudou")
	}
	// Apagar da pasta tira da base.
	_ = os.Remove(filepath.Join(pasta, "unit5.md"))
	_ = b.Sync(context.Background(), io.Discard)
	if len(b.Materials()) != 0 {
		t.Fatal("o material apagado da pasta deveria sair da base")
	}
}

func TestDividir(t *testing.T) {
	longo := strings.Repeat("This is a sentence about the past simple. ", 60)
	trechos := SplitText("Título\n\n"+longo+"\n\nFim.", 300, 60)
	if len(trechos) < 5 {
		t.Fatalf("esperava vários trechos, vieram %d", len(trechos))
	}
	for _, tr := range trechos {
		if len(tr) > 300+60+50 {
			t.Fatalf("trecho grande demais (%d)", len(tr))
		}
	}
	if !strings.HasPrefix(trechos[0], "Título") {
		t.Fatalf("primeiro trecho: %q", trechos[0])
	}
}

func TestExtrairPDF(t *testing.T) {
	texto, err := ExtractText("aula.pdf", pdfMinimo("Past simple: yesterday I went to the beach."))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(texto, "went to the beach") {
		t.Fatalf("texto do PDF: %q", texto)
	}
	if _, err := ExtractText("ruim.pdf", []byte("%PDF-1.4 lixo")); err == nil {
		t.Fatal("esperava erro com PDF inválido")
	}
	if _, err := ExtractText("foto.jpg", []byte("x")); err == nil {
		t.Fatal("esperava erro com formato não suportado")
	}
}

// pdfMinimo monta um PDF de uma página com uma linha de texto.
func pdfMinimo(linha string) []byte {
	conteudo := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", linha)
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(conteudo), conteudo),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}
