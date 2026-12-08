package vad

import (
	"errors"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// EventKind diz o que o VAD percebeu no microfone.
type EventKind int

const (
	SpeechStarted EventKind = iota // a pessoa começou a falar
	SpeechEnded                    // a pessoa parou de falar (silêncio maior que a pausa)
)

// Event é algo que aconteceu no fluxo do microfone.
type Event struct {
	Kind EventKind
	// Em SpeechStarted: o áudio do começo da fala que já chegou (inclui ~0,4 s antes),
	// para a transcrição ao vivo não perder a primeira palavra.
	// Em SpeechEnded: a fala inteira (com um pouco antes do começo).
	Samples []float32
}

// Stream acompanha o microfone ao vivo: avisa quando a fala começa e entrega a
// fala inteira quando ela termina. Cada aluno tem o seu (o VAD guarda estado).
type Stream struct {
	mu      sync.Mutex
	vad     *sherpa.VoiceActivityDetector
	resto   []float32 // pedaço que ainda não completou uma janela
	emFala  bool
	recente []float32 // últimos ~0,4 s antes da fala (para não cortar o começo da primeira palavra)
	inicio  []float32 // "recente" congelado quando a fala começou
}

const preFala = SampleRate * 4 / 10

// NewStream cria um detector ao vivo. pausa = segundos de silêncio que encerram a fala.
func (f *Filter) NewStream(pausa float32) (*Stream, error) {
	if pausa <= 0 {
		pausa = 0.7
	}
	c := sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              f.o.Model,
			Threshold:          f.o.Threshold,
			MinSilenceDuration: pausa,
			MinSpeechDuration:  f.o.MinSpeech,
			WindowSize:         512,
			MaxSpeechDuration:  30,
		},
		SampleRate: SampleRate,
		NumThreads: 1,
	}
	v := sherpa.NewVoiceActivityDetector(&c, 60)
	if v == nil {
		return nil, errors.New("não consegui criar o detector de fala")
	}
	return &Stream{vad: v}, nil
}

// Close libera o detector.
func (fl *Stream) Close() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		sherpa.DeleteVoiceActivityDetector(fl.vad)
		fl.vad = nil
	}
}

// InSpeech diz se a pessoa está falando agora.
func (fl *Stream) InSpeech() bool {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	return fl.emFala
}

// Accept recebe mais áudio do microfone (16 kHz) e devolve o que aconteceu.
func (fl *Stream) Accept(amostras []float32) []Event {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad == nil {
		return nil
	}
	var eventos []Event
	dados := append(fl.resto, amostras...)
	const janela = 512
	i := 0
	for ; i+janela <= len(dados); i += janela {
		w := dados[i : i+janela]
		fl.vad.AcceptWaveform(w)
		if !fl.emFala {
			fl.recente = append(fl.recente, w...)
			if len(fl.recente) > preFala {
				fl.recente = fl.recente[len(fl.recente)-preFala:]
			}
		}
		if !fl.emFala && fl.vad.IsSpeech() {
			fl.emFala = true
			fl.inicio = append([]float32(nil), fl.recente...)
			comeco := append(append([]float32(nil), fl.inicio...), dados[i+janela:]...)
			eventos = append(eventos, Event{Kind: SpeechStarted, Samples: comeco})
		}
		for !fl.vad.IsEmpty() {
			seg := fl.vad.Front()
			fl.vad.Pop()
			fala := append(append([]float32(nil), fl.inicio...), seg.Samples...)
			eventos = append(eventos, Event{Kind: SpeechEnded, Samples: fala})
			fl.emFala, fl.inicio, fl.recente = false, nil, nil
		}
	}
	fl.resto = append([]float32(nil), dados[i:]...)
	return eventos
}

// Reset descarta o que estava em andamento (ex.: o aluno desligou o mãos livres).
func (fl *Stream) Reset() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		fl.vad.Reset()
	}
	fl.resto, fl.emFala, fl.recente, fl.inicio = nil, false, nil, nil
}
