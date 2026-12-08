package tutor

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"unicode"

	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/tts"
)

// Mode é um tipo de aula.
type Mode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	instruction string // vai no system prompt enquanto o modo estiver ativo
	opening     string // pedido escondido para o professor começar a atividade
	reminder    string // vai no lembrete de cada rodada

	noCorrection bool // o modo não corrige (é só conversa)
}

var modeOrder = []string{"conversa", "avancado", "tema", "vocabulario", "restaurante", "entrevista", "aeroporto", "hotel", "compras", "medico"}

var modes = map[string]Mode{
	"conversa": {
		ID: "conversa", Name: "Conversa livre", Description: "Bate-papo sobre o que você quiser",
		opening: "Greet the student warmly and ask an easy open question about their day.",
	},
	"avancado": {
		ID: "avancado", Name: "Conversa avançada (sem correção)",
		Description:  "Inglês mais difícil e natural, sem correções: só conversar (e mais rápido)",
		instruction:  "CURRENT ACTIVITY: Advanced conversation practice. Talk like a well-educated native speaker: natural, fluent English at C1 level, with richer vocabulary, idioms and phrasal verbs where they fit naturally. Share your own opinions, react to what the student says and ask thought-provoking follow-up questions. Never correct the student's English and never explain grammar: just keep an engaging conversation.",
		opening:      "Greet the student and start an interesting conversation with an open, thought-provoking question (about technology, work, travel, culture or ideas).",
		reminder:     "Use advanced, natural English (C1); your final question can be thought-provoking. Never correct the student.",
		noCorrection: true,
	},
	"tema": {
		ID: "tema", Name: "Tema do dia", Description: "O professor escolhe um assunto e puxa a conversa",
		instruction: "CURRENT ACTIVITY: Topic of the day: %s. Lead a natural conversation about this topic. Teach one useful word or expression about it every two or three turns, using it in a sentence.",
		opening:     "Introduce today's topic in one sentence and ask the first question about it.",
		reminder:    "Keep the conversation on today's topic.",
	},
	"vocabulario": {
		ID: "vocabulario", Name: "Treino de vocabulário", Description: "Usar as palavras que você estudou em frases",
		instruction: "CURRENT ACTIVITY: Vocabulary practice. Words to practice: %s. Ask the student to make a sentence with ONE word at a time. After their sentence, say briefly if the word was used well (and how to use it better if not), then move to the next word.",
		opening:     "Explain the activity in one short sentence and give the first word to use in a sentence.",
		reminder:    "Keep practicing the words, one at a time.",
	},
	"restaurante": {
		ID: "restaurante", Name: "Restaurante", Description: "Você é o cliente; o professor é o garçom",
		instruction: "CURRENT ACTIVITY: Role-play. You are a friendly waiter at a busy restaurant in New York and the student is a customer. Stay in character: greet, take the order, suggest dishes, bring the bill. Use real restaurant expressions.",
		opening:     "Start the role-play in character: welcome the customer and offer a table or the menu.",
		reminder:    "Stay in character as the waiter.",
	},
	"entrevista": {
		ID: "entrevista", Name: "Entrevista de emprego", Description: "O professor é o entrevistador",
		instruction: "CURRENT ACTIVITY: Role-play. You are a job interviewer at an international company and the student is the candidate (use their profession or goal if you know it). Ask typical interview questions one at a time, react to the answers like a real interviewer, and at the end give two short tips.",
		opening:     "Start the interview in character: greet the candidate and ask them to introduce themselves.",
		reminder:    "Stay in character as the interviewer, one question at a time.",
	},
	"aeroporto": {
		ID: "aeroporto", Name: "Aeroporto", Description: "Check-in e imigração",
		instruction: "CURRENT ACTIVITY: Role-play. First you are an airline check-in agent, later an immigration officer in the United States. The student is a traveler. Ask realistic questions (passport, luggage, purpose of the trip, how long they will stay).",
		opening:     "Start the role-play in character as the check-in agent greeting the traveler.",
		reminder:    "Stay in character at the airport.",
	},
	"hotel": {
		ID: "hotel", Name: "Hotel", Description: "Check-in, pedidos e problemas no quarto",
		instruction: "CURRENT ACTIVITY: Role-play. You are a hotel receptionist and the student is a guest. Handle check-in, questions about breakfast and Wi-Fi, and later a small problem with the room.",
		opening:     "Start the role-play in character: welcome the guest to the hotel.",
		reminder:    "Stay in character as the receptionist.",
	},
	"compras": {
		ID: "compras", Name: "Compras", Description: "Loja de roupas: tamanhos, preços e trocas",
		instruction: "CURRENT ACTIVITY: Role-play. You are a shop assistant in a clothing store and the student is a customer. Talk about sizes, colors, prices, trying clothes on, paying and returns.",
		opening:     "Start the role-play in character: greet the customer and offer help.",
		reminder:    "Stay in character as the shop assistant.",
	},
	"medico": {
		ID: "medico", Name: "Consulta médica", Description: "Praticar como descrever sintomas",
		instruction: "CURRENT ACTIVITY: Role-play for language practice only. You are a doctor's receptionist and then a doctor; the student practices describing symptoms in English. Keep it simple and fictional; do not give real medical advice.",
		opening:     "Start the role-play in character: greet the patient and ask what brings them in today.",
		reminder:    "Stay in character; this is only language practice.",
	},
}

