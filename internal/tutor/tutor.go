// Package tutor is the teacher's brain: conversation, history and pronunciation
// drill. It knows nothing about terminal or WebSocket: whoever uses it receives the
// events through the Events interface and decides how to show and speak them.
package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/memory"
	"github.com/cryty13/echo-teacher/internal/pronunciation"
	"github.com/cryty13/echo-teacher/internal/stt"
	"github.com/cryty13/echo-teacher/internal/tts"
)

// Chatter is what the tutor needs from the LLM.
type Chatter interface {
	Chat(ctx context.Context, msgs []llm.Message, temperature float64) (string, error)
	ChatJSON(ctx context.Context, msgs []llm.Message) (string, error)
	Stream(ctx context.Context, msgs []llm.Message, onDelta func(string)) (string, error)
}

// Transcriber is what the tutor needs from speech recognition.
type Transcriber interface {
	Transcribe(ctx context.Context, wav []byte, language string) (stt.Result, error)
}

// KnowledgeSource is what the student has already studied (RAG). Optional.
type KnowledgeSource interface {
	Context() string // profile + summary of the materials, for the system prompt
	Search(ctx context.Context, query string, k int) ([]knowledge.Result, error)
	Vocabulary(n int) []string
}

// MemorySource is what the teacher remembers from earlier lessons. Optional.
type MemorySource interface {
	Context() string // facts, last lesson and recurring mistakes, for the system prompt
}

// Stages shown to the user.
const (
	StageTranscribing = "transcribing"
	StageThinking     = "thinking"
	StageSpeaking     = "speaking"
)

// Events receives everything that happens in a turn. Implementations must not
// block for long (the terminal speaks right away; the WebSocket queues).
type Events interface {
	Status(stage string)
	Transcript(text, language string, suspects []string)
	Delta(text string)                               // chunk of the written answer
	Speak(text string, lang tts.Lang, speed float64) // something to say aloud
	DrillSentence(sentence string, attempt, max int)
	DrillResult(r DrillResult)
	Sources(materials []string) // materials used to answer (RAG)
	Corrections(c Correction)   // analysis of the student's utterance (may come with no mistakes)
}

// Mistake is an error found in the student's utterance.
type Mistake struct {
	Wrong       string `json:"wrong"`
	Right       string `json:"right"`
	Kind        string `json:"kind"` // gramatica, vocabulario, expressao
	Explanation string `json:"explanation"`
}

// Correction is the result of analysing one utterance.
type Correction struct {
	Original  string    `json:"original"`
	Corrected string    `json:"corrected"`
	Mistakes  []Mistake `json:"mistakes"`
}

// DrillResult is the result of one attempt in the pronunciation drill.
type DrillResult struct {
	Sentence string `json:"sentence"`
	Heard    string `json:"heard"`
	pronunciation.Assessment
	Tip      string `json:"tip,omitempty"`
	Passed   bool   `json:"passed"`
	Attempt  int    `json:"attempt"`
	Max      int    `json:"max"`
	Finished bool   `json:"finished"`
}

// Options adjusts the tutor's behaviour.
type Options struct {
	Threshold float64 // confidence below this = suspicious pronunciation
	// SpeechLanguage is the language the student speaks in the lesson ("en").
	// Empty lets the recogniser detect it, which sometimes "hears" English as
	// Portuguese and writes a Portuguese sentence the student never said.
	SpeechLanguage string
	MaxHistory     int     // messages remembered (besides the system prompt)
	MaxAttempts    int     // attempts per sentence in the drill
	Corrections    bool    // analyses each utterance in parallel and speaks the correction before the answer
	EarlyWords     int     // starts speaking at the first comma after N words (0 = whole sentences only)
	Guardrail      bool    // checks in parallel whether the request is about learning English
	Analyzer       Chatter // model for the correction analysis (nil = the same as the conversation)
	Knowledge      KnowledgeSource
	Memory         MemorySource
	Log            func(msg string, args ...any) // optional
}

// Tutor holds the dependencies; each conversation is a Session.
type Tutor struct {
	llm  Chatter
	stt  Transcriber
	opts Options

	cacheMu          sync.Mutex
	translationCache map[string]Translation
}

// New creates the tutor.
func New(chatter Chatter, transcriber Transcriber, opts Options) *Tutor {
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 3
	}
	if opts.MaxHistory <= 0 {
		opts.MaxHistory = 20
	}
	return &Tutor{llm: chatter, stt: transcriber, opts: opts, translationCache: map[string]Translation{}}
}

