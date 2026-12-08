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
	"github.com/cryty13/echo-teacher/internal/memory"
	"github.com/cryty13/echo-teacher/internal/timing"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/tutor"
	"github.com/cryty13/echo-teacher/internal/ws"
)

// Protocol (see docs/protocol.md for the full list).
//
// Client → server (JSON text):
//   {"type":"audio_start","sampleRate":16000}  starts an utterance (interrupts the teacher)
//   (binary)                                   chunks of 16-bit mono PCM audio
//   {"type":"audio_end"}                       finished speaking
//   {"type":"text","text":"..."}               typed message
//   {"type":"drill"} / {"type":"drill_stop"}   enters / leaves the pronunciation drill
//   {"type":"cancel"}                          interrupts the current answer
//   {"type":"settings","speed":0.85}           voice speed (0.5 to 1.5; 1 = normal)
//   {"type":"repeat","speed":0.7}              repeats the last line more slowly
//   {"type":"speak","text":"...","speed":1}    says a text again (a sentence not understood)
//   {"type":"mode","mode":"restaurante"}       changes the kind of lesson (resets the conversation)
//   {"type":"suggest","text":"...","id":"x"}   suggestions for how to answer this line
//   {"type":"settings","speed":1,"corrections":false,"aiFilter":false,"prefetch":false}
//                                              speed and toggles (absent = unchanged)
//
// With prefetch on (ready.prefetch), after each written answer the
// server sends on its own: preparing (turn), translation (turn, text|message),
// suggestion (turn, index, one suggestion as soon as it is ready) and suggestions
// (turn, all|message), with "ms" since the prefetch began. The "suggest" request
// also gets suggestion (id, index) for each suggestion and suggestions at the end.
//   {"type":"listen_start"} / {"type":"listen_stop"}  turns hands-free on / off
//
// Server → client: ready, turn_start, status, transcript, delta, audio (+ binary WAV),
// speak_text, drill_sentence, drill_result, done, error.

type inMsg struct {
	Type       string  `json:"type"`
	Text       string  `json:"text"`
	SampleRate int     `json:"sampleRate"`
	Speed      float64 `json:"speed"`
	Mode       string  `json:"mode"`
	ID         string  `json:"id"`

	// "settings": page toggles (absent = unchanged)
	Corrections *bool `json:"corrections,omitempty"`
	FilterAI    *bool `json:"aiFilter,omitempty"`
	Prepare     *bool `json:"prefetch,omitempty"`
	// "settings": how hard the teacher's English is ("" = follow the profile)
	Level *string `json:"level,omitempty"`
}

// pageToggles are the toggles the page shows.
type pageToggles struct {
	Corrections bool `json:"corrections"`
	AIFilter    bool `json:"aiFilter"`
	Prefetch    bool `json:"prefetch"`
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
	Timing      *timing.Measures   `json:"timing,omitempty"`
	On          bool               `json:"on,omitempty"`
	Modes       []tutor.Mode       `json:"modes,omitempty"`
	ID          string             `json:"id,omitempty"`
	Suggestions []tutor.Suggestion `json:"suggestions,omitempty"`
	Mode        string             `json:"mode,omitempty"`
	State       string             `json:"state,omitempty"`
	Correction  *tutor.Correction  `json:"correction,omitempty"`
	Message     string             `json:"message,omitempty"`
	Prepare     bool               `json:"prefetch,omitempty"`
	Options     *pageToggles       `json:"options,omitempty"`
	Ms          int64              `json:"ms,omitempty"`
	Index       int                `json:"index,omitempty"`
	Memory      bool               `json:"memory,omitempty"` // ready: lessons are remembered (shows "Encerrar aula")
	Report      *memory.Report     `json:"report,omitempty"` // lesson_report
}

const (
	maxAudioBytes = 2 * audio.SampleRate * 120 // 2 minutes of speech
	minAudioSecs  = 0.3
)

// session ties a WebSocket connection to a tutor conversation.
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

	listener *listener // hands-free (nil = off)

	lastVoice atomic.Int64 // last turn that has already sent audio (the teacher started speaking)

	speedMu sync.Mutex
	speed   float64 // voice speed chosen by the student (1 = normal)

	noPrefetch atomic.Bool // the student turned off the prefetch of translation and suggestions
}

