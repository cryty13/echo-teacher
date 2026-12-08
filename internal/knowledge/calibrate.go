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

const chunksPerSearch = 3 // quantos trechos o tutor pede

// Calibrate mede a busca com os exemplos e escolhe o limiar e a margem.
// Não salva nada: use SaveTuning com rel.Escolhido.
func (b *Base) Calibrate(ctx context.Context, examples []Example) (Report, error) {
	var rel Report
	if len(b.Materials()) == 0 {
		return rel, errors.New("não há materiais: coloque arquivos na pasta de materiais antes de calibrar")
	}
	names := b.names()
	type measured struct {
		ex    Example
		cands []Candidate
	}
	var measuredList []measured
	for _, ex := range examples {
		if strings.TrimSpace(ex.Utterance) == "" && strings.TrimSpace(ex.Teacher) == "" {
			continue
		}
		cands, err := b.Candidates(ctx, BuildQuery(ex.Teacher, ex.Utterance), minCandidates)
		if err != nil {
			return rel, err
		}
		measuredList = append(measuredList, measured{ex, cands})
		if ex.Material != "" {
			rel.Positives++
			best := 0.0
			for _, c := range cands {
				if names[c.Material] == ex.Material {
					best = c.Score
					break
				}
			}
			rel.PositiveScores = append(rel.PositiveScores, best)
		} else {
			rel.Negatives++
			best := 0.0
			if len(cands) > 0 {
				best = cands[0].Score
			}
			rel.NegativeScores = append(rel.NegativeScores, best)
		}
	}
	if rel.Positives < 3 || rel.Negatives < 3 {
		return rel, fmt.Errorf("poucos exemplos (%d com material e %d sem): são precisos pelo menos 3 de cada", rel.Positives, rel.Negatives)
	}

	evaluate := func(threshold, margin float64) (Row, []Wrong) {
		l := Row{Threshold: threshold, Margin: margin}
		var vp, fp, fn int
		var wrongOnes []Wrong
		for _, m := range measuredList {
			sel := selectChunks(m.cands, chunksPerSearch, threshold, margin)
			var got []string
			right := false
			for _, c := range sel {
				n := names[c.Material]
				got = append(got, n)
				if n == m.ex.Material {
					right = true
				}
			}
			switch {
			case m.ex.Material == "" && len(sel) > 0:
				fp++
				l.FalsePositives++
			case m.ex.Material == "":
				// certo: nada veio
			case right:
				vp++
			default:
				fn++
				if len(sel) > 0 {
					fp++ // veio material, mas o errado
				}
			}
			if (m.ex.Material == "" && len(sel) > 0) || (m.ex.Material != "" && !right) {
				wrongOnes = append(wrongOnes, Wrong{Example: m.ex, Got: unique(got)})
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
		return l, wrongOnes
	}

	rel.Before, _ = b.Tuning()
	before, _ := evaluate(rel.Before.Threshold, rel.Before.Margin)
	rel.AccuracyBefore = before.Accuracy

	var best Row
	best.Accuracy = -1
	for _, margin := range []float64{0.05, 0.08, 0.10, 0.15, 0.20, 1} {
		for l := 0.25; l <= 0.901; l += 0.01 {
			threshold := math.Round(l*100) / 100
			line, _ := evaluate(threshold, margin)
			rel.Table = append(rel.Table, line)
			// Empate: fica o limiar mais alto (traz menos lixo) e a margem menor.
			if line.Accuracy > best.Accuracy+1e-9 ||
				(math.Abs(line.Accuracy-best.Accuracy) <= 1e-9 && (threshold > best.Threshold || (threshold == best.Threshold && margin < best.Margin))) {
				best = line
			}
		}
	}
	_, rel.StillWrong = evaluate(best.Threshold, best.Margin)
	rel.Chosen = Tuning{
		Model: b.emb.Model(), Threshold: best.Threshold, Margin: best.Margin,
		CalibratedAt: time.Now().UTC().Truncate(time.Second), Examples: len(measuredList), Accuracy: best.Accuracy,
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

func unique(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// ---------------------------------------------------------------- exemplos automáticos

const promptExamplesMaterial = `You create test data for the search system of an English tutor app.
A Brazilian student learning English has studied this material:
Name: %s
Summary: %s
Key words: %s
Excerpt:
%s

1) Write 4 different things the student might SAY during a spoken English lesson that relate to this material (its topic, grammar or vocabulary), in natural spoken English, 6 to 20 words each. Two should be direct and two indirect (they use the vocabulary or grammar without naming the topic).
2) Write 2 short exchanges where the teacher says something clearly about this material's topic and the student answers with only 1 to 4 words (like "Yes, I did" or "Not really").
Reply ONLY with JSON: {"falas": ["...", "...", "...", "..."], "trocas": [{"professor": "...", "fala": "..."}, {"professor": "...", "fala": "..."}]}`

const promptExamplesOutside = `You create test data for the search system of an English tutor app.
A Brazilian student has studied ONLY these topics:
%s

Write 8 different things the student might say in a spoken English lesson that have NOTHING to do with any of these topics (other subjects of daily life, work, hobbies, weather, plans...), 6 to 20 words each.
Reply ONLY with JSON: {"falas": ["...", "..."]}`

// Utterances vazias de assunto, que nunca deveriam trazer material sozinhas.
var emptyUtterances = []string{"Yes.", "I don't know.", "Okay, thanks!", "Can you repeat that, please?", "Hmm, let me think."}

// GenerateExamples usa o LLM para escrever exemplos a partir dos materiais:
// falas que deveriam achar cada material e falas que não deveriam achar
// nada. É um ponto de partida: edite o arquivo e acrescente falas reais suas.
func (b *Base) GenerateExamples(ctx context.Context, perMaterial int, progress func(string)) ([]Example, error) {
	materials := b.Materials()
	if len(materials) == 0 {
		return nil, errors.New("não há materiais para gerar exemplos")
	}
	if perMaterial <= 0 {
		perMaterial = 6
	}
	chunks, err := b.arm.Chunks(ctx)
	if err != nil {
		return nil, err
	}
	start := map[string]string{}
	for _, t := range chunks {
		if t.Order <= 1 && len(start[t.Material]) < 1500 {
			start[t.Material] += t.Text + "\n"
		}
	}

	var out []Example
	var topics []string
	for i, m := range materials {
		if i >= 15 {
			break // o suficiente para calibrar
		}
		if progress != nil {
			progress(fmt.Sprintf("escrevendo exemplos para %s", m.Name))
		}
		topics = append(topics, fmt.Sprintf("- %s: %s", m.Name, m.Summary))
		resp, err := b.llm.ChatJSON(ctx, []llm.Message{
			{Role: "system", Content: fmt.Sprintf(promptExamplesMaterial, m.Name, m.Summary, strings.Join(firstN(m.Words, 20), ", "), truncate(start[m.ID], 1500))},
			{Role: "user", Content: "Write the test data now."},
		})
		if err != nil {
			return nil, fmt.Errorf("gerando exemplos para %s: %w", m.Name, err)
		}
		var r struct {
			Utterances []string  `json:"falas"`
			Swaps      []Example `json:"trocas"`
		}
		if json.Unmarshal([]byte(onlyObject(resp)), &r) != nil {
			continue
		}
		n := 0
		for _, f := range r.Utterances {
			if f = strings.TrimSpace(f); f != "" && n < perMaterial {
				out = append(out, Example{Utterance: f, Material: m.Name})
				n++
			}
		}
		for _, t := range r.Swaps {
			if strings.TrimSpace(t.Teacher) != "" && strings.TrimSpace(t.Utterance) != "" && n < perMaterial {
				out = append(out, Example{Teacher: strings.TrimSpace(t.Teacher), Utterance: strings.TrimSpace(t.Utterance), Material: m.Name})
				n++
			}
		}
	}

	if progress != nil {
		progress("escrevendo falas de outros assuntos")
	}
	resp, err := b.llm.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptExamplesOutside, strings.Join(topics, "\n"))},
		{Role: "user", Content: "Write the test data now."},
	})
	if err != nil {
		return nil, fmt.Errorf("gerando exemplos de outros assuntos: %w", err)
	}
	var outside struct {
		Utterances []string `json:"falas"`
	}
	_ = json.Unmarshal([]byte(onlyObject(resp)), &outside)
	for _, f := range outside.Utterances {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, Example{Utterance: f})
		}
	}
	for _, f := range emptyUtterances {
		out = append(out, Example{Utterance: f})
	}
	return out, nil
}

func onlyObject(s string) string {
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