// ErrEmpty means nothing could be understood in the audio.
var ErrEmpty = errors.New("não entendi nada, tente de novo")

// Session is a conversation with one student. The methods must not be called at
// the same time: the caller guarantees one turn at a time.
type Session struct {
	t *Tutor

	mu          sync.Mutex
	history     []llm.Message
	drill       *drill
	corrections []Correction // mistakes of this conversation (basis for the memory between lessons)
	mode        string       // instruction of the current lesson mode ("" = free talk)
	modeID      string
	startedAt   time.Time // when this lesson began (for the memory between lessons)
	level       string    // "", beginner, intermediate or advanced ("" = follow the profile)

	// Page toggles (zero = the teacher's default).
	noCorrection bool // corrects nothing (neither the analysis nor the teacher)
	noAIFilter   bool // without the AI topic filter (the rule-based lock stays)
}

// Toggles are the switches the page turns on and off during the lesson.
type Toggles struct {
	Corrections bool `json:"corrections"` // correct the student's mistakes
	AIFilter    bool `json:"aiFilter"`    // AI topic filter (on top of the rule-based lock)
}

// Toggles returns this session's toggles.
func (s *Session) Toggles() Toggles {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Toggles{Corrections: !s.noCorrection, AIFilter: !s.noAIFilter}
}

// SetToggles turns the toggles on or off (nil = unchanged). It applies from the
// next utterance. Fewer things on = faster answer: the answer runs
// alone on Ollama and nothing holds it back.
func (s *Session) SetToggles(corrections, aiFilter *bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if corrections != nil {
		s.noCorrection = !*corrections
	}
	if aiFilter != nil {
		s.noAIFilter = !*aiFilter
	}
}

// correctsNothing: the "Correções" toggle off or a mode without correction.
func (s *Session) correctsNothing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.noCorrection || modes[s.modeID].noCorrection
}

// usesAnalysis: the parallel analysis (the correction card) applies to this utterance.
func (s *Session) usesAnalysis() bool {
	return s.t.opts.Corrections && !s.correctsNothing()
}

// usesAIFilter: the AI topic filter applies to this utterance.
func (s *Session) usesAIFilter() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.noAIFilter
}

// Corrections returns the corrections made in this conversation.
func (s *Session) Corrections() []Correction {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Correction(nil), s.corrections...)
}

type drill struct {
	sentence string
	attempt  int
}

// NewSession starts a new conversation.
func (t *Tutor) NewSession() *Session {
	return &Session{t: t, history: []llm.Message{{Role: "system", Content: promptChat}}, startedAt: time.Now()}
}

// Levels the student can choose on the page. The empty level follows the
// profile in "Meus estudos".
var levels = map[string]string{
	"beginner":     "STUDENT LEVEL: beginner (A1-A2). Use short sentences, at most about ten words, and only very common words. Stick to simple tenses. Ask one simple question at a time. If the student seems lost, add a very short hint in Portuguese in parentheses.",
	"intermediate": "STUDENT LEVEL: intermediate (B1-B2). Speak naturally, with everyday vocabulary and some common phrasal verbs. Explain things in English; use Portuguese only if the student asks for it.",
	"advanced":     "STUDENT LEVEL: advanced (C1). Speak as you would to a fluent adult: idioms, phrasal verbs, precise vocabulary. Never use Portuguese. Push the student with follow-up questions and ask them to justify their opinions.",
}

// SetLevel chooses how hard the teacher's English is. "" follows the profile.
func (s *Session) SetLevel(level string) error {
	if _, ok := levels[level]; !ok && level != "" {
		return fmt.Errorf("nível desconhecido: %s", level)
	}
	s.mu.Lock()
	s.level = level
	s.mu.Unlock()
	return nil
}

// Level returns the level chosen on the page ("" = follow the profile).
func (s *Session) Level() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.level
}

// levelRule is the part of the system prompt that sets the level.
func (s *Session) levelRule() string {
	if rule := levels[s.Level()]; rule != "" {
		return "\n\n" + rule
	}
	return ""
}

