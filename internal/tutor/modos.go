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
	Name        string `json:"nome"`
	Description string `json:"descricao"`
	instrucao   string // vai no system prompt enquanto o modo estiver ativo
	abertura    string // pedido escondido para o professor começar a atividade
	lembrete    string // vai no lembrete de cada rodada

	semCorrecao bool // o modo não corrige (é só conversa)
}

var ordemModos = []string{"conversa", "avancado", "tema", "vocabulario", "restaurante", "entrevista", "aeroporto", "hotel", "compras", "medico"}

var modos = map[string]Mode{
	"conversa": {
		ID: "conversa", Name: "Conversa livre", Description: "Bate-papo sobre o que você quiser",
		abertura: "Greet the student warmly and ask an easy open question about their day.",
	},
	"avancado": {
		ID: "avancado", Name: "Conversa avançada (sem correção)",
		Description: "Inglês mais difícil e natural, sem correções: só conversar (e mais rápido)",
		instrucao:   "CURRENT ACTIVITY: Advanced conversation practice. Talk like a well-educated native speaker: natural, fluent English at C1 level, with richer vocabulary, idioms and phrasal verbs where they fit naturally. Share your own opinions, react to what the student says and ask thought-provoking follow-up questions. Never correct the student's English and never explain grammar: just keep an engaging conversation.",
		abertura:    "Greet the student and start an interesting conversation with an open, thought-provoking question (about technology, work, travel, culture or ideas).",
		lembrete:    "Use advanced, natural English (C1); your final question can be thought-provoking. Never correct the student.",
		semCorrecao: true,
	},
	"tema": {
		ID: "tema", Name: "Tema do dia", Description: "O professor escolhe um assunto e puxa a conversa",
		instrucao: "CURRENT ACTIVITY: Topic of the day: %s. Lead a natural conversation about this topic. Teach one useful word or expression about it every two or three turns, using it in a sentence.",
		abertura:  "Introduce today's topic in one sentence and ask the first question about it.",
		lembrete:  "Keep the conversation on today's topic.",
	},
	"vocabulario": {
		ID: "vocabulario", Name: "Treino de vocabulário", Description: "Usar as palavras que você estudou em frases",
		instrucao: "CURRENT ACTIVITY: Vocabulary practice. Words to practice: %s. Ask the student to make a sentence with ONE word at a time. After their sentence, say briefly if the word was used well (and how to use it better if not), then move to the next word.",
		abertura:  "Explain the activity in one short sentence and give the first word to use in a sentence.",
		lembrete:  "Keep practicing the words, one at a time.",
	},
	"restaurante": {
		ID: "restaurante", Name: "Restaurante", Description: "Você é o cliente; o professor é o garçom",
		instrucao: "CURRENT ACTIVITY: Role-play. You are a friendly waiter at a busy restaurant in New York and the student is a customer. Stay in character: greet, take the order, suggest dishes, bring the bill. Use real restaurant expressions.",
		abertura:  "Start the role-play in character: welcome the customer and offer a table or the menu.",
		lembrete:  "Stay in character as the waiter.",
	},
	"entrevista": {
		ID: "entrevista", Name: "Entrevista de emprego", Description: "O professor é o entrevistador",
		instrucao: "CURRENT ACTIVITY: Role-play. You are a job interviewer at an international company and the student is the candidate (use their profession or goal if you know it). Ask typical interview questions one at a time, react to the answers like a real interviewer, and at the end give two short tips.",
		abertura:  "Start the interview in character: greet the candidate and ask them to introduce themselves.",
		lembrete:  "Stay in character as the interviewer, one question at a time.",
	},
	"aeroporto": {
		ID: "aeroporto", Name: "Aeroporto", Description: "Check-in e imigração",
		instrucao: "CURRENT ACTIVITY: Role-play. First you are an airline check-in agent, later an immigration officer in the United States. The student is a traveler. Ask realistic questions (passport, luggage, purpose of the trip, how long they will stay).",
		abertura:  "Start the role-play in character as the check-in agent greeting the traveler.",
		lembrete:  "Stay in character at the airport.",
	},
	"hotel": {
		ID: "hotel", Name: "Hotel", Description: "Check-in, pedidos e problemas no quarto",
		instrucao: "CURRENT ACTIVITY: Role-play. You are a hotel receptionist and the student is a guest. Handle check-in, questions about breakfast and Wi-Fi, and later a small problem with the room.",
		abertura:  "Start the role-play in character: welcome the guest to the hotel.",
		lembrete:  "Stay in character as the receptionist.",
	},
	"compras": {
		ID: "compras", Name: "Compras", Description: "Loja de roupas: tamanhos, preços e trocas",
		instrucao: "CURRENT ACTIVITY: Role-play. You are a shop assistant in a clothing store and the student is a customer. Talk about sizes, colors, prices, trying clothes on, paying and returns.",
		abertura:  "Start the role-play in character: greet the customer and offer help.",
		lembrete:  "Stay in character as the shop assistant.",
	},
	"medico": {
		ID: "medico", Name: "Consulta médica", Description: "Praticar como descrever sintomas",
		instrucao: "CURRENT ACTIVITY: Role-play for language practice only. You are a doctor's receptionist and then a doctor; the student practices describing symptoms in English. Keep it simple and fictional; do not give real medical advice.",
		abertura:  "Start the role-play in character: greet the patient and ask what brings them in today.",
		lembrete:  "Stay in character; this is only language practice.",
	},
}

