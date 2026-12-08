package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"time"
)

// ModelSwitcher is the conversation model as the page sees it: where it
// runs, which models exist and how to switch. *llm.Client implements it.
type ModelSwitcher interface {
	Model() string
	SetModel(name string)
	Models(ctx context.Context) ([]string, error)
	Provider() string
	Remote() bool
	Warm(ctx context.Context) error
}

// WithModels lets the page list the models and switch the one in use.
func (s *Server) WithModels(m ModelSwitcher) *Server {
	s.models = m
	return s
}

type modelsReply struct {
	Current  string   `json:"current"`
	Provider string   `json:"provider"`
	Remote   bool     `json:"remote"` // the text of the conversation leaves this machine
	Models   []string `json:"models"`
}

func (s *Server) modelsNow(ctx context.Context) modelsReply {
	out := modelsReply{Current: s.models.Model(), Provider: s.models.Provider(), Remote: s.models.Remote(), Models: []string{}}
	if names, err := s.models.Models(ctx); err == nil {
		out.Models = names
	}
	if !slices.Contains(out.Models, out.Current) {
		out.Models = append([]string{out.Current}, out.Models...)
	}
	return out
}

func (s *Server) routesModels(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/models", func(w http.ResponseWriter, r *http.Request) {
		if s.models == nil {
			writeError(w, http.StatusNotFound, "a troca de modelo não está disponível")
			return
		}
		writeJSON(w, http.StatusOK, s.modelsNow(r.Context()))
	})
	mux.HandleFunc("PUT /api/model", ownPageOnly(func(w http.ResponseWriter, r *http.Request) {
		if s.models == nil {
			writeError(w, http.StatusNotFound, "a troca de modelo não está disponível")
			return
		}
		var p struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&p); err != nil || p.Model == "" {
			writeError(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		// When the server lists its models, only one of them can be chosen.
		if names, err := s.models.Models(r.Context()); err == nil && len(names) > 0 && !slices.Contains(names, p.Model) {
			writeError(w, http.StatusUnprocessableEntity, "modelo não encontrado: "+p.Model)
			return
		}
		s.models.SetModel(p.Model)
		s.log.Info("modelo trocado pela página", "modelo", p.Model)
		// Load it now, so the next answer does not wait for it.
		s.pending.Add(1)
		go func() {
			defer s.pending.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := s.models.Warm(ctx); err != nil {
				s.log.Warn("não consegui carregar o modelo novo", "erro", err)
			}
		}()
		writeJSON(w, http.StatusOK, s.modelsNow(r.Context()))
	}))
}
