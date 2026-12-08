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

// fakeEmb builds "bag of words" vectors: texts with words in common
// end up close. Enough to test the search without Ollama.
type fakeEmb struct{ calls int }

func (f *fakeEmb) Model() string { return "nomic-embed-text" }
func (f *fakeEmb) Embed(_ context.Context, texts []string) ([][]float32, error) {
	f.calls++
	out := make([][]float32, len(texts))
	for i, t := range texts {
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

type fakeSummary struct{}

func (fakeSummary) ChatJSON(_ context.Context, msgs []llm.Message) (string, error) {
	if strings.Contains(msgs[1].Content, "past simple") {
		return `{"resumo": "Past simple of regular and irregular verbs.", "palavras": ["went", "saw", "yesterday"]}`, nil
	}
	return `{"resumo": "Food vocabulary and ordering at a restaurant.", "palavras": ["menu", "bill", "waiter"]}`, nil
}

const pastMaterial = `Unit 3 - The past simple

We use the past simple for finished actions. Yesterday I went to the beach. Last week she saw a movie.

Irregular verbs: go - went, see - saw, eat - ate, buy - bought.`

const foodMaterial = `Unit 5 - At the restaurant

Can I see the menu, please? Could we have the bill? The waiter brought our food.`

func newBase(t *testing.T) (*Base, string) {
	t.Helper()
	dir := t.TempDir()
	b, err := Open(filepath.Join(dir, "dados"), filepath.Join(dir, "materiais"), &fakeEmb{}, fakeSummary{})
	if err != nil {
		t.Fatal(err)
	}
	return b, dir
}

func TestAddSearchRemove(t *testing.T) {
	b, dir := newBase(t)
	ctx := context.Background()

	m1, err := b.Add(ctx, "unit3.txt", []byte(pastMaterial))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add(ctx, "unit5.md", []byte(foodMaterial)); err != nil {
		t.Fatal(err)
	}
	if m1.Summary != "Past simple of regular and irregular verbs." || len(m1.Words) != 3 || m1.Chunks == 0 {
		t.Fatalf("material: %+v", m1)
	}
	if _, err := os.Stat(filepath.Join(dir, "materiais", "unit3.txt")); err != nil {
		t.Fatal("o arquivo deveria ter ido para a pasta de materiais")
	}

	// The same file again is not duplicated.
	again, _ := b.Add(ctx, "copia.txt", []byte(pastMaterial))
	if again.ID != m1.ID || len(b.Materials()) != 2 {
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
	for _, expected := range []string{"unit3.txt", "Past simple", "went", "unit5.md", "Build on what the student already knows"} {
		if !strings.Contains(ctxTxt, expected) {
			t.Fatalf("contexto sem %q:\n%s", expected, ctxTxt)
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

func TestProfileAndPersistence(t *testing.T) {
	b, dir := newBase(t)
	if b.Context() != "" {
		t.Fatal("base vazia não deveria ter contexto")
	}
	if err := b.SaveProfile(Profile{StudyTime: "2 anos", Level: "B1", Goal: "viajar", Notes: "tenho dificuldade com th"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add(context.Background(), "unit3.txt", []byte(pastMaterial)); err != nil {
		t.Fatal(err)
	}

	// Reopen from disk.
	b2, err := Open(filepath.Join(dir, "dados"), filepath.Join(dir, "materiais"), &fakeEmb{}, fakeSummary{})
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

func TestSyncFolder(t *testing.T) {
	b, dir := newBase(t)
	folder := filepath.Join(dir, "materiais")
	_ = os.WriteFile(filepath.Join(folder, "unit5.md"), []byte(foodMaterial), 0o644)
	_ = os.WriteFile(filepath.Join(folder, "foto.jpg"), []byte("não é texto"), 0o644)

	var log bytes.Buffer
	if err := b.Sync(context.Background(), &log); err != nil {
		t.Fatal(err)
	}
	if ms := b.Materials(); len(ms) != 1 || ms[0].File != "unit5.md" {
		t.Fatalf("sincronização: %+v\n%s", ms, log.String())
	}
	// Running again does not reindex.
	emb := b.emb.(*fakeEmb)
	before := emb.calls
	_ = b.Sync(context.Background(), io.Discard)
	if emb.calls != before {
		t.Fatal("reindexou um arquivo que não mudou")
	}
	// Deleting from the folder removes it from the base.
	_ = os.Remove(filepath.Join(folder, "unit5.md"))
	_ = b.Sync(context.Background(), io.Discard)
	if len(b.Materials()) != 0 {
		t.Fatal("o material apagado da pasta deveria sair da base")
	}
}

func TestSplitText(t *testing.T) {
	long := strings.Repeat("This is a sentence about the past simple. ", 60)
	chunks := SplitText("Título\n\n"+long+"\n\nFim.", 300, 60)
	if len(chunks) < 5 {
		t.Fatalf("esperava vários trechos, vieram %d", len(chunks))
	}
	for _, tr := range chunks {
		if len(tr) > 300+60+50 {
			t.Fatalf("trecho grande demais (%d)", len(tr))
		}
	}
	if !strings.HasPrefix(chunks[0], "Título") {
		t.Fatalf("primeiro trecho: %q", chunks[0])
	}
}

func TestExtractPDF(t *testing.T) {
	text, err := ExtractText("aula.pdf", minimalPDF("Past simple: yesterday I went to the beach."))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "went to the beach") {
		t.Fatalf("texto do PDF: %q", text)
	}
	if _, err := ExtractText("ruim.pdf", []byte("%PDF-1.4 lixo")); err == nil {
		t.Fatal("esperava erro com PDF inválido")
	}
	if _, err := ExtractText("foto.jpg", []byte("x")); err == nil {
		t.Fatal("esperava erro com formato não suportado")
	}
}

// minimalPDF builds a one-page PDF with one line of text.
func minimalPDF(line string) []byte {
	content := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", line)
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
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
