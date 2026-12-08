package dialogue

import (
	"context"
	"strings"
	"testing"

	"github.com/cryty13/echo-teacher/internal/llm"
)

type fakeLLM struct {
	resp    string
	pedidos []string
}

func (f *fakeLLM) StreamFree(_ context.Context, msgs []llm.Message, _ float64, _ int, onDelta func(string)) (string, error) {
	f.pedidos = append(f.pedidos, msgs[0].Content)
	for i := 0; i < len(f.resp); i += 5 {
		onDelta(f.resp[i:min(i+5, len(f.resp))])
	}
	return f.resp, nil
}

func TestGerarComElenco(t *testing.T) {
	l := &fakeLLM{resp: "Sure! Here it is:\n" +
		"**CAST:** Sarah (interviewer, woman) | Lucas (candidate, man)\n\n" +
		"**Sarah:** Hi Lucas, thanks for coming in today.\n" +
		"Lucas: Thanks for having me! I'm excited about the backend role.\n" +
		"(Sarah smiles)\n" +
		"Sarah: Great. Can you tell me about a project you're proud of?\n" +
		"Mike: I shouldn't be here.\n" +
		"Lucas: Sure. I migrated our payments API to Go and cut latency by 40%."}
	var elenco []Character
	var falas []Utterance
	r, err := Generate(context.Background(), l, Request{Topic: "entrevista de emprego de TI", Lines: 10},
		func(e []Character) { elenco = e }, func(f Utterance) { falas = append(falas, f) })
	if err != nil {
		t.Fatal(err)
	}
	if len(elenco) != 2 || elenco[0].Name != "Sarah" || elenco[0].Role != "interviewer" || elenco[0].Voice != "af_heart" ||
		elenco[1].Name != "Lucas" || elenco[1].Voice != "am_michael" {
		t.Fatalf("elenco: %+v", elenco)
	}
	if len(falas) != 4 || falas[0].Who != "Sarah" || falas[0].Text != "Hi Lucas, thanks for coming in today." ||
		falas[3].Who != "Lucas" || !strings.Contains(falas[3].Text, "40%") || falas[3].Index != 3 {
		t.Fatalf("falas: %+v", falas)
	}
	if !strings.Contains(l.pedidos[0], "entrevista de emprego de TI") || !strings.Contains(l.pedidos[0], "intermediate") {
		t.Fatalf("prompt sem tema/nível: %s", l.pedidos[0])
	}

	// continuar: manda o que já foi dito e numera depois
	l.resp = "Sarah: Impressive. Why do you want to join us?\nLucas: I love your engineering culture."
	var mais []Utterance
	if err := r.Continue(context.Background(), l, 4, func(f Utterance) { mais = append(mais, f) }); err != nil {
		t.Fatal(err)
	}
	if len(mais) != 2 || mais[0].Index != 4 || len(r.Utterances) != 6 || r.Voice("Lucas") != "am_michael" {
		t.Fatalf("continuação: %+v / %d", mais, len(r.Utterances))
	}
	if !strings.Contains(l.pedidos[1], "Lucas: Sure. I migrated") {
		t.Fatalf("continuação sem o histórico: %s", l.pedidos[1])
	}
}

func TestGerarSemElencoELimite(t *testing.T) {
	l := &fakeLLM{resp: "Anna: Hello!\nTom: Hi Anna.\nAnna: How are you?\nTom: Fine."}
	var elenco []Character
	r, err := Generate(context.Background(), l, Request{Topic: "café", Lines: 3}, func(e []Character) { elenco = e }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Utterances) != 3 {
		t.Fatalf("deveria parar em 3 falas: %d", len(r.Utterances))
	}
	if len(r.Cast) != 2 || r.Voice("Anna") == r.Voice("Tom") || len(elenco) == 0 {
		t.Fatalf("elenco inferido: %+v", r.Cast)
	}
}

func TestSemFormato(t *testing.T) {
	l := &fakeLLM{resp: "I cannot do that."}
	if _, err := Generate(context.Background(), l, Request{Topic: "x"}, nil, nil); err == nil {
		t.Fatal("deveria reclamar do formato")
	}
	if _, err := Generate(context.Background(), l, Request{}, nil, nil); err == nil {
		t.Fatal("deveria pedir um tema")
	}
}
