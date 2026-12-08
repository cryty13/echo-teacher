// Package tempo mede quanto cada etapa de uma rodada demora:
// ouvir (Whisper) → pensar (Llama) → falar (Kokoro).
package timing

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Stage é um momento marcado durante a rodada.
type Stage int

const (
	Transcribed   Stage = iota // o Whisper devolveu o texto
	FirstChunk                 // o Llama mandou o primeiro pedaço da resposta
	FirstSentence              // a primeira frase completa foi para a voz
	FirstVoice                 // o áudio da primeira frase ficou pronto
	LastChunk                  // o Llama terminou de escrever
	Analyzed                   // a análise das correções chegou
	numEtapas
)

// Round guarda os momentos de uma rodada. Pode ser marcada de várias goroutines.
type Round struct {
	mu     sync.Mutex
	inicio time.Time
	marcas [numEtapas]time.Time
	agora  func() time.Time
}

// New começa a contar agora.
func New() *Round { return NewWith(time.Now) }

// NewWith usa outro relógio (para testes).
func NewWith(agora func() time.Time) *Round {
	return &Round{inicio: agora(), agora: agora}
}

// Mark registra a etapa na primeira vez (as próximas são ignoradas).
func (r *Round) Mark(e Stage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.marcas[e].IsZero() {
		r.marcas[e] = r.agora()
	}
}

// MarkAlways registra a etapa, trocando a marca anterior (ex.: último pedaço).
func (r *Round) MarkAlways(e Stage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marcas[e] = r.agora()
}

// Measures são as durações, em milissegundos (0 = a etapa não aconteceu).
type Measures struct {
	Listen   int64 `json:"ouvir"`    // início → texto do Whisper
	Think    int64 `json:"pensar"`   // texto → primeiro pedaço do Llama
	Sentence int64 `json:"frase"`    // primeiro pedaço → primeira frase completa
	Voice    int64 `json:"voz"`      // primeira frase → áudio pronto (Kokoro)
	ToVoice  int64 `json:"ateAVoz"`  // início → primeira voz pronta (o que você sente)
	Writing  int64 `json:"escrita"`  // primeiro → último pedaço do Llama
	Reply    int64 `json:"resposta"` // início → Llama terminou
	Correct  int64 `json:"corrigir"` // texto → análise das correções pronta
}

// Measure calcula as durações.
func (r *Round) Measure() Measures {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.marcas
	ms := func(de, ate time.Time) int64 {
		if de.IsZero() || ate.IsZero() || ate.Before(de) {
			return 0
		}
		return ate.Sub(de).Milliseconds()
	}
	baseLLM := m[Transcribed]
	if baseLLM.IsZero() {
		baseLLM = r.inicio // texto digitado: não teve Whisper
	}
	return Measures{
		Listen:   ms(r.inicio, m[Transcribed]),
		Think:    ms(baseLLM, m[FirstChunk]),
		Sentence: ms(m[FirstChunk], m[FirstSentence]),
		Voice:    ms(m[FirstSentence], m[FirstVoice]),
		ToVoice:  ms(r.inicio, m[FirstVoice]),
		Writing:  ms(m[FirstChunk], m[LastChunk]),
		Reply:    ms(r.inicio, m[LastChunk]),
		Correct:  ms(baseLLM, m[Analyzed]),
	}
}

// HasMeasures diz se a rodada passou pelo Whisper ou pelo Llama (uma rodada só
// de "ouvir de novo" não tem nada para mostrar).
func (r *Round) HasMeasures() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.marcas[Transcribed].IsZero() || !r.marcas[FirstChunk].IsZero()
}

// String resume numa linha: "ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · até a voz 2,7 s".
func (m Measures) String() string {
	var partes []string
	add := func(nome string, v int64) {
		if v > 0 {
			partes = append(partes, fmt.Sprintf("%s %s", nome, segundos(v)))
		}
	}
	add("ouvir", m.Listen)
	add("pensar", m.Think)
	add("corrigir", m.Correct)
	add("frase", m.Sentence)
	add("voz", m.Voice)
	add("até a voz", m.ToVoice)
	return strings.Join(partes, " · ")
}

func segundos(ms int64) string {
	return strings.Replace(fmt.Sprintf("%.1f s", float64(ms)/1000), ".", ",", 1)
}
