package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cryty13/echo-teacher/internal/audio"
	"github.com/cryty13/echo-teacher/internal/timing"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/tutor"
	"github.com/cryty13/echo-teacher/internal/ws"
)

// Protocolo (veja docs/protocol.md para a lista completa).
//
// Cliente → servidor (texto JSON):
//   {"type":"audio_start","sampleRate":16000}  começa a fala (interrompe o professor)
//   (binário)                                  pedaços de áudio PCM 16 bits mono
//   {"type":"audio_end"}                       terminou de falar
//   {"type":"text","text":"..."}               mensagem digitada
//   {"type":"drill"} / {"type":"drill_stop"}   entra / sai do treino de pronúncia
//   {"type":"cancel"}                          interrompe a resposta atual
//   {"type":"settings","speed":0.85}           velocidade da voz (0.5 a 1.5; 1 = normal)
//   {"type":"repeat","speed":0.7}              repete a última fala mais devagar
//   {"type":"speak","text":"...","speed":1}    fala de novo um texto (frase que não entendeu)
//   {"type":"mode","mode":"restaurante"}       muda o tipo de aula (zera a conversa)
//   {"type":"suggest","text":"...","id":"x"}   sugestões de como responder a essa fala
//   {"type":"settings","speed":1,"corrections":false,"filterAI":false,"prepare":false}
//                                              velocidade e chaves (ausente = não mexe)
//
// Com o preparo ligado (ready.prepare), depois de cada resposta escrita o
// servidor manda sozinho: preparing (turn), translation (turn, text|message),
// suggestion (turn, index, uma sugestão assim que fica pronta) e suggestions
// (turn, todas|message), com "ms" desde o começo do preparo. O pedido "suggest"
// também recebe suggestion (id, index) a cada sugestão e suggestions no fim.
//   {"type":"listen_start"} / {"type":"listen_stop"}  liga / desliga o mãos livres
//
// Servidor → cliente: ready, turn_start, status, transcript, delta, audio (+ binário WAV),
// speak_text, drill_sentence, drill_result, done, error.

type inMsg struct {
	Type       string  `json:"type"`
	Text       string  `json:"text"`
	SampleRate int     `json:"sampleRate"`
	Speed      float64 `json:"speed"`
	Mode       string  `json:"mode"`
	ID         string  `json:"id"`

	// "settings": chaves da página (ausente = não mexe)
	Corrections *bool `json:"corrections,omitempty"`
	FilterAI    *bool `json:"filterAI,omitempty"`
	Prepare     *bool `json:"prepare,omitempty"`
}

// opcoesPagina são as chaves que a página mostra.
type opcoesPagina struct {
	Correcoes bool `json:"correcoes"`
	FiltroIA  bool `json:"filtroIA"`
	Adiantar  bool `json:"adiantar"`
}

type outMsg struct {
	Type        string             `json:"type"`
	Turn        int                `json:"turn,omitempty"`
	Stage       string             `json:"stage,omitempty"`
	Text        string             `json:"text,omitempty"`
	Language    string             `json:"language,omitempty"`
	Suspects    []string           `json:"suspects,omitempty"`
	Lang        string             `json:"lang,omitempty"`
	Speed       float64            `json:"speed,omitempty"`
	Attempt     int                `json:"attempt,omitempty"`
	Max         int                `json:"max,omitempty"`
	Result      *tutor.DrillResult `json:"result,omitempty"`
	InDrill     bool               `json:"inDrill,omitempty"`
	Voice       string             `json:"voice,omitempty"`
	Sources     []string           `json:"sources,omitempty"`
	Timing      *timing.Medidas    `json:"timing,omitempty"`
	On          bool               `json:"on,omitempty"`
	Modes       []tutor.Modo       `json:"modes,omitempty"`
	ID          string             `json:"id,omitempty"`
	Suggestions []tutor.Sugestao   `json:"suggestions,omitempty"`
	Mode        string             `json:"mode,omitempty"`
	State       string             `json:"state,omitempty"`
	Correction  *tutor.Correcao    `json:"correction,omitempty"`
	Message     string             `json:"message,omitempty"`
	Prepare     bool               `json:"prepare,omitempty"`
	Options     *opcoesPagina      `json:"options,omitempty"`
	Ms          int64              `json:"ms,omitempty"`
	Index       int                `json:"index,omitempty"`
}

