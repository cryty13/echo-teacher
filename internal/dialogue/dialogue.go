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
	StreamFree(ctx context.Context, msgs []llm.Message, temperature float64, maxTokens int, onDelta func(string)) (string, error)
}

// Character é quem fala no diálogo.
type Character struct {
	Name   string `json:"nome"`
	Role   string `json:"papel"`
	Gender string `json:"genero"` // "f", "m" ou ""
	Voice  string `json:"voz"`    // voz do Kokoro
}

// Utterance é uma linha do diálogo.
type Utterance struct {
	Index int    `json:"indice"`
	Who   string `json:"quem"`
	Text  string `json:"texto"`
}

// Script é o diálogo inteiro até agora.
type Script struct {
	mu sync.Mutex // as falas chegam numa goroutine e a voz é gerada em outra

	Topic      string      `json:"tema"`
	Level      string      `json:"nivel"`
	Cast       []Character `json:"elenco"`
	Utterances []Utterance `json:"falas"`

	lines int
}

// Request é o que o aluno escolheu.
type Request struct {
	Topic string // pode ser em português
	Level string // "iniciante", "intermediário", "avançado" ou o perfil do aluno
	Lines int    // quantas falas (padrão 12)
}

const promptNew = `You write realistic English dialogues for a Brazilian student to LISTEN to and learn from.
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

const promptContinue = `You write realistic English dialogues for a Brazilian student to LISTEN to and learn from.
Topic: %s
Student level: %s
Cast: %s
Here is the conversation so far:
%s

Continue this same conversation with %d more lines, alternating speakers, moving it forward naturally (do not repeat what was said). If it is near a natural end, wrap it up.
Same rules: real spoken English for the level, 1 to 3 sentences per line, at most 35 words, no narration, no markdown.
Output ONLY the new lines, in the format:
FirstName: line`

// Generate escreve um diálogo novo, chamando onCast quando souber quem fala e
// onLine a cada fala completa.
func Generate(ctx context.Context, l Streamer, p Request, onCast func([]Character), onLine func(Utterance)) (*Script, error) {
	r, err := New(p)
	if err != nil {
		return nil, err
	}
	return r, r.Start(ctx, l, onCast, onLine)
}

// New prepara um roteiro vazio (para quem precisa dele antes das falas chegarem).
func New(p Request) (*Script, error) {
	p.Topic = strings.TrimSpace(p.Topic)
	if p.Topic == "" {
		return nil, errors.New("escolha um tema")
	}
	if p.Lines <= 0 {
		p.Lines = 12
	}
	return &Script{Topic: p.Topic, Level: levelOrDefault(p.Level), lines: min(p.Lines, 30)}, nil
}

// Start escreve as primeiras falas do roteiro criado por Novo.
func (r *Script) Start(ctx context.Context, l Streamer, onCast func([]Character), onLine func(Utterance)) error {
	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptNew, r.Topic, r.Level, r.lines)},
		{Role: "user", Content: "Write the dialogue now."},
	}
	return r.write(ctx, l, msgs, r.lines, onCast, onLine)
}

// Continue acrescenta mais falas ao mesmo diálogo.
func (r *Script) Continue(ctx context.Context, l Streamer, lines int, onLine func(Utterance)) error {
	msgs, err := r.continueMessages(lines)
	if err != nil {
		return err
	}
	if lines <= 0 {
		lines = 8
	}
	return r.write(ctx, l, msgs, min(lines, 30), nil, onLine)
}

func (r *Script) continueMessages(lines int) ([]llm.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.Utterances) == 0 {
		return nil, errors.New("ainda não há diálogo para continuar")
	}
	if lines <= 0 {
		lines = 8
	}
	lines = min(lines, 30)
	var cast []string
	for _, p := range r.Cast {
		cast = append(cast, fmt.Sprintf("%s (%s)", p.Name, p.Role))
	}
	var upTo []string
	for _, f := range r.Utterances[max(0, len(r.Utterances)-24):] {
		upTo = append(upTo, f.Who+": "+f.Text)
	}
	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptContinue, r.Topic, r.Level, strings.Join(cast, " | "), strings.Join(upTo, "\n"), lines)},
		{Role: "user", Content: "Continue the dialogue now."},
	}
	return msgs, nil
}

// escrever lê o streaming linha a linha e transforma em elenco e falas.
func (r *Script) write(ctx context.Context, l Streamer, msgs []llm.Message, lines int, onCast func([]Character), onLine func(Utterance)) error {
	added := 0
	r.mu.Lock()
	castSent := len(r.Cast) > 0
	r.mu.Unlock()
	notify := func() {
		r.mu.Lock()
		cast := append([]Character(nil), r.Cast...)
		r.mu.Unlock()
		if !castSent && len(cast) > 0 {
			castSent = true
			if onCast != nil {
				onCast(cast)
			}
		}
	}
	var line strings.Builder
	closeFn := func() {
		text := line.String()
		line.Reset()
		if added >= lines {
			return
		}
		r.mu.Lock()
		if cast, ok := parseCast(text); ok && len(r.Cast) == 0 {
			r.Cast = cast
			r.mu.Unlock()
			notify()
			return
		}
		who, utterance, ok := r.parseLine(text)
		if !ok {
			r.mu.Unlock()
			return
		}
		f := Utterance{Index: len(r.Utterances), Who: who, Text: utterance}
		r.Utterances = append(r.Utterances, f)
		r.mu.Unlock()
		notify() // sem a linha CAST, o elenco nasce das próprias falas
		added++
		if onLine != nil {
			onLine(f)
		}
	}
	// ~60 tokens por fala, com folga
	_, err := l.StreamFree(ctx, msgs, 0.8, 80*lines+60, func(p string) {
		for _, c := range p {
			if c == '\n' {
				closeFn()
				continue
			}
			line.WriteRune(c)
		}
	})
	closeFn()
	if added > 0 && ctx.Err() == nil {
		return nil // o que veio já serve, mesmo se o fim deu erro
	}
	if err != nil {
		return err
	}
	return errors.New("o modelo não escreveu o diálogo no formato esperado; tente de novo")
}

var (
	reCast = regexp.MustCompile(`^\s*([^()|]+?)\s*\(([^)]*)\)\s*$`)
	reLine = regexp.MustCompile(`^\s*[*_]*([A-Za-zÀ-ÿ][A-Za-zÀ-ÿ.' -]{0,30}?)[*_]*\s*:\s*[*_]*\s*(.+)$`)
)

// parseCast entende "CAST: Sarah (interviewer, woman) | Lucas (candidate, man)".
func parseCast(line string) ([]Character, bool) {
	line = strings.Trim(strings.TrimSpace(line), "*_")
	i := strings.Index(strings.ToUpper(line), "CAST")
	if i < 0 || i > 3 {
		return nil, false
	}
	rest := line[i+4:]
	rest = strings.TrimLeft(rest, "*_: ")
	var out []Character
	for _, part := range strings.Split(rest, "|") {
		m := reCast.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			continue
		}
		p := Character{Name: strings.TrimSpace(m[1])}
		for _, d := range strings.Split(m[2], ",") {
			d = strings.TrimSpace(d)
			switch strings.ToLower(d) {
			case "woman", "female", "f", "girl":
				p.Gender = "f"
			case "man", "male", "m", "boy":
				p.Gender = "m"
			default:
				if p.Role == "" {
					p.Role = d
				}
			}
		}
		out = append(out, p)
	}
	if len(out) < 2 {
		return nil, false
	}
	return pickVoices(out[:2]), true
}

