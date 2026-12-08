package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
)

// Calibrate o RAG é achar os números da busca (limiar e margem) que trazem o
// material certo quando a conversa é sobre ele e nada quando não é. Cada
// modelo de embeddings tem a sua escala de similaridade, então o número certo
// só sai medindo com exemplos.
//
// Um exemplo é uma fala do aluno (e, se quiser, a fala do professor antes
// dela), com o material que deveria aparecer ou vazio se nada deveria.

// Example de calibração.
type Example struct {
	Teacher   string `json:"professor,omitempty"` // a fala do professor antes (opcional)
	Utterance string `json:"fala"`
	Material  string `json:"material"` // nome do material esperado; "" = nenhum material deveria aparecer
}

// Report é o resultado de uma calibração.
type Report struct {
	Before         Tuning // números em uso antes
	AccuracyBefore float64
	Chosen         Tuning
	Positives      int // exemplos que esperam um material
	Negatives      int // exemplos que não esperam nada
	Table          []Row
	// Similaridade do material certo nos positivos e do melhor trecho nos
	// negativos: se as duas faixas se sobrepõem muito, o modelo de embeddings
	// não separa bem os seus materiais.
	PositiveScores []float64
	NegativeScores []float64
	StillWrong     []Wrong // exemplos que continuam errados com os números escolhidos
}

// Row é o resultado de um par (limiar, margem).
type Row struct {
	Threshold, Margin float64
	Accuracy          float64 // F0,5: precisão pesa o dobro da cobertura
	Precision         float64 // dos trechos que vieram, quantos eram do material certo
	Coverage          float64 // dos positivos, em quantos o material certo veio
	FalsePositives    int     // negativos que trouxeram algo
}

// Wrong é um exemplo que a busca ainda erra.
type Wrong struct {
	Example
	Got []string // materiais que vieram
}

const trechosPorBusca = 3 // quantos trechos o tutor pede

