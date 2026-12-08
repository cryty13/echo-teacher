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

// JSONStore keeps everything in one file and searches in memory. For personal
// materials (thousands of chunks) it is fast and needs no database.
type JSONStore struct {
	file string

	mu     sync.RWMutex
	stored baseFile
}

type baseFile struct {
	Version   int        `json:"versao"`
	Model     string     `json:"modelo"`
	Profile   Profile    `json:"perfil"`
	Tuning    Tuning     `json:"ajustes"`
	Materials []Material `json:"materiais"`
	Chunks    []Chunk    `json:"trechos"`
}

// OpenJSONStore opens (or creates) dados/conhecimento.json.
func OpenJSONStore(data string) (*JSONStore, error) {
	if err := os.MkdirAll(data, 0o755); err != nil {
		return nil, err
	}
	a := &JSONStore{file: filepath.Join(data, "conhecimento.json")}
	a.stored.Version = 2
	content, err := os.ReadFile(a.file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return a, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(content, &a.stored); err != nil {
		return nil, fmt.Errorf("%s está corrompido: %w", a.file, err)
	}
	a.stored.Version = 2
	return a, nil
}

// File returns the path of the base file.
func (a *JSONStore) File() string { return a.file }

func (a *JSONStore) Load(context.Context) (State, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return State{
		Model:     a.stored.Model,
		Profile:   a.stored.Profile,
		Tuning:    a.stored.Tuning,
		Materials: append([]Material(nil), a.stored.Materials...),
	}, nil
}

func (a *JSONStore) SwitchModel(_ context.Context, model string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stored.Model = model
	a.stored.Materials, a.stored.Chunks = nil, nil
	return a.save()
}

func (a *JSONStore) SaveProfile(_ context.Context, p Profile) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stored.Profile = p
	return a.save()
}

func (a *JSONStore) SaveTuning(_ context.Context, aj Tuning) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stored.Tuning = aj
	return a.save()
}

func (a *JSONStore) AddMaterial(_ context.Context, m Material, chunks []Chunk) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stored.Materials = append(a.stored.Materials, m)
	a.stored.Chunks = append(a.stored.Chunks, chunks...)
	return a.save()
}

func (a *JSONStore) RemoveMaterial(_ context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	found := false
	materials := a.stored.Materials[:0]
	for _, m := range a.stored.Materials {
		if m.ID == id {
			found = true
			continue
		}
		materials = append(materials, m)
	}
	if !found {
		return os.ErrNotExist
	}
	a.stored.Materials = materials
	chunks := a.stored.Chunks[:0]
	for _, t := range a.stored.Chunks {
		if t.Material != id {
			chunks = append(chunks, t)
		}
	}
	a.stored.Chunks = chunks
	return a.save()
}

func (a *JSONStore) Candidates(_ context.Context, vector []float32, n int) ([]Candidate, error) {
	a.mu.RLock()
	out := make([]Candidate, 0, len(a.stored.Chunks))
	for _, t := range a.stored.Chunks {
		out = append(out, Candidate{Material: t.Material, Order: t.Order, Text: t.Text, Score: float64(dot(vector, t.Vector))})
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
	return append([]Chunk(nil), a.stored.Chunks...), nil
}

func (a *JSONStore) Close() error { return nil }

// save writes atomically (needs the lock).
func (a *JSONStore) save() error {
	content, err := json.Marshal(a.stored)
	if err != nil {
		return err
	}
	tmp := a.file + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.file)
}
