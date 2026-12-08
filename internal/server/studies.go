package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/cryty13/echo-teacher/internal/knowledge"
)

const maxMaterial = 70 << 20 // 70 MB per file

// routesStudies exposes the profile and the materials (RAG) to the page.
//
//	GET    /api/studies            profile + materials
//	PUT    /api/profile            saves the profile
//	POST   /api/materials         uploads a file (multipart, field "file")
//	DELETE /api/materials/{id}     removes a material
func (s *Server) routesStudies(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/studies", func(w http.ResponseWriter, _ *http.Request) {
		if s.studies == nil {
			writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "reason": s.noStudiesReason})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":   true,
			"profile":   toProfileDTO(s.studies.Profile()),
			"materials": toMaterialDTOs(s.studies.Materials()),
			"formatos":  knowledge.Formats,
		})
	})

	mux.HandleFunc("PUT /api/profile", s.sameOriginOnly(func(w http.ResponseWriter, r *http.Request) {
		var p profileDTO
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&p); err != nil {
			writeError(w, http.StatusBadRequest, "perfil inválido")
			return
		}
		if err := s.studies.SaveProfile(p.profile()); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, toProfileDTO(s.studies.Profile()))
	}))

	mux.HandleFunc("POST /api/materials", s.sameOriginOnly(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxMaterial+1<<20)
		f, h, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "envie o arquivo no campo 'arquivo' (até 70 MB)")
			return
		}
		defer f.Close()
		if !knowledge.Accepts(h.Filename) {
			writeError(w, http.StatusBadRequest, "formato não suportado: use .txt, .md ou .pdf")
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, maxMaterial+1))
		if err != nil || len(data) > maxMaterial {
			writeError(w, http.StatusRequestEntityTooLarge, "arquivo grande demais (máximo 70 MB)")
			return
		}
		s.log.Info("lendo material", "arquivo", h.Filename, "bytes", len(data))
		start := time.Now()

		// With "Accept: application/x-ndjson", the page gets each step
		// live (one JSON line per step) and, at the end, the material or the error.
		if !strings.Contains(r.Header.Get("Accept"), "application/x-ndjson") {
			m, err := s.studies.Add(r.Context(), h.Filename, data)
			if err != nil {
				s.log.Warn("material falhou", "arquivo", h.Filename, "erro", err)
				writeError(w, http.StatusUnprocessableEntity, err.Error())
				return
			}
			s.log.Info("material guardado", "arquivo", h.Filename, "trechos", m.Chunks, "segundos", int(time.Since(start).Seconds()))
			writeJSON(w, http.StatusCreated, toMaterialDTO(m))
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		enc := json.NewEncoder(w)
		line := func(v any) {
			_ = enc.Encode(v)
			if fl != nil {
				fl.Flush()
			}
		}
		m, err := s.studies.AddWith(r.Context(), h.Filename, data, func(step string) {
			s.log.Info("material", "arquivo", h.Filename, "etapa", step)
			line(map[string]any{"step": step, "seconds": int(time.Since(start).Seconds())})
		})
		if err != nil {
			s.log.Warn("material falhou", "arquivo", h.Filename, "erro", err)
			line(map[string]any{"error": err.Error()})
			return
		}
		s.log.Info("material guardado", "arquivo", h.Filename, "trechos", m.Chunks, "segundos", int(time.Since(start).Seconds()))
		line(map[string]any{"done": toMaterialDTO(m), "seconds": int(time.Since(start).Seconds())})
	}))

	mux.HandleFunc("DELETE /api/materials/{id}", s.sameOriginOnly(func(w http.ResponseWriter, r *http.Request) {
		err := s.studies.Remove(r.PathValue("id"))
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeError(w, http.StatusNotFound, "material não encontrado")
		case err != nil:
			writeError(w, http.StatusInternalServerError, err.Error())
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
}

// routeTranslation translates a word or expression selected on the page.
//
//	POST /api/translate  {"text":"bill","context":"Could we have the bill?"}
func (s *Server) routeTranslation(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/translate", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "origem não permitida")
			return
		}
		var p struct {
			Text    string `json:"text"`
			Context string `json:"context"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&p); err != nil {
			writeError(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		tr, err := s.tutor.Translate(r.Context(), p.Text, p.Context)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if s.memory != nil {
			s.memory.NoteWord(tr.Text, tr.Translation) // goes into this lesson's vocabulary
		}
		writeJSON(w, http.StatusOK, tr)
	})
}

// routeTranslateSpeech translates a whole answer from the teacher.
//
//	POST /api/translate-speech  {"text":"Where did you go yesterday?"}  →  {"translation":"Onde você foi ontem?"}
func (s *Server) routeTranslateSpeech(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/translate-speech", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "origem não permitida")
			return
		}
		var p struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&p); err != nil {
			writeError(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		tr, err := s.tutor.TranslateSpeech(r.Context(), p.Text)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"translation": tr})
	})
}

// routeHowToSay turns what the student wants to say, written in Portuguese,
// into English to listen to and say.
//
//	POST /api/how-to-say  {"text":"eu nadei no mar","context":"What did you do at the beach?"}  →  {"english":"I swam in the sea."}
func (s *Server) routeHowToSay(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/how-to-say", func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "origem não permitida")
			return
		}
		var p struct {
			Text    string `json:"text"`
			Context string `json:"context"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&p); err != nil {
			writeError(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		english, err := s.tutor.HowToSay(r.Context(), p.Text, p.Context)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"english": english})
	})
}

// sameOriginOnly only lets its own page change data (another site open
// in the browser cannot touch your studies), and only when RAG is on.
func (s *Server) sameOriginOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "origem não permitida")
			return
		}
		if s.studies == nil {
			writeError(w, http.StatusServiceUnavailable, "os estudos (RAG) estão desligados: "+s.noStudiesReason)
			return
		}
		h(w, r)
	}
}

func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
