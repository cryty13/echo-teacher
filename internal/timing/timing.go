// Package timing measures how long each stage of a turn takes:
// listen (Whisper) → think (Llama) → speak (Kokoro).
package timing

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Stage is a moment marked during the turn.
type Stage int

const (
	Transcribed   Stage = iota // Whisper returned the text
	FirstChunk                 // Llama sent the first chunk of the answer
	FirstSentence              // the first complete sentence went to the voice
	FirstVoice                 // the audio of the first sentence is ready
	LastChunk                  // Llama finished writing
	Analyzed                   // the correction analysis arrived
	numStages
)

// Round holds the moments of one turn. It may be marked from several goroutines.
type Round struct {
	mu    sync.Mutex
	start time.Time
	marks [numStages]time.Time
	now   func() time.Time
}

// New starts counting now.
func New() *Round { return NewWith(time.Now) }

// NewWith uses another clock (for tests).
func NewWith(now func() time.Time) *Round {
	return &Round{start: now(), now: now}
}

// Mark records the stage the first time (later calls are ignored).
func (r *Round) Mark(e Stage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.marks[e].IsZero() {
		r.marks[e] = r.now()
	}
}

// MarkAlways records the stage, replacing the previous mark (e.g. last chunk).
func (r *Round) MarkAlways(e Stage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marks[e] = r.now()
}

// Measures are the durations, in milliseconds (0 = the stage did not happen).
type Measures struct {
	Listen   int64 `json:"listen"`   // start → Whisper text
	Think    int64 `json:"think"`    // text → first Llama chunk
	Sentence int64 `json:"sentence"` // first chunk → first complete sentence
	Voice    int64 `json:"voice"`    // first sentence → audio ready (Kokoro)
	ToVoice  int64 `json:"toVoice"`  // start → first voice ready (what you feel)
	Writing  int64 `json:"writing"`  // first → last Llama chunk
	Reply    int64 `json:"reply"`    // start → Llama finished
	Correct  int64 `json:"correct"`  // text → correction analysis ready
}

// Measure computes the durations.
func (r *Round) Measure() Measures {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.marks
	ms := func(de, upTo time.Time) int64 {
		if de.IsZero() || upTo.IsZero() || upTo.Before(de) {
			return 0
		}
		return upTo.Sub(de).Milliseconds()
	}
	baseLLM := m[Transcribed]
	if baseLLM.IsZero() {
		baseLLM = r.start // typed text: no Whisper involved
	}
	return Measures{
		Listen:   ms(r.start, m[Transcribed]),
		Think:    ms(baseLLM, m[FirstChunk]),
		Sentence: ms(m[FirstChunk], m[FirstSentence]),
		Voice:    ms(m[FirstSentence], m[FirstVoice]),
		ToVoice:  ms(r.start, m[FirstVoice]),
		Writing:  ms(m[FirstChunk], m[LastChunk]),
		Reply:    ms(r.start, m[LastChunk]),
		Correct:  ms(baseLLM, m[Analyzed]),
	}
}

// HasMeasures reports whether the turn went through Whisper or Llama (a turn that
// only "listens again" has nothing to show).
func (r *Round) HasMeasures() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.marks[Transcribed].IsZero() || !r.marks[FirstChunk].IsZero()
}

// String sums it up in one line: "ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · até a voz 2,7 s".
func (m Measures) String() string {
	var parts []string
	add := func(name string, v int64) {
		if v > 0 {
			parts = append(parts, fmt.Sprintf("%s %s", name, seconds(v)))
		}
	}
	add("ouvir", m.Listen)
	add("pensar", m.Think)
	add("corrigir", m.Correct)
	add("frase", m.Sentence)
	add("voz", m.Voice)
	add("até a voz", m.ToVoice)
	return strings.Join(parts, " · ")
}

func seconds(ms int64) string {
	return strings.Replace(fmt.Sprintf("%.1f s", float64(ms)/1000), ".", ",", 1)
}