// parseLine entende "Sarah: Hi there." (e variações com markdown).
func (r *Script) parseLine(line string) (string, string, bool) {
	m := reLine.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", "", false
	}
	who, utterance := strings.TrimSpace(m[1]), strings.Trim(strings.TrimSpace(m[2]), `"“”*_ `)
	if utterance == "" || strings.EqualFold(who, "cast") {
		return "", "", false
	}
	for _, p := range r.Cast {
		if strings.EqualFold(p.Name, who) || strings.EqualFold(strings.Fields(p.Name)[0], strings.Fields(who)[0]) {
			return p.Name, utterance, true
		}
	}
	if len(r.Cast) >= 2 {
		return "", "", false // alguém de fora do elenco: ignora
	}
	// Sem a linha CAST: o elenco nasce das falas (mulher e homem, para as vozes variarem).
	g := "f"
	if len(r.Cast) == 1 && r.Cast[0].Gender == "f" {
		g = "m"
	}
	r.Cast = pickVoices(append(r.Cast, Character{Name: who, Gender: g}))
	return who, utterance, true
}

// pickVoices dá uma voz do Kokoro diferente para cada personagem.
func pickVoices(cast []Character) []Character {
	female := []string{"af_heart", "bf_emma"}
	male := []string{"am_michael", "bm_george"}
	var f, m int
	for i := range cast {
		switch {
		case cast[i].Gender == "m" || (cast[i].Gender == "" && i%2 == 1):
			cast[i].Voice = male[m%len(male)]
			m++
		default:
			cast[i].Voice = female[f%len(female)]
			f++
		}
	}
	return cast
}

func levelOrDefault(n string) string {
	if strings.TrimSpace(n) == "" {
		return "intermediate (B1)"
	}
	return n
}

// Voice devolve a voz de quem fala.
func (r *Script) Voice(who string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.Cast {
		if p.Name == who {
			return p.Voice
		}
	}
	return "af_heart"
}

// Utterance devolve a fala de número i.
func (r *Script) Utterance(i int) (Utterance, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.Utterances) {
		return Utterance{}, false
	}
	return r.Utterances[i], true
}

// Total diz quantas falas já existem.
func (r *Script) Total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.Utterances)
}
