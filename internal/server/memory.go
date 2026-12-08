package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/cryty13/echo-teacher/internal/memory"
)

// routesMemory lets the student see and erase what the teacher remembers.
func (s *Server) routesMemory(mux *http.ServeMux) {
	type overview struct {
		Enabled bool `json:"enabled"`
		memory.Overview
	}
	mux.HandleFunc("GET /api/memory", func(w http.ResponseWriter, r *http.Request) {
		if s.memory == nil {
			writeJSON(w, http.StatusOK, overview{})
			return
		}
		o, err := s.memory.Overview(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, overview{Enabled: true, Overview: o})
	})
	mux.HandleFunc("DELETE /api/memory/facts/{id}", ownPageOnly(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || s.memory == nil {
			writeError(w, http.StatusNotFound, "não encontrado")
			return
		}
		if err := s.memory.DeleteFact(r.Context(), id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("GET /api/memory/progress", func(w http.ResponseWriter, r *http.Request) {
		if s.memory == nil {
			writeError(w, http.StatusNotFound, "a memória entre aulas está desligada")
			return
		}
		p, err := s.memory.Progress(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, p)
	})
	mux.HandleFunc("GET /api/memory/reviews", func(w http.ResponseWriter, r *http.Request) {
		if s.memory == nil {
			writeJSON(w, http.StatusOK, map[string]any{"due": []memory.ReviewItem{}, "total": 0})
			return
		}
		due, total, err := s.memory.Due(r.Context(), r.URL.Query().Get("early") == "1")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"due": due, "total": total})
	})
	mux.HandleFunc("POST /api/memory/reviews/{id}", ownPageOnly(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || s.memory == nil {
			writeError(w, http.StatusNotFound, "não encontrado")
			return
		}
		var p struct {
			Remembered bool `json:"remembered"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&p); err != nil {
			writeError(w, http.StatusBadRequest, "pedido inválido")
			return
		}
		item, err := s.memory.Grade(r.Context(), id, p.Remembered)
		switch {
		case errors.Is(err, memory.ErrNoReview):
			writeError(w, http.StatusNotFound, err.Error())
		case err != nil:
			writeError(w, http.StatusInternalServerError, err.Error())
		default:
			writeJSON(w, http.StatusOK, item)
		}
	}))
	mux.HandleFunc("DELETE /api/memory", ownPageOnly(func(w http.ResponseWriter, r *http.Request) {
		if s.memory == nil {
			writeError(w, http.StatusNotFound, "não encontrado")
			return
		}
		if err := s.memory.Clear(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// ownPageOnly refuses requests that come from another site. Unlike
// sameOriginOnly it does not depend on the study materials being on.
func ownPageOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "origem não permitida")
			return
		}
		h(w, r)
	}
}