var temasDoDia = []string{
	"your favorite movie", "a trip you want to take", "your morning routine", "food from your city",
	"working from home", "a hobby you love", "your best friend", "music", "the weather", "your last weekend",
	"technology in daily life", "a place you lived", "sports", "cooking", "learning languages",
}

// Modes lista os modos na ordem para mostrar ao aluno.
func Modes() []Mode {
	out := make([]Mode, 0, len(ordemModos))
	for _, id := range ordemModos {
		out = append(out, modos[id])
	}
	return out
}

func regraDoModo(modo string) string {
	if modo == "" {
		return ""
	}
	return "\n\n" + modo
}

// Mode devolve o id do modo atual.
func (s *Session) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modoID
}

// StartMode começa um tipo de aula: zera a conversa e o professor abre a atividade.
func (s *Session) StartMode(ctx context.Context, id string, ev Events) error {
	m, ok := modos[id]
	if !ok {
		return fmt.Errorf("modo desconhecido: %s", id)
	}

	instrucao := m.instrucao
	switch id {
	case "tema":
		instrucao = fmt.Sprintf(instrucao, temasDoDia[rand.IntN(len(temasDoDia))])
	case "vocabulario":
		var palavras []string
		if k := s.t.opts.Knowledge; k != nil {
			palavras = k.Vocabulary(8)
		}
		if len(palavras) == 0 {
			return errors.New("para o treino de vocabulário, envie seus materiais em \"Meus estudos\" (é de lá que vêm as palavras)")
		}
		instrucao = fmt.Sprintf(instrucao, strings.Join(palavras, ", "))
	}

	s.mu.Lock()
	s.modo, s.modoID = instrucao, id
	s.drill = nil
	s.history = []llm.Message{{Role: "system", Content: promptConversa}}
	s.mu.Unlock()

	// O professor abre a atividade. O pedido escondido não vai para o histórico.
	ev.Status(StageThinking)
	msgs := []llm.Message{{Role: "system", Content: promptConversa + s.regraDeCorrecao() + regraDoModo(instrucao)}}
	if k := s.t.opts.Knowledge; k != nil {
		if c := k.Context(); c != "" {
			msgs[0].Content += "\n\n" + c
		}
	}
	msgs = append(msgs, llm.Message{Role: "user", Content: "[" + m.abertura + " Keep it to one or two short sentences.]"})

	sp := sentenceSplitter{cedo: s.t.opts.EarlyWords}
	falou := false
	falar := func(f string) {
		if f = tts.Clean(f); f == "" {
			return
		}
		if !falou {
			ev.Status(StageSpeaking)
			falou = true
		}
		ev.Speak(f, tts.EN, 1)
	}
	abertura, err := s.t.llm.Stream(ctx, msgs, func(d string) {
		ev.Delta(d)
		for _, f := range sp.Push(d) {
			falar(f)
		}
	})
	if resto := sp.Flush(); resto != "" && ctx.Err() == nil {
		falar(resto)
	}
	if strings.TrimSpace(abertura) != "" {
		s.mu.Lock()
		s.history = append(s.history, llm.Message{Role: "assistant", Content: abertura})
		s.mu.Unlock()
	}
	if err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}