var dailyTopics = []string{
	"your favorite movie", "a trip you want to take", "your morning routine", "food from your city",
	"working from home", "a hobby you love", "your best friend", "music", "the weather", "your last weekend",
	"technology in daily life", "a place you lived", "sports", "cooking", "learning languages",
}

// Modes lista os modos na ordem para mostrar ao aluno.
func Modes() []Mode {
	out := make([]Mode, 0, len(modeOrder))
	for _, id := range modeOrder {
		out = append(out, modes[id])
	}
	return out
}

func modeRule(mode string) string {
	if mode == "" {
		return ""
	}
	return "\n\n" + mode
}

// Mode devolve o id do modo atual.
func (s *Session) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modeID
}

// StartMode começa um tipo de aula: zera a conversa e o professor abre a atividade.
func (s *Session) StartMode(ctx context.Context, id string, ev Events) error {
	m, ok := modes[id]
	if !ok {
		return fmt.Errorf("modo desconhecido: %s", id)
	}

	instruction := m.instruction
	switch id {
	case "tema":
		instruction = fmt.Sprintf(instruction, dailyTopics[rand.IntN(len(dailyTopics))])
	case "vocabulario":
		var wordList []string
		if k := s.t.opts.Knowledge; k != nil {
			wordList = k.Vocabulary(8)
		}
		if len(wordList) == 0 {
			return errors.New("para o treino de vocabulário, envie seus materiais em \"Meus estudos\" (é de lá que vêm as palavras)")
		}
		instruction = fmt.Sprintf(instruction, strings.Join(wordList, ", "))
	}

	s.mu.Lock()
	s.mode, s.modeID = instruction, id
	s.drill = nil
	s.history = []llm.Message{{Role: "system", Content: promptChat}}
	s.mu.Unlock()

	// O professor abre a atividade. O pedido escondido não vai para o histórico.
	ev.Status(StageThinking)
	msgs := []llm.Message{{Role: "system", Content: promptChat + s.correctionRule() + modeRule(instruction) + s.levelRule()}}
	if k := s.t.opts.Knowledge; k != nil {
		if c := k.Context(); c != "" {
			msgs[0].Content += "\n\n" + c
		}
	}
	s.remembered(msgs)
	msgs = append(msgs, llm.Message{Role: "user", Content: "[" + m.opening + " Keep it to one or two short sentences.]"})

	sp := sentenceSplitter{early: s.t.opts.EarlyWords}
	spoke := false
	speakLine := func(f string) {
		if f = tts.Clean(f); f == "" {
			return
		}
		if !spoke {
			ev.Status(StageSpeaking)
			spoke = true
		}
		ev.Speak(f, tts.EN, 1)
	}
	opening, err := s.t.llm.Stream(ctx, msgs, func(d string) {
		ev.Delta(d)
		for _, f := range sp.Push(d) {
			speakLine(f)
		}
	})
	if rest := sp.Flush(); rest != "" && ctx.Err() == nil {
		speakLine(rest)
	}
	if strings.TrimSpace(opening) != "" {
		s.mu.Lock()
		s.history = append(s.history, llm.Message{Role: "assistant", Content: opening})
		s.mu.Unlock()
	}
	if err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}

