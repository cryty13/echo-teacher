package conhecimento

import (
	"context"
	"strings"
	"testing"

	"github.com/cryty13/echo-teacher/internal/llm"
)

func TestCalibrar(t *testing.T) {
	b, _ := novaBase(t)
	ctx := context.Background()
	for nome, texto := range map[string]string{"unit3.txt": materialPassado, "unit5.md": materialComida} {
		if _, err := b.Adicionar(ctx, nome, []byte(texto)); err != nil {
			t.Fatal(err)
		}
	}
	exemplos := []Exemplo{
		{Fala: "Yesterday I went to the beach and saw a movie", Material: "unit3.txt"},
		{Fala: "Irregular verbs like go went, see saw, buy bought", Material: "unit3.txt"},
		{Professor: "We use the past simple for finished actions. Do you remember the irregular verbs?", Fala: "Yes", Material: "unit3.txt"},
		{Fala: "Could we have the menu and the bill please", Material: "unit5.md"},
		{Fala: "The waiter brought our food at the restaurant", Material: "unit5.md"},
		{Fala: "My cat sleeps on the sofa every afternoon"},
		{Fala: "It is raining a lot in São Paulo today"},
		{Fala: "I need to fix my bike tomorrow morning"},
		{Fala: "Yes."},
	}
	rel, err := b.Calibrar(ctx, exemplos)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Positivos != 5 || rel.Negativos != 4 || len(rel.ScoresPositivos) != 5 || len(rel.ScoresNegativos) != 4 {
		t.Fatalf("contagem: %+v", rel)
	}
	e := rel.Escolhido
	t.Logf("pos %.2f neg %.2f", rel.ScoresPositivos, rel.ScoresNegativos)
	if e.Acerto < 0.99 || e.Limiar <= 0 || e.Modelo != "nomic-embed-text" || e.Exemplos != 9 || e.Calibrado.IsZero() {
		t.Fatalf("escolhido: %+v (erros: %+v)", e, rel.Errados)
	}
	if len(rel.Errados) != 0 {
		t.Fatalf("com exemplos separáveis não deveria sobrar erro: %+v", rel.Errados)
	}
	if m := rel.Melhores(3); len(m) != 3 || m[0].Acerto < m[2].Acerto {
		t.Fatalf("melhores: %+v", m)
	}
	// Os números escolhidos valem depois de salvos.
	if err := b.SalvarAjustes(ctx, e); err != nil {
		t.Fatal(err)
	}
	if a, ok := b.Ajustes(); !ok || a.Limiar != e.Limiar {
		t.Fatalf("ajustes: %+v %v", a, ok)
	}

	if _, err := b.Calibrar(ctx, exemplos[:2]); err == nil || !strings.Contains(err.Error(), "poucos exemplos") {
		t.Fatalf("com poucos exemplos deveria reclamar: %v", err)
	}
}

type fakeGerador struct{ fakeResumo }

func (fakeGerador) ChatJSON(_ context.Context, msgs []llm.Message) (string, error) {
	sys := msgs[0].Content
	switch {
	case strings.Contains(sys, "NOTHING to do"):
		return `{"falas": ["My cat sleeps a lot", "  ", "I like rainy days"]}`, nil
	case strings.Contains(sys, "test data"):
		return "Sure:\n" + `{"falas": ["Yesterday I went to the beach", "I saw a movie last week", "", "She ate pizza"],
			"trocas": [{"professor": "Did you go out yesterday?", "fala": "Yes, I did"}, {"professor": "", "fala": "x"}]}`, nil
	}
	return fakeResumo{}.ChatJSON(context.Background(), msgs)
}

func TestGerarExemplos(t *testing.T) {
	b, _ := novaBase(t)
	b.llm = fakeGerador{}
	ctx := context.Background()
	if _, err := b.GerarExemplos(ctx, 6, nil); err == nil {
		t.Fatal("sem materiais deveria reclamar")
	}
	if _, err := b.Adicionar(ctx, "unit3.txt", []byte(materialPassado)); err != nil {
		t.Fatal(err)
	}
	var passos []string
	ex, err := b.GerarExemplos(ctx, 6, func(s string) { passos = append(passos, s) })
	if err != nil {
		t.Fatal(err)
	}
	var pos, neg, troca int
	for _, e := range ex {
		switch {
		case e.Material == "unit3.txt" && e.Professor != "":
			troca++
		case e.Material == "unit3.txt":
			pos++
		case e.Material == "":
			neg++
		}
	}
	if pos != 3 || troca != 1 || neg != 2+len(falasVazias) || len(passos) != 2 {
		t.Fatalf("exemplos: %d falas, %d trocas, %d negativos, passos %v\n%+v", pos, troca, neg, passos, ex)
	}
}
