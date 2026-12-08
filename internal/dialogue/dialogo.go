// Package dialogo escreve diálogos em inglês para o aluno só OUVIR e ler:
// ele dá um tema ("entrevista de emprego de TI") e dois personagens encenam a
// conversa, cada um com a sua voz.
//
// O roteiro vem do LLM em streaming, uma fala por linha, para a primeira voz
// começar enquanto o resto ainda está sendo escrito:
//
//	CAST: Sarah (interviewer, woman) | Lucas (candidate, man)
//	Sarah: Hi Lucas, thanks for coming in today.
//	Lucas: Thanks for having me!
package dialogue

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/cryty13/echo-teacher/internal/llm"
)

// Streamer é o que o diálogo precisa do LLM.
type Streamer interface {
	StreamLivre(ctx context.Context, msgs []llm.Message, temperature float64, maxTokens int, onDelta func(string)) (string, error)
}

// Personagem é quem fala no diálogo.
type Personagem struct {
	Nome   string `json:"nome"`
	Papel  string `json:"papel"`
	Genero string `json:"genero"` // "f", "m" ou ""
	Voz    string `json:"voz"`    // voz do Kokoro
}

// Fala é uma linha do diálogo.
type Fala struct {
	Indice int    `json:"indice"`
	Quem   string `json:"quem"`
	Texto  string `json:"texto"`
}

// Roteiro é o diálogo inteiro até agora.
type Roteiro struct {
	mu sync.Mutex // as falas chegam numa goroutine e a voz é gerada em outra

	Tema   string       `json:"tema"`
	Nivel  string       `json:"nivel"`
	Elenco []Personagem `json:"elenco"`
	Falas  []Fala       `json:"falas"`

	linhas int
}

// Pedido é o que o aluno escolheu.
type Pedido struct {
	Tema   string // pode ser em português
	Nivel  string // "iniciante", "intermediário", "avançado" ou o perfil do aluno
	Linhas int    // quantas falas (padrão 12)
}

const promptNovo = `You write realistic English dialogues for a Brazilian student to LISTEN to and learn from.
Topic (it may be written in Portuguese): %s
Student level: %s
Write a natural spoken conversation between 2 people about this topic, with %d lines in total, alternating speakers.
Rules:
- real spoken English for this level, with useful expressions people actually use in this situation;
- each line has 1 to 3 sentences and at most 35 words;
- realistic, specific details (names, companies, technologies, numbers, places);
- no narration, no stage directions, no markdown, no translation.
Output format, exactly (the first line is the cast, with role and woman/man):
CAST: FirstName (role, woman) | FirstName (role, man)
FirstName: line
FirstName: line`

const promptContinuar = `You write realistic English dialogues for a Brazilian student to LISTEN to and learn from.
Topic: %s
Student level: %s
Cast: %s
Here is the conversation so far:
%s

Continue this same conversation with %d more lines, alternating speakers, moving it forward naturally (do not repeat what was said). If it is near a natural end, wrap it up.
Same rules: real spoken English for the level, 1 to 3 sentences per line, at most 35 words, no narration, no markdown.
Output ONLY the new lines, in the format:
FirstName: line`

// Gerar escreve um diálogo novo, chamando aoElenco quando souber quem fala e
// aoFalar a cada fala completa.
func Gerar(ctx context.Context, l Streamer, p Pedido, aoElenco func([]Personagem), aoFalar func(Fala)) (*Roteiro, error) {
	r, err := Novo(p)
	if err != nil {
		return nil, err
	}
	return r, r.Comecar(ctx, l, aoElenco, aoFalar)
}

// Novo prepara um roteiro vazio (para quem precisa dele antes das falas chegarem).
func Novo(p Pedido) (*Roteiro, error) {
	p.Tema = strings.TrimSpace(p.Tema)
	if p.Tema == "" {
		return nil, errors.New("escolha um tema")
	}
	if p.Linhas <= 0 {
		p.Linhas = 12
	}
	return &Roteiro{Tema: p.Tema, Nivel: nivelOuPadrao(p.Nivel), linhas: min(p.Linhas, 30)}, nil
}

