package conhecimento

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

// Calibrar o RAG é achar os números da busca (limiar e margem) que trazem o
// material certo quando a conversa é sobre ele e nada quando não é. Cada
// modelo de embeddings tem a sua escala de similaridade, então o número certo
// só sai medindo com exemplos.
//
// Um exemplo é uma fala do aluno (e, se quiser, a fala do professor antes
// dela), com o material que deveria aparecer ou vazio se nada deveria.

// Exemplo de calibração.
type Exemplo struct {
	Professor string `json:"professor,omitempty"` // a fala do professor antes (opcional)
	Fala      string `json:"fala"`
	Material  string `json:"material"` // nome do material esperado; "" = nenhum material deveria aparecer
}

// Relatorio é o resultado de uma calibração.
type Relatorio struct {
	Antes       Ajustes // números em uso antes
	AcertoAntes float64
	Escolhido   Ajustes
	Positivos   int // exemplos que esperam um material
	Negativos   int // exemplos que não esperam nada
	Tabela      []Linha
	// Similaridade do material certo nos positivos e do melhor trecho nos
	// negativos: se as duas faixas se sobrepõem muito, o modelo de embeddings
	// não separa bem os seus materiais.
	ScoresPositivos []float64
	ScoresNegativos []float64
	Errados         []Errado // exemplos que continuam errados com os números escolhidos
}

// Linha é o resultado de um par (limiar, margem).
type Linha struct {
	Limiar, Margem float64
	Acerto         float64 // F0,5: precisão pesa o dobro da cobertura
	Precisao       float64 // dos trechos que vieram, quantos eram do material certo
	Cobertura      float64 // dos positivos, em quantos o material certo veio
	Falsos         int     // negativos que trouxeram algo
}

// Errado é um exemplo que a busca ainda erra.
type Errado struct {
	Exemplo
	Veio []string // materiais que vieram
}

const trechosPorBusca = 3 // quantos trechos o tutor pede

// Calibrar mede a busca com os exemplos e escolhe o limiar e a margem.
// Não salva nada: use SalvarAjustes com rel.Escolhido.
func (b *Base) Calibrar(ctx context.Context, exemplos []Exemplo) (Relatorio, error) {
	var rel Relatorio
	if len(b.Materiais()) == 0 {
		return rel, errors.New("não há materiais: coloque arquivos na pasta de materiais antes de calibrar")
	}
	nomes := b.nomes()
	type medido struct {
		ex    Exemplo
		cands []Candidato
	}
	var medidos []medido
	for _, ex := range exemplos {
		if strings.TrimSpace(ex.Fala) == "" && strings.TrimSpace(ex.Professor) == "" {
			continue
		}
		cands, err := b.Candidatos(ctx, MontarConsulta(ex.Professor, ex.Fala), candidatosMin)
		if err != nil {
			return rel, err
		}
		medidos = append(medidos, medido{ex, cands})
		if ex.Material != "" {
			rel.Positivos++
			melhor := 0.0
			for _, c := range cands {
				if nomes[c.Material] == ex.Material {
					melhor = c.Score
					break
				}
			}
			rel.ScoresPositivos = append(rel.ScoresPositivos, melhor)
		} else {
			rel.Negativos++
			melhor := 0.0
			if len(cands) > 0 {
				melhor = cands[0].Score
			}
			rel.ScoresNegativos = append(rel.ScoresNegativos, melhor)
		}
	}
	if rel.Positivos < 3 || rel.Negativos < 3 {
		return rel, fmt.Errorf("poucos exemplos (%d com material e %d sem): são precisos pelo menos 3 de cada", rel.Positivos, rel.Negativos)
	}

	avaliar := func(limiar, margem float64) (Linha, []Errado) {
		l := Linha{Limiar: limiar, Margem: margem}
		var vp, fp, fn int
		var errados []Errado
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
				l.Falsos++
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
				errados = append(errados, Errado{Exemplo: m.ex, Veio: unicos(veio)})
			}
		}
		if vp+fp > 0 {
			l.Precisao = float64(vp) / float64(vp+fp)
		}
		if vp+fn > 0 {
			l.Cobertura = float64(vp) / float64(vp+fn)
		}
		const beta2 = 0.25 // β = 0,5
		if d := beta2*l.Precisao + l.Cobertura; d > 0 {
			l.Acerto = (1 + beta2) * l.Precisao * l.Cobertura / d
		}
		return l, errados
	}

	rel.Antes, _ = b.Ajustes()
	antes, _ := avaliar(rel.Antes.Limiar, rel.Antes.Margem)
	rel.AcertoAntes = antes.Acerto

	var melhor Linha
	melhor.Acerto = -1
	for _, margem := range []float64{0.05, 0.08, 0.10, 0.15, 0.20, 1} {
		for l := 0.25; l <= 0.901; l += 0.01 {
			limiar := math.Round(l*100) / 100
			linha, _ := avaliar(limiar, margem)
			rel.Tabela = append(rel.Tabela, linha)
			// Empate: fica o limiar mais alto (traz menos lixo) e a margem menor.
			if linha.Acerto > melhor.Acerto+1e-9 ||
				(math.Abs(linha.Acerto-melhor.Acerto) <= 1e-9 && (limiar > melhor.Limiar || (limiar == melhor.Limiar && margem < melhor.Margem))) {
				melhor = linha
			}
		}
	}
	_, rel.Errados = avaliar(melhor.Limiar, melhor.Margem)
	rel.Escolhido = Ajustes{
		Modelo: b.emb.Model(), Limiar: melhor.Limiar, Margem: melhor.Margem,
		Calibrado: time.Now().UTC().Truncate(time.Second), Exemplos: len(medidos), Acerto: melhor.Acerto,
	}
	return rel, nil
}

