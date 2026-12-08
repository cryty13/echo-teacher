// Package tutor é o cérebro do professor: conversa, histórico e treino de
// pronúncia. Não sabe nada de terminal nem de WebSocket: quem o usa recebe os
// acontecimentos pela interface Events e decide como mostrar e falar.
package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"unicode"

	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/pronunciation"
	"github.com/cryty13/echo-teacher/internal/stt"
	"github.com/cryty13/echo-teacher/internal/tts"
)

// Chatter é o que o tutor precisa do LLM.
type Chatter interface {
	Chat(ctx context.Context, msgs []llm.Message, temperature float64) (string, error)
	ChatJSON(ctx context.Context, msgs []llm.Message) (string, error)
	Stream(ctx context.Context, msgs []llm.Message, onDelta func(string)) (string, error)
}

// Transcriber é o que o tutor precisa do reconhecimento de fala.
type Transcriber interface {
	Transcribe(ctx context.Context, wav []byte, language string) (stt.Result, error)
}

// KnowledgeSource é o que o aluno já estudou (RAG). Opcional.
type KnowledgeSource interface {
	Context() string // perfil + resumo dos materiais, para o system prompt
	Search(ctx context.Context, consulta string, k int) ([]knowledge.Result, error)
	Vocabulary(n int) []string
}

// Etapas mostradas para o usuário.
const (
	StageTranscribing = "transcribing"
	StageThinking     = "thinking"
	StageSpeaking     = "speaking"
)

// Events recebe tudo o que acontece numa rodada. As implementações não podem
// bloquear por muito tempo (o terminal fala na hora; o WebSocket enfileira).
type Events interface {
	Status(stage string)
	Transcript(text, language string, suspects []string)
	Delta(text string)                               // pedaço da resposta escrita
	Speak(text string, lang tts.Lang, speed float64) // algo para falar em voz alta
	DrillSentence(sentence string, attempt, max int)
	DrillResult(r DrillResult)
	Sources(materiais []string) // materiais usados para responder (RAG)
	Corrections(c Correction)   // análise da fala do aluno (pode vir sem erros)
}

// Mistake é um erro encontrado na fala do aluno.
type Mistake struct {
	Wrong       string `json:"errado"`
	Right       string `json:"certo"`
	Kind        string `json:"tipo"` // gramatica, vocabulario, expressao
	Explanation string `json:"explicacao"`
}

// Correction é o resultado da análise de uma fala.
type Correction struct {
	Original  string    `json:"original"`
	Corrected string    `json:"corrigida"`
	Mistakes  []Mistake `json:"erros"`
}

// DrillResult é o resultado de uma tentativa no treino de pronúncia.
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

// Options ajusta o comportamento do tutor.
type Options struct {
	Threshold   float64 // confiança abaixo disso = pronúncia suspeita
	MaxHistory  int     // mensagens lembradas (fora o system prompt)
	MaxAttempts int     // tentativas por frase no treino
	Corrections bool    // analisa cada fala em paralelo e fala a correção antes da resposta
	EarlyWords  int     // começa a falar na primeira vírgula depois de N palavras (0 = só frases inteiras)
	Guardrail   bool    // verifica em paralelo se o pedido é sobre aprender inglês
	Analyzer    Chatter // modelo para a análise das correções (nil = o mesmo da conversa)
	Knowledge   KnowledgeSource
	Log         func(msg string, args ...any) // opcional
}

// Tutor guarda as dependências; cada conversa é uma Session.
type Tutor struct {
	llm  Chatter
	stt  Transcriber
	opts Options

	cacheMu       sync.Mutex
	cacheTraducao map[string]Translation
}

// New cria o tutor.
func New(chatter Chatter, transcriber Transcriber, opts Options) *Tutor {
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 3
	}
	if opts.MaxHistory <= 0 {
		opts.MaxHistory = 20
	}
	return &Tutor{llm: chatter, stt: transcriber, opts: opts, cacheTraducao: map[string]Translation{}}
}

// ErrEmpty indica que não deu para entender nada no áudio.
var ErrEmpty = errors.New("não entendi nada, tente de novo")

// Session é uma conversa com um aluno. Os métodos não devem ser chamados ao
// mesmo tempo: quem usa garante uma rodada por vez.
type Session struct {
	t *Tutor

	mu        sync.Mutex
	history   []llm.Message
	drill     *drill
	correcoes []Correction // erros desta conversa (base para a memória entre aulas)
	modo      string       // instrução do modo de aula atual ("" = conversa livre)
	modoID    string

	// Chaves da página (zero = o padrão do professor).
	semCorrecao bool // não corrige nada (nem a análise, nem o professor)
	semFiltroIA bool // sem o filtro de assunto por IA (a trava por regras continua)
}