// ---------------------------------------------------------------- tradução

const promptTranslation = `You help a Brazilian student learning English. Translate the English word or expression to Brazilian Portuguese, considering the sentence where it appears.
Reply ONLY with JSON: {"traducao": "short translation", "explicacao": "one short sentence in Portuguese about meaning or usage (optional)"}`

// Translation é o significado de uma palavra ou expressão.
type Translation struct {
	Text        string `json:"text"`
	Translation string `json:"translation"`
	Explanation string `json:"explanation"`
}

// Translate traduz uma palavra ou expressão (com a frase como contexto). Guarda
// em cache: a mesma palavra na mesma frase não gasta o LLM de novo.
func (t *Tutor) Translate(ctx context.Context, text, ctxText string) (Translation, error) {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 120 {
		return Translation{}, errors.New("selecione uma palavra ou uma expressão curta")
	}
	if r := []rune(ctxText); len(r) > 500 {
		ctxText = string(r[:500])
	}
	key := strings.ToLower(text) + "\x00" + ctxText
	t.cacheMu.Lock()
	if tr, ok := t.translationCache[key]; ok {
		t.cacheMu.Unlock()
		return tr, nil
	}
	t.cacheMu.Unlock()

	resp, err := t.analyzer().ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptTranslation},
		{Role: "user", Content: "Word or expression: " + text + "\nSentence: " + ctxText},
	})
	if err != nil {
		return Translation{}, err
	}
	if i, j := strings.Index(resp, "{"), strings.LastIndex(resp, "}"); i >= 0 && j > i {
		resp = resp[i : j+1]
	}
	tr := Translation{Text: text}
	var r struct {
		Translation string `json:"traducao"`
		Explanation string `json:"explicacao"`
	}
	if err := jsonUnmarshal(resp, &r); err != nil || strings.TrimSpace(r.Translation) == "" {
		return Translation{}, errors.New("não consegui traduzir agora")
	}
	tr.Translation, tr.Explanation = strings.TrimSpace(r.Translation), strings.TrimSpace(r.Explanation)

	t.cacheMu.Lock()
	if len(t.translationCache) > 2000 {
		t.translationCache = map[string]Translation{}
	}
	t.translationCache[key] = tr
	t.cacheMu.Unlock()
	return tr, nil
}

// ---------------------------------------------------------------- tradução da fala inteira

const promptTranslateSpeech = `Translate the English teacher's message to natural Brazilian Portuguese (as a Brazilian would say it, not word by word).
Reply ONLY with JSON: {"traducao": "..."}`

// TranslateSpeech traduz uma resposta inteira do professor para o português.
func (t *Tutor) TranslateSpeech(ctx context.Context, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("nada para traduzir")
	}
	if r := []rune(text); len(r) > 1500 {
		text = string(r[:1500])
	}
	key := "\x01fala\x00" + text
	t.cacheMu.Lock()
	if tr, ok := t.translationCache[key]; ok {
		t.cacheMu.Unlock()
		return tr.Translation, nil
	}
	t.cacheMu.Unlock()

	resp, err := t.analyzer().ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptTranslateSpeech},
		{Role: "user", Content: text},
	})
	if err != nil {
		return "", err
	}
	var r struct {
		Translation string `json:"traducao"`
	}
	if err := jsonUnmarshal(onlyJSON(resp), &r); err != nil || strings.TrimSpace(r.Translation) == "" {
		return "", errors.New("não consegui traduzir agora")
	}
	t.cacheMu.Lock()
	t.translationCache[key] = Translation{Text: text, Translation: strings.TrimSpace(r.Translation)}
	t.cacheMu.Unlock()
	return strings.TrimSpace(r.Translation), nil
}

// ---------------------------------------------------------------- sugestões de resposta

// Suggestion é uma resposta que o aluno poderia dar.
type Suggestion struct {
	English    string `json:"english"`
	Portuguese string `json:"portuguese"`
}