const (
	maxAudioBytes = 2 * audio.SampleRate * 120 // 2 minutos de fala
	minAudioSecs  = 0.3
)

// session liga uma conexão WebSocket a uma conversa do tutor.
type session struct {
	srv  *Server
	conn *ws.Conn
	sess *tutor.Session

	ctx    context.Context
	speakQ chan speakJob

	turnMu     sync.Mutex
	turnID     int
	turnCancel context.CancelFunc
	turnDone   chan struct{}

	escuta *escuta // mãos livres (nil = desligado)

	ultimaVoz atomic.Int64 // última rodada que já mandou áudio (o professor começou a falar)

	speedMu sync.Mutex
	speed   float64 // velocidade da voz escolhida pelo aluno (1 = normal)

	semAdiantar atomic.Bool // o aluno desligou o adiantamento de tradução e sugestões
}

func (c *session) opcoes() *opcoesPagina {
	o := c.sess.Opcoes()
	return &opcoesPagina{Correcoes: o.Correcoes, FiltroIA: o.FiltroIA, Adiantar: c.srv.preparar && !c.semAdiantar.Load()}
}

func (c *session) voiceSpeed() float64 {
	c.speedMu.Lock()
	defer c.speedMu.Unlock()
	return c.speed
}

func (c *session) setVoiceSpeed(v float64) {
	c.speedMu.Lock()
	c.speed = clampSpeed(v)
	c.speedMu.Unlock()
}

func clampSpeed(v float64) float64 {
	switch {
	case v <= 0:
		return 1
	case v < 0.5:
		return 0.5
	case v > 1.5:
		return 1.5
	}
	return v
}

type speakJob struct {
	ctx   context.Context
	turn  int
	text  string
	lang  tts.Lang
	speed float64
	done  bool // marcador de fim da rodada (vai na ordem, depois do áudio)

	rodada *timing.Rodada
}

func newSession(srv *Server, conn *ws.Conn) *session {
	return &session{
		srv:    srv,
		conn:   conn,
		sess:   srv.tutor.NewSession(),
		speakQ: make(chan speakJob, 256),
		speed:  1,
	}
}

