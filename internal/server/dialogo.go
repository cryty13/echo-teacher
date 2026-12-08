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

// Módulo de diálogos: o aluno escolhe um tema e dois personagens encenam a
// conversa, cada um com a sua voz. A página é /dialogo e conversa por /dialogo/ws.
//
// Cliente → servidor
//
//	{"type":"start","tema":"entrevista de emprego de TI","nivel":"","linhas":12,"speed":0.9}
//	{"type":"continue","linhas":8}   mais falas no mesmo diálogo
//	{"type":"stop"}                  para de escrever e de gerar voz
//	{"type":"speak","index":3,"speed":0.7}  fala uma linha de novo (ex.: devagar)
//	{"type":"settings","speed":0.9}
//
// Servidor → cliente
//
//	ready (vozes: dá para ter uma voz por personagem), cast (elenco, tema),
//	line (fala), audio (index, gen, replay) + WAV binário, done (gen), error
type dialogoIn struct {
	Type   string  `json:"type"`
	Tema   string  `json:"tema"`
	Nivel  string  `json:"nivel"`
	Linhas int     `json:"linhas"`
	Speed  float64 `json:"speed"`
	Index  int     `json:"index"`
	Gen    int     `json:"gen"` // número escolhido pela página, volta nas mensagens dessa geração
}

type dialogoOut struct {
	Type    string                `json:"type"`
	Gen     int                   `json:"gen,omitempty"`
	Tema    string                `json:"tema,omitempty"`
	Elenco  []dialogue.Personagem `json:"elenco,omitempty"`
	Fala    *dialogue.Fala        `json:"fala,omitempty"`
	Voz     string                `json:"voz,omitempty"`
	Index   int                   `json:"index"`
	Replay  bool                  `json:"replay,omitempty"`
	Vozes   bool                  `json:"vozes,omitempty"`
	Audio   bool                  `json:"audio,omitempty"` // o servidor gera a voz (senão, o navegador fala)
	Nivel   string                `json:"nivel,omitempty"`
	Message string                `json:"message,omitempty"`
	Ms      int64                 `json:"ms,omitempty"`
}

// ComDialogo liga o módulo de diálogos.
func (s *Server) ComDialogo(l dialogue.Streamer) *Server {
	s.dialogo = l
	return s
}

func (s *Server) rotasDialogo(mux *http.ServeMux, pagina fs.FS) {
	mux.HandleFunc("GET /dialogo", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, pagina, "dialogo.html")
	})
	mux.HandleFunc("GET /dialogo/ws", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" && !mesmaOrigem(r) {
			http.Error(w, "origem não permitida", http.StatusForbidden)
			return
		}
		if s.dialogo == nil {
			http.Error(w, "diálogos desligados", http.StatusServiceUnavailable)
			return
		}
		conn, err := ws.Upgrade(w, r)
		if err != nil {
			s.log.Warn("websocket do diálogo recusado", "erro", err)
			return
		}
		s.handleDialogo(conn, r.Context())
	})
}

type sessaoDialogo struct {
	srv  *Server
	conn *ws.Conn
	ctx  context.Context

	mu      sync.Mutex
	roteiro *dialogue.Roteiro
	cancel  context.CancelFunc
	fim     chan struct{}

	speedMu sync.Mutex
	speed   float64
}

func (s *Server) handleDialogo(conn *ws.Conn, parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	defer conn.Close()
	d := &sessaoDialogo{srv: s, conn: conn, ctx: ctx, speed: 1}

	nivel := ""
	if s.estudos != nil {
		nivel = s.estudos.Contexto()
	}
	vozes := false
	switch v := s.synth.(type) {
	case tts.Chain:
		vozes = v.TemVozes()
	case tts.ComVozes:
		vozes = true
	}
	d.send(dialogoOut{Type: "ready", Vozes: vozes, Audio: s.synth != nil, Nivel: nivel})

	for {
		op, data, err := conn.Read()
		if err != nil {
			break
		}
		if op != ws.Text {
			continue
		}
		var in dialogoIn
		if json.Unmarshal(data, &in) != nil {
			continue
		}
		switch in.Type {
		case "start":
			if in.Speed > 0 {
				d.setSpeed(in.Speed)
			}
			r, err := dialogue.Novo(dialogue.Pedido{Tema: in.Tema, Nivel: d.nivel(in.Nivel), Linhas: in.Linhas})
			if err != nil {
				d.send(dialogoOut{Type: "error", Message: err.Error()})
				continue
			}
			d.rodar(in.Gen, r, func(ctx context.Context, falar func(dialogue.Fala)) error {
				return r.Comecar(ctx, s.dialogo, func(e []dialogue.Personagem) {
					d.send(dialogoOut{Type: "cast", Gen: in.Gen, Elenco: e, Tema: r.Tema})
				}, falar)
			})
		case "continue":
			d.mu.Lock()
			r := d.roteiro
			d.mu.Unlock()
			if r == nil {
				d.send(dialogoOut{Type: "error", Message: "comece um diálogo primeiro"})
				continue
			}
			d.rodar(in.Gen, r, func(ctx context.Context, falar func(dialogue.Fala)) error {
				return r.Continuar(ctx, s.dialogo, in.Linhas, falar)
			})
		case "stop":
			d.parar()
		case "settings":
			d.setSpeed(in.Speed)
		case "speak":
			go d.falarDeNovo(in.Index, in.Speed)
		}
	}
	d.parar()
}