// Comecar escreve as primeiras falas do roteiro criado por Novo.
func (r *Roteiro) Comecar(ctx context.Context, l Streamer, aoElenco func([]Personagem), aoFalar func(Fala)) error {
	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptNovo, r.Tema, r.Nivel, r.linhas)},
		{Role: "user", Content: "Write the dialogue now."},
	}
	return r.escrever(ctx, l, msgs, r.linhas, aoElenco, aoFalar)
}

// Continuar acrescenta mais falas ao mesmo diálogo.
func (r *Roteiro) Continuar(ctx context.Context, l Streamer, linhas int, aoFalar func(Fala)) error {
	msgs, err := r.pedidoContinuar(linhas)
	if err != nil {
		return err
	}
	if linhas <= 0 {
		linhas = 8
	}
	return r.escrever(ctx, l, msgs, min(linhas, 30), nil, aoFalar)
}

func (r *Roteiro) pedidoContinuar(linhas int) ([]llm.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.Falas) == 0 {
		return nil, errors.New("ainda não há diálogo para continuar")
	}
	if linhas <= 0 {
		linhas = 8
	}
	linhas = min(linhas, 30)
	var elenco []string
	for _, p := range r.Elenco {
		elenco = append(elenco, fmt.Sprintf("%s (%s)", p.Nome, p.Papel))
	}
	var ate []string
	for _, f := range r.Falas[max(0, len(r.Falas)-24):] {
		ate = append(ate, f.Quem+": "+f.Texto)
	}
	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptContinuar, r.Tema, r.Nivel, strings.Join(elenco, " | "), strings.Join(ate, "\n"), linhas)},
		{Role: "user", Content: "Continue the dialogue now."},
	}
	return msgs, nil
}

// escrever lê o streaming linha a linha e transforma em elenco e falas.
func (r *Roteiro) escrever(ctx context.Context, l Streamer, msgs []llm.Message, linhas int, aoElenco func([]Personagem), aoFalar func(Fala)) error {
	novas := 0
	r.mu.Lock()
	avisouElenco := len(r.Elenco) > 0
	r.mu.Unlock()
	avisar := func() {
		r.mu.Lock()
		elenco := append([]Personagem(nil), r.Elenco...)
		r.mu.Unlock()
		if !avisouElenco && len(elenco) > 0 {
			avisouElenco = true
			if aoElenco != nil {
				aoElenco(elenco)
			}
		}
	}
	var linha strings.Builder
	fechar := func() {
		texto := linha.String()
		linha.Reset()
		if novas >= linhas {
			return
		}
		r.mu.Lock()
		if elenco, ok := lerElenco(texto); ok && len(r.Elenco) == 0 {
			r.Elenco = elenco
			r.mu.Unlock()
			avisar()
			return
		}
		quem, fala, ok := r.lerFala(texto)
		if !ok {
			r.mu.Unlock()
			return
		}
		f := Fala{Indice: len(r.Falas), Quem: quem, Texto: fala}
		r.Falas = append(r.Falas, f)
		r.mu.Unlock()
		avisar() // sem a linha CAST, o elenco nasce das próprias falas
		novas++
		if aoFalar != nil {
			aoFalar(f)
		}
	}
	// ~60 tokens por fala, com folga
	_, err := l.StreamLivre(ctx, msgs, 0.8, 80*linhas+60, func(p string) {
		for _, c := range p {
			if c == '\n' {
				fechar()
				continue
			}
			linha.WriteRune(c)
		}
	})
	fechar()
	if novas > 0 && ctx.Err() == nil {
		return nil // o que veio já serve, mesmo se o fim deu erro
	}
	if err != nil {
		return err
	}
	return errors.New("o modelo não escreveu o diálogo no formato esperado; tente de novo")
}