func (c *session) options() *pageToggles {
	o := c.sess.Toggles()
	return &pageToggles{Corrections: o.Corrections, AIFilter: o.AIFilter, Prefetch: c.srv.prefetch && !c.noPrefetch.Load()}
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
	done  bool // end-of-turn marker (goes in order, after the audio)

	round *timing.Round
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

	voice := ""
	if c.srv.synth != nil {
		voice = c.srv.synth.Name()
	}
	c.send(outMsg{Type: "ready", Voice: voice, Modes: tutor.Modes(), Mode: "conversa", Prepare: c.srv.prefetch, Options: c.options(), Memory: c.srv.memory != nil})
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
			if c.listener != nil {
				c.listener.receive(data)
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
			c.cancelTurn("você apertou para falar") // talking over the teacher interrupts it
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

		case "end_lesson":
			c.endLesson("aula encerrada", true, true)

		case "mode":
			mode := in.Mode
			c.endLesson("mudou o modo", false, false) // each mode is a lesson of its own
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.StartMode(ctx, mode, ev)
			})
			c.send(outMsg{Type: "mode", Mode: mode})

		case "drill_stop":
			c.cancelTurn("treino parado")
			c.sess.StopDrill()
			c.send(outMsg{Type: "done", Turn: c.currentTurn()})

		case "cancel":
			c.cancelTurn("botão parar")

		case "listen_start":
			if c.listener == nil {
				e, err := newListener(c, in.SampleRate)
				if err != nil {
					c.send(outMsg{Type: "error", Message: err.Error()})
					continue
				}
				c.listener = e
			}
			c.send(outMsg{Type: "listening", On: true})

		case "listen_stop":
			if c.listener != nil {
				c.listener.stop()
				c.listener = nil
			}
			c.send(outMsg{Type: "listening", On: false})

		case "speak":
			phrase, factor := in.Text, clampSpeed(in.Speed)
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.SayAgain(ctx, phrase, factor, ev)
			})

		case "suggest":
			// Not a turn: it interrupts neither the teacher nor the voice queue.
			phrase, id := in.Text, in.ID
			go func() {
				ctx, cancel := context.WithTimeout(c.ctx, c.srv.timeout)
				defer cancel()
				sug, err := c.sess.Suggest(ctx, phrase, func(i int, sg tutor.Suggestion) {
					c.send(outMsg{Type: "suggestion", ID: id, Index: i, Suggestions: []tutor.Suggestion{sg}})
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
			c.sess.SetToggles(in.Corrections, in.FilterAI)
			if in.Level != nil {
				if err := c.sess.SetLevel(*in.Level); err != nil {
					c.send(outMsg{Type: "error", Message: err.Error()})
				}
			}
			if in.Prepare != nil {
				c.noPrefetch.Store(!*in.Prepare)
			}
			c.send(outMsg{Type: "settings", Speed: c.voiceSpeed(), Options: c.options()})

		case "repeat":
			factor := clampSpeed(in.Speed)
			if in.Speed == 0 {
				factor = 0.7
			}
			c.startTurn(func(ctx context.Context, ev tutor.Events) error {
				return c.sess.RepeatSlow(ctx, factor, ev)
			})

		default:
			c.send(outMsg{Type: "error", Message: "tipo desconhecido: " + in.Type})
		}
	}
	if c.listener != nil {
		c.listener.stop()
	}
	c.cancelTurn("página fechada")
	c.endLesson("página fechada", false, false)
}