// Calibrate mede a busca com os exemplos e escolhe o limiar e a margem.
// Não salva nada: use SaveTuning com rel.Escolhido.
func (b *Base) Calibrate(ctx context.Context, exemplos []Example) (Report, error) {
	var rel Report
	if len(b.Materials()) == 0 {
		return rel, errors.New("não há materiais: coloque arquivos na pasta de materiais antes de calibrar")
	}
	nomes := b.nomes()
	type medido struct {
		ex    Example
		cands []Candidate
	}
	var medidos []medido
	for _, ex := range exemplos {
		if strings.TrimSpace(ex.Utterance) == "" && strings.TrimSpace(ex.Teacher) == "" {
			continue
		}
		cands, err := b.Candidates(ctx, BuildQuery(ex.Teacher, ex.Utterance), candidatosMin)
		if err != nil {
			return rel, err
		}
		medidos = append(medidos, medido{ex, cands})
		if ex.Material != "" {
			rel.Positives++
			melhor := 0.0
			for _, c := range cands {
				if nomes[c.Material] == ex.Material {
					melhor = c.Score
					break
				}
			}
			rel.PositiveScores = append(rel.PositiveScores, melhor)
		} else {
			rel.Negatives++
			melhor := 0.0
			if len(cands) > 0 {
				melhor = cands[0].Score
			}
			rel.NegativeScores = append(rel.NegativeScores, melhor)
		}
	}
	if rel.Positives < 3 || rel.Negatives < 3 {
		return rel, fmt.Errorf("poucos exemplos (%d com material e %d sem): são precisos pelo menos 3 de cada", rel.Positives, rel.Negatives)
	}

	avaliar := func(limiar, margem float64) (Row, []Wrong) {
		l := Row{Threshold: limiar, Margin: margem}
		var vp, fp, fn int
		var errados []Wrong
		for _, m := range medidos {
			sel := selecionar(m.cands, trechosPorBusca, limiar, margem)
			var veio []string
			certo := false
			for _, c := range sel {
				n := nomes[c.Material]
				veio = append(veio, n)
				if n == m.ex.Material {
					certo = true
				}
			}
			switch {
			case m.ex.Material == "" && len(sel) > 0:
				fp++
				l.FalsePositives++
			case m.ex.Material == "":
				// certo: nada veio
			case certo:
				vp++
			default:
				fn++
				if len(sel) > 0 {
					fp++ // veio material, mas o errado
				}
			}
			if (m.ex.Material == "" && len(sel) > 0) || (m.ex.Material != "" && !certo) {
				errados = append(errados, Wrong{Example: m.ex, Got: unicos(veio)})
			}
		}
		if vp+fp > 0 {
			l.Precision = float64(vp) / float64(vp+fp)
		}
		if vp+fn > 0 {
			l.Coverage = float64(vp) / float64(vp+fn)
		}
		const beta2 = 0.25 // β = 0,5
		if d := beta2*l.Precision + l.Coverage; d > 0 {
			l.Accuracy = (1 + beta2) * l.Precision * l.Coverage / d
		}
		return l, errados
	}

	rel.Before, _ = b.Tuning()
	antes, _ := avaliar(rel.Before.Threshold, rel.Before.Margin)
	rel.AccuracyBefore = antes.Accuracy

	var melhor Row
	melhor.Accuracy = -1
	for _, margem := range []float64{0.05, 0.08, 0.10, 0.15, 0.20, 1} {
		for l := 0.25; l <= 0.901; l += 0.01 {
			limiar := math.Round(l*100) / 100
			linha, _ := avaliar(limiar, margem)
			rel.Table = append(rel.Table, linha)
			// Empate: fica o limiar mais alto (traz menos lixo) e a margem menor.
			if linha.Accuracy > melhor.Accuracy+1e-9 ||
				(math.Abs(linha.Accuracy-melhor.Accuracy) <= 1e-9 && (limiar > melhor.Threshold || (limiar == melhor.Threshold && margem < melhor.Margin))) {
				melhor = linha
			}
		}
	}
	_, rel.StillWrong = avaliar(melhor.Threshold, melhor.Margin)
	rel.Chosen = Tuning{
		Model: b.emb.Model(), Threshold: melhor.Threshold, Margin: melhor.Margin,
		CalibratedAt: time.Now().UTC().Truncate(time.Second), Examples: len(medidos), Accuracy: melhor.Accuracy,
	}
	return rel, nil
}

// Best devolve as n melhores linhas da tabela (para mostrar).
func (r Report) Best(n int) []Row {
	t := append([]Row(nil), r.Table...)
	sort.SliceStable(t, func(i, j int) bool {
		if t[i].Accuracy != t[j].Accuracy {
			return t[i].Accuracy > t[j].Accuracy
		}
		return t[i].Threshold > t[j].Threshold
	})
	if len(t) > n {
		t = t[:n]
	}
	return t
}

func unicos(s []string) []string {
	visto := map[string]bool{}
	var out []string
	for _, x := range s {
		if !visto[x] {
			visto[x] = true
			out = append(out, x)
		}
	}
	return out
}

// ---------------------------------------------------------------- exemplos automáticos

const promptExemplosMaterial = `You create test data for the search system of an English tutor app.
A Brazilian student learning English has studied this material:
Name: %s
Summary: %s
Key words: %s
Excerpt:
%s

1) Write 4 different things the student might SAY during a spoken English lesson that relate to this material (its topic, grammar or vocabulary), in natural spoken English, 6 to 20 words each. Two should be direct and two indirect (they use the vocabulary or grammar without naming the topic).
2) Write 2 short exchanges where the teacher says something clearly about this material's topic and the student answers with only 1 to 4 words (like "Yes, I did" or "Not really").
Reply ONLY with JSON: {"falas": ["...", "...", "...", "..."], "trocas": [{"professor": "...", "fala": "..."}, {"professor": "...", "fala": "..."}]}`

