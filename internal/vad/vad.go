// Package vad separates speech from silence and noise with Silero VAD (sherpa-onnx).
//
// Whisper "makes up" sentences ("Thank you.", "Bye.") when it gets audio with no
// speech. Going through the VAD first, audio without speech never reaches Whisper, and the
// silence at the start and end is trimmed (which also makes transcription faster).
package vad

import (
	"errors"
	"fmt"
	"os"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// SampleRate is the sample rate Silero VAD uses.
const SampleRate = 16000

// Options adjusts the sensitivity.
type Options struct {
	Model      string  // path to silero_vad.onnx
	Threshold  float32 // 0..1: above this is speech (default 0.5)
	MinSpeech  float32 // seconds: speech shorter than this is ignored (click, cough)
	MinSilence float32 // seconds of silence that separate two utterances
	Margin     float32 // seconds of audio kept before and after each utterance
	Threads    int
}

// Filter holds the loaded model. It runs one analysis at a time.
type Filter struct {
	mu  sync.Mutex
	vad *sherpa.VoiceActivityDetector
	o   Options
}

// New loads the VAD.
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
	v := sherpa.NewVoiceActivityDetector(&c, 130) // buffer: up to ~2 min of audio
	if v == nil {
		return nil, errors.New("não consegui carregar o VAD")
	}
	return &Filter{vad: v, o: o}, nil
}

// Close releases the model.
func (f *Filter) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vad != nil {
		sherpa.DeleteVoiceActivityDetector(f.vad)
		f.vad = nil
	}
}

// Result says what the VAD found.
type Result struct {
	Samples       []float32 // only the stretches with speech (with margin), at 16 kHz
	Utterances    int       // how many stretches of speech
	SpeechSeconds float64   // seconds of speech
	TotalSeconds  float64   // seconds of the original audio
}

// HasSpeech reports whether the audio had any speech.
func (r Result) HasSpeech() bool { return r.Utterances > 0 }

// Filter takes audio at 16 kHz and returns only the parts with speech.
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
		last := make([]float32, window) // pads the last window with silence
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

// join cuts the stretches with margin, merges the ones that touch and separates the
// others with a short silence (Whisper understands better with a pause between sentences).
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
	pause := make([]float32, SampleRate/5) // 0.2 s
	var out []float32
	for i, f := range spans {
		if i > 0 {
			out = append(out, pause...)
		}
		out = append(out, samples[f[0]:f[1]]...)
	}
	return out
}