// Toggles são as chaves que a página liga e desliga durante a aula.
type Toggles struct {
	Corrections bool `json:"correcoes"` // corrigir os erros do aluno
	AIFilter    bool `json:"filtroIA"`  // filtro de assunto por IA (além da trava por regras)
}

// Toggles devolve as chaves desta sessão.
func (s *Session) Toggles() Toggles {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Toggles{Corrections: !s.semCorrecao, AIFilter: !s.semFiltroIA}
}

// SetToggles liga ou desliga as chaves (nil = não mexe). Vale a partir da
// próxima fala. Menos coisas ligadas = resposta mais rápida: a resposta roda
// sozinha no Ollama e nada a segura.
func (s *Session) SetToggles(correcoes, filtroIA *bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if correcoes != nil {
		s.semCorrecao = !*correcoes
	}
	if filtroIA != nil {
		s.semFiltroIA = !*filtroIA
	}
}

// corrigeNada: a chave "Correções" desligada ou um modo sem correção.
func (s *Session) corrigeNada() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.semCorrecao || modos[s.modoID].semCorrecao
}

// usaAnalise: a análise em paralelo (o cartão de correção) vale para esta fala.
func (s *Session) usaAnalise() bool {
	return s.t.opts.Corrections && !s.corrigeNada()
}

// usaFiltroIA: o filtro de assunto por IA vale para esta fala.
func (s *Session) usaFiltroIA() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.semFiltroIA
}

// Corrections devolve as correções feitas nesta conversa.
func (s *Session) Corrections() []Correction {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Correction(nil), s.correcoes...)
}

type drill struct {
	sentence string
	attempt  int
}

// NewSession começa uma conversa nova.
func (t *Tutor) NewSession() *Session {
	return &Session{t: t, history: []llm.Message{{Role: "system", Content: promptConversa}}}
}

// Greet faz a saudação inicial.
func (s *Session) Greet(ev Events) {
	s.mu.Lock()
	s.history = append(s.history, llm.Message{Role: "assistant", Content: saudacao})
	s.mu.Unlock()
	ev.Delta(saudacao)
	ev.Speak(saudacao, tts.EN, 1)
}

// InDrill diz se a sessão está no treino de pronúncia.
func (s *Session) InDrill() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drill != nil
}

// StopDrill sai do treino de pronúncia.
func (s *Session) StopDrill() {
	s.mu.Lock()
	s.drill = nil
	s.mu.Unlock()
}

// RepeatSlow repete a última fala do professor mais devagar (no treino, a frase
// para repetir). factor < 1 deixa mais lento.
func (s *Session) RepeatSlow(_ context.Context, factor float64, ev Events) error {
	s.mu.Lock()
	texto := ""
	if s.drill != nil {
		texto = s.drill.sentence
	} else {
		for i := len(s.history) - 1; i > 0; i-- {
			if s.history[i].Role == "assistant" {
				texto = s.history[i].Content
				break
			}
		}
	}
	s.mu.Unlock()
	if texto == "" {
		return errors.New("ainda não tenho nada para repetir")
	}
	return s.SayAgain(context.Background(), texto, factor, ev)
}

// SayAgain fala de novo um texto (uma frase que o aluno não entendeu, por
// exemplo), frase por frase, na velocidade pedida.
func (s *Session) SayAgain(_ context.Context, texto string, factor float64, ev Events) error {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return errors.New("nada para falar")
	}
	if r := []rune(texto); len(r) > 1000 {
		texto = string(r[:1000])
	}
	ev.Status(StageSpeaking)
	var sp sentenceSplitter
	for _, frase := range append(sp.Push(texto+" "), sp.Flush()) {
		if frase = tts.Clean(frase); frase != "" {
			ev.Speak(frase, tts.EN, factor)
		}
	}
	return nil
}

// HandleAudio processa uma fala: no treino, avalia a pronúncia; fora dele, conversa.
func (s *Session) HandleAudio(ctx context.Context, wav []byte, ev Events) error {
	if s.InDrill() {
		return s.evaluateDrill(ctx, wav, ev)
	}
	ev.Status(StageTranscribing)
	res, err := s.t.stt.Transcribe(ctx, wav, "")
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

// HandleTranscript conversa a partir de um texto que já foi transcrito (pela
// transcrição ao vivo), sem passar pelo Whisper.
func (s *Session) HandleTranscript(ctx context.Context, text, language string, ev Events) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmpty
	}
	ev.Transcript(text, language, nil)
	return s.reply(ctx, text, nil, ev)
}

// HandleText conversa a partir de um texto digitado.
func (s *Session) HandleText(ctx context.Context, text string, ev Events) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmpty
	}
	s.StopDrill()
	ev.Transcript(text, "", nil)
	return s.reply(ctx, text, nil, ev)
}

