package memory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// JSONStore keeps the memory in one JSON file (dados/memory.json). It is the
// store used when the teacher runs without Postgres.
type JSONStore struct {
	mu   sync.Mutex
	file string
	data jsonFile
}

type jsonFile struct {
	Version int          `json:"version"`
	NextID  int64        `json:"nextId"`
	Lessons []Lesson     `json:"lessons"`
	Facts   []Fact       `json:"facts"`
	Reviews []ReviewItem `json:"reviews"`
}

// OpenJSONStore opens (or creates) memory.json inside dir.
func OpenJSONStore(dir string) (*JSONStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &JSONStore{file: filepath.Join(dir, "memory.json"), data: jsonFile{Version: 1, NextID: 1}}
	b, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		return nil, errors.New("o arquivo " + s.file + " está corrompido: " + err.Error())
	}
	if s.data.NextID < 1 {
		s.data.NextID = 1
	}
	return s, nil
}

// File is where the memory is kept.
func (s *JSONStore) File() string { return s.file }

func (s *JSONStore) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file)
}

func (s *JSONStore) id() int64 {
	id := s.data.NextID
	s.data.NextID++
	return id
}

// SaveLesson implements Store.
func (s *JSONStore) SaveLesson(_ context.Context, l Lesson) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l.ID = s.id()
	s.data.Lessons = append(s.data.Lessons, l)
	return l.ID, s.save()
}

// Lessons implements Store.
func (s *JSONStore) Lessons(_ context.Context, n int) ([]Lesson, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Lesson, 0, n)
	for i := len(s.data.Lessons) - 1; i >= 0 && len(out) < n; i-- {
		l := s.data.Lessons[i]
		l.Mistakes, l.Words = nil, nil
		out = append(out, l)
	}
	return out, nil
}

// Mistakes implements Store.
func (s *JSONStore) Mistakes(_ context.Context, since time.Time) ([]Mistake, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Mistake
	for _, l := range s.data.Lessons {
		for _, e := range l.Mistakes {
			if !e.At.Before(since) {
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

// Facts implements Store.
func (s *JSONStore) Facts(_ context.Context) ([]Fact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Fact(nil), s.data.Facts...), nil
}

// AddFacts implements Store.
func (s *JSONStore) AddFacts(_ context.Context, facts []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, f := range facts {
		s.data.Facts = append(s.data.Facts, Fact{ID: s.id(), Text: f, At: now})
	}
	return s.save()
}

// DeleteFact implements Store.
func (s *JSONStore) DeleteFact(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.data.Facts[:0]
	for _, f := range s.data.Facts {
		if f.ID != id {
			kept = append(kept, f)
		}
	}
	s.data.Facts = kept
	return s.save()
}

// Reviews implements Store.
func (s *JSONStore) Reviews(_ context.Context) ([]ReviewItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ReviewItem(nil), s.data.Reviews...), nil
}

// AddReviews implements Store.
func (s *JSONStore) AddReviews(_ context.Context, items []ReviewItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range items {
		it.ID = s.id()
		s.data.Reviews = append(s.data.Reviews, it)
	}
	return s.save()
}

// UpdateReview implements Store.
func (s *JSONStore) UpdateReview(_ context.Context, item ReviewItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Reviews {
		if s.data.Reviews[i].ID == item.ID {
			s.data.Reviews[i] = item
			return s.save()
		}
	}
	return ErrNoReview
}

// Clear implements Store.
func (s *JSONStore) Clear(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Lessons, s.data.Facts, s.data.Reviews = nil, nil, nil
	return s.save()
}

// Close implements Store.
func (s *JSONStore) Close() error { return nil }
