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

// Mode is a kind of lesson.
type Mode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	instruction string // goes into the system prompt while the mode is active
	opening     string // hidden request for the teacher to start the activity
	reminder    string // goes into the reminder of each turn

	noCorrection bool // the mode does not correct (it is just conversation)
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

// Modes lists the modes in the order shown to the student.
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

// Mode returns the id of the current mode.
func (s *Session) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modeID
}

// StartMode starts a kind of lesson: resets the conversation and the teacher opens the activity.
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

	// The teacher opens the activity. The hidden request does not go into the history.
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

// ---------------------------------------------------------------- translation

const promptTranslation = `You help a Brazilian student learning English. Translate the English word or expression to Brazilian Portuguese, considering the sentence where it appears.
Reply ONLY with JSON: {"traducao": "short translation", "explicacao": "one short sentence in Portuguese about meaning or usage (optional)"}`

// Translation is the meaning of a word or expression.
type Translation struct {
	Text        string `json:"text"`
	Translation string `json:"translation"`
	Explanation string `json:"explanation"`
}

// Translate translates a word or expression (with the sentence as context). It
// caches: the same word in the same sentence does not spend the LLM again.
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

// ---------------------------------------------------------------- translation of a whole line

const promptTranslateSpeech = `Translate the English teacher's message to natural Brazilian Portuguese (as a Brazilian would say it, not word by word).
Translate the WHOLE message, every sentence, to the end: never shorten it and never end with "...".
If the message quotes an English sentence, keep the quoted part in English, between single quotes.
Reply ONLY with JSON: {"traducao": "..."}`

const promptTranslateSpeechPlain = `Translate the English teacher's message to natural Brazilian Portuguese (as a Brazilian would say it, not word by word).
Translate the WHOLE message, every sentence, to the end. Keep quoted English sentences in English.
Reply ONLY with the translation: no notes, no title, no quotes around it.`

// TranslateSpeech translates a whole answer from the teacher into Portuguese.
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
	_ = jsonUnmarshal(onlyJSON(resp), &r)
	out := strings.TrimSpace(r.Translation)
	if out == "" || cutShort(text, out) {
		// Small models sometimes stop in the middle ("Lembrei que você gosta
		// de...") or break the JSON when the message has quotes: ask again
		// in plain text and keep the longer one.
		if plain := t.translatePlain(ctx, text); len(plain) > len(out) {
			out = plain
		}
	}
	if out == "" {
		return "", errors.New("não consegui traduzir agora")
	}
	if !cutShort(text, out) {
		t.cacheMu.Lock()
		t.translationCache[key] = Translation{Text: text, Translation: out}
		t.cacheMu.Unlock()
	}
	return out, nil
}

const promptHowToSay = `A Brazilian student of English is in a spoken conversation with their teacher and does not know how to say something. They wrote it in Portuguese.
%s
Write how the student would say it in natural spoken English, in the first person, as one answer they can say out loud to the teacher. Keep their meaning exactly: do not add or remove ideas. Use words that fit their level. At most 30 words.
Reply ONLY with the English sentence: no notes, no translation back, no quotes around it.`