var (
	reElenco = regexp.MustCompile(`^\s*([^()|]+?)\s*\(([^)]*)\)\s*$`)
	reFala   = regexp.MustCompile(`^\s*[*_]*([A-Za-zÀ-ÿ][A-Za-zÀ-ÿ.' -]{0,30}?)[*_]*\s*:\s*[*_]*\s*(.+)$`)
)

// lerElenco entende "CAST: Sarah (interviewer, woman) | Lucas (candidate, man)".
func lerElenco(linha string) ([]Personagem, bool) {
	linha = strings.Trim(strings.TrimSpace(linha), "*_")
	i := strings.Index(strings.ToUpper(linha), "CAST")
	if i < 0 || i > 3 {
		return nil, false
	}
	resto := linha[i+4:]
	resto = strings.TrimLeft(resto, "*_: ")
	var out []Personagem
	for _, parte := range strings.Split(resto, "|") {
		m := reElenco.FindStringSubmatch(strings.TrimSpace(parte))
		if m == nil {
			continue
		}
		p := Personagem{Nome: strings.TrimSpace(m[1])}
		for _, d := range strings.Split(m[2], ",") {
			d = strings.TrimSpace(d)
			switch strings.ToLower(d) {
			case "woman", "female", "f", "girl":
				p.Genero = "f"
			case "man", "male", "m", "boy":
				p.Genero = "m"
			default:
				if p.Papel == "" {
					p.Papel = d
				}
			}
		}
		out = append(out, p)
	}
	if len(out) < 2 {
		return nil, false
	}
	return escolherVozes(out[:2]), true
}

// lerFala entende "Sarah: Hi there." (e variações com markdown).
func (r *Roteiro) lerFala(linha string) (string, string, bool) {
	m := reFala.FindStringSubmatch(strings.TrimSpace(linha))
	if m == nil {
		return "", "", false
	}
	quem, fala := strings.TrimSpace(m[1]), strings.Trim(strings.TrimSpace(m[2]), `"“”*_ `)
	if fala == "" || strings.EqualFold(quem, "cast") {
		return "", "", false
	}
	for _, p := range r.Elenco {
		if strings.EqualFold(p.Nome, quem) || strings.EqualFold(strings.Fields(p.Nome)[0], strings.Fields(quem)[0]) {
			return p.Nome, fala, true
		}
	}
	if len(r.Elenco) >= 2 {
		return "", "", false // alguém de fora do elenco: ignora
	}
	// Sem a linha CAST: o elenco nasce das falas (mulher e homem, para as vozes variarem).
	g := "f"
	if len(r.Elenco) == 1 && r.Elenco[0].Genero == "f" {
		g = "m"
	}
	r.Elenco = escolherVozes(append(r.Elenco, Personagem{Nome: quem, Genero: g}))
	return quem, fala, true
}

// escolherVozes dá uma voz do Kokoro diferente para cada personagem.
func escolherVozes(elenco []Personagem) []Personagem {
	femininas := []string{"af_heart", "bf_emma"}
	masculinas := []string{"am_michael", "bm_george"}
	var f, m int
	for i := range elenco {
		switch {
		case elenco[i].Genero == "m" || (elenco[i].Genero == "" && i%2 == 1):
			elenco[i].Voz = masculinas[m%len(masculinas)]
			m++
		default:
			elenco[i].Voz = femininas[f%len(femininas)]
			f++
		}
	}
	return elenco
}

func nivelOuPadrao(n string) string {
	if strings.TrimSpace(n) == "" {
		return "intermediate (B1)"
	}
	return n
}

// Voz devolve a voz de quem fala.
func (r *Roteiro) Voz(quem string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.Elenco {
		if p.Nome == quem {
			return p.Voz
		}
	}
	return "af_heart"
}

// Fala devolve a fala de número i.
func (r *Roteiro) Fala(i int) (Fala, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.Falas) {
		return Fala{}, false
	}
	return r.Falas[i], true
}

// Total diz quantas falas já existem.
func (r *Roteiro) Total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.Falas)
}