func (c *session) run(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	c.ctx = ctx
	defer c.conn.Close()

	go c.speaker()

	voz := ""
	if c.srv.synth != nil {
		voz = c.srv.synth.Name()
	}
	c.send(outMsg{Type: "ready", Voice: voz, Modes: tutor.Modos(), Mode: "conversa", Prepare: c.srv.preparar, Options: c.opcoes()})
	c.startTurn(func(_ context.Context, ev tutor.Events) error {
		c.sess.Greet(ev)
		return nil
	})

	var (
		rec       []byte
		recording bool
		rate      = audio.SampleRate
	)
	for {
		typ, data, err := c.conn.Read()
		if err != nil {
			break
		}
		if typ == ws.Binary {
			if c.escuta != nil {
				c.escuta.receber(data)
				continue
			}
			if recording && len(rec)+len(data) <= maxAudioBytes {
				rec = append(rec, data...)
			}
			continue
		}

		var in inMsg
		if err := json.Unmarshal(data, &in); err != nil {
			c.send(outMsg{Type: "error", Message: "mensagem inválida"})
			continue
		}
		switch in.Type {
		case "audio_start":
			c.cancelTurn("você apertou para falar") // falar por cima interrompe o professor
			recording, rec = true, rec[:0]
			rate = audio.SampleRate
			if in.SampleRate > 0 {
				rate = in.SampleRate
			}

		case "audio_end":
			if !recording {
				continue
			}
			recording = false
			if audio.DurationPCM(rec, rate) < minAudioSecs {
				c.send(outMsg{Type: "error", Message: "áudio muito curto, segure o botão enquanto fala"})
				continue
			}
			wav := audio.EncodeWAV(append([]byte(nil), rec...), rate, 1)
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.HandleAudio(ctx, wav, ev)
			})

		case "text":
			text := in.Text
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.HandleText(ctx, text, ev)
			})

		case "drill":
			c.startTurn(c.sess.StartDrill)

		case "mode":
			modo := in.Mode
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.StartMode(ctx, modo, ev)
			})
			c.send(outMsg{Type: "mode", Mode: modo})

		case "drill_stop":
			c.cancelTurn("treino parado")
			c.sess.StopDrill()
			c.send(outMsg{Type: "done", Turn: c.turnoAtual()})

		case "cancel":
			c.cancelTurn("botão parar")

		case "listen_start":
			if c.escuta == nil {
				e, err := novaEscuta(c, in.SampleRate)
				if err != nil {
					c.send(outMsg{Type: "error", Message: err.Error()})
					continue
				}
				c.escuta = e
			}
			c.send(outMsg{Type: "listening", On: true})

		case "listen_stop":
			if c.escuta != nil {
				c.escuta.parar()
				c.escuta = nil
			}
			c.send(outMsg{Type: "listening", On: false})

		case "speak":
			texto, fator := in.Text, clampSpeed(in.Speed)
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.SayAgain(ctx, texto, fator, ev)
			})

		case "suggest":
			// Não é uma rodada: não interrompe o professor nem a fila de voz.
			texto, id := in.Text, in.ID
			go func() {
				ctx, cancel := context.WithTimeout(c.ctx, c.srv.timeout)
				defer cancel()
				sug, err := c.sess.Sugerir(ctx, texto, func(i int, sg tutor.Sugestao) {
					c.send(outMsg{Type: "suggestion", ID: id, Index: i, Suggestions: []tutor.Sugestao{sg}})
				})
				if err != nil {
					c.send(outMsg{Type: "suggestions", ID: id, Message: err.Error()})
					return
				}
				c.send(outMsg{Type: "suggestions", ID: id, Suggestions: sug})
			}()

		case "settings":
			if in.Speed > 0 {
				c.setVoiceSpeed(in.Speed)
			}
			c.sess.DefinirOpcoes(in.Corrections, in.FilterAI)
			if in.Prepare != nil {
				c.semAdiantar.Store(!*in.Prepare)
			}
			c.send(outMsg{Type: "settings", Speed: c.voiceSpeed(), Options: c.opcoes()})

		case "repeat":
			fator := clampSpeed(in.Speed)
			if in.Speed == 0 {
				fator = 0.7
			}
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.RepeatSlow(ctx, fator, ev)
			})

		default:
			c.send(outMsg{Type: "error", Message: "tipo desconhecido: " + in.Type})
		}
	}
	if c.escuta != nil {
		c.escuta.parar()
	}
	c.cancelTurn("página fechada")
}

// startTurn interrompe a rodada atual e começa outra numa goroutine.
// Pode ser chamado pela leitura do WebSocket e pela escuta (mãos livres).
func (c *session) startTurn(fn func(context.Context, tutor.Events) error) {
	c.turnMu.Lock()
	defer c.turnMu.Unlock()
	c.cancelTurnLocked("chegou uma mensagem nova")
	c.turnID++
	id := c.turnID

	turnCtx, cancel := context.WithCancel(c.ctx) // vale até a próxima rodada (inclui o áudio na fila)
	done := make(chan struct{})
	c.turnCancel, c.turnDone = cancel, done
	c.send(outMsg{Type: "turn_start", Turn: id})

	go func() {
		defer close(done)
		workCtx, stop := context.WithTimeout(turnCtx, c.srv.timeout)
		defer stop()

		rodada := timing.Nova()
		ev := &events{c: c, ctx: turnCtx, turn: id, rodada: rodada}
		err := fn(workCtx, ev)
		if err == nil && turnCtx.Err() == nil {
			c.preparar(turnCtx, id, ev.textoEscrito())
		}
		switch {
		case turnCtx.Err() != nil:
			return // interrompida pelo aluno: nada a dizer
		case errors.Is(err, context.DeadlineExceeded):
			c.send(outMsg{Type: "error", Turn: id, Message: "a resposta demorou demais"})
		case err != nil:
			c.srv.log.Warn("rodada falhou", "erro", err)
			c.send(outMsg{Type: "error", Turn: id, Message: err.Error()})
		}
		c.enqueue(turnCtx, speakJob{ctx: turnCtx, turn: id, done: true, rodada: rodada})
	}()
}

