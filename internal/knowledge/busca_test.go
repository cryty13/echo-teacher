package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMontarConsulta(t *testing.T) {
	prof := "Nice! Have you ever been to the beach in Rio? What did you do there?"
	casos := []struct {
		professor, fala, quer string
	}{
		// fala com assunto: vai sozinha
		{prof, "Yesterday I went to the beach with my friends and we played volleyball", "Yesterday I went to the beach with my friends and we played volleyball"},
		// fala vazia de assunto: o assunto vem do professor
		{prof, "Yes!", prof + "\nYes!"},
		{prof, "I don't know, maybe", prof + "\nI don't know, maybe"},
		{prof, "I swam a lot", prof + "\nI swam a lot"},
		// sem professor: só a fala, e nada se ela não diz nada
		{"", "I swam a lot", "I swam a lot"},
		{"", "yes, okay, thanks", ""},
		{"", "   ", ""},
	}
	for _, c := range casos {
		if got := BuildQuery(c.professor, c.fala); got != c.quer {
			t.Errorf("MontarConsulta(%q, %q) = %q, queria %q", c.professor, c.fala, got, c.quer)
		}
	}
	// professor muito longo: fica o fim (onde está a pergunta)
	longo := ""
	for len(longo) < 1000 {
		longo += "blah blah blah. "
	}
	longo += "What is your favorite food?"
	got := BuildQuery(longo, "pizza")
	if len([]rune(got)) > 420 || got[len(got)-len("What is your favorite food?\npizza"):] != "What is your favorite food?\npizza" {
		t.Fatalf("corte do professor: %q", got)
	}
}

func TestPalavrasUteis(t *testing.T) {
	for frase, quer := range map[string]int{
		"Yes":                                 0,
		"I don't know":                        0,
		"Yeah, I think so":                    0,
		"I went to the beach":                 2, // went, beach
		"My favorite food is pizza and sushi": 4, // favorite food pizza sushi
	} {
		if got := UsefulWords(frase); got != quer {
			t.Errorf("PalavrasUteis(%q) = %d, queria %d", frase, got, quer)
		}
	}
}

func TestSelecionar(t *testing.T) {
	c := []Candidate{
		{Material: "a", Order: 3, Text: "a3", Score: 0.70},
		{Material: "a", Order: 4, Text: "a4 (vizinho do a3)", Score: 0.69},
		{Material: "b", Order: 0, Text: "b0", Score: 0.66},
		{Material: "a", Order: 9, Text: "a9", Score: 0.64},
		{Material: "c", Order: 0, Text: "c0 (longe do melhor)", Score: 0.55},
		{Material: "d", Order: 0, Text: "d0 (abaixo do limiar)", Score: 0.40},
	}
	textos := func(cs []Candidate) []string {
		var out []string
		for _, x := range cs {
			out = append(out, x.Text)
		}
		return out
	}
	got := textos(selecionar(c, 3, 0.45, 0.10))
	if len(got) != 3 || got[0] != "a3" || got[1] != "b0" || got[2] != "a9" {
		t.Fatalf("seleção: %v", got)
	}
	if got := selecionar(c, 3, 0.75, 0.10); got != nil {
		t.Fatalf("melhor abaixo do limiar: nada deveria passar, veio %v", textos(got))
	}
	if got := textos(selecionar(c, 5, 0.45, 0.30)); len(got) != 4 || got[3] != "c0 (longe do melhor)" {
		t.Fatalf("margem larga: %v", got)
	}
	if got := selecionar(c, 0, 0.45, 0.1); got != nil {
		t.Fatal("k=0 não devolve nada")
	}
	// fora de ordem na entrada: ordena antes
	inv := []Candidate{c[2], c[0]}
	if got := textos(selecionar(inv, 2, 0.45, 0.1)); got[0] != "a3" {
		t.Fatalf("ordem: %v", got)
	}
}

func TestAjustesCalibradosValemNaBusca(t *testing.T) {
	b, _ := novaBase(t)
	ctx := context.Background()
	if _, err := b.Add(ctx, "unit3.txt", []byte(materialPassado)); err != nil {
		t.Fatal(err)
	}
	a, calibrado := b.Tuning()
	if calibrado || a.Threshold != DefaultThreshold || a.Margin != DefaultMargin {
		t.Fatalf("sem calibração deveria usar o padrão: %+v %v", a, calibrado)
	}
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) == 0 {
		t.Fatal("com o padrão deveria achar")
	}
	// Um limiar calibrado altíssimo corta tudo...
	if err := b.SaveTuning(ctx, Tuning{Threshold: 0.99, Margin: 0.1}); err != nil {
		t.Fatal(err)
	}
	if a, ok := b.Tuning(); !ok || a.Threshold != 0.99 || a.Model != "nomic-embed-text" {
		t.Fatalf("ajustes: %+v %v", a, ok)
	}
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) != 0 {
		t.Fatalf("limiar 0.99 deveria cortar: %+v", res)
	}
	// ...e a flag (WithThreshold) vale mais que a calibração.
	b.WithThreshold(0.3)
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) == 0 {
		t.Fatal("ComLimiar deveria valer mais que a calibração")
	}
}

func TestRemoverMandaParaALixeira(t *testing.T) {
	b, dir := novaBase(t)
	m, err := b.Add(context.Background(), "unit3.txt", []byte(materialPassado))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Remove(m.ID); err != nil {
		t.Fatal(err)
	}
	pasta := filepath.Join(dir, "materiais")
	if _, err := os.Stat(filepath.Join(pasta, "unit3.txt")); err == nil {
		t.Fatal("o arquivo deveria ter saído da pasta")
	}
	lixo, _ := os.ReadDir(filepath.Join(pasta, ".lixeira"))
	if len(lixo) != 1 {
		t.Fatalf("o arquivo deveria estar na lixeira: %v", lixo)
	}
	// A sincronização ignora a lixeira (pasta escondida).
	if err := b.Sync(context.Background(), os.Stderr); err != nil || len(b.Materials()) != 0 {
		t.Fatalf("a lixeira não pode voltar para a base: %v %+v", err, b.Materials())
	}
}

func TestSemControle(t *testing.T) {
	// Text de PDF em UTF-16: um 0x00 entre cada letra.
	if got := StripControl("\x00A\x00u\x00l\x00a\x00 \x001"); got != "Aula 1" {
		t.Fatalf("nulos: %q", got)
	}
	if got := StripControl("linha 1\r\nlinha\t2\x07fim\xff"); got != "linha 1\n\nlinha\t2 fim" {
		t.Fatalf("controle: %q", got)
	}
	texto, err := ExtractText("aula.txt", []byte("\x00Y\x00e\x00s\x00t\x00e\x00r\x00d\x00a\x00y I went to the beach and saw my friends."))
	if err != nil || strings.ContainsRune(texto, 0) || !strings.HasPrefix(texto, "Yesterday") {
		t.Fatalf("extrair: %q %v", texto, err)
	}
}
