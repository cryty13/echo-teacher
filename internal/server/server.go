// Package server expõe o professor pela web: a página (embutida no binário)
// e o WebSocket /ws, por onde sobe o áudio do microfone e descem o texto e a voz.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/cryty13/echo-teacher/internal/dialogue"
	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/memory"
	"github.com/cryty13/echo-teacher/internal/stt"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/tutor"
	"github.com/cryty13/echo-teacher/internal/vad"
	"github.com/cryty13/echo-teacher/internal/ws"
)

//go:embed web
var webFS embed.FS

// Server é o servidor HTTP + WebSocket.
type Server struct {
	tutor   *tutor.Tutor
	synth   tts.Synthesizer // nil = o navegador fala sozinho
	timeout time.Duration
	log     *slog.Logger

	studies         *knowledge.Base // nil = RAG desligado
	noStudiesReason string

	ear listenOptions // mãos livres e transcrição ao vivo

	prefetch bool // adianta tradução e sugestões de cada resposta

	dialogueLLM dialogue.Streamer // módulo de diálogos (nil = desligado)

	models ModelSwitcher // the conversation model, switchable from the page (nil = fixed)

	memory  *memory.Memory // what the teacher remembers between lessons (nil = off)
	pending sync.WaitGroup // lessons still being summarised and stored
}

// WithMemory turns on the memory between lessons: when a lesson ends it is
// summarised and stored, and the student can see and erase what is kept.
func (s *Server) WithMemory(m *memory.Memory) *Server {
	s.memory = m
	return s
}

// WithPrefetch liga o adiantamento: assim que o professor termina de escrever
// uma resposta, o servidor já pede a tradução e as sugestões (em paralelo) e
// manda para a página, para o clique mostrar na hora.
func (s *Server) WithPrefetch(on bool) *Server {
	s.prefetch = on
	return s
}

type listenOptions struct {
	vad            *vad.Filter
	pause          float32        // silêncio que encerra a fala (s)
	streaming      *stt.Streaming // legendas ao vivo (nil = sem)
	finalStreaming bool           // usar o texto ao vivo como transcrição final (mais rápido, só inglês)
}

// WithHandsFree liga o modo mãos livres (precisa do VAD) e, se streaming não
// for nil, as legendas ao vivo.
func (s *Server) WithHandsFree(f *vad.Filter, pause float32, streaming *stt.Streaming, finalStreaming bool) *Server {
	s.ear = listenOptions{vad: f, pause: pause, streaming: streaming, finalStreaming: finalStreaming && streaming != nil}
	return s
}

// New cria o servidor.
func New(t *tutor.Tutor, synth tts.Synthesizer, timeout time.Duration, log *slog.Logger) *Server {
	return &Server{tutor: t, synth: synth, timeout: timeout, log: log, noStudiesReason: "não configurado"}
}

// WithStudies liga as rotas de perfil e materiais (RAG). Com base nil, a página
// mostra o motivo de estar desligado.
func (s *Server) WithStudies(base *knowledge.Base, reasonIfOff string) *Server {
	s.studies, s.noStudiesReason = base, reasonIfOff
	return s
}

// Handler devolve as rotas.
func (s *Server) Handler() http.Handler {
	page, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(page))
	mux.HandleFunc("GET /ws", s.handleWS)
	s.routesStudies(mux)
	s.routeTranslation(mux)
	s.routeTranslateSpeech(mux)
	s.routesDialogue(mux, page)
	s.routesMemory(mux)
	s.routesModels(mux)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	return mux
}

// Run sobe o servidor e para quando o contexto for cancelado.
// onReady é chamado com a URL assim que o servidor estiver ouvindo.
func (s *Server) Run(ctx context.Context, addr string, onReady func(url string)) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	if onReady != nil {
		address := ln.Addr().String()
		if host, port, err := net.SplitHostPort(address); err == nil && (host == "0.0.0.0" || host == "::") {
			address = net.JoinHostPort("localhost", port) // ouvindo em tudo (Docker): no navegador é localhost
		}
		onReady("http://" + address)
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	s.waitPending(30 * time.Second)
	return nil
}

// waitPending gives lessons that are being stored a chance to finish before
// the program exits.
func (s *Server) waitPending(limit time.Duration) {
	done := make(chan struct{})
	go func() {
		s.pending.Wait()
		close(done)
	}()
	select {
	case <-done:
		return
	case <-time.After(300 * time.Millisecond):
	}
	s.log.Info("guardando a aula antes de sair…")
	select {
	case <-done:
	case <-time.After(limit):
		s.log.Warn("a aula não foi guardada a tempo")
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	// Só aceita conexões vindas da própria página (outro site não pode usar o professor).
	if r.Header.Get("Origin") != "" && !sameOrigin(r) {
		http.Error(w, "origem não permitida", http.StatusForbidden)
		return
	}
	conn, err := ws.Upgrade(w, r)
	if err != nil {
		s.log.Warn("websocket recusado", "erro", err)
		return
	}
	s.log.Info("aluno conectou", "remoto", r.RemoteAddr)
	sess := newSession(s, conn)
	if v, err := strconv.ParseFloat(r.URL.Query().Get("speed"), 64); err == nil {
		sess.setVoiceSpeed(v) // já vale para a saudação
	}
	sess.run(r.Context())
	s.log.Info("aluno desconectou", "remoto", r.RemoteAddr)
}
