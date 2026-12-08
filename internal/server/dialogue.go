package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cryty13/echo-teacher/internal/dialogue"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/ws"
)

// Dialogue module: the student chooses a topic and two characters act out the
// conversation, each with its own voice. The page is /dialogue and talks over /dialogue/ws.
//
// Page → server
//
//	{"type":"start","topic":"entrevista de emprego de TI","level":"","lines":12,"speed":0.9}
//	{"type":"continue","lines":8}   more lines in the same dialogue
//	{"type":"stop"}                  stops writing and generating voice
//	{"type":"speak","index":3,"speed":0.7}  says one line again (e.g. slowly)
//	{"type":"settings","speed":0.9}
//
// Server → page
//
//	ready (voices: one voice per character is possible), cast (cast, topic),
//	line (line), audio (index, gen, replay) + binary WAV, done (gen), error
type dialogueIn struct {
	Type  string  `json:"type"`
	Topic string  `json:"topic"`
	Level string  `json:"level"`
	Lines int     `json:"lines"`
	Speed float64 `json:"speed"`
	Index int     `json:"index"`
	Gen   int     `json:"gen"` // number chosen by the page, echoed in the messages of that generation
}

type dialogueOut struct {
	Type      string               `json:"type"`
	Gen       int                  `json:"gen,omitempty"`
	Topic     string               `json:"topic,omitempty"`
	Cast      []dialogue.Character `json:"cast,omitempty"`
	Utterance *dialogue.Utterance  `json:"line,omitempty"`
	Voice     string               `json:"voice,omitempty"`
	Index     int                  `json:"index"`
	Replay    bool                 `json:"replay,omitempty"`
	Voices    bool                 `json:"voices,omitempty"`
	Audio     bool                 `json:"audio,omitempty"` // the server generates the voice (otherwise the browser speaks)
	Level     string               `json:"level,omitempty"`
	Message   string               `json:"message,omitempty"`
	Ms        int64                `json:"ms,omitempty"`
}

// WithDialogue turns the dialogue module on.
func (s *Server) WithDialogue(l dialogue.Streamer) *Server {
	s.dialogueLLM = l
	return s
}

func (s *Server) routesDialogue(mux *http.ServeMux, page fs.FS) {
	mux.HandleFunc("GET /dialogue", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, page, "index.html") // the same page; it picks the screen from the path
	})
	mux.HandleFunc("GET /dialogue/ws", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" && !sameOrigin(r) {
			http.Error(w, "origem não permitida", http.StatusForbidden)
			return
		}
		if s.dialogueLLM == nil {
			http.Error(w, "diálogos desligados", http.StatusServiceUnavailable)
			return
		}
		conn, err := ws.Upgrade(w, r)
		if err != nil {
			s.log.Warn("websocket do diálogo recusado", "erro", err)
			return
		}
		s.handleDialogue(conn, r.Context())
	})
}

type dialogueSession struct {
	srv  *Server
	conn *ws.Conn
	ctx  context.Context

	mu     sync.Mutex
	script *dialogue.Script
	cancel context.CancelFunc
	end    chan struct{}

	speedMu sync.Mutex
	speed   float64
}

func (s *Server) handleDialogue(conn *ws.Conn, parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	defer conn.Close()
	d := &dialogueSession{srv: s, conn: conn, ctx: ctx, speed: 1}

	level := ""
	if s.studies != nil {
		level = s.studies.Context()
	}
	voices := false
	switch v := s.synth.(type) {
	case tts.Chain:
		voices = v.HasVoices()
	case tts.MultiVoice:
		voices = true
	}
	d.send(dialogueOut{Type: "ready", Voices: voices, Audio: s.synth != nil, Level: level})

	for {
		op, data, err := conn.Read()
		if err != nil {
			break
		}
		if op != ws.Text {
			continue
		}
		var in dialogueIn
		if json.Unmarshal(data, &in) != nil {
			continue
		}
		switch in.Type {
		case "start":
			if in.Speed > 0 {
				d.setSpeed(in.Speed)
			}
			r, err := dialogue.New(dialogue.Request{Topic: in.Topic, Level: d.level(in.Level), Lines: in.Lines})
			if err != nil {
				d.send(dialogueOut{Type: "error", Message: err.Error()})
				continue
			}
			d.runScript(in.Gen, r, func(ctx context.Context, speakLine func(dialogue.Utterance)) error {
				return r.Start(ctx, s.dialogueLLM, func(e []dialogue.Character) {
					d.send(dialogueOut{Type: "cast", Gen: in.Gen, Cast: e, Topic: r.Topic})
				}, speakLine)
			})
		case "continue":
			d.mu.Lock()
			r := d.script
			d.mu.Unlock()
			if r == nil {
				d.send(dialogueOut{Type: "error", Message: "comece um diálogo primeiro"})
				continue
			}
			d.runScript(in.Gen, r, func(ctx context.Context, speakLine func(dialogue.Utterance)) error {
				return r.Continue(ctx, s.dialogueLLM, in.Lines, speakLine)
			})
		case "stop":
			d.stop()
		case "settings":
			d.setSpeed(in.Speed)
		case "speak":
			go d.speakAgain(in.Index, in.Speed)
		}
	}
	d.stop()
}

