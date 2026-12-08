package conhecimento

import (
	"sort"
	"strings"
	"unicode"
)

// Números da busca quando ainda não houve calibração (veja Calibrar).
const (
	LimiarPadrao   = 0.45 // similaridade mínima de um trecho
	MargemPadrao   = 0.10 // um trecho só vale se estiver até isto abaixo do melhor
	candidatosMin  = 12   // quantos trechos pedir ao armazém antes do corte
	palavrasBastam = 5    // com tantas palavras úteis, a fala sozinha já diz o assunto
)

// MontarConsulta decide o que procurar nos materiais. A fala do aluno sozinha
// muitas vezes não diz o assunto ("yes", "I don't know", "maybe tomorrow"):
// nesses casos a última fala do professor entra junto, porque é ela que tem o
// tema. Devolve "" quando não há nada que valha procurar.
func MontarConsulta(professor, fala string) string {
	fala = strings.TrimSpace(fala)
	professor = strings.TrimSpace(professor)
	uteis := PalavrasUteis(fala)
	if uteis >= palavrasBastam {
		return fala
	}
	if professor == "" {
		if uteis == 0 {
			return "" // "yes", "ok", "I don't know"... sem contexto, só traria lixo
		}
		return fala
	}
	if r := []rune(professor); len(r) > 400 {
		professor = string(r[len(r)-400:]) // o fim da fala do professor costuma ser a pergunta
	}
	if fala == "" {
		return professor
	}
	return professor + "\n" + fala
}

// PalavrasUteis conta as palavras que dizem algo sobre o assunto (sem
// "yes", "the", "I", "don't"...).
func PalavrasUteis(s string) int {
	n := 0
	for _, p := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\''
	}) {
		p = strings.Trim(p, "'")
		if len([]rune(p)) > 2 && !vazias[p] {
			n++
		}
	}
	return n
}

var vazias = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`yes yeah yep yup nope okay sure thanks thank please sorry hello bye
		the and but for you your yours are was were not don't doesn't didn't isn't aren't can't won't i'm it's that's
		this that these those there here what when where who why how which with from about into have has had
		just really very well maybe know think guess mean like also too much many more some any all
		our ours his her hers its they them their him she will would could should can did does done
		been being get got let's lets right good great fine cool nice hmm uhm umm hey wow
		sim não nao obrigado obrigada`) {
		vazias[p] = true
	}
}

// selecionar aplica o corte: similaridade mínima, distância até o melhor
// trecho e um trecho só de cada par vizinho do mesmo material (os vizinhos
// repetem 150 caracteres e diriam quase a mesma coisa).
func selecionar(cands []Candidato, k int, limiar, margem float64) []Candidato {
	if len(cands) == 0 || k <= 0 {
		return nil
	}
	ordenados := append([]Candidato(nil), cands...)
	sort.SliceStable(ordenados, func(i, j int) bool { return ordenados[i].Score > ordenados[j].Score })
	melhor := ordenados[0].Score
	if melhor < limiar {
		return nil
	}
	var out []Candidato
	for _, c := range ordenados {
		if c.Score < limiar || c.Score < melhor-margem {
			break
		}
		vizinho := false
		for _, o := range out {
			if o.Material == c.Material && abs(o.Ordem-c.Ordem) == 1 {
				vizinho = true
				break
			}
		}
		if vizinho {
			continue
		}
		out = append(out, c)
		if len(out) == k {
			break
		}
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
