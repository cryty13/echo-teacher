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

func (f *fakeLLM) StreamLivre(_ context.Context, msgs []llm.Message, _ float64, _ int, onDelta func(string)) (string, error) {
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
	var elenco []Personagem
	var falas []Fala
	r, err := Gerar(context.Background(), l, Pedido{Tema: "entrevista de emprego de TI", Linhas: 10},
		func(e []Personagem) { elenco = e }, func(f Fala) { falas = append(falas, f) })
	if err != nil {
		t.Fatal(err)
	}
	if len(elenco) != 2 || elenco[0].Nome != "Sarah" || elenco[0].Papel != "interviewer" || elenco[0].Voz != "af_heart" ||
		elenco[1].Nome != "Lucas" || elenco[1].Voz != "am_michael" {
		t.Fatalf("elenco: %+v", elenco)
	}
	if len(falas) != 4 || falas[0].Quem != "Sarah" || falas[0].Texto != "Hi Lucas, thanks for coming in today." ||
		falas[3].Quem != "Lucas" || !strings.Contains(falas[3].Texto, "40%") || falas[3].Indice != 3 {
		t.Fatalf("falas: %+v", falas)
	}
	if !strings.Contains(l.pedidos[0], "entrevista de emprego de TI") || !strings.Contains(l.pedidos[0], "intermediate") {
		t.Fatalf("prompt sem tema/nível: %s", l.pedidos[0])
	}

	// continuar: manda o que já foi dito e numera depois
	l.resp = "Sarah: Impressive. Why do you want to join us?\nLucas: I love your engineering culture."
	var mais []Fala
	if err := r.Continuar(context.Background(), l, 4, func(f Fala) { mais = append(mais, f) }); err != nil {
		t.Fatal(err)
	}
	if len(mais) != 2 || mais[0].Indice != 4 || len(r.Falas) != 6 || r.Voz("Lucas") != "am_michael" {
		t.Fatalf("continuação: %+v / %d", mais, len(r.Falas))
	}
	if !strings.Contains(l.pedidos[1], "Lucas: Sure. I migrated") {
		t.Fatalf("continuação sem o histórico: %s", l.pedidos[1])
	}
}

func TestGerarSemElencoELimite(t *testing.T) {
	l := &fakeLLM{resp: "Anna: Hello!\nTom: Hi Anna.\nAnna: How are you?\nTom: Fine."}
	var elenco []Personagem
	r, err := Gerar(context.Background(), l, Pedido{Tema: "café", Linhas: 3}, func(e []Personagem) { elenco = e }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Falas) != 3 {
		t.Fatalf("deveria parar em 3 falas: %d", len(r.Falas))
	}
	if len(r.Elenco) != 2 || r.Voz("Anna") == r.Voz("Tom") || len(elenco) == 0 {
		t.Fatalf("elenco inferido: %+v", r.Elenco)
	}
}

func TestSemFormato(t *testing.T) {
	l := &fakeLLM{resp: "I cannot do that."}
	if _, err := Gerar(context.Background(), l, Pedido{Tema: "x"}, nil, nil); err == nil {
		t.Fatal("deveria reclamar do formato")
	}
	if _, err := Gerar(context.Background(), l, Pedido{}, nil, nil); err == nil {
		t.Fatal("deveria pedir um tema")
	}
}
