// Package pronuncia compara o que o aluno deveria dizer com o que o Whisper
// ouviu e aponta as palavras com problema de pronúncia.
package pronunciation

import (
	"strings"
	"unicode"

	"github.com/cryty13/echo-teacher/internal/stt"
)

// Diff é uma palavra da frase-alvo que não saiu certa.
// Ouvido == "" significa que a palavra não foi ouvida.
type Diff struct {
	Expected string `json:"expected"`
	Heard    string `json:"heard"`
}

// Assessment é o resultado de uma tentativa.
type Assessment struct {
	Mistakes []Diff   `json:"errors"`   // trocadas ou que faltaram
	Suspects []string `json:"suspects"` // certas, mas com confiança baixa
	Score    float64  `json:"score"`    // 0 a 1
}

// Normalize deixa a palavra em minúsculas e sem pontuação (mantém o apóstrofo).
func Normalize(p string) string {
	p = strings.ToLower(strings.ReplaceAll(p, "’", "'"))
	return strings.TrimFunc(p, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}

func tokens(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if n := Normalize(f); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// Compare alinha a frase-alvo com o que foi ouvido (distância de edição por
// palavra) e aponta trocas, palavras que faltaram e palavras inseguras.
func Compare(alvo string, ouvidas []stt.Word, limiar float64) Assessment {
	esperadas := tokens(alvo)

	var ouv []string
	var conf []float64
	for _, w := range ouvidas {
		for _, t := range tokens(w.Text) {
			ouv = append(ouv, t)
			conf = append(conf, w.Confidence)
		}
	}

	n, m := len(esperadas), len(ouv)
	if n == 0 {
		return Assessment{Score: 1}
	}

	d := make([][]int, n+1)
	for i := range d {
		d[i] = make([]int, m+1)
		d[i][0] = i
	}
	for j := 0; j <= m; j++ {
		d[0][j] = j
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			custo := 1
			if esperadas[i-1] == ouv[j-1] {
				custo = 0
			}
			d[i][j] = min(d[i-1][j-1]+custo, d[i-1][j]+1, d[i][j-1]+1)
		}
	}

	var av Assessment
	acertos := 0
	for i, j := n, m; i > 0 || j > 0; {
		switch {
		case i > 0 && j > 0 && esperadas[i-1] == ouv[j-1] && d[i][j] == d[i-1][j-1]:
			acertos++
			if conf[j-1] < limiar && len(esperadas[i-1]) >= 3 {
				av.Suspects = append(av.Suspects, esperadas[i-1])
			}
			i, j = i-1, j-1
		case i > 0 && j > 0 && d[i][j] == d[i-1][j-1]+1:
			av.Mistakes = append(av.Mistakes, Diff{Expected: esperadas[i-1], Heard: ouv[j-1]})
			i, j = i-1, j-1
		case i > 0 && d[i][j] == d[i-1][j]+1:
			av.Mistakes = append(av.Mistakes, Diff{Expected: esperadas[i-1]})
			i--
		default: // palavra a mais: ignora
			j--
		}
	}

	reverse(av.Mistakes)
	reverse(av.Suspects)
	av.Score = float64(acertos) / float64(n)
	return av
}

// Suspects devolve as palavras ditas com confiança baixa (conversa livre).
func Suspects(words []stt.Word, limiar float64) []string {
	visto := map[string]bool{}
	var out []string
	for _, w := range words {
		p := Normalize(w.Text)
		if w.Confidence < limiar && len(p) >= 3 && !visto[p] {
			visto[p] = true
			out = append(out, p)
		}
	}
	return out
}

func reverse[T any](s []T) {
	for a, b := 0, len(s)-1; a < b; a, b = a+1, b-1 {
		s[a], s[b] = s[b], s[a]
	}
}