// analisar pede ao LLM a lista de erros da fala, em JSON, e filtra o que não faz sentido.
func (s *Session) analisar(ctx context.Context, fala, anterior string) (*Correction, error) {
	pedido := "Student said: " + fala
	if anterior != "" {
		pedido = "Teacher's previous message (context only, do not check it): " + anterior + "\n" + pedido
	}
	analisador := s.t.opts.Analyzer
	if analisador == nil {
		analisador = s.t.llm
	}
	resp, err := analisador.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptAnalise},
		{Role: "user", Content: pedido},
	})
	if err != nil {
		return nil, err
	}
	return lerCorrecao(fala, resp)
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }

func lerCorrecao(fala, resp string) (*Correction, error) {
	if i, j := strings.Index(resp, "{"), strings.LastIndex(resp, "}"); i >= 0 && j > i {
		resp = resp[i : j+1]
	}
	var bruto struct {
		SentenceCorrect *bool `json:"frase_correta"`
		Mistakes        []struct {
			Mistake
			Severity string `json:"gravidade"`
		} `json:"erros"`
		Corrected string `json:"corrigida"`
	}
	if err := json.Unmarshal([]byte(resp), &bruto); err != nil {
		return nil, fmt.Errorf("análise veio fora do formato: %w", err)
	}
	c := &Correction{Original: fala, Corrected: strings.TrimSpace(bruto.Corrected)}
	falaNorm := normalizarFrase(fala)
	if bruto.SentenceCorrect != nil && *bruto.SentenceCorrect {
		bruto.Mistakes = nil // o próprio modelo disse que a frase está certa
	}
	for _, eg := range bruto.Mistakes {
		e := eg.Mistake
		if strings.EqualFold(strings.TrimSpace(eg.Severity), "estilo") {
			continue // está certo, só seria outro jeito de dizer
		}
		e.Wrong, e.Right = strings.TrimSpace(e.Wrong), strings.TrimSpace(e.Right)
		e.Kind = strings.ToLower(strings.TrimSpace(e.Kind))
		switch {
		case e.Wrong == "" || e.Right == "":
			continue
		case normalizarFrase(e.Wrong) == normalizarFrase(e.Right):
			continue // "correção" que não muda nada (só pontuação ou maiúscula)
		case !strings.Contains(falaNorm, normalizarFrase(e.Wrong)):
			continue // o modelo inventou um trecho que o aluno não disse
		case soTrocaDeDeterminante(e.Wrong, e.Right):
			continue // "my exam" → "the exam": os dois estão certos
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
		c.Corrected = fala
	}
	return c, nil
}

// determinantes que o modelo adora trocar entre si sem haver erro.
var determinantes = map[string]bool{
	"my": true, "your": true, "his": true, "her": true, "its": true, "our": true, "their": true,
	"the": true, "a": true, "an": true, "this": true, "that": true, "these": true, "those": true, "some": true,
}

// soTrocaDeDeterminante diz se a "correção" só trocou uma palavra como my/the/a
// por outra do mesmo tipo (o resto igual). Tirar ou pôr um artigo continua
// valendo como erro ("I go to the school" → "I go to school").
func soTrocaDeDeterminante(errado, certo string) bool {
	a, b := strings.Fields(normalizarFrase(errado)), strings.Fields(normalizarFrase(certo))
	if len(a) != len(b) {
		return false
	}
	trocas := 0
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		if !determinantes[a[i]] || !determinantes[b[i]] {
			return false
		}
		trocas++
	}
	return trocas > 0
}

