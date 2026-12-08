package pronunciation

import (
	"testing"

	"github.com/cryty13/echo-teacher/internal/stt"
)

func palavras(ws ...string) []stt.Word {
	var out []stt.Word
	for _, w := range ws {
		out = append(out, stt.Word{Text: w, Confidence: 0.95})
	}
	return out
}

func TestComparar(t *testing.T) {
	casos := []struct {
		nome      string
		alvo      string
		ouvido    []stt.Word
		erros     []Diferenca
		suspeitas []string
		nota      float64
	}{
		{
			nome:   "perfeito",
			alvo:   "I think this is great.",
			ouvido: palavras("I", "think", "this", "is", "great."),
			nota:   1,
		},
		{
			nome:   "troca",
			alvo:   "I thought so",
			ouvido: palavras("I", "taught", "so"),
			erros:  []Diferenca{{"thought", "taught"}},
			nota:   2.0 / 3,
		},
		{
			nome:   "troca e palavra que faltou",
			alvo:   "She worked all day yesterday",
			ouvido: palavras("She", "work", "all", "day"),
			erros:  []Diferenca{{"worked", "work"}, {"yesterday", ""}},
			nota:   3.0 / 5,
		},
		{
			nome: "suspeita",
			alvo: "I live here",
			ouvido: func() []stt.Word {
				w := palavras("I", "live", "here")
				w[1].Confidence = 0.2
				return w
			}(),
			suspeitas: []string{"live"},
			nota:      1,
		},
		{
			nome:   "palavra a mais é ignorada",
			alvo:   "Good morning",
			ouvido: palavras("Good", "good", "morning"),
			nota:   1,
		},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			av := Comparar(c.alvo, c.ouvido, 0.5)
			if len(av.Erros) != len(c.erros) {
				t.Fatalf("erros: esperava %v, veio %v", c.erros, av.Erros)
			}
			for i := range c.erros {
				if av.Erros[i] != c.erros[i] {
					t.Fatalf("erro %d: esperava %v, veio %v", i, c.erros[i], av.Erros[i])
				}
			}
			if len(av.Suspeitas) != len(c.suspeitas) {
				t.Fatalf("suspeitas: esperava %v, veio %v", c.suspeitas, av.Suspeitas)
			}
			if av.Nota != c.nota {
				t.Fatalf("nota: esperava %.2f, veio %.2f", c.nota, av.Nota)
			}
		})
	}
}

func TestSuspeitas(t *testing.T) {
	w := palavras("The", "weather", "is", "nice")
	w[1].Confidence = 0.3
	w[2].Confidence = 0.1 // curta demais, ignora
	got := Suspeitas(w, 0.5)
	if len(got) != 1 || got[0] != "weather" {
		t.Fatalf("esperava [weather], veio %v", got)
	}
}
