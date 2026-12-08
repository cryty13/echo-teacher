package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// JSONStore guarda tudo num arquivo e busca em memória. Para materiais
// pessoais (milhares de trechos) é rápido e não precisa de banco.
type JSONStore struct {
	arquivo string

	mu   sync.RWMutex
	dado arquivoBase
}

type arquivoBase struct {
	Version   int        `json:"versao"`
	Model     string     `json:"modelo"`
	Profile   Profile    `json:"perfil"`
	Tuning    Tuning     `json:"ajustes"`
	Materials []Material `json:"materiais"`
	Chunks    []Chunk    `json:"trechos"`
}

// OpenJSONStore abre (ou cria) dados/conhecimento.json.
func OpenJSONStore(dados string) (*JSONStore, error) {
	if err := os.MkdirAll(dados, 0o755); err != nil {
		return nil, err
	}
	a := &JSONStore{arquivo: filepath.Join(dados, "conhecimento.json")}
	a.dado.Version = 2
	conteudo, err := os.ReadFile(a.arquivo)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return a, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(conteudo, &a.dado); err != nil {
		return nil, fmt.Errorf("%s está corrompido: %w", a.arquivo, err)
	}
	a.dado.Version = 2
	return a, nil
}

// File devolve o caminho do arquivo da base.
func (a *JSONStore) File() string { return a.arquivo }

func (a *JSONStore) Load(context.Context) (State, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return State{
		Model:     a.dado.Model,
		Profile:   a.dado.Profile,
		Tuning:    a.dado.Tuning,
		Materials: append([]Material(nil), a.dado.Materials...),
	}, nil
}

func (a *JSONStore) SwitchModel(_ context.Context, modelo string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Model = modelo
	a.dado.Materials, a.dado.Chunks = nil, nil
	return a.salvar()
}

func (a *JSONStore) SaveProfile(_ context.Context, p Profile) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Profile = p
	return a.salvar()
}

func (a *JSONStore) SaveTuning(_ context.Context, aj Tuning) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Tuning = aj
	return a.salvar()
}

func (a *JSONStore) AddMaterial(_ context.Context, m Material, trechos []Chunk) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Materials = append(a.dado.Materials, m)
	a.dado.Chunks = append(a.dado.Chunks, trechos...)
	return a.salvar()
}

func (a *JSONStore) RemoveMaterial(_ context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	achou := false
	materiais := a.dado.Materials[:0]
	for _, m := range a.dado.Materials {
		if m.ID == id {
			achou = true
			continue
		}
		materiais = append(materiais, m)
	}
	if !achou {
		return os.ErrNotExist
	}
	a.dado.Materials = materiais
	trechos := a.dado.Chunks[:0]
	for _, t := range a.dado.Chunks {
		if t.Material != id {
			trechos = append(trechos, t)
		}
	}
	a.dado.Chunks = trechos
	return a.salvar()
}

func (a *JSONStore) Candidates(_ context.Context, vetor []float32, n int) ([]Candidate, error) {
	a.mu.RLock()
	out := make([]Candidate, 0, len(a.dado.Chunks))
	for _, t := range a.dado.Chunks {
		out = append(out, Candidate{Material: t.Material, Order: t.Order, Text: t.Text, Score: float64(dot(vetor, t.Vector))})
	}
	a.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

func (a *JSONStore) Chunks(context.Context) ([]Chunk, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]Chunk(nil), a.dado.Chunks...), nil
}

func (a *JSONStore) Close() error { return nil }

// salvar grava de forma atômica (precisa do lock).
func (a *JSONStore) salvar() error {
	conteudo, err := json.Marshal(a.dado)
	if err != nil {
		return err
	}
	tmp := a.arquivo + ".tmp"
	if err := os.WriteFile(tmp, conteudo, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.arquivo)
}
