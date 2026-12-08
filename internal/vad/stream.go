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
	mu       sync.Mutex
	vad      *sherpa.VoiceActivityDetector
	rest     []float32 // pedaço que ainda não completou uma janela
	inSpeech bool
	recent   []float32 // últimos ~0,4 s antes da fala (para não cortar o começo da primeira palavra)
	start    []float32 // "recente" congelado quando a fala começou
}

const preSpeech = SampleRate * 4 / 10

// NewStream cria um detector ao vivo. pausa = segundos de silêncio que encerram a fala.
func (f *Filter) NewStream(pause float32) (*Stream, error) {
	if pause <= 0 {
		pause = 0.7
	}
	c := sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              f.o.Model,
			Threshold:          f.o.Threshold,
			MinSilenceDuration: pause,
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
	return fl.inSpeech
}

// Accept recebe mais áudio do microfone (16 kHz) e devolve o que aconteceu.
func (fl *Stream) Accept(samples []float32) []Event {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad == nil {
		return nil
	}
	var evts []Event
	data := append(fl.rest, samples...)
	const window = 512
	i := 0
	for ; i+window <= len(data); i += window {
		w := data[i : i+window]
		fl.vad.AcceptWaveform(w)
		if !fl.inSpeech {
			fl.recent = append(fl.recent, w...)
			if len(fl.recent) > preSpeech {
				fl.recent = fl.recent[len(fl.recent)-preSpeech:]
			}
		}
		if !fl.inSpeech && fl.vad.IsSpeech() {
			fl.inSpeech = true
			fl.start = append([]float32(nil), fl.recent...)
			head := append(append([]float32(nil), fl.start...), data[i+window:]...)
			evts = append(evts, Event{Kind: SpeechStarted, Samples: head})
		}
		for !fl.vad.IsEmpty() {
			seg := fl.vad.Front()
			fl.vad.Pop()
			utterance := append(append([]float32(nil), fl.start...), seg.Samples...)
			evts = append(evts, Event{Kind: SpeechEnded, Samples: utterance})
			fl.inSpeech, fl.start, fl.recent = false, nil, nil
		}
	}
	fl.rest = append([]float32(nil), data[i:]...)
	return evts
}

// Reset descarta o que estava em andamento (ex.: o aluno desligou o mãos livres).
func (fl *Stream) Reset() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		fl.vad.Reset()
	}
	fl.rest, fl.inSpeech, fl.recent, fl.start = nil, false, nil, nil
}