// TakeLesson hands over the lesson so far (conversation and corrections) and
// starts counting a new one. With reset, the conversation also goes back to
// the beginning, in free-talk mode.
func (s *Session) TakeLesson(reset bool) memory.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	rec := memory.Record{StartedAt: s.startedAt, Mode: s.modeID}
	if rec.Mode == "" {
		rec.Mode = "conversa"
	}
	for _, m := range s.history {
		if m.Role != "system" {
			rec.Messages = append(rec.Messages, m)
		}
	}
	for _, c := range s.corrections {
		for _, e := range c.Mistakes {
			rec.Mistakes = append(rec.Mistakes, memory.Mistake{
				Wrong: e.Wrong, Right: e.Right, Kind: e.Kind, Explanation: e.Explanation, Sentence: c.Corrected, At: now,
			})
		}
	}
	s.corrections = nil
	s.startedAt = now
	if reset {
		s.history = []llm.Message{{Role: "system", Content: promptChat}}
		s.drill = nil
		s.mode, s.modeID = "", ""
	}
	return rec
}

// remembered adds what the teacher remembers from earlier lessons to the
// system prompt (msgs[0]).
func (s *Session) remembered(msgs []llm.Message) {
	if mem := s.t.opts.Memory; mem != nil {
		if c := mem.Context(); c != "" {
			msgs[0] = llm.Message{Role: "system", Content: msgs[0].Content + "\n\n" + c}
		}
	}
}

// Greet makes the opening greeting.
func (s *Session) Greet(ev Events) {
	s.mu.Lock()
	s.history = append(s.history, llm.Message{Role: "assistant", Content: greeting})
	s.mu.Unlock()
	ev.Delta(greeting)
	ev.Speak(greeting, tts.EN, 1)
}

// InDrill reports whether the session is in the pronunciation drill.
func (s *Session) InDrill() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drill != nil
}

// StopDrill leaves the pronunciation drill.
func (s *Session) StopDrill() {
	s.mu.Lock()
	s.drill = nil
	s.mu.Unlock()
}

// RepeatSlow repeats the teacher's last line more slowly (in the drill, the sentence
// to repeat). factor < 1 makes it slower.
func (s *Session) RepeatSlow(_ context.Context, factor float64, ev Events) error {
	s.mu.Lock()
	text := ""
	if s.drill != nil {
		text = s.drill.sentence
	} else {
		for i := len(s.history) - 1; i > 0; i-- {
			if s.history[i].Role == "assistant" {
				text = s.history[i].Content
				break
			}
		}
	}
	s.mu.Unlock()
	if text == "" {
		return errors.New("ainda não tenho nada para repetir")
	}
	return s.SayAgain(context.Background(), text, factor, ev)
}

// SayAgain says a text again (a sentence the student did not understand, for
// example), sentence by sentence, at the requested speed.
func (s *Session) SayAgain(_ context.Context, text string, factor float64, ev Events) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("nada para falar")
	}
	if r := []rune(text); len(r) > 1000 {
		text = string(r[:1000])
	}
	ev.Status(StageSpeaking)
	var sp sentenceSplitter
	for _, sentence := range append(sp.Push(text+" "), sp.Flush()) {
		if sentence = tts.Clean(sentence); sentence != "" {
			ev.Speak(sentence, tts.EN, factor)
		}
	}
	return nil
}

// HandleAudio handles an utterance: in the drill, it grades the pronunciation; outside it, it converses.
func (s *Session) HandleAudio(ctx context.Context, wav []byte, ev Events) error {
	if s.InDrill() {
		return s.evaluateDrill(ctx, wav, ev)
	}
	ev.Status(StageTranscribing)
	res, err := s.t.stt.Transcribe(ctx, wav, s.t.opts.SpeechLanguage)
	if err != nil {
		return err
	}
	if res.Text == "" {
		return ErrEmpty
	}
	var suspects []string
	if res.Language == "en" {
		suspects = pronunciation.Suspects(res.Words, s.t.opts.Threshold)
	}
	ev.Transcript(res.Text, res.Language, suspects)
	return s.reply(ctx, res.Text, suspects, ev)
}

// HandleTranscript converses from a text that has already been transcribed (by the
// live transcription), without going through Whisper.
func (s *Session) HandleTranscript(ctx context.Context, text, language string, ev Events) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmpty
	}
	ev.Transcript(text, language, nil)
	return s.reply(ctx, text, nil, ev)
}

// HandleText converses from a typed text.
func (s *Session) HandleText(ctx context.Context, text string, ev Events) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmpty
	}
	s.StopDrill()
	ev.Transcript(text, "", nil)
	return s.reply(ctx, text, nil, ev)
}