// HowToSay turns what the student wants to say, written in Portuguese, into
// English they can say out loud. teacherLine is the line being answered ("" if none).
func (t *Tutor) HowToSay(ctx context.Context, portuguese, teacherLine string) (string, error) {
	portuguese = strings.TrimSpace(portuguese)
	if portuguese == "" {
		return "", errors.New("escreva o que você quer dizer")
	}
	if r := []rune(portuguese); len(r) > 400 {
		portuguese = string(r[:400])
	}
	level := "The student is at an intermediate level."
	if k := t.opts.Knowledge; k != nil {
		if c := k.Context(); c != "" {
			level = c
		}
	}
	user := "What the student wants to say (in Portuguese): " + portuguese
	if teacherLine = strings.TrimSpace(teacherLine); teacherLine != "" {
		user = "The teacher said: " + teacherLine + "\n\n" + user
	}
	msgs := []llm.Message{
		{Role: "system", Content: fmt.Sprintf(promptHowToSay, level)},
		{Role: "user", Content: user},
	}
	for attempt := 1; attempt <= 2; attempt++ {
		var resp string
		var err error
		if l, ok := t.analyzer().(freeStreamer); ok {
			resp, err = l.StreamFree(ctx, msgs, 0.3, 120, func(string) {})
		} else {
			resp, err = t.analyzer().Chat(ctx, msgs, 0.3)
		}
		if err != nil {
			if attempt == 2 || ctx.Err() != nil {
				return "", err
			}
			continue
		}
		// One line only, without labels or quotes; never Portuguese back.
		english := cleanSuggestion(strings.SplitN(strings.TrimSpace(resp), "\n", 2)[0])
		if english != "" && hasLetter(english) && !looksPortuguese(english) {
			return english, nil
		}
	}
	return "", errors.New("não consegui montar a frase agora")
}

// translatePlain asks for the translation as plain text ("" if it fails).
func (t *Tutor) translatePlain(ctx context.Context, text string) string {
	msgs := []llm.Message{
		{Role: "system", Content: promptTranslateSpeechPlain},
		{Role: "user", Content: text},
	}
	var resp string
	var err error
	if l, ok := t.analyzer().(freeStreamer); ok {
		resp, err = l.StreamFree(ctx, msgs, 0.2, 700, func(string) {})
	} else {
		resp, err = t.analyzer().Chat(ctx, msgs, 0.2)
	}
	if err != nil {
		return ""
	}
	return strings.Trim(strings.TrimSpace(resp), "\"“”")
}

// cutShort reports whether a translation looks like it stopped before the end
// of the original: it trails off in "..." when the original does not, or it is
// much shorter.
func cutShort(original, translation string) bool {
	trails := func(s string) bool {
		s = strings.TrimRight(strings.TrimSpace(s), "\"'”’ ")
		return strings.HasSuffix(s, "...") || strings.HasSuffix(s, "…")
	}
	if trails(translation) && !trails(original) {
		return true
	}
	return len([]rune(translation))*2 < len([]rune(original))
}

// ---------------------------------------------------------------- answer suggestions

// Suggestion is an answer the student could give.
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

