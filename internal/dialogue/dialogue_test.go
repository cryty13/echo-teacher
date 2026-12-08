package dialogue

import (
	"context"
	"strings"
	"testing"

	"github.com/cryty13/echo-teacher/internal/llm"
)

type fakeLLM struct {
	resp     string
	requests []string
}

func (f *fakeLLM) StreamFree(_ context.Context, msgs []llm.Message, _ float64, _ int, onDelta func(string)) (string, error) {
	f.requests = append(f.requests, msgs[0].Content)
	for i := 0; i < len(f.resp); i += 5 {
		onDelta(f.resp[i:min(i+5, len(f.resp))])
	}
	return f.resp, nil
}

func TestGenerateWithCast(t *testing.T) {
	l := &fakeLLM{resp: "Sure! Here it is:\n" +
		"**CAST:** Sarah (interviewer, woman) | Lucas (candidate, man)\n\n" +
		"**Sarah:** Hi Lucas, thanks for coming in today.\n" +
		"Lucas: Thanks for having me! I'm excited about the backend role.\n" +
		"(Sarah smiles)\n" +
		"Sarah: Great. Can you tell me about a project you're proud of?\n" +
		"Mike: I shouldn't be here.\n" +
		"Lucas: Sure. I migrated our payments API to Go and cut latency by 40%."}
	var cast []Character
	var utterances []Utterance
	r, err := Generate(context.Background(), l, Request{Topic: "entrevista de emprego de TI", Lines: 10},
		func(e []Character) { cast = e }, func(f Utterance) { utterances = append(utterances, f) })
	if err != nil {
		t.Fatal(err)
	}
	if len(cast) != 2 || cast[0].Name != "Sarah" || cast[0].Role != "interviewer" || cast[0].Voice != "af_heart" ||
		cast[1].Name != "Lucas" || cast[1].Voice != "am_michael" {
		t.Fatalf("elenco: %+v", cast)
	}
	if len(utterances) != 4 || utterances[0].Who != "Sarah" || utterances[0].Text != "Hi Lucas, thanks for coming in today." ||
		utterances[3].Who != "Lucas" || !strings.Contains(utterances[3].Text, "40%") || utterances[3].Index != 3 {
		t.Fatalf("falas: %+v", utterances)
	}
	if !strings.Contains(l.requests[0], "entrevista de emprego de TI") || !strings.Contains(l.requests[0], "intermediate") {
		t.Fatalf("prompt sem tema/nível: %s", l.requests[0])
	}

	// continue: send what was already said and number from there
	l.resp = "Sarah: Impressive. Why do you want to join us?\nLucas: I love your engineering culture."
	var more []Utterance
	if err := r.Continue(context.Background(), l, 4, func(f Utterance) { more = append(more, f) }); err != nil {
		t.Fatal(err)
	}
	if len(more) != 2 || more[0].Index != 4 || len(r.Utterances) != 6 || r.Voice("Lucas") != "am_michael" {
		t.Fatalf("continuação: %+v / %d", more, len(r.Utterances))
	}
	if !strings.Contains(l.requests[1], "Lucas: Sure. I migrated") {
		t.Fatalf("continuação sem o histórico: %s", l.requests[1])
	}
}

func TestGenerateWithoutCastAndLimit(t *testing.T) {
	l := &fakeLLM{resp: "Anna: Hello!\nTom: Hi Anna.\nAnna: How are you?\nTom: Fine."}
	var cast []Character
	r, err := Generate(context.Background(), l, Request{Topic: "café", Lines: 3}, func(e []Character) { cast = e }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Utterances) != 3 {
		t.Fatalf("deveria parar em 3 falas: %d", len(r.Utterances))
	}
	if len(r.Cast) != 2 || r.Voice("Anna") == r.Voice("Tom") || len(cast) == 0 {
		t.Fatalf("elenco inferido: %+v", r.Cast)
	}
}

func TestNoFormat(t *testing.T) {
	l := &fakeLLM{resp: "I cannot do that."}
	if _, err := Generate(context.Background(), l, Request{Topic: "x"}, nil, nil); err == nil {
		t.Fatal("deveria reclamar do formato")
	}
	if _, err := Generate(context.Background(), l, Request{}, nil, nil); err == nil {
		t.Fatal("deveria pedir um tema")
	}
}