// ---------------------------------------------------------------- tradução

const promptTraducao = `You help a Brazilian student learning English. Translate the English word or expression to Brazilian Portuguese, considering the sentence where it appears.
Reply ONLY with JSON: {"traducao": "short translation", "explicacao": "one short sentence in Portuguese about meaning or usage (optional)"}`

// Translation é o significado de uma palavra ou expressão.
type Translation struct {
	Text        string `json:"texto"`
	Translation string `json:"traducao"`
	Explanation string `json:"explicacao"`
}

// Translate traduz uma palavra ou expressão (com a frase como contexto). Guarda
// em cache: a mesma palavra na mesma frase não gasta o LLM de novo.
func (t *Tutor) Translate(ctx context.Context, texto, contexto string) (Translation, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" || len([]rune(texto)) > 120 {
		return Translation{}, errors.New("selecione uma palavra ou uma expressão curta")
	}
	if r := []rune(contexto); len(r) > 500 {
		contexto = string(r[:500])
	}
	chave := strings.ToLower(texto) + "\x00" + contexto
	t.cacheMu.Lock()
	if tr, ok := t.cacheTraducao[chave]; ok {
		t.cacheMu.Unlock()
		return tr, nil
	}
	t.cacheMu.Unlock()

	resp, err := t.analisador().ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptTraducao},
		{Role: "user", Content: "Word or expression: " + texto + "\nSentence: " + contexto},
	})
	if err != nil {
		return Translation{}, err
	}
	if i, j := strings.Index(resp, "{"), strings.LastIndex(resp, "}"); i >= 0 && j > i {
		resp = resp[i : j+1]
	}
	tr := Translation{Text: texto}
	var r struct {
		Translation string `json:"traducao"`
		Explanation string `json:"explicacao"`
	}
	if err := jsonUnmarshal(resp, &r); err != nil || strings.TrimSpace(r.Translation) == "" {
		return Translation{}, errors.New("não consegui traduzir agora")
	}
	tr.Translation, tr.Explanation = strings.TrimSpace(r.Translation), strings.TrimSpace(r.Explanation)

	t.cacheMu.Lock()
	if len(t.cacheTraducao) > 2000 {
		t.cacheTraducao = map[string]Translation{}
	}
	t.cacheTraducao[chave] = tr
	t.cacheMu.Unlock()
	return tr, nil
}

// ---------------------------------------------------------------- tradução da fala inteira

const promptTraduzirFala = `Translate the English teacher's message to natural Brazilian Portuguese (as a Brazilian would say it, not word by word).
Reply ONLY with JSON: {"traducao": "..."}`

// TranslateSpeech traduz uma resposta inteira do professor para o português.
func (t *Tutor) TranslateSpeech(ctx context.Context, texto string) (string, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return "", errors.New("nada para traduzir")
	}
	if r := []rune(texto); len(r) > 1500 {
		texto = string(r[:1500])
	}
	chave := "\x01fala\x00" + texto
	t.cacheMu.Lock()
	if tr, ok := t.cacheTraducao[chave]; ok {
		t.cacheMu.Unlock()
		return tr.Translation, nil
	}
	t.cacheMu.Unlock()

	resp, err := t.analisador().ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptTraduzirFala},
		{Role: "user", Content: texto},
	})
	if err != nil {
		return "", err
	}
	var r struct {
		Translation string `json:"traducao"`
	}
	if err := jsonUnmarshal(soJSON(resp), &r); err != nil || strings.TrimSpace(r.Translation) == "" {
		return "", errors.New("não consegui traduzir agora")
	}
	t.cacheMu.Lock()
	t.cacheTraducao[chave] = Translation{Text: texto, Translation: strings.TrimSpace(r.Translation)}
	t.cacheMu.Unlock()
	return strings.TrimSpace(r.Translation), nil
}