func (c *session) cancelTurn(motivo string) {
	c.turnMu.Lock()
	defer c.turnMu.Unlock()
	c.cancelTurnLocked(motivo)
}

func (c *session) turnoAtual() int {
	c.turnMu.Lock()
	defer c.turnMu.Unlock()
	return c.turnID
}

// cancelTurnLocked para a rodada atual. Se ela ainda estava trabalhando
// (escrevendo a resposta), avisa no terminal o motivo: ajuda a entender uma
// resposta que "sumiu".
func (c *session) cancelTurnLocked(motivo string) {
	if c.turnCancel == nil {
		return
	}
	select {
	case <-c.turnDone:
	default:
		c.srv.log.Info("rodada interrompida antes de terminar", "turno", c.turnID, "motivo", motivo)
	}
	c.turnCancel()
	<-c.turnDone
	c.turnCancel = nil
}

func (c *session) enqueue(ctx context.Context, j speakJob) {
	select {
	case c.speakQ <- j:
	case <-ctx.Done():
	}
}

// speaker gera o áudio das frases em ordem, enquanto o LLM ainda escreve as próximas.
func (c *session) speaker() {
	for {
		var j speakJob
		select {
		case <-c.ctx.Done():
			return
		case j = <-c.speakQ:
		}
		if j.ctx.Err() != nil {
			continue // rodada interrompida: descarta
		}
		if j.done {
			if j.rodada.TemMedidas() {
				m := j.rodada.Medir()
				c.send(outMsg{Type: "timing", Turn: j.turn, Timing: &m})
				c.srv.log.Info("rodada", "turno", j.turn, "tempos", m.String())
				c.srv.log.Info("rodada", "turno", j.turn, "tempos", m.String())
			}
			c.send(outMsg{Type: "done", Turn: j.turn, InDrill: c.sess.InDrill()})
			continue
		}
		speed := j.speed * c.voiceSpeed()
		if c.srv.synth == nil {
			j.rodada.Marcar(timing.PrimeiraVoz)
			c.send(outMsg{Type: "speak_text", Turn: j.turn, Text: j.text, Lang: string(j.lang), Speed: speed})
			continue
		}

		start := time.Now()
		wav, err := c.srv.synth.Synthesize(j.ctx, j.text, j.lang, speed)
		if j.ctx.Err() != nil {
			continue
		}
		if err != nil {
			c.srv.log.Warn("voz falhou, o navegador vai falar", "erro", err)
			j.rodada.Marcar(timing.PrimeiraVoz)
			c.send(outMsg{Type: "speak_text", Turn: j.turn, Text: j.text, Lang: string(j.lang), Speed: speed})
			continue
		}
		j.rodada.Marcar(timing.PrimeiraVoz)
		c.srv.log.Debug("voz gerada", "ms", time.Since(start).Milliseconds(), "texto", j.text)

		c.ultimaVoz.Store(int64(j.turn))
		meta, _ := json.Marshal(outMsg{Type: "audio", Turn: j.turn, Text: j.text, Lang: string(j.lang)})
		_ = c.conn.WriteMany(ws.Message{Type: ws.Text, Data: meta}, ws.Message{Type: ws.Binary, Data: wav})
	}
}

func (c *session) send(m outMsg) {
	b, _ := json.Marshal(m)
	_ = c.conn.WriteText(b)
}