// Suggest gives 3 ideas for how to answer a line from the teacher, using the
// conversation and the student's level. Each suggestion is handed to each() as soon as
// it is ready (the first arrives in 1-2 s), and the whole list comes back at the end.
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
	var held *Suggestion // English line waiting for its translation on the next line
	emit := func(sg Suggestion) {
		if len(out) == 3 {
			return
		}
		for _, have := range out {
			if strings.EqualFold(have.English, sg.English) {
				return
			}
		}
		out = append(out, sg)
		if each != nil {
			each(len(out)-1, sg)
		}
	}
	flush := func() {
		if held != nil {
			emit(*held)
			held = nil
		}
	}
	closeFn := func() {
		text := line.String()
		line.Reset()
		// One line normally carries "EN: ... || PT: ...", but small models also
		// put the translation on a line of its own, or several answers on one
		// line. So each "||" piece is read by itself: a Portuguese piece is the
		// translation of the answer before it, an English one is a new answer.
		for _, piece := range strings.Split(text, "||") {
			if pt, ok := translationLine(piece); ok {
				if held != nil {
					held.Portuguese = pt
					flush()
				}
				continue
			}
			if looksPortuguese(piece) {
				if held != nil {
					held.Portuguese = cleanSuggestion(piece)
					flush()
				}
				continue
			}
			sg, ok := parseSuggestion(piece)
			if !ok {
				continue
			}
			flush()
			if sg.Portuguese == "" {
				held = &sg
				continue
			}
			emit(sg)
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

	ask := func(msgs []llm.Message) error {
		var err error
		if l, ok := s.t.analyzer().(freeStreamer); ok {
			_, err = l.StreamFree(ctx, msgs, 0.6, 400, onChunk)
		} else {
			_, err = s.t.analyzer().Stream(ctx, msgs, onChunk)
		}
		closeFn() // the last line may come without "\n"
		flush()
		return err
	}
	err := ask(msgs)
	if len(out) < 3 && ctx.Err() == nil {
		// Fewer than 3 came (or the request failed): ask once more for the rest.
		more := append([]llm.Message(nil), msgs...)
		if len(out) > 0 {
			var have []string
			for _, sg := range out {
				have = append(have, "EN: "+sg.English)
			}
			more = append(more,
				llm.Message{Role: "assistant", Content: strings.Join(have, "\n")},
				llm.Message{Role: "user", Content: fmt.Sprintf("Write %d MORE answers, different from those, in the same format.", 3-len(out))})
		}
		if err2 := ask(more); err == nil {
			err = err2
		}
	}
	if len(out) > 0 && ctx.Err() == nil {
		return out, nil // we already have something useful, even if the end came with an error
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("não consegui pensar em sugestões agora")
}

// freeStreamer is what the Ollama client offers beyond Chatter: a stream without
// the size limit of the conversation answers.
type freeStreamer interface {
	StreamFree(ctx context.Context, msgs []llm.Message, temperature float64, maxTokens int, onDelta func(string)) (string, error)
}

// parseSuggestion understands "EN: ... || PT: ..." (and variations the model makes up).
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
	en, pt = cleanSuggestion(en), cleanSuggestion(pt)
	if en == "" || !hasLetter(en) || strings.HasSuffix(strings.ToLower(en), "answers:") {
		return Suggestion{}, false
	}
	if looksPortuguese(en) {
		return Suggestion{}, false // an answer to say out loud must be in English
	}
	return Suggestion{English: en, Portuguese: pt}, true
}

// cleanSuggestion strips the "EN:"/"PT:" labels, quotes and markdown around a piece.
func cleanSuggestion(t string) string {
	t = strings.TrimSpace(t)
	for _, p := range []string{"EN:", "En:", "en:", "PT:", "Pt:", "pt:"} {
		t = strings.TrimSpace(strings.TrimPrefix(t, p))
	}
	return strings.Trim(t, "\"“”*| ")
}

// translationLine reports whether the line is only a translation ("PT: ...").
func translationLine(line string) (string, bool) {
	line = strings.TrimSpace(line)
	line = strings.TrimLeft(line, "-*•|) ")
	for _, p := range []string{"PT:", "Pt:", "pt:"} {
		if rest, ok := strings.CutPrefix(line, p); ok {
			return strings.Trim(strings.TrimSpace(rest), "\"“”*| "), true
		}
	}
	return "", false
}

// portugueseWords are common words that do not exist in English.
var portugueseWords = map[string]bool{
	"eu": true, "você": true, "voce": true, "não": true, "nao": true, "que": true, "uma": true,
	"para": true, "com": true, "meu": true, "minha": true, "gosto": true,
	"porque": true, "muito": true, "mas": true, "foi": true, "sou": true, "estou": true, "tenho": true,
	"é": true, "ontem": true, "hoje": true, "dizer": true, "aula": true, "fui": true, "meus": true, "ao": true, "sim": true,
}

// looksPortuguese reports whether a sentence is Portuguese rather than English.
// Words inside quotes do not count (the student may quote an English sentence).
func looksPortuguese(s string) bool {
	quoted := false
	var b strings.Builder
	for _, r := range s {
		if r == '"' || r == '“' || r == '”' {
			quoted = !quoted
			b.WriteRune(' ')
			continue
		}
		if !quoted {
			b.WriteRune(r)
		}
	}
	words := strings.FieldsFunc(strings.ToLower(b.String()), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\''
	})
	if len(words) == 0 {
		return false
	}
	hits := 0
	for _, w := range words {
		if portugueseWords[w] || strings.ContainsAny(w, "ãõçáàéíóúâêô") {
			hits++
		}
	}
	return hits*4 >= len(words) || hits >= 3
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