// normalizarFrase deixa só letras, números, apóstrofo e espaços simples, em minúsculas.
func normalizarFrase(s string) string {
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

// fraseDeCorrecao monta o que o professor fala antes da resposta.
func fraseDeCorrecao(erros []Mistake) string {
	if len(erros) == 0 {
		return ""
	}
	partes := make([]string, 0, 2)
	for _, e := range erros[:min(2, len(erros))] {
		partes = append(partes, fmt.Sprintf("say %q, not %q", e.Right, e.Wrong))
	}
	if len(partes) == 1 {
		return "Small correction: " + partes[0] + "."
	}
	return "Small corrections: " + partes[0] + ", and " + partes[1] + "."
}

// comConhecimento junta o perfil do aluno ao system prompt e coloca, antes da
// fala do aluno, os trechos dos materiais mais parecidos com o que ele disse.
func (s *Session) comConhecimento(ctx context.Context, msgs []llm.Message, fala string, ev Events) []llm.Message {
	k := s.t.opts.Knowledge
	if k == nil {
		return msgs
	}
	if c := k.Context(); c != "" {
		msgs[0] = llm.Message{Role: "system", Content: msgs[0].Content + "\n\n" + c}
	}

	// O que procurar: a fala do aluno e, se ela for curta ("yes", "maybe"),
	// também a última fala do professor, que é onde está o assunto.
	professor := ""
	for i := len(msgs) - 2; i >= 1; i-- {
		if msgs[i].Role == "assistant" {
			professor = msgs[i].Content
			break
		}
	}
	consulta := knowledge.BuildQuery(professor, fala)
	if consulta == "" {
		return msgs
	}
	achados, err := k.Search(ctx, consulta, 3)
	if err != nil {
		if s.t.opts.Log != nil {
			s.t.opts.Log("busca nos materiais falhou", "erro", err)
		}
		return msgs
	}
	if len(achados) == 0 {
		return msgs
	}
	var sb strings.Builder
	sb.WriteString("Relevant excerpts from materials the student has already studied. Use them when helpful (reuse their examples, vocabulary and grammar). Never mention excerpts or file names.\n")
	var fontes []string
	visto := map[string]bool{}
	for i, a := range achados {
		fmt.Fprintf(&sb, "\n[%d] %s\n", i+1, a.Text)
		if !visto[a.Material] {
			visto[a.Material] = true
			fontes = append(fontes, a.Material)
		}
	}
	ev.Sources(fontes)

	ultima := msgs[len(msgs)-1]
	out := append(msgs[:len(msgs)-1:len(msgs)-1], llm.Message{Role: "system", Content: sb.String()}, ultima)
	return out
}

func (s *Session) trimHistory() {
	if extra := len(s.history) - 1 - s.t.opts.MaxHistory; extra > 0 {
		s.history = append(s.history[:1], s.history[1+extra:]...)
	}
}

// StartDrill gera uma frase nova e entra no treino de pronúncia.
func (s *Session) StartDrill(ctx context.Context, ev Events) error {
	ev.Status(StageThinking)
	tema := temas[rand.IntN(len(temas))]
	pedido := "Topic: " + tema
	if k := s.t.opts.Knowledge; k != nil {
		if palavras := k.Vocabulary(12); len(palavras) > 0 {
			pedido = "Use one or two of these words the student has studied, in a natural sentence: " +
				strings.Join(palavras, ", ")
		}
	}
	frase, err := s.t.llm.Chat(ctx, []llm.Message{
		{Role: "system", Content: promptFrase},
		{Role: "user", Content: pedido},
	}, 0.9)
	if err != nil {
		return err
	}
	frase = cleanSentence(frase)
	if frase == "" {
		return errors.New("o modelo não gerou uma frase")
	}

	s.mu.Lock()
	s.drill = &drill{sentence: frase, attempt: 1}
	s.mu.Unlock()

	ev.DrillSentence(frase, 1, s.t.opts.MaxAttempts)
	ev.Status(StageSpeaking)
	ev.Speak("Repeat after me.", tts.EN, 1)
	ev.Speak(frase, tts.EN, 1)
	return nil
}

func (s *Session) evaluateDrill(ctx context.Context, wav []byte, ev Events) error {
	s.mu.Lock()
	d := *s.drill
	s.mu.Unlock()
	max := s.t.opts.MaxAttempts

	ev.Status(StageTranscribing)
	// Força inglês: queremos saber o que um "ouvido inglês" entendeu.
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
			{Role: "system", Content: promptDica},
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

// sentenceSplitter junta os pedaços do streaming e devolve frases completas.
//
// Com cedo > 0, o primeiro pedaço pode sair já numa vírgula (ou ; ou :) se
// tiver pelo menos "cedo" palavras: a voz começa antes de a frase terminar.
// Depois disso, só frases inteiras (a entonação fica mais natural).
type sentenceSplitter struct {
	buf    string
	cedo   int
	soltou bool
}

func (sp *sentenceSplitter) Push(delta string) []string {
	sp.buf += delta
	var out []string
	for {
		i := sentenceEnd(sp.buf)
		if i < 0 && !sp.soltou && sp.cedo > 0 {
			i = clauseEnd(sp.buf, sp.cedo)
		}
		if i < 0 {
			return out
		}
		if f := strings.TrimSpace(sp.buf[:i]); f != "" {
			out = append(out, f)
			sp.soltou = true
		}
		sp.buf = sp.buf[i:]
	}
}

// clauseEnd acha o fim de uma oração (vírgula, ponto e vírgula, dois-pontos)
// que já tenha pelo menos minPalavras palavras.
func clauseEnd(s string, minPalavras int) int {
	for i := 0; i < len(s)-1; i++ {
		if strings.ContainsRune(",;:", rune(s[i])) && s[i+1] == ' ' && len(strings.Fields(s[:i])) >= minPalavras {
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
