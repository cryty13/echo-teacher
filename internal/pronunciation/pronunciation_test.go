package pronunciation

import (
	"testing"

	"github.com/cryty13/echo-teacher/internal/stt"
)

func wordList(ws ...string) []stt.Word {
	var out []stt.Word
	for _, w := range ws {
		out = append(out, stt.Word{Text: w, Confidence: 0.95})
	}
	return out
}

func TestCompare(t *testing.T) {
	cases := []struct {
		name     string
		target   string
		ear      []stt.Word
		mistakes []Diff
		suspects []string
		score    float64
	}{
		{
			name:   "perfeito",
			target: "I think this is great.",
			ear:    wordList("I", "think", "this", "is", "great."),
			score:  1,
		},
		{
			name:     "troca",
			target:   "I thought so",
			ear:      wordList("I", "taught", "so"),
			mistakes: []Diff{{"thought", "taught"}},
			score:    2.0 / 3,
		},
		{
			name:     "troca e palavra que faltou",
			target:   "She worked all day yesterday",
			ear:      wordList("She", "work", "all", "day"),
			mistakes: []Diff{{"worked", "work"}, {"yesterday", ""}},
			score:    3.0 / 5,
		},
		{
			name:   "suspeita",
			target: "I live here",
			ear: func() []stt.Word {
				w := wordList("I", "live", "here")
				w[1].Confidence = 0.2
				return w
			}(),
			suspects: []string{"live"},
			score:    1,
		},
		{
			name:   "palavra a mais é ignorada",
			target: "Good morning",
			ear:    wordList("Good", "good", "morning"),
			score:  1,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			av := Compare(c.target, c.ear, 0.5)
			if len(av.Mistakes) != len(c.mistakes) {
				t.Fatalf("erros: esperava %v, veio %v", c.mistakes, av.Mistakes)
			}
			for i := range c.mistakes {
				if av.Mistakes[i] != c.mistakes[i] {
					t.Fatalf("erro %d: esperava %v, veio %v", i, c.mistakes[i], av.Mistakes[i])
				}
			}
			if len(av.Suspects) != len(c.suspects) {
				t.Fatalf("suspeitas: esperava %v, veio %v", c.suspects, av.Suspects)
			}
			if av.Score != c.score {
				t.Fatalf("nota: esperava %.2f, veio %.2f", c.score, av.Score)
			}
		})
	}
}

func TestSuspects(t *testing.T) {
	w := wordList("The", "weather", "is", "nice")
	w[1].Confidence = 0.3
	w[2].Confidence = 0.1 // curta demais, ignora
	got := Suspects(w, 0.5)
	if len(got) != 1 || got[0] != "weather" {
		t.Fatalf("esperava [weather], veio %v", got)
	}
}
