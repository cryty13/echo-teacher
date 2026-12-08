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

// Calibrating the RAG means finding the search numbers (threshold and margin) that bring the
// right material when the conversation is about it and nothing when it is not. Each
// embeddings model has its own similarity scale, so the right number
// only comes from measuring with examples.
//
// An example is something the student says (and, optionally, what the teacher said before
// it), with the material that should show up, or empty when nothing should.

// Example is one calibration example.
type Example struct {
	Teacher   string `json:"professor,omitempty"` // what the teacher said before (optional)
	Utterance string `json:"fala"`
	Material  string `json:"material"` // name of the expected material; "" = no material should show up
}

// Report is the result of a calibration.
type Report struct {
	Before         Tuning // numbers in use before
	AccuracyBefore float64
	Chosen         Tuning
	Positives      int // examples that expect a material
	Negatives      int // examples that expect nothing
	Table          []Row
	// Similarity of the right material in the positives and of the best chunk in the
	// negatives: if the two ranges overlap a lot, the embeddings model
	// does not separate your materials well.
	PositiveScores []float64
	NegativeScores []float64
	StillWrong     []Wrong // examples still wrong with the chosen numbers
}

// Row is the result of one pair (threshold, margin).
type Row struct {
	Threshold, Margin float64
	Accuracy          float64 // F0.5: precision weighs twice as much as coverage
	Precision         float64 // of the chunks that came, how many were from the right material
	Coverage          float64 // of the positives, in how many the right material came
	FalsePositives    int     // negatives that brought something
}

// Wrong is an example the search still gets wrong.
type Wrong struct {
	Example
	Got []string // materials that came
}

const chunksPerSearch = 3 // how many chunks the tutor asks for

// Calibrate measures the search with the examples and chooses the threshold and the margin.
// It stores nothing: use SaveTuning with the Chosen field of the report.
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
				// right: nothing came
			case right:
				vp++
			default:
				fn++
				if len(sel) > 0 {
					fp++ // a material came, but the wrong one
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
		const beta2 = 0.25 // β = 0.5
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
			// Tie: keep the higher threshold (brings less junk) and the smaller margin.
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

// Best returns the n best rows of the table (for display).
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

// ---------------------------------------------------------------- automatic examples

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

// Utterances with no subject, which should never bring a material on their own.
var emptyUtterances = []string{"Yes.", "I don't know.", "Okay, thanks!", "Can you repeat that, please?", "Hmm, let me think."}

// GenerateExamples uses the LLM to write examples from the materials:
// utterances that should find each material and utterances that should find
// nothing. It is a starting point: edit the file and add real utterances of yours.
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
			break // enough to calibrate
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