// Melhores devolve as n melhores linhas da tabela (para mostrar).
func (r Relatorio) Melhores(n int) []Linha {
	t := append([]Linha(nil), r.Tabela...)
	sort.SliceStable(t, func(i, j int) bool {
		if t[i].Acerto != t[j].Acerto {
			return t[i].Acerto > t[j].Acerto
		}
		return t[i].Limiar > t[j].Limiar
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

// Falas vazias de assunto, que nunca deveriam trazer material sozinhas.
var falasVazias = []string{"Yes.", "I don't know.", "Okay, thanks!", "Can you repeat that, please?", "Hmm, let me think."}

// GerarExemplos usa o LLM para escrever exemplos a partir dos materiais:
// falas que deveriam achar cada material e falas que não deveriam achar
// nada. É um ponto de partida: edite o arquivo e acrescente falas reais suas.
func (b *Base) GerarExemplos(ctx context.Context, porMaterial int, progresso func(string)) ([]Exemplo, error) {
	materiais := b.Materiais()
	if len(materiais) == 0 {
		return nil, errors.New("não há materiais para gerar exemplos")
	}
	if porMaterial <= 0 {
		porMaterial = 6
	}
	trechos, err := b.arm.Trechos(ctx)
	if err != nil {
		return nil, err
	}
	inicio := map[string]string{}
	for _, t := range trechos {
		if t.Ordem <= 1 && len(inicio[t.Material]) < 1500 {
			inicio[t.Material] += t.Texto + "\n"
		}
	}

	var out []Exemplo
	var temas []string
	for i, m := range materiais {
		if i >= 15 {
			break // o suficiente para calibrar
		}
		if progresso != nil {
			progresso(fmt.Sprintf("escrevendo exemplos para %s", m.Nome))
		}
		temas = append(temas, fmt.Sprintf("- %s: %s", m.Nome, m.Resumo))
		resp, err := b.llm.ChatJSON(ctx, []llm.Message{
			{Role: "system", Content: fmt.Sprintf(promptExemplosMaterial, m.Nome, m.Resumo, strings.Join(primeiras(m.Palavras, 20), ", "), corta(inicio[m.ID], 1500))},
			{Role: "user", Content: "Write the test data now."},
		})
		if err != nil {
			return nil, fmt.Errorf("gerando exemplos para %s: %w", m.Nome, err)
		}
		var r struct {
			Falas  []string  `json:"falas"`
			Trocas []Exemplo `json:"trocas"`
		}
		if json.Unmarshal([]byte(soObjeto(resp)), &r) != nil {
			continue
		}
		n := 0
		for _, f := range r.Falas {
			if f = strings.TrimSpace(f); f != "" && n < porMaterial {
				out = append(out, Exemplo{Fala: f, Material: m.Nome})
				n++
			}
		}
		for _, t := range r.Trocas {
			if strings.TrimSpace(t.Professor) != "" && strings.TrimSpace(t.Fala) != "" && n < porMaterial {
				out = append(out, Exemplo{Professor: strings.TrimSpace(t.Professor), Fala: strings.TrimSpace(t.Fala), Material: m.Nome})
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
		Falas []string `json:"falas"`
	}
	_ = json.Unmarshal([]byte(soObjeto(resp)), &fora)
	for _, f := range fora.Falas {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, Exemplo{Fala: f})
		}
	}
	for _, f := range falasVazias {
		out = append(out, Exemplo{Fala: f})
	}
	return out, nil
}

func soObjeto(s string) string {
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
