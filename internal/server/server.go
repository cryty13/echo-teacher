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
	"time"

	"github.com/cryty13/echo-teacher/internal/conhecimento"
	"github.com/cryty13/echo-teacher/internal/dialogo"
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

	estudos          *conhecimento.Base // nil = RAG desligado
	motivoSemEstudos string

	ouvido opcoesOuvido // mãos livres e transcrição ao vivo

	preparar bool // adianta tradução e sugestões de cada resposta

	dialogo dialogo.Streamer // módulo de diálogos (nil = desligado)
}

// ComPreparo liga o adiantamento: assim que o professor termina de escrever
// uma resposta, o servidor já pede a tradução e as sugestões (em paralelo) e
// manda para a página, para o clique mostrar na hora.
func (s *Server) ComPreparo(ligado bool) *Server {
	s.preparar = ligado
	return s
}

type opcoesOuvido struct {
	vad            *vad.Filtro
	pausa          float32        // silêncio que encerra a fala (s)
	streaming      *stt.Streaming // legendas ao vivo (nil = sem)
	finalStreaming bool           // usar o texto ao vivo como transcrição final (mais rápido, só inglês)
}

// ComMaosLivres liga o modo mãos livres (precisa do VAD) e, se streaming não
// for nil, as legendas ao vivo.
func (s *Server) ComMaosLivres(f *vad.Filtro, pausa float32, streaming *stt.Streaming, finalStreaming bool) *Server {
	s.ouvido = opcoesOuvido{vad: f, pausa: pausa, streaming: streaming, finalStreaming: finalStreaming && streaming != nil}
	return s
}

// New cria o servidor.
func New(t *tutor.Tutor, synth tts.Synthesizer, timeout time.Duration, log *slog.Logger) *Server {
	return &Server{tutor: t, synth: synth, timeout: timeout, log: log, motivoSemEstudos: "não configurado"}
}

// ComEstudos liga as rotas de perfil e materiais (RAG). Com base nil, a página
// mostra o motivo de estar desligado.
func (s *Server) ComEstudos(base *conhecimento.Base, motivoSeDesligado string) *Server {
	s.estudos, s.motivoSemEstudos = base, motivoSeDesligado
	return s
}

// Handler devolve as rotas.
func (s *Server) Handler() http.Handler {
	pagina, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(pagina))
	mux.HandleFunc("GET /ws", s.handleWS)
	s.rotasEstudos(mux)
	s.rotaTraducao(mux)
	s.rotaTraducaoFala(mux)
	s.rotasDialogo(mux, pagina)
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
		endereco := ln.Addr().String()
		if host, porta, err := net.SplitHostPort(endereco); err == nil && (host == "0.0.0.0" || host == "::") {
			endereco = net.JoinHostPort("localhost", porta) // ouvindo em tudo (Docker): no navegador é localhost
		}
		onReady("http://" + endereco)
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	// Só aceita conexões vindas da própria página (outro site não pode usar o professor).
	if r.Header.Get("Origin") != "" && !mesmaOrigem(r) {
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