// ---------------------------------------------------------------- sugestões de resposta

// Suggestion é uma resposta que o aluno poderia dar.
type Suggestion struct {
	English    string `json:"ingles"`
	Portuguese string `json:"portugues"`
}

const promptSugestoes = `You help a Brazilian student answer their English teacher during a spoken conversation.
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
func (s *Session) Suggest(ctx context.Context, fala string, cada func(i int, sg Suggestion)) ([]Suggestion, error) {
	fala = strings.TrimSpace(fala)
	if fala == "" {
		return nil, errors.New("nada para responder")
	}

	nivel := "The student is at an intermediate level."
	if k := s.t.opts.Knowledge; k != nil {
		if c := k.Context(); c != "" {
			nivel = c
		}
	}

	s.mu.Lock()
	var conversa []string
	inicio := max(1, len(s.history)-6)
	for _, m := range s.history[inicio:] {
		quem := "Teacher"
		if m.Role == "user" {
			quem = "Student"
		}
		conteudo := m.Content
		if i := strings.Index(conteudo, "[System note"); i >= 0 {
			conteudo = strings.TrimSpace(conteudo[:i])
		}
		conversa = append(conversa, quem+": "+conteudo)
	}
	s.mu.Unlock()

	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptSugestoes, nivel)},
		{Role: "user", Content: "Conversation so far:\n" + strings.Join(conversa, "\n") + "\n\nTeacher's message to answer: " + fala},
	}

	var out []Suggestion
	var linha strings.Builder
	fechar := func() {
		sg, ok := lerSugestao(linha.String())
		linha.Reset()
		if !ok || len(out) == 3 {
			return
		}
		out = append(out, sg)
		if cada != nil {
			cada(len(out)-1, sg)
		}
	}
	aoChegar := func(pedaco string) {
		for _, r := range pedaco {
			if r == '\n' {
				fechar()
				continue
			}
			linha.WriteRune(r)
		}
	}

	var err error
	if l, ok := s.t.analisador().(streamLivre); ok {
		_, err = l.StreamFree(ctx, msgs, 0.6, 220, aoChegar)
	} else {
		_, err = s.t.analisador().Stream(ctx, msgs, aoChegar)
	}
	fechar() // a última linha pode vir sem "\n"
	if len(out) > 0 && ctx.Err() == nil {
		return out, nil // já temos algo útil, mesmo se o fim veio com erro
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("não consegui pensar em sugestões agora")
}

// streamLivre é o que o cliente do Ollama oferece além do Chatter: stream sem
// o limite de tamanho das respostas da conversa.
type streamLivre interface {
	StreamFree(ctx context.Context, msgs []llm.Message, temperature float64, maxTokens int, onDelta func(string)) (string, error)
}

// lerSugestao entende "EN: ... || PT: ..." (e variações que o modelo inventa).
func lerSugestao(linha string) (Suggestion, bool) {
	linha = strings.TrimSpace(linha)
	linha = strings.TrimLeft(linha, "-*•0123456789.) ")
	if linha == "" {
		return Suggestion{}, false
	}
	en, pt := linha, ""
	for _, sep := range []string{"||", " | ", "PT:", "Pt:", "pt:"} {
		if i := strings.Index(linha, sep); i > 0 {
			en, pt = linha[:i], linha[i+len(sep):]
			break
		}
	}
	limpar := func(t string) string {
		t = strings.TrimSpace(t)
		for _, p := range []string{"EN:", "En:", "en:", "PT:", "Pt:", "pt:"} {
			t = strings.TrimSpace(strings.TrimPrefix(t, p))
		}
		return strings.Trim(t, "\"“”*| ")
	}
	en, pt = limpar(en), limpar(pt)
	if en == "" || !temLetra(en) || strings.HasSuffix(strings.ToLower(en), "answers:") {
		return Suggestion{}, false
	}
	return Suggestion{English: en, Portuguese: pt}, true
}

func temLetra(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func (t *Tutor) analisador() Chatter {
	if t.opts.Analyzer != nil {
		return t.opts.Analyzer
	}
	return t.llm
}

func soJSON(s string) string {
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
