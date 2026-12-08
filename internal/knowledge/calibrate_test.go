package knowledge

import (
	"context"
	"strings"
	"testing"

	"github.com/cryty13/echo-teacher/internal/llm"
)

func TestCalibrate(t *testing.T) {
	b, _ := newBase(t)
	ctx := context.Background()
	for name, text := range map[string]string{"unit3.txt": pastMaterial, "unit5.md": foodMaterial} {
		if _, err := b.Add(ctx, name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	examples := []Example{
		{Utterance: "Yesterday I went to the beach and saw a movie", Material: "unit3.txt"},
		{Utterance: "Irregular verbs like go went, see saw, buy bought", Material: "unit3.txt"},
		{Teacher: "We use the past simple for finished actions. Do you remember the irregular verbs?", Utterance: "Yes", Material: "unit3.txt"},
		{Utterance: "Could we have the menu and the bill please", Material: "unit5.md"},
		{Utterance: "The waiter brought our food at the restaurant", Material: "unit5.md"},
		{Utterance: "My cat sleeps on the sofa every afternoon"},
		{Utterance: "It is raining a lot in São Paulo today"},
		{Utterance: "I need to fix my bike tomorrow morning"},
		{Utterance: "Yes."},
	}
	rel, err := b.Calibrate(ctx, examples)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Positives != 5 || rel.Negatives != 4 || len(rel.PositiveScores) != 5 || len(rel.NegativeScores) != 4 {
		t.Fatalf("contagem: %+v", rel)
	}
	e := rel.Chosen
	t.Logf("pos %.2f neg %.2f", rel.PositiveScores, rel.NegativeScores)
	if e.Accuracy < 0.99 || e.Threshold <= 0 || e.Model != "nomic-embed-text" || e.Examples != 9 || e.CalibratedAt.IsZero() {
		t.Fatalf("escolhido: %+v (erros: %+v)", e, rel.StillWrong)
	}
	if len(rel.StillWrong) != 0 {
		t.Fatalf("com exemplos separáveis não deveria sobrar erro: %+v", rel.StillWrong)
	}
	if m := rel.Best(3); len(m) != 3 || m[0].Accuracy < m[2].Accuracy {
		t.Fatalf("melhores: %+v", m)
	}
	// Os números escolhidos valem depois de salvos.
	if err := b.SaveTuning(ctx, e); err != nil {
		t.Fatal(err)
	}
	if a, ok := b.Tuning(); !ok || a.Threshold != e.Threshold {
		t.Fatalf("ajustes: %+v %v", a, ok)
	}

	if _, err := b.Calibrate(ctx, examples[:2]); err == nil || !strings.Contains(err.Error(), "poucos exemplos") {
		t.Fatalf("com poucos exemplos deveria reclamar: %v", err)
	}
}

type fakeGenerator struct{ fakeSummary }

func (fakeGenerator) ChatJSON(_ context.Context, msgs []llm.Message) (string, error) {
	sys := msgs[0].Content
	switch {
	case strings.Contains(sys, "NOTHING to do"):
		return `{"falas": ["My cat sleeps a lot", "  ", "I like rainy days"]}`, nil
	case strings.Contains(sys, "test data"):
		return "Sure:\n" + `{"falas": ["Yesterday I went to the beach", "I saw a movie last week", "", "She ate pizza"],
			"trocas": [{"professor": "Did you go out yesterday?", "fala": "Yes, I did"}, {"professor": "", "fala": "x"}]}`, nil
	}
	return fakeSummary{}.ChatJSON(context.Background(), msgs)
}

func TestGenerateExamples(t *testing.T) {
	b, _ := newBase(t)
	b.llm = fakeGenerator{}
	ctx := context.Background()
	if _, err := b.GenerateExamples(ctx, 6, nil); err == nil {
		t.Fatal("sem materiais deveria reclamar")
	}
	if _, err := b.Add(ctx, "unit3.txt", []byte(pastMaterial)); err != nil {
		t.Fatal(err)
	}
	var stepList []string
	ex, err := b.GenerateExamples(ctx, 6, func(s string) { stepList = append(stepList, s) })
	if err != nil {
		t.Fatal(err)
	}
	var pos, neg, swap int
	for _, e := range ex {
		switch {
		case e.Material == "unit3.txt" && e.Teacher != "":
			swap++
		case e.Material == "unit3.txt":
			pos++
		case e.Material == "":
			neg++
		}
	}
	if pos != 3 || swap != 1 || neg != 2+len(emptyUtterances) || len(stepList) != 2 {
		t.Fatalf("exemplos: %d falas, %d trocas, %d negativos, passos %v\n%+v", pos, swap, neg, stepList, ex)
	}
}
