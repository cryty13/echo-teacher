package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"

	"professor-voz/internal/conhecimento"
)

const maxMaterial = 70 << 20 // 70 MB por arquivo

// rotasEstudos expõe o perfil e os materiais (RAG) para a página.
//
//	GET    /api/estudos            perfil + materiais
//	PUT    /api/perfil             salva o perfil
//	POST   /api/materiais          envia um arquivo (multipart, campo "arquivo")
//	DELETE /api/materiais/{id}     remove um material
func (s *Server) rotasEstudos(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/estudos", func(w http.ResponseWriter, _ *http.Request) {
		if s.estudos == nil {
			responder(w, http.StatusOK, map[string]any{"ativo": false, "motivo": s.motivoSemEstudos})
			return
		}
		responder(w, http.StatusOK, map[string]any{
			"ativo":     true,
			"perfil":    s.estudos.Perfil(),
			"materiais": s.estudos.Materiais(),
			"formatos":  conhecimento.Formatos,
		})
	})

	mux.HandleFunc("PUT /api/perfil", s.soDaPagina(func(w http.ResponseWriter, r *http.Request) {
		var p conhecimento.Perfil
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&p); err != nil {
			erro(w, http.StatusBadRequest, "perfil inválido")
			return
		}
		if err := s.estudos.SalvarPerfil(p); err != nil {
			erro(w, http.StatusInternalServerError, err.Error())
			return
		}
		responder(w, http.StatusOK, s.estudos.Perfil())
	}))

	mux.HandleFunc("POST /api/materiais", s.soDaPagina(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxMaterial+1<<20)
		f, h, err := r.FormFile("arquivo")
		if err != nil {
			erro(w, http.StatusBadRequest, "envie o arquivo no campo 'arquivo' (até 70 MB)")
			return
		}
		defer f.Close()
		if !conhecimento.Aceita(h.Filename) {
			erro(w, http.StatusBadRequest, "formato não suportado: use .txt, .md ou .pdf")
			return
		}
		dados, err := io.ReadAll(io.LimitReader(f, maxMaterial+1))
		if err != nil || len(dados) > maxMaterial {
			erro(w, http.StatusRequestEntityTooLarge, "arquivo grande demais (máximo 70 MB)")
			return
		}
		s.log.Info("lendo material", "arquivo", h.Filename, "bytes", len(dados))
		m, err := s.estudos.Adicionar(r.Context(), h.Filename, dados)
		if err != nil {
			erro(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		responder(w, http.StatusCreated, m)
	}))

	mux.HandleFunc("DELETE /api/materiais/{id}", s.soDaPagina(func(w http.ResponseWriter, r *http.Request) {
		err := s.estudos.Remover(r.PathValue("id"))
		switch {
		case errors.Is(err, os.ErrNotExist):
			erro(w, http.StatusNotFound, "material não encontrado")
		case err != nil:
			erro(w, http.StatusInternalServerError, err.Error())
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

// rotaTraducao traduz uma palavra ou expressão selecionada na página.
//
//	POST /api/traduzir  {"texto":"bill","contexto":"Could we have the bill?"}
func (s *Server) rotaTraducao(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/traduzir", func(w http.ResponseWriter, r *http.Request) {
		if !mesmaOrigem(r) {
			erro(w, http.StatusForbidden, "origem não permitida")
			return
		}
		var p struct {
			Texto    string `json:"texto"`
			Contexto string `json:"contexto"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&p); err != nil {
			erro(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		tr, err := s.tutor.Traduzir(r.Context(), p.Texto, p.Contexto)
		if err != nil {
			erro(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		responder(w, http.StatusOK, tr)
	})
}

// rotaTraducaoFala traduz uma resposta inteira do professor.
//
//	POST /api/traduzir-fala  {"texto":"Where did you go yesterday?"}  →  {"traducao":"Onde você foi ontem?"}
func (s *Server) rotaTraducaoFala(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/traduzir-fala", func(w http.ResponseWriter, r *http.Request) {
		if !mesmaOrigem(r) {
			erro(w, http.StatusForbidden, "origem não permitida")
			return
		}
		var p struct {
			Texto string `json:"texto"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&p); err != nil {
			erro(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		tr, err := s.tutor.TraduzirFala(r.Context(), p.Texto)
		if err != nil {
			erro(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		responder(w, http.StatusOK, map[string]string{"traducao": tr})
	})
}

// soDaPagina só deixa mudar dados quem vem da própria página (outro site aberto
// no navegador não pode mexer nos seus estudos) e quando o RAG está ligado.
func (s *Server) soDaPagina(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !mesmaOrigem(r) {
			erro(w, http.StatusForbidden, "origem não permitida")
			return
		}
		if s.estudos == nil {
			erro(w, http.StatusServiceUnavailable, "os estudos (RAG) estão desligados: "+s.motivoSemEstudos)
			return
		}
		h(w, r)
	}
}

func mesmaOrigem(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func responder(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func erro(w http.ResponseWriter, status int, msg string) {
	responder(w, status, map[string]string{"erro": msg})
}