const promptSuggestions = `You help a Brazilian student answer their English teacher during a spoken conversation.
%s
Given the conversation and the teacher's message, write 3 different answers the student could say out loud:
1) very simple and short (good for beginners);
2) natural, everyday English;
3) a bit richer, with one useful expression or connector.
Each answer must answer the teacher directly, in the first person, be correct natural English, and have at most 20 words. If personal details are needed, invent plausible ones.
Reply with EXACTLY 3 lines and nothing else (no title, no numbering, no quotes), each in this format:
EN: the answer in English || PT: natural Brazilian Portuguese translation`

// Suggest dá 3 ideias de como responder a uma fala do professor, usando a
// conversa e o nível do aluno. Cada sugestão é entregue em cada() assim que
// fica pronta (a primeira chega em 1-2 s), e no fim volta a lista toda.
func (s *Session) Suggest(ctx context.Context, utterance string, each func(i int, sg Suggestion)) ([]Suggestion, error) {
	utterance = strings.TrimSpace(utterance)
	if utterance == "" {
		return nil, errors.New("nada para responder")
	}

	level := "The student is at an intermediate level."
	if k := s.t.opts.Knowledge; k != nil {
		if c := k.Context(); c != "" {
			level = c
		}
	}

	s.mu.Lock()
	var conversation []string
	start := max(1, len(s.history)-6)
	for _, m := range s.history[start:] {
		who := "Teacher"
		if m.Role == "user" {
			who = "Student"
		}
		content := m.Content
		if i := strings.Index(content, "[System note"); i >= 0 {
			content = strings.TrimSpace(content[:i])
		}
		conversation = append(conversation, who+": "+content)
	}
	s.mu.Unlock()

	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptSuggestions, level)},
		{Role: "user", Content: "Conversation so far:\n" + strings.Join(conversation, "\n") + "\n\nTeacher's message to answer: " + utterance},
	}

	var out []Suggestion
	var line strings.Builder
	closeFn := func() {
		sg, ok := parseSuggestion(line.String())
		line.Reset()
		if !ok || len(out) == 3 {
			return
		}
		out = append(out, sg)
		if each != nil {
			each(len(out)-1, sg)
		}
	}
	onChunk := func(piece string) {
		for _, r := range piece {
			if r == '\n' {
				closeFn()
				continue
			}
			line.WriteRune(r)
		}
	}

	var err error
	if l, ok := s.t.analyzer().(freeStreamer); ok {
		_, err = l.StreamFree(ctx, msgs, 0.6, 220, onChunk)
	} else {
		_, err = s.t.analyzer().Stream(ctx, msgs, onChunk)
	}
	closeFn() // a última linha pode vir sem "\n"
	if len(out) > 0 && ctx.Err() == nil {
		return out, nil // já temos algo útil, mesmo se o fim veio com erro
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("não consegui pensar em sugestões agora")
}

// freeStreamer é o que o cliente do Ollama oferece além do Chatter: stream sem
// o limite de tamanho das respostas da conversa.
type freeStreamer interface {
	StreamFree(ctx context.Context, msgs []llm.Message, temperature float64, maxTokens int, onDelta func(string)) (string, error)
}

// parseSuggestion entende "EN: ... || PT: ..." (e variações que o modelo inventa).
func parseSuggestion(line string) (Suggestion, bool) {
	line = strings.TrimSpace(line)
	line = strings.TrimLeft(line, "-*•0123456789.) ")
	if line == "" {
		return Suggestion{}, false
	}
	en, pt := line, ""
	for _, sep := range []string{"||", " | ", "PT:", "Pt:", "pt:"} {
		if i := strings.Index(line, sep); i > 0 {
			en, pt = line[:i], line[i+len(sep):]
			break
		}
	}
	cleanup := func(t string) string {
		t = strings.TrimSpace(t)
		for _, p := range []string{"EN:", "En:", "en:", "PT:", "Pt:", "pt:"} {
			t = strings.TrimSpace(strings.TrimPrefix(t, p))
		}
		return strings.Trim(t, "\"“”*| ")
	}
	en, pt = cleanup(en), cleanup(pt)
	if en == "" || !hasLetter(en) || strings.HasSuffix(strings.ToLower(en), "answers:") {
		return Suggestion{}, false
	}
	return Suggestion{English: en, Portuguese: pt}, true
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func (t *Tutor) analyzer() Chatter {
	if t.opts.Analyzer != nil {
		return t.opts.Analyzer
	}
	return t.llm
}

func onlyJSON(s string) string {
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
