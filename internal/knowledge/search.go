package knowledge

import (
	"sort"
	"strings"
	"unicode"
)

// Números da busca quando ainda não houve calibração (veja Calibrar).
const (
	DefaultThreshold = 0.45 // similaridade mínima de um trecho
	DefaultMargin    = 0.10 // um trecho só vale se estiver até isto abaixo do melhor
	minCandidates    = 12   // quantos trechos pedir ao armazém antes do corte
	enoughWords      = 5    // com tantas palavras úteis, a fala sozinha já diz o assunto
)

// BuildQuery decide o que procurar nos materiais. A fala do aluno sozinha
// muitas vezes não diz o assunto ("yes", "I don't know", "maybe tomorrow"):
// nesses casos a última fala do professor entra junto, porque é ela que tem o
// tema. Devolve "" quando não há nada que valha procurar.
func BuildQuery(teacher, utterance string) string {
	utterance = strings.TrimSpace(utterance)
	teacher = strings.TrimSpace(teacher)
	useful := UsefulWords(utterance)
	if useful >= enoughWords {
		return utterance
	}
	if teacher == "" {
		if useful == 0 {
			return "" // "yes", "ok", "I don't know"... sem contexto, só traria lixo
		}
		return utterance
	}
	if r := []rune(teacher); len(r) > 400 {
		teacher = string(r[len(r)-400:]) // o fim da fala do professor costuma ser a pergunta
	}
	if utterance == "" {
		return teacher
	}
	return teacher + "\n" + utterance
}

// UsefulWords conta as palavras que dizem algo sobre o assunto (sem
// "yes", "the", "I", "don't"...).
func UsefulWords(s string) int {
	n := 0
	for _, p := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\''
	}) {
		p = strings.Trim(p, "'")
		if len([]rune(p)) > 2 && !empty[p] {
			n++
		}
	}
	return n
}

var empty = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`yes yeah yep yup nope okay sure thanks thank please sorry hello bye
		the and but for you your yours are was were not don't doesn't didn't isn't aren't can't won't i'm it's that's
		this that these those there here what when where who why how which with from about into have has had
		just really very well maybe know think guess mean like also too much many more some any all
		our ours his her hers its they them their him she will would could should can did does done
		been being get got let's lets right good great fine cool nice hmm uhm umm hey wow
		sim não nao obrigado obrigada`) {
		empty[p] = true
	}
}

// selecionar aplica o corte: similaridade mínima, distância até o melhor
// trecho e um trecho só de cada par vizinho do mesmo material (os vizinhos
// repetem 150 caracteres e diriam quase a mesma coisa).
func selectChunks(cands []Candidate, k int, threshold, margin float64) []Candidate {
	if len(cands) == 0 || k <= 0 {
		return nil
	}
	sorted := append([]Candidate(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Score > sorted[j].Score })
	best := sorted[0].Score
	if best < threshold {
		return nil
	}
	var out []Candidate
	for _, c := range sorted {
		if c.Score < threshold || c.Score < best-margin {
			break
		}
		neighbor := false
		for _, o := range out {
			if o.Material == c.Material && abs(o.Order-c.Order) == 1 {
				neighbor = true
				break
			}
		}
		if neighbor {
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
