// Package server exposes the teacher on the web: the page (embedded in the binary)
// and the /ws WebSocket, which carries the microphone audio up and the text and voice down.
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

// Server is the HTTP + WebSocket server.
type Server struct {
	tutor   *tutor.Tutor
	synth   tts.Synthesizer // nil = the browser speaks on its own
	timeout time.Duration
	log     *slog.Logger

	studies         *knowledge.Base // nil = RAG off
	noStudiesReason string

	ear listenOptions // hands-free and live transcription

	prefetch bool // prepare translation and suggestions of each answer ahead

	dialogueLLM dialogue.Streamer // dialogue module (nil = off)

	models ModelSwitcher // the conversation model, switchable from the page (nil = fixed)

	memory  *memory.Memory // what the teacher remembers between lessons (nil = off)
	pending pendingWork    // lessons still being summarised and stored
}

// WithMemory turns on the memory between lessons: when a lesson ends it is
// summarised and stored, and the student can see and erase what is kept.
func (s *Server) WithMemory(m *memory.Memory) *Server {
	s.memory = m
	return s
}

// WithPrefetch turns the prefetch on: as soon as the teacher finishes writing
// an answer, the server asks for the translation and the suggestions (in parallel) and
// sends them to the page, so a click shows them at once.
func (s *Server) WithPrefetch(on bool) *Server {
	s.prefetch = on
	return s
}

type listenOptions struct {
	vad            *vad.Filter
	pause          float32        // silence that ends the utterance (s)
	streaming      *stt.Streaming // live captions (nil = none)
	finalStreaming bool           // use the live text as the final transcript (faster, English only)
}

// WithHandsFree turns on hands-free mode (needs the VAD) and, if streaming is
// not nil, the live captions.
func (s *Server) WithHandsFree(f *vad.Filter, pause float32, streaming *stt.Streaming, finalStreaming bool) *Server {
	s.ear = listenOptions{vad: f, pause: pause, streaming: streaming, finalStreaming: finalStreaming && streaming != nil}
	return s
}

// New creates the server.
func New(t *tutor.Tutor, synth tts.Synthesizer, timeout time.Duration, log *slog.Logger) *Server {
	return &Server{tutor: t, synth: synth, timeout: timeout, log: log, noStudiesReason: "não configurado"}
}

// WithStudies turns on the profile and material routes (RAG). With a nil base, the page
// shows why it is off.
func (s *Server) WithStudies(base *knowledge.Base, reasonIfOff string) *Server {
	s.studies, s.noStudiesReason = base, reasonIfOff
	return s
}

// Handler returns the routes.
func (s *Server) Handler() http.Handler {
	page, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(page))
	mux.HandleFunc("GET /ws", s.handleWS)
	s.routesStudies(mux)
	s.routeTranslation(mux)
	s.routeTranslateSpeech(mux)
	s.routeHowToSay(mux)
	s.routesDialogue(mux, page)
	s.routesMemory(mux)
	s.routesModels(mux)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	return mux
}

// Run starts the server and stops when the context is cancelled.
// onReady is called with the URL as soon as the server is listening.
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
			address = net.JoinHostPort("localhost", port) // listening on everything (Docker): in the browser it is localhost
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
	start := time.Now()
	warned := false
	for !s.pending.idle() {
		switch since := time.Since(start); {
		case since > limit:
			s.log.Warn("a aula não foi guardada a tempo")
			return
		case since > 300*time.Millisecond && !warned:
			warned = true
			s.log.Info("guardando a aula antes de sair…")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pendingWork counts background jobs. Unlike sync.WaitGroup, a job may start
// while someone is waiting (a page closing during shutdown).
type pendingWork struct {
	mu sync.Mutex
	n  int
}

func (p *pendingWork) Add(n int) {
	p.mu.Lock()
	p.n += n
	p.mu.Unlock()
}

func (p *pendingWork) Done() { p.Add(-1) }

func (p *pendingWork) idle() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n == 0
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	// Only accepts connections from its own page (another site cannot use the teacher).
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
		sess.setVoiceSpeed(v) // already applies to the greeting
	}
	sess.run(r.Context())
	s.log.Info("aluno desconectou", "remoto", r.RemoteAddr)
}