// analyze asks the LLM for the list of mistakes in the utterance, in JSON, and filters out what makes no sense.
func (s *Session) analyze(ctx context.Context, utterance, previous string) (*Correction, error) {
	payload := "Student said: " + utterance
	if previous != "" {
		payload = "Teacher's previous message (context only, do not check it): " + previous + "\n" + payload
	}
	analyzer := s.t.opts.Analyzer
	if analyzer == nil {
		analyzer = s.t.llm
	}
	resp, err := analyzer.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptAnalysis},
		{Role: "user", Content: payload},
	})
	if err != nil {
		return nil, err
	}
	return parseCorrection(utterance, resp)
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }

func parseCorrection(utterance, resp string) (*Correction, error) {
	if i, j := strings.Index(resp, "{"), strings.LastIndex(resp, "}"); i >= 0 && j > i {
		resp = resp[i : j+1]
	}
	var raw struct {
		SentenceCorrect *bool `json:"frase_correta"`
		Mistakes        []struct {
			Wrong       string `json:"errado"`
			Right       string `json:"certo"`
			Kind        string `json:"tipo"`
			Explanation string `json:"explicacao"`
			Severity    string `json:"gravidade"`
		} `json:"erros"`
		Corrected string `json:"corrigida"`
	}
	if err := json.Unmarshal([]byte(resp), &raw); err != nil {
		return nil, fmt.Errorf("análise veio fora do formato: %w", err)
	}
	c := &Correction{Original: utterance, Corrected: strings.TrimSpace(raw.Corrected)}
	normUtterance := normalizeSentence(utterance)
	if raw.SentenceCorrect != nil && *raw.SentenceCorrect {
		raw.Mistakes = nil // the model itself said the sentence is right
	}
	for _, eg := range raw.Mistakes {
		e := Mistake{Wrong: eg.Wrong, Right: eg.Right, Kind: eg.Kind, Explanation: eg.Explanation}
		if strings.EqualFold(strings.TrimSpace(eg.Severity), "estilo") {
			continue // it is right, it would just be another way of saying it
		}
		e.Wrong, e.Right = strings.TrimSpace(e.Wrong), strings.TrimSpace(e.Right)
		e.Kind = strings.ToLower(strings.TrimSpace(e.Kind))
		switch {
		case e.Wrong == "" || e.Right == "":
			continue
		case normalizeSentence(e.Wrong) == normalizeSentence(e.Right):
			continue // "correction" that changes nothing (only punctuation or capitals)
		case !strings.Contains(normUtterance, normalizeSentence(e.Wrong)):
			continue // the model made up a stretch the student did not say
		case onlyDeterminerSwap(e.Wrong, e.Right):
			continue // "my exam" → "the exam": both are right
		case aboutTheQuestion(e.Explanation):
			continue // "the question was about school": that changes the content, not the English
		}
		if e.Kind != "gramatica" && e.Kind != "vocabulario" && e.Kind != "expressao" {
			e.Kind = "gramatica"
		}
		c.Mistakes = append(c.Mistakes, e)
		if len(c.Mistakes) == 3 {
			break
		}
	}
	if len(c.Mistakes) == 0 || c.Corrected == "" {
		c.Corrected = utterance
	}
	return c, nil
}

// aboutTheQuestion reports whether the explanation justifies the "correction"
// by what the teacher asked, instead of by a language rule.
func aboutTheQuestion(explanation string) bool {
	e := strings.ToLower(explanation)
	for _, w := range []string{"a pergunta", "o professor perguntou", "a professora perguntou", "foi perguntado", "the question", "o assunto era", "o contexto"} {
		if strings.Contains(e, w) {
			return true
		}
	}
	return false
}

// determiners the model loves to swap for one another when there is no mistake.
var determiners = map[string]bool{
	"my": true, "your": true, "his": true, "her": true, "its": true, "our": true, "their": true,
	"the": true, "a": true, "an": true, "this": true, "that": true, "these": true, "those": true, "some": true,
}

// onlyDeterminerSwap reports whether the "correction" only swapped a word like my/the/a
// for another of the same kind (the rest unchanged). Dropping or adding an article still
// counts as a mistake ("I go to the school" → "I go to school").
func onlyDeterminerSwap(wrong, right string) bool {
	a, b := strings.Fields(normalizeSentence(wrong)), strings.Fields(normalizeSentence(right))
	if len(a) != len(b) {
		return false
	}
	swaps := 0
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		if !determiners[a[i]] || !determiners[b[i]] {
			return false
		}
		swaps++
	}
	return swaps > 0
}