func (d *sessaoDialogo) nivel(escolhido string) string {
	if strings.TrimSpace(escolhido) != "" {
		return escolhido
	}
	if d.srv.estudos != nil {
		return d.srv.estudos.Contexto()
	}
	return ""
}

// rodar para o que estiver acontecendo e começa uma geração nova: o LLM
// escreve as falas e, ao mesmo tempo, outra goroutine gera a voz de cada uma,
// em ordem.
func (d *sessaoDialogo) rodar(gen int, r *dialogue.Roteiro, escrever func(ctx context.Context, falar func(dialogue.Fala)) error) {
	d.parar()
	d.mu.Lock()
	d.roteiro = r
	ctx, cancel := context.WithTimeout(d.ctx, 5*time.Minute)
	fim := make(chan struct{})
	d.cancel, d.fim = cancel, fim
	d.mu.Unlock()

	fila := make(chan dialogue.Fala, 64)
	go func() { // voz, em ordem
		defer close(fim)
		for f := range fila {
			if ctx.Err() != nil {
				continue
			}
			d.mandarVoz(ctx, gen, r, f, d.getSpeed(), false)
		}
		if ctx.Err() == nil {
			d.send(dialogoOut{Type: "done", Gen: gen})
		}
	}()
	go func() { // texto
		defer close(fila)
		inicio := time.Now()
		err := escrever(ctx, func(f dialogue.Fala) {
			d.send(dialogoOut{Type: "line", Gen: gen, Fala: &f, Voz: r.Voz(f.Quem), Index: f.Indice, Ms: time.Since(inicio).Milliseconds()})
			select {
			case fila <- f:
			case <-ctx.Done():
			}
		})
		if err != nil && ctx.Err() == nil {
			d.srv.log.Warn("diálogo falhou", "erro", err)
			d.send(dialogoOut{Type: "error", Gen: gen, Message: err.Error()})
		}
	}()
}

func (d *sessaoDialogo) parar() {
	d.mu.Lock()
	cancel, fim := d.cancel, d.fim
	d.cancel, d.fim = nil, nil
	d.mu.Unlock()
	if cancel != nil {
		cancel()
		<-fim
	}
}

// mandarVoz gera o áudio de uma fala com a voz do personagem.
func (d *sessaoDialogo) mandarVoz(ctx context.Context, gen int, r *dialogue.Roteiro, f dialogue.Fala, speed float64, replay bool) {
	if d.srv.synth == nil {
		return // sem voz no servidor: a página fala com a voz do navegador
	}
	voz := r.Voz(f.Quem)

	var wav []byte
	var err error
	if v, ok := d.srv.synth.(tts.ComVozes); ok {
		wav, err = v.SynthesizeVoz(ctx, f.Texto, voz, speed)
	} else {
		wav, err = d.srv.synth.Synthesize(ctx, f.Texto, tts.EN, speed)
	}
	if err != nil {
		if ctx.Err() == nil {
			d.srv.log.Warn("voz do diálogo falhou", "erro", err)
		}
		return
	}
	meta, _ := json.Marshal(dialogoOut{Type: "audio", Gen: gen, Index: f.Indice, Replay: replay})
	_ = d.conn.WriteMany(ws.Message{Type: ws.Text, Data: meta}, ws.Message{Type: ws.Binary, Data: wav})
}

func (d *sessaoDialogo) falarDeNovo(index int, speed float64) {
	d.mu.Lock()
	r := d.roteiro
	d.mu.Unlock()
	if r == nil {
		return
	}
	f, ok := r.Fala(index)
	if !ok {
		return
	}
	if speed <= 0 {
		speed = d.getSpeed()
	}
	ctx, cancel := context.WithTimeout(d.ctx, time.Minute)
	defer cancel()
	d.mandarVoz(ctx, 0, r, f, clampSpeed(speed), true)
}

func (d *sessaoDialogo) setSpeed(v float64) {
	d.speedMu.Lock()
	d.speed = clampSpeed(v)
	d.speedMu.Unlock()
}

func (d *sessaoDialogo) getSpeed() float64 {
	d.speedMu.Lock()
	defer d.speedMu.Unlock()
	return d.speed
}

func (d *sessaoDialogo) send(m dialogoOut) {
	b, _ := json.Marshal(m)
	_ = d.conn.WriteText(b)
}
