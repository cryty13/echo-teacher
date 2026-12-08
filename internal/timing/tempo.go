// Package tempo mede quanto cada etapa de uma rodada demora:
// ouvir (Whisper) → pensar (Llama) → falar (Kokoro).
package timing

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Etapa é um momento marcado durante a rodada.
type Etapa int

const (
	Transcrito     Etapa = iota // o Whisper devolveu o texto
	PrimeiroPedaco              // o Llama mandou o primeiro pedaço da resposta
	PrimeiraFrase               // a primeira frase completa foi para a voz
	PrimeiraVoz                 // o áudio da primeira frase ficou pronto
	UltimoPedaco                // o Llama terminou de escrever
	Analisado                   // a análise das correções chegou
	numEtapas
)

// Rodada guarda os momentos de uma rodada. Pode ser marcada de várias goroutines.
type Rodada struct {
	mu     sync.Mutex
	inicio time.Time
	marcas [numEtapas]time.Time
	agora  func() time.Time
}

// Nova começa a contar agora.
func Nova() *Rodada { return NovaCom(time.Now) }

// NovaCom usa outro relógio (para testes).
func NovaCom(agora func() time.Time) *Rodada {
	return &Rodada{inicio: agora(), agora: agora}
}

// Marcar registra a etapa na primeira vez (as próximas são ignoradas).
func (r *Rodada) Marcar(e Etapa) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.marcas[e].IsZero() {
		r.marcas[e] = r.agora()
	}
}

// MarcarSempre registra a etapa, trocando a marca anterior (ex.: último pedaço).
func (r *Rodada) MarcarSempre(e Etapa) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marcas[e] = r.agora()
}

// Medidas são as durações, em milissegundos (0 = a etapa não aconteceu).
type Medidas struct {
	Ouvir    int64 `json:"ouvir"`    // início → texto do Whisper
	Pensar   int64 `json:"pensar"`   // texto → primeiro pedaço do Llama
	Frase    int64 `json:"frase"`    // primeiro pedaço → primeira frase completa
	Voz      int64 `json:"voz"`      // primeira frase → áudio pronto (Kokoro)
	AteAVoz  int64 `json:"ateAVoz"`  // início → primeira voz pronta (o que você sente)
	Escrita  int64 `json:"escrita"`  // primeiro → último pedaço do Llama
	Resposta int64 `json:"resposta"` // início → Llama terminou
	Corrigir int64 `json:"corrigir"` // texto → análise das correções pronta
}

// Medir calcula as durações.
func (r *Rodada) Medir() Medidas {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.marcas
	ms := func(de, ate time.Time) int64 {
		if de.IsZero() || ate.IsZero() || ate.Before(de) {
			return 0
		}
		return ate.Sub(de).Milliseconds()
	}
	baseLLM := m[Transcrito]
	if baseLLM.IsZero() {
		baseLLM = r.inicio // texto digitado: não teve Whisper
	}
	return Medidas{
		Ouvir:    ms(r.inicio, m[Transcrito]),
		Pensar:   ms(baseLLM, m[PrimeiroPedaco]),
		Frase:    ms(m[PrimeiroPedaco], m[PrimeiraFrase]),
		Voz:      ms(m[PrimeiraFrase], m[PrimeiraVoz]),
		AteAVoz:  ms(r.inicio, m[PrimeiraVoz]),
		Escrita:  ms(m[PrimeiroPedaco], m[UltimoPedaco]),
		Resposta: ms(r.inicio, m[UltimoPedaco]),
		Corrigir: ms(baseLLM, m[Analisado]),
	}
}

// TemMedidas diz se a rodada passou pelo Whisper ou pelo Llama (uma rodada só
// de "ouvir de novo" não tem nada para mostrar).
func (r *Rodada) TemMedidas() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.marcas[Transcrito].IsZero() || !r.marcas[PrimeiroPedaco].IsZero()
}

// String resume numa linha: "ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · até a voz 2,7 s".
func (m Medidas) String() string {
	var partes []string
	add := func(nome string, v int64) {
		if v > 0 {
			partes = append(partes, fmt.Sprintf("%s %s", nome, segundos(v)))
		}
	}
	add("ouvir", m.Ouvir)
	add("pensar", m.Pensar)
	add("corrigir", m.Corrigir)
	add("frase", m.Frase)
	add("voz", m.Voz)
	add("até a voz", m.AteAVoz)
	return strings.Join(partes, " · ")
}

func segundos(ms int64) string {
	return strings.Replace(fmt.Sprintf("%.1f s", float64(ms)/1000), ".", ",", 1)
}