const promptExemplosFora = `You create test data for the search system of an English tutor app.
A Brazilian student has studied ONLY these topics:
%s

Write 8 different things the student might say in a spoken English lesson that have NOTHING to do with any of these topics (other subjects of daily life, work, hobbies, weather, plans...), 6 to 20 words each.
Reply ONLY with JSON: {"falas": ["...", "..."]}`

// Utterances vazias de assunto, que nunca deveriam trazer material sozinhas.
var falasVazias = []string{"Yes.", "I don't know.", "Okay, thanks!", "Can you repeat that, please?", "Hmm, let me think."}

// GenerateExamples usa o LLM para escrever exemplos a partir dos materiais:
// falas que deveriam achar cada material e falas que não deveriam achar
// nada. É um ponto de partida: edite o arquivo e acrescente falas reais suas.
func (b *Base) GenerateExamples(ctx context.Context, porMaterial int, progresso func(string)) ([]Example, error) {
	materiais := b.Materials()
	if len(materiais) == 0 {
		return nil, errors.New("não há materiais para gerar exemplos")
	}
	if porMaterial <= 0 {
		porMaterial = 6
	}
	trechos, err := b.arm.Chunks(ctx)
	if err != nil {
		return nil, err
	}
	inicio := map[string]string{}
	for _, t := range trechos {
		if t.Order <= 1 && len(inicio[t.Material]) < 1500 {
			inicio[t.Material] += t.Text + "\n"
		}
	}

	var out []Example
	var temas []string
	for i, m := range materiais {
		if i >= 15 {
			break // o suficiente para calibrar
		}
		if progresso != nil {
			progresso(fmt.Sprintf("escrevendo exemplos para %s", m.Name))
		}
		temas = append(temas, fmt.Sprintf("- %s: %s", m.Name, m.Summary))
		resp, err := b.llm.ChatJSON(ctx, []llm.Message{
			{Role: "system", Content: fmt.Sprintf(promptExemplosMaterial, m.Name, m.Summary, strings.Join(primeiras(m.Words, 20), ", "), corta(inicio[m.ID], 1500))},
			{Role: "user", Content: "Write the test data now."},
		})
		if err != nil {
			return nil, fmt.Errorf("gerando exemplos para %s: %w", m.Name, err)
		}
		var r struct {
			Utterances []string  `json:"falas"`
			Swaps      []Example `json:"trocas"`
		}
		if json.Unmarshal([]byte(soObjeto(resp)), &r) != nil {
			continue
		}
		n := 0
		for _, f := range r.Utterances {
			if f = strings.TrimSpace(f); f != "" && n < porMaterial {
				out = append(out, Example{Utterance: f, Material: m.Name})
				n++
			}
		}
		for _, t := range r.Swaps {
			if strings.TrimSpace(t.Teacher) != "" && strings.TrimSpace(t.Utterance) != "" && n < porMaterial {
				out = append(out, Example{Teacher: strings.TrimSpace(t.Teacher), Utterance: strings.TrimSpace(t.Utterance), Material: m.Name})
				n++
			}
		}
	}

	if progresso != nil {
		progresso("escrevendo falas de outros assuntos")
	}
	resp, err := b.llm.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptExemplosFora, strings.Join(temas, "\n"))},
		{Role: "user", Content: "Write the test data now."},
	})
	if err != nil {
		return nil, fmt.Errorf("gerando exemplos de outros assuntos: %w", err)
	}
	var fora struct {
		Utterances []string `json:"falas"`
	}
	_ = json.Unmarshal([]byte(soObjeto(resp)), &fora)
	for _, f := range fora.Utterances {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, Example{Utterance: f})
		}
	}
	for _, f := range falasVazias {
		out = append(out, Example{Utterance: f})
	}
	return out, nil
}

func soObjeto(s string) string {
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
