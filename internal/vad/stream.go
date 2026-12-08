package vad

import (
	"errors"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// EventKind says what the VAD noticed on the microphone.
type EventKind int

const (
	SpeechStarted EventKind = iota // the person started speaking
	SpeechEnded                    // the person stopped speaking (silence longer than the pause)
)

// Event is something that happened in the microphone stream.
type Event struct {
	Kind EventKind
	// On SpeechStarted: the audio from the start of the utterance that has arrived (includes ~0.4 s before),
	// so the live transcription does not miss the first word.
	// On SpeechEnded: the whole utterance (with a little before its start).
	Samples []float32
}

// Stream follows the microphone live: it signals when speech starts and hands over the
// whole utterance when it ends. Each student has their own (the VAD keeps state).
type Stream struct {
	mu       sync.Mutex
	vad      *sherpa.VoiceActivityDetector
	rest     []float32 // chunk that has not filled a window yet
	inSpeech bool
	recent   []float32 // last ~0.4 s before the speech (so the start of the first word is not cut)
	start    []float32 // "recente" frozen when the speech started
}

const preSpeech = SampleRate * 4 / 10

// NewStream creates a live detector. pause = seconds of silence that end the utterance.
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

// Close releases the detector.
func (fl *Stream) Close() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		sherpa.DeleteVoiceActivityDetector(fl.vad)
		fl.vad = nil
	}
}

// InSpeech reports whether the person is speaking now.
func (fl *Stream) InSpeech() bool {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	return fl.inSpeech
}

// Accept takes more microphone audio (16 kHz) and returns what happened.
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

// Reset discards what was in progress (e.g. the student turned hands-free off).
func (fl *Stream) Reset() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		fl.vad.Reset()
	}
	fl.rest, fl.inSpeech, fl.recent, fl.start = nil, false, nil, nil
}