// startTurn interrupts the current turn and starts another in a goroutine.
// It may be called by the WebSocket reader and by the listener (hands-free).
func (c *session) startTurn(fn func(context.Context, tutor.Events) error) {
	c.turnMu.Lock()
	defer c.turnMu.Unlock()
	c.cancelTurnLocked("chegou uma mensagem nova")
	c.turnID++
	id := c.turnID

	turnCtx, cancel := context.WithCancel(c.ctx) // valid until the next turn (includes the queued audio)
	done := make(chan struct{})
	c.turnCancel, c.turnDone = cancel, done
	c.send(outMsg{Type: "turn_start", Turn: id})

	go func() {
		defer close(done)
		workCtx, stop := context.WithTimeout(turnCtx, c.srv.timeout)
		defer stop()

		round := timing.New()
		ev := &events{c: c, ctx: turnCtx, turn: id, round: round}
		err := fn(workCtx, ev)
		if err == nil && turnCtx.Err() == nil {
			c.prefetch(turnCtx, id, ev.writtenText())
		}
		switch {
		case turnCtx.Err() != nil:
			return // interrupted by the student: nothing to say
		case errors.Is(err, context.DeadlineExceeded):
			c.send(outMsg{Type: "error", Turn: id, Message: "a resposta demorou demais"})
		case err != nil:
			c.srv.log.Warn("rodada falhou", "erro", err)
			c.send(outMsg{Type: "error", Turn: id, Message: err.Error()})
		}
		c.enqueue(turnCtx, speakJob{ctx: turnCtx, turn: id, done: true, round: round})
	}()
}

// endLesson closes the current lesson for the memory between lessons: the
// conversation so far is summarised and stored in the background. With reset
// the conversation starts over; with report the result goes back to the page.
func (c *session) endLesson(reason string, reset, report bool) {
	m := c.srv.memory
	if m == nil {
		if report {
			c.send(outMsg{Type: "error", Message: "a memória entre aulas está desligada"})
		}
		return
	}
	c.cancelTurn(reason)
	rec := c.sess.TakeLesson(reset)
	c.srv.pending.Add(1)
	go func() {
		defer c.srv.pending.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		rep, err := m.End(ctx, rec)
		if err != nil {
			c.srv.log.Warn("fim da aula", "erro", err)
		}
		c.srv.log.Info("aula encerrada", "motivo", reason, "falas", rep.Turns, "erros", len(rep.Mistakes), "guardada", rep.Saved)
		if report {
			c.send(outMsg{Type: "lesson_report", Report: &rep})
		}
	}()
}

func (c *session) cancelTurn(reason string) {
	c.turnMu.Lock()
	defer c.turnMu.Unlock()
	c.cancelTurnLocked(reason)
}

func (c *session) currentTurn() int {
	c.turnMu.Lock()
	defer c.turnMu.Unlock()
	return c.turnID
}