// normalizeSentence keeps only letters, digits, apostrophes and single spaces, in lower case.
func normalizeSentence(s string) string {
	var b strings.Builder
	for _, f := range strings.Fields(strings.ToLower(strings.ReplaceAll(s, "’", "'"))) {
		f = strings.TrimFunc(f, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
		if f == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(f)
	}
	return b.String()
}

// correctionSentence builds what the teacher says before the answer.
func correctionSentence(mistakes []Mistake) string {
	if len(mistakes) == 0 {
		return ""
	}
	parts := make([]string, 0, 2)
	for _, e := range mistakes[:min(2, len(mistakes))] {
		parts = append(parts, fmt.Sprintf("say %q, not %q", e.Right, e.Wrong))
	}
	if len(parts) == 1 {
		return "Small correction: " + parts[0] + "."
	}
	return "Small corrections: " + parts[0] + ", and " + parts[1] + "."
}

// withKnowledge adds the student's profile to the system prompt and puts, before the
// student's utterance, the passages from the materials closest to what they said.
func (s *Session) withKnowledge(ctx context.Context, msgs []llm.Message, utterance string, ev Events) []llm.Message {
	s.remembered(msgs)
	k := s.t.opts.Knowledge
	if k == nil {
		return msgs
	}
	if c := k.Context(); c != "" {
		msgs[0] = llm.Message{Role: "system", Content: msgs[0].Content + "\n\n" + c}
	}

	// What to search for: the student's utterance and, if it is short ("yes", "maybe"),
	// also the teacher's last line, which is where the topic is.
	teacher := ""
	for i := len(msgs) - 2; i >= 1; i-- {
		if msgs[i].Role == "assistant" {
			teacher = msgs[i].Content
			break
		}
	}
	query := knowledge.BuildQuery(teacher, utterance)
	if query == "" {
		return msgs
	}
	found, err := k.Search(ctx, query, 3)
	if err != nil {
		if s.t.opts.Log != nil {
			s.t.opts.Log("busca nos materiais falhou", "erro", err)
		}
		return msgs
	}
	if len(found) == 0 {
		return msgs
	}
	var sb strings.Builder
	sb.WriteString("Relevant excerpts from materials the student has already studied. They are only a reference: use them if they help you answer THIS message (a word, a structure the student already knows). Do not change the subject to them, do not quiz the student on them, and do not reuse their examples lesson after lesson: the conversation follows what the student wants to talk about. Never mention excerpts or file names.\n")
	var sources []string
	seen := map[string]bool{}
	for i, a := range found {
		fmt.Fprintf(&sb, "\n[%d] %s\n", i+1, a.Text)
		if !seen[a.Material] {
			seen[a.Material] = true
			sources = append(sources, a.Material)
		}
	}
	ev.Sources(sources)

	last := msgs[len(msgs)-1]
	out := append(msgs[:len(msgs)-1:len(msgs)-1], llm.Message{Role: "system", Content: sb.String()}, last)
	return out
}

func (s *Session) trimHistory() {
	if extra := len(s.history) - 1 - s.t.opts.MaxHistory; extra > 0 {
		s.history = append(s.history[:1], s.history[1+extra:]...)
	}
}

// StartDrill generates a new sentence and enters the pronunciation drill.
func (s *Session) StartDrill(ctx context.Context, ev Events) error {
	ev.Status(StageThinking)
	topic := topics[rand.IntN(len(topics))]
	payload := "Topic: " + topic
	if k := s.t.opts.Knowledge; k != nil {
		if wordList := k.Vocabulary(12); len(wordList) > 0 {
			payload = "Use one or two of these words the student has studied, in a natural sentence: " +
				strings.Join(wordList, ", ")
		}
	}
	sentence, err := s.t.llm.Chat(ctx, []llm.Message{
		{Role: "system", Content: promptSentence},
		{Role: "user", Content: payload},
	}, 0.9)
	if err != nil {
		return err
	}
	sentence = cleanSentence(sentence)
	if sentence == "" {
		return errors.New("o modelo não gerou uma frase")
	}

	s.mu.Lock()
	s.drill = &drill{sentence: sentence, attempt: 1}
	s.mu.Unlock()

	ev.DrillSentence(sentence, 1, s.t.opts.MaxAttempts)
	ev.Status(StageSpeaking)
	ev.Speak("Repeat after me.", tts.EN, 1)
	ev.Speak(sentence, tts.EN, 1)
	return nil
}

func (s *Session) evaluateDrill(ctx context.Context, wav []byte, ev Events) error {
	s.mu.Lock()
	d := *s.drill
	s.mu.Unlock()
	max := s.t.opts.MaxAttempts

	ev.Status(StageTranscribing)
	// Forces English: we want to know what an "English ear" understood.
	res, err := s.t.stt.Transcribe(ctx, wav, "en")
	if err != nil {
		return err
	}
	ev.Transcript(res.Text, "en", nil)

	r := DrillResult{
		Sentence:   d.sentence,
		Heard:      res.Text,
		Assessment: pronunciation.Compare(d.sentence, res.Words, s.t.opts.Threshold),
		Attempt:    d.attempt,
		Max:        max,
	}
	r.Passed = len(r.Mistakes) == 0
	r.Finished = r.Passed || d.attempt >= max

	if !r.Passed {
		ev.Status(StageThinking)
		var desc []string
		for _, e := range r.Mistakes {
			if e.Heard == "" {
				desc = append(desc, fmt.Sprintf("%q não foi ouvida", e.Expected))
			} else {
				desc = append(desc, fmt.Sprintf("%q foi entendida como %q", e.Expected, e.Heard))
			}
		}
		tip, err := s.t.llm.Chat(ctx, []llm.Message{
			{Role: "system", Content: promptTip},
			{Role: "user", Content: "Frase: " + d.sentence + "\nErros: " + strings.Join(desc, "; ")},
		}, 0.4)
		if err == nil {
			r.Tip = tip
		} else if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	ev.DrillResult(r)
	ev.Status(StageSpeaking)

	switch {
	case r.Passed && len(r.Suspects) == 0:
		ev.Speak("Perfect! Great pronunciation.", tts.EN, 1)
	case r.Passed:
		ev.Speak("Good! Just polish these words.", tts.EN, 1)
		for _, w := range r.Suspects {
			ev.Speak(w, tts.EN, 0.6)
		}
	default:
		if r.Tip != "" {
			ev.Speak(tts.Clean(r.Tip), tts.PT, 1.05)
		}
		ev.Speak("Listen.", tts.EN, 1)
		for _, e := range r.Mistakes {
			ev.Speak(e.Expected, tts.EN, 0.6)
		}
		if r.Finished {
			ev.Speak("Good effort! Let's move on.", tts.EN, 1)
		} else {
			ev.Speak("Let's try again.", tts.EN, 1)
			ev.Speak(d.sentence, tts.EN, 1)
		}
	}

	s.mu.Lock()
	if r.Finished {
		s.drill = nil
	} else if s.drill != nil {
		s.drill.attempt++
		next := s.drill.attempt
		s.mu.Unlock()
		ev.DrillSentence(d.sentence, next, max)
		return nil
	}
	s.mu.Unlock()
	return nil
}

func cleanSentence(s string) string {
	s = strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
	return strings.Trim(s, "\"'“”*")
}

// sentenceSplitter joins the stream chunks and returns complete sentences.
//
// With cedo > 0, the first chunk may come out at a comma (or ; or :) if it
// has at least "cedo" words: the voice starts before the sentence ends.
// After that, whole sentences only (the intonation sounds more natural).
type sentenceSplitter struct {
	buf      string
	early    int
	released bool
}

func (sp *sentenceSplitter) Push(delta string) []string {
	sp.buf += delta
	var out []string
	for {
		i := sentenceEnd(sp.buf)
		if i < 0 && !sp.released && sp.early > 0 {
			i = clauseEnd(sp.buf, sp.early)
		}
		if i < 0 {
			return out
		}
		if f := strings.TrimSpace(sp.buf[:i]); f != "" {
			out = append(out, f)
			sp.released = true
		}
		sp.buf = sp.buf[i:]
	}
}

// clauseEnd finds the end of a clause (comma, semicolon, colon)
// that already has at least minWords words.
func clauseEnd(s string, minWords int) int {
	for i := 0; i < len(s)-1; i++ {
		if strings.ContainsRune(",;:", rune(s[i])) && s[i+1] == ' ' && len(strings.Fields(s[:i])) >= minWords {
			return i + 1
		}
	}
	return -1
}

func (sp *sentenceSplitter) Flush() string {
	f := strings.TrimSpace(sp.buf)
	sp.buf = ""
	return f
}

func sentenceEnd(s string) int {
	for i := 0; i < len(s)-1; i++ {
		if strings.ContainsRune(".!?", rune(s[i])) && (s[i+1] == ' ' || s[i+1] == '\n') {
			return i + 1
		}
	}
	return -1
}