// preparar adianta a tradução e as sugestões da resposta que acabou de ser
// escrita, as duas ao mesmo tempo. Vale até a próxima rodada: se o aluno
// falar antes, o que faltar é cancelado (para não atrasar o professor).
func (c *session) preparar(turnCtx context.Context, turn int, texto string) {
	texto = strings.TrimSpace(texto)
	if !c.srv.preparar || c.semAdiantar.Load() || texto == "" || c.sess.InDrill() {
		return
	}
	c.send(outMsg{Type: "preparing", Turn: turn})
	ctx, cancel := context.WithTimeout(turnCtx, c.srv.timeout)
	inicio := time.Now()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		tr, err := c.srv.tutor.TraduzirFala(ctx, texto)
		ms := time.Since(inicio).Milliseconds()
		if err != nil {
			c.send(outMsg{Type: "translation", Turn: turn, Message: motivo(ctx, err)})
			return
		}
		c.send(outMsg{Type: "translation", Turn: turn, Text: tr, Ms: ms})
		c.srv.log.Debug("tradução adiantada", "turno", turn, "ms", ms)
	}()
	go func() {
		defer wg.Done()
		sug, err := c.sess.Sugerir(ctx, texto, func(i int, sg tutor.Sugestao) {
			c.send(outMsg{Type: "suggestion", Turn: turn, Index: i, Suggestions: []tutor.Sugestao{sg}, Ms: time.Since(inicio).Milliseconds()})
		})
		ms := time.Since(inicio).Milliseconds()
		if err != nil {
			c.send(outMsg{Type: "suggestions", Turn: turn, Message: motivo(ctx, err)})
			return
		}
		c.send(outMsg{Type: "suggestions", Turn: turn, Suggestions: sug, Ms: ms})
		c.srv.log.Debug("sugestões adiantadas", "turno", turn, "ms", ms)
	}()
	go func() { wg.Wait(); cancel() }()
}

func motivo(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return "cancelado"
	}
	return err.Error()
}

// events implementa tutor.Events para uma rodada.
type events struct {
	c      *session
	ctx    context.Context
	turn   int
	rodada *timing.Rodada

	mu      sync.Mutex
	escrito strings.Builder // tudo o que foi para a bolha (os "delta")
}

func (e *events) textoEscrito() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.escrito.String()
}

func (e *events) Status(stage string) {
	e.c.send(outMsg{Type: "status", Turn: e.turn, Stage: stage})
}

func (e *events) Transcript(text, language string, suspects []string) {
	e.rodada.Marcar(timing.Transcrito)
	e.c.send(outMsg{Type: "transcript", Turn: e.turn, Text: text, Language: language, Suspects: suspects})
}

func (e *events) Delta(text string) {
	e.rodada.Marcar(timing.PrimeiroPedaco)
	e.rodada.MarcarSempre(timing.UltimoPedaco)
	e.mu.Lock()
	e.escrito.WriteString(text)
	e.mu.Unlock()
	e.c.send(outMsg{Type: "delta", Turn: e.turn, Text: text})
}

func (e *events) Speak(text string, lang tts.Lang, speed float64) {
	if text == "" {
		return
	}
	e.rodada.Marcar(timing.PrimeiraFrase)
	e.c.enqueue(e.ctx, speakJob{ctx: e.ctx, turn: e.turn, text: text, lang: lang, speed: speed, rodada: e.rodada})
}

func (e *events) DrillSentence(sentence string, attempt, max int) {
	e.c.send(outMsg{Type: "drill_sentence", Turn: e.turn, Text: sentence, Attempt: attempt, Max: max})
}

func (e *events) Corrections(c tutor.Correcao) {
	e.rodada.Marcar(timing.Analisado)
	e.c.send(outMsg{Type: "corrections", Turn: e.turn, Correction: &c})
}

func (e *events) Sources(materiais []string) {
	e.c.send(outMsg{Type: "sources", Turn: e.turn, Sources: materiais})
}

func (e *events) DrillResult(r tutor.DrillResult) {
	e.c.send(outMsg{Type: "drill_result", Turn: e.turn, Result: &r})
}
