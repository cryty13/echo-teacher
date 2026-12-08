// Package vad separa fala de silêncio e ruído com o Silero VAD (sherpa-onnx).
//
// O Whisper "inventa" frases ("Thank you.", "Bye.") quando recebe áudio sem
// fala. Passando antes pelo VAD, o áudio sem fala nem chega ao Whisper, e o
// silêncio do começo e do fim é cortado (o que ainda deixa a transcrição mais rápida).
package vad

import (
	"errors"
	"fmt"
	"os"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// SampleRate é a taxa de amostragem que o Silero VAD usa.
const SampleRate = 16000

// Options ajusta a sensibilidade.
type Options struct {
	Model      string  // caminho do silero_vad.onnx
	Threshold  float32 // 0..1: acima disso é fala (padrão 0.5)
	MinSpeech  float32 // segundos: fala mais curta que isso é ignorada (clique, tosse)
	MinSilence float32 // segundos de silêncio para separar duas falas
	Margin     float32 // segundos de áudio mantidos antes e depois de cada fala
	Threads    int
}

// Filter guarda o modelo carregado. Usa uma análise por vez.
type Filter struct {
	mu  sync.Mutex
	vad *sherpa.VoiceActivityDetector
	o   Options
}

// New carrega o VAD.
func New(o Options) (*Filter, error) {
	if _, err := os.Stat(o.Model); err != nil {
		return nil, fmt.Errorf("modelo do VAD não encontrado (%s): rode 'make models'", o.Model)
	}
	if o.Threshold <= 0 {
		o.Threshold = 0.5
	}
	if o.MinSpeech <= 0 {
		o.MinSpeech = 0.25
	}
	if o.MinSilence <= 0 {
		o.MinSilence = 0.3
	}
	if o.Margin <= 0 {
		o.Margin = 0.2
	}
	c := sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              o.Model,
			Threshold:          o.Threshold,
			MinSilenceDuration: o.MinSilence,
			MinSpeechDuration:  o.MinSpeech,
			WindowSize:         512,
			MaxSpeechDuration:  30,
		},
		SampleRate: SampleRate,
		NumThreads: max(1, o.Threads),
	}
	v := sherpa.NewVoiceActivityDetector(&c, 130) // buffer: até ~2 min de áudio
	if v == nil {
		return nil, errors.New("não consegui carregar o VAD")
	}
	return &Filter{vad: v, o: o}, nil
}

// Close libera o modelo.
func (f *Filter) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vad != nil {
		sherpa.DeleteVoiceActivityDetector(f.vad)
		f.vad = nil
	}
}

// Result diz o que o VAD achou.
type Result struct {
	Samples       []float32 // só os trechos com fala (com margem), a 16 kHz
	Utterances    int       // quantos trechos de fala
	SpeechSeconds float64   // segundos de fala
	TotalSeconds  float64   // segundos do áudio original
}

// HasSpeech diz se o áudio tinha alguma fala.
func (r Result) HasSpeech() bool { return r.Utterances > 0 }

// Filter recebe áudio a 16 kHz e devolve só as partes com fala.
func (f *Filter) Filter(samples []float32) (Result, error) {
	res := Result{TotalSeconds: float64(len(samples)) / SampleRate}
	if len(samples) == 0 {
		return res, nil
	}

	f.mu.Lock()
	if f.vad == nil {
		f.mu.Unlock()
		return res, errors.New("vad fechado")
	}
	f.vad.Reset()
	const window = 512
	for i := 0; i+window <= len(samples); i += window {
		f.vad.AcceptWaveform(samples[i : i+window])
	}
	if rest := len(samples) % window; rest > 0 {
		last := make([]float32, window) // completa a última janela com silêncio
		copy(last, samples[len(samples)-rest:])
		f.vad.AcceptWaveform(last)
	}
	f.vad.Flush()
	var chunks [][2]int
	for !f.vad.IsEmpty() {
		s := f.vad.Front()
		start := int(s.Start)
		chunks = append(chunks, [2]int{start, start + len(s.Samples)})
		f.vad.Pop()
	}
	f.mu.Unlock()

	res.Utterances = len(chunks)
	if res.Utterances == 0 {
		return res, nil
	}
	for _, t := range chunks {
		res.SpeechSeconds += float64(t[1]-t[0]) / SampleRate
	}
	res.Samples = join(samples, chunks, int(f.o.Margin*SampleRate))
	return res, nil
}

// juntar recorta os trechos com margem, junta os que se encostam e separa os
// outros com um silêncio curto (o Whisper entende melhor com uma pausa entre frases).
func join(samples []float32, chunks [][2]int, margin int) []float32 {
	var spans [][2]int
	for _, t := range chunks {
		start, end := max(0, t[0]-margin), min(len(samples), t[1]+margin)
		if n := len(spans); n > 0 && start <= spans[n-1][1] {
			spans[n-1][1] = max(spans[n-1][1], end)
			continue
		}
		spans = append(spans, [2]int{start, end})
	}
	pause := make([]float32, SampleRate/5) // 0,2 s
	var out []float32
	for i, f := range spans {
		if i > 0 {
			out = append(out, pause...)
		}
		out = append(out, samples[f[0]:f[1]]...)
	}
	return out
}