func (d *dialogueSession) level(chosen string) string {
	if strings.TrimSpace(chosen) != "" {
		return chosen
	}
	if d.srv.studies != nil {
		return d.srv.studies.Context()
	}
	return ""
}

// runScript stops whatever is going on and starts a new generation: the LLM
// writes the lines and, at the same time, another goroutine generates the voice of each one,
// in order.
func (d *dialogueSession) runScript(gen int, r *dialogue.Script, write func(ctx context.Context, speakLine func(dialogue.Utterance)) error) {
	d.stop()
	d.mu.Lock()
	d.script = r
	ctx, cancel := context.WithTimeout(d.ctx, 5*time.Minute)
	end := make(chan struct{})
	d.cancel, d.end = cancel, end
	d.mu.Unlock()

	queue := make(chan dialogue.Utterance, 64)
	go func() { // voice, in order
		defer close(end)
		for f := range queue {
			if ctx.Err() != nil {
				continue
			}
			d.sendVoice(ctx, gen, r, f, d.getSpeed(), false)
		}
		if ctx.Err() == nil {
			d.send(dialogueOut{Type: "done", Gen: gen})
		}
	}()
	go func() { // text
		defer close(queue)
		start := time.Now()
		err := write(ctx, func(f dialogue.Utterance) {
			d.send(dialogueOut{Type: "line", Gen: gen, Utterance: &f, Voice: r.Voice(f.Who), Index: f.Index, Ms: time.Since(start).Milliseconds()})
			select {
			case queue <- f:
			case <-ctx.Done():
			}
		})
		if err != nil && ctx.Err() == nil {
			d.srv.log.Warn("diálogo falhou", "erro", err)
			d.send(dialogueOut{Type: "error", Gen: gen, Message: err.Error()})
		}
	}()
}

func (d *dialogueSession) stop() {
	d.mu.Lock()
	cancel, end := d.cancel, d.end
	d.cancel, d.end = nil, nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
		<-end
	}
}

// sendVoice generates the audio of one line with the character's voice.
func (d *dialogueSession) sendVoice(ctx context.Context, gen int, r *dialogue.Script, f dialogue.Utterance, speed float64, replay bool) {
	if d.srv.synth == nil {
		return // no voice on the server: the page speaks with the browser's voice
	}
	voice := r.Voice(f.Who)

	var wav []byte
	var err error
	if v, ok := d.srv.synth.(tts.MultiVoice); ok {
		wav, err = v.SynthesizeVoice(ctx, f.Text, voice, speed)
	} else {
		wav, err = d.srv.synth.Synthesize(ctx, f.Text, tts.EN, speed)
	}
	if err != nil {
		if ctx.Err() == nil {
			d.srv.log.Warn("voz do diálogo falhou", "erro", err)
		}
		return
	}
	meta, _ := json.Marshal(dialogueOut{Type: "audio", Gen: gen, Index: f.Index, Replay: replay})
	_ = d.conn.WriteMany(ws.Message{Type: ws.Text, Data: meta}, ws.Message{Type: ws.Binary, Data: wav})
}

func (d *dialogueSession) speakAgain(index int, speed float64) {
	d.mu.Lock()
	r := d.script
	d.mu.Unlock()
	if r == nil {
		return
	}
	f, ok := r.Utterance(index)
	if !ok {
		return
	}
	if speed <= 0 {
		speed = d.getSpeed()
	}
	ctx, cancel := context.WithTimeout(d.ctx, time.Minute)
	defer cancel()
	d.sendVoice(ctx, 0, r, f, clampSpeed(speed), true)
}

func (d *dialogueSession) setSpeed(v float64) {
	d.speedMu.Lock()
	d.speed = clampSpeed(v)
	d.speedMu.Unlock()
}

func (d *dialogueSession) getSpeed() float64 {
	d.speedMu.Lock()
	defer d.speedMu.Unlock()
	return d.speed
}

func (d *dialogueSession) send(m dialogueOut) {
	b, _ := json.Marshal(m)
	_ = d.conn.WriteText(b)
}
