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

// Taxa é a taxa de amostragem que o Silero VAD usa.
const Taxa = 16000

// Opcoes ajusta a sensibilidade.
type Opcoes struct {
	Modelo      string  // caminho do silero_vad.onnx
	Limiar      float32 // 0..1: acima disso é fala (padrão 0.5)
	MinFala     float32 // segundos: fala mais curta que isso é ignorada (clique, tosse)
	MinSilencio float32 // segundos de silêncio para separar duas falas
	Margem      float32 // segundos de áudio mantidos antes e depois de cada fala
	Threads     int
}

// Filtro guarda o modelo carregado. Usa uma análise por vez.
type Filtro struct {
	mu  sync.Mutex
	vad *sherpa.VoiceActivityDetector
	o   Opcoes
}

// Novo carrega o VAD.
func Novo(o Opcoes) (*Filtro, error) {
	if _, err := os.Stat(o.Modelo); err != nil {
		return nil, fmt.Errorf("modelo do VAD não encontrado (%s): rode 'make modelos'", o.Modelo)
	}
	if o.Limiar <= 0 {
		o.Limiar = 0.5
	}
	if o.MinFala <= 0 {
		o.MinFala = 0.25
	}
	if o.MinSilencio <= 0 {
		o.MinSilencio = 0.3
	}
	if o.Margem <= 0 {
		o.Margem = 0.2
	}
	c := sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              o.Modelo,
			Threshold:          o.Limiar,
			MinSilenceDuration: o.MinSilencio,
			MinSpeechDuration:  o.MinFala,
			WindowSize:         512,
			MaxSpeechDuration:  30,
		},
		SampleRate: Taxa,
		NumThreads: max(1, o.Threads),
	}
	v := sherpa.NewVoiceActivityDetector(&c, 130) // buffer: até ~2 min de áudio
	if v == nil {
		return nil, errors.New("não consegui carregar o VAD")
	}
	return &Filtro{vad: v, o: o}, nil
}

// Close libera o modelo.
func (f *Filtro) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vad != nil {
		sherpa.DeleteVoiceActivityDetector(f.vad)
		f.vad = nil
	}
}

// Resultado diz o que o VAD achou.
type Resultado struct {
	Amostras []float32 // só os trechos com fala (com margem), a 16 kHz
	Falas    int       // quantos trechos de fala
	SegFala  float64   // segundos de fala
	SegTotal float64   // segundos do áudio original
}

// TemFala diz se o áudio tinha alguma fala.
func (r Resultado) TemFala() bool { return r.Falas > 0 }

// Filtrar recebe áudio a 16 kHz e devolve só as partes com fala.
func (f *Filtro) Filtrar(amostras []float32) (Resultado, error) {
	res := Resultado{SegTotal: float64(len(amostras)) / Taxa}
	if len(amostras) == 0 {
		return res, nil
	}

	f.mu.Lock()
	if f.vad == nil {
		f.mu.Unlock()
		return res, errors.New("vad fechado")
	}
	f.vad.Reset()
	const janela = 512
	for i := 0; i+janela <= len(amostras); i += janela {
		f.vad.AcceptWaveform(amostras[i : i+janela])
	}
	if resto := len(amostras) % janela; resto > 0 {
		ultimo := make([]float32, janela) // completa a última janela com silêncio
		copy(ultimo, amostras[len(amostras)-resto:])
		f.vad.AcceptWaveform(ultimo)
	}
	f.vad.Flush()
	var trechos [][2]int
	for !f.vad.IsEmpty() {
		s := f.vad.Front()
		ini := int(s.Start)
		trechos = append(trechos, [2]int{ini, ini + len(s.Samples)})
		f.vad.Pop()
	}
	f.mu.Unlock()

	res.Falas = len(trechos)
	if res.Falas == 0 {
		return res, nil
	}
	for _, t := range trechos {
		res.SegFala += float64(t[1]-t[0]) / Taxa
	}
	res.Amostras = juntar(amostras, trechos, int(f.o.Margem*Taxa))
	return res, nil
}

// juntar recorta os trechos com margem, junta os que se encostam e separa os
// outros com um silêncio curto (o Whisper entende melhor com uma pausa entre frases).
func juntar(amostras []float32, trechos [][2]int, margem int) []float32 {
	var faixas [][2]int
	for _, t := range trechos {
		ini, fim := max(0, t[0]-margem), min(len(amostras), t[1]+margem)
		if n := len(faixas); n > 0 && ini <= faixas[n-1][1] {
			faixas[n-1][1] = max(faixas[n-1][1], fim)
			continue
		}
		faixas = append(faixas, [2]int{ini, fim})
	}
	pausa := make([]float32, Taxa/5) // 0,2 s
	var out []float32
	for i, f := range faixas {
		if i > 0 {
			out = append(out, pausa...)
		}
		out = append(out, amostras[f[0]:f[1]]...)
	}
	return out
}