// cancelTurnLocked stops the current turn. If it was still working
// (writing the answer), it logs the reason to the terminal: this helps explain an
// answer that "vanished".
func (c *session) cancelTurnLocked(reason string) {
	if c.turnCancel == nil {
		return
	}
	select {
	case <-c.turnDone:
	default:
		c.srv.log.Info("rodada interrompida antes de terminar", "turno", c.turnID, "motivo", reason)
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

// speaker generates the audio of the sentences in order, while the LLM is still writing the next ones.
func (c *session) speaker() {
	for {
		var j speakJob
		select {
		case <-c.ctx.Done():
			return
		case j = <-c.speakQ:
		}
		if j.ctx.Err() != nil {
			continue // interrupted turn: discard
		}
		if j.done {
			if j.round.HasMeasures() {
				m := j.round.Measure()
				c.send(outMsg{Type: "timing", Turn: j.turn, Timing: &m})
				c.srv.log.Info("rodada", "turno", j.turn, "tempos", m.String())
			}
			c.send(outMsg{Type: "done", Turn: j.turn, InDrill: c.sess.InDrill()})
			continue
		}
		speed := j.speed * c.voiceSpeed()
		if c.srv.synth == nil {
			j.round.Mark(timing.FirstVoice)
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
			j.round.Mark(timing.FirstVoice)
			c.send(outMsg{Type: "speak_text", Turn: j.turn, Text: j.text, Lang: string(j.lang), Speed: speed})
			continue
		}
		j.round.Mark(timing.FirstVoice)
		c.srv.log.Debug("voz gerada", "ms", time.Since(start).Milliseconds(), "phrase", j.text)

		c.lastVoice.Store(int64(j.turn))
		meta, _ := json.Marshal(outMsg{Type: "audio", Turn: j.turn, Text: j.text, Lang: string(j.lang)})
		_ = c.conn.WriteMany(ws.Message{Type: ws.Text, Data: meta}, ws.Message{Type: ws.Binary, Data: wav})
	}
}

func (c *session) send(m outMsg) {
	b, _ := json.Marshal(m)
	_ = c.conn.WriteText(b)
}

// prefetch prefetches the translation and the suggestions for the answer that was just
// written, both at the same time. Valid until the next turn: if the student
// speaks first, whatever is missing is cancelled (so the teacher is not delayed).
func (c *session) prefetch(turnCtx context.Context, turn int, phrase string) {
	phrase = strings.TrimSpace(phrase)
	if !c.srv.prefetch || c.noPrefetch.Load() || phrase == "" || c.sess.InDrill() {
		return
	}
	c.send(outMsg{Type: "preparing", Turn: turn})
	ctx, cancel := context.WithTimeout(turnCtx, c.srv.timeout)
	start := time.Now()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		tr, err := c.srv.tutor.TranslateSpeech(ctx, phrase)
		ms := time.Since(start).Milliseconds()
		if err != nil {
			c.send(outMsg{Type: "translation", Turn: turn, Message: reason(ctx, err)})
			return
		}
		c.send(outMsg{Type: "translation", Turn: turn, Text: tr, Ms: ms})
		c.srv.log.Debug("tradução adiantada", "turno", turn, "ms", ms)
	}()
	go func() {
		defer wg.Done()
		sug, err := c.sess.Suggest(ctx, phrase, func(i int, sg tutor.Suggestion) {
			c.send(outMsg{Type: "suggestion", Turn: turn, Index: i, Suggestions: []tutor.Suggestion{sg}, Ms: time.Since(start).Milliseconds()})
		})
		ms := time.Since(start).Milliseconds()
		if err != nil {
			c.send(outMsg{Type: "suggestions", Turn: turn, Message: reason(ctx, err)})
			return
		}
		c.send(outMsg{Type: "suggestions", Turn: turn, Suggestions: sug, Ms: ms})
		c.srv.log.Debug("sugestões adiantadas", "turno", turn, "ms", ms)
	}()
	go func() { wg.Wait(); cancel() }()
}

func reason(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return "cancelado"
	}
	return err.Error()
}

// events implements tutor.Events for one turn.
type events struct {
	c     *session
	ctx   context.Context
	turn  int
	round *timing.Round

	mu      sync.Mutex
	written strings.Builder // everything that went into the bubble (the "delta" messages)
}

func (e *events) writtenText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.written.String()
}

func (e *events) Status(stage string) {
	e.c.send(outMsg{Type: "status", Turn: e.turn, Stage: stage})
}

func (e *events) Transcript(text, language string, suspects []string) {
	e.round.Mark(timing.Transcribed)
	e.c.send(outMsg{Type: "transcript", Turn: e.turn, Text: text, Language: language, Suspects: suspects})
}

func (e *events) Delta(text string) {
	e.round.Mark(timing.FirstChunk)
	e.round.MarkAlways(timing.LastChunk)
	e.mu.Lock()
	e.written.WriteString(text)
	e.mu.Unlock()
	e.c.send(outMsg{Type: "delta", Turn: e.turn, Text: text})
}

func (e *events) Speak(text string, lang tts.Lang, speed float64) {
	if text == "" {
		return
	}
	e.round.Mark(timing.FirstSentence)
	e.c.enqueue(e.ctx, speakJob{ctx: e.ctx, turn: e.turn, text: text, lang: lang, speed: speed, round: e.round})
}

func (e *events) DrillSentence(sentence string, attempt, max int) {
	e.c.send(outMsg{Type: "drill_sentence", Turn: e.turn, Text: sentence, Attempt: attempt, Max: max})
}

func (e *events) Corrections(c tutor.Correction) {
	e.round.Mark(timing.Analyzed)
	e.c.send(outMsg{Type: "corrections", Turn: e.turn, Correction: &c})
}

func (e *events) Sources(materials []string) {
	e.c.send(outMsg{Type: "sources", Turn: e.turn, Sources: materials})
}

func (e *events) DrillResult(r tutor.DrillResult) {
	e.c.send(outMsg{Type: "drill_result", Turn: e.turn, Result: &r})
}
