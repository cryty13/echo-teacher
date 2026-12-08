// Package stt turns speech into text with Whisper, running inside the
// program itself (sherpa-onnx), with no external service.
package stt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"

	"github.com/cryty13/echo-teacher/internal/audio"
	"github.com/cryty13/echo-teacher/internal/vad"
)

// Word is a transcribed word.
//
// Confidence goes from 0 to 1. The sherpa-onnx Whisper does not report per-word
// confidence, so today it is always 1 (the interface is ready for
// a recogniser that does).
type Word struct {
	Text       string  `json:"word"`
	Confidence float64 `json:"prob"`
}

// Result is the transcript of an audio clip.
type Result struct {
	Text     string `json:"text"`
	Language string `json:"language"`
	Words    []Word `json:"words"`
}

// ErrNoSpeech means the VAD found no speech in the audio (silence or noise).
var ErrNoSpeech = errors.New("não ouvi nenhuma fala: fale um pouco mais perto do microfone, segurando o botão enquanto fala")

// SpeechFilter separates speech from silence (package vad implements it).
type SpeechFilter interface {
	Filter(samples []float32) (vad.Result, error)
}

// Whisper is the speech recogniser.
type Whisper struct {
	mu  sync.Mutex // the recogniser decodes one audio clip at a time
	rec *sherpa.OfflineRecognizer
	vad SpeechFilter
}

// WithVAD turns on the silence and noise filter before transcription.
func (w *Whisper) WithVAD(f SpeechFilter) *Whisper {
	w.vad = f
	return w
}

// Options configures Whisper.
type Options struct {
	Dir      string // model folder (e.g. modelos/whisper-small)
	Size     string // tiny, base, small, medium, turbo
	Threads  int
	Provider string // cpu or coreml
}

// New loads the model. It takes a few seconds.
func New(o Options) (*Whisper, error) {
	arq := func(name string) string { return filepath.Join(o.Dir, o.Size+"-"+name) }
	enc, dec, tok := arq("encoder.int8.onnx"), arq("decoder.int8.onnx"), arq("tokens.txt")
	for _, f := range []string{enc, dec, tok} {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("modelo do Whisper não encontrado (%s): rode 'make models'", f)
		}
	}

	c := sherpa.OfflineRecognizerConfig{}
	c.FeatConfig = sherpa.FeatureConfig{SampleRate: 16000, FeatureDim: 80}
	c.ModelConfig.Whisper = sherpa.OfflineWhisperModelConfig{
		Encoder: enc, Decoder: dec, Task: "transcribe", TailPaddings: -1,
	}
	c.ModelConfig.Tokens = tok
	c.ModelConfig.NumThreads = max(1, o.Threads)
	c.ModelConfig.Provider = o.Provider
	c.DecodingMethod = "greedy_search"

	rec := sherpa.NewOfflineRecognizer(&c)
	if rec == nil {
		return nil, errors.New("não consegui carregar o Whisper (veja as mensagens acima)")
	}
	return &Whisper{rec: rec}, nil
}

// Close releases the model.
func (w *Whisper) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rec != nil {
		sherpa.DeleteOfflineRecognizer(w.rec)
		w.rec = nil
	}
}

// Transcribe transcribes a 16-bit PCM WAV. language "" = detect it.
func (w *Whisper) Transcribe(ctx context.Context, wav []byte, language string) (Result, error) {
	samples, rate, err := audio.DecodeWAV(wav)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	samples, rate = audio.Resample(samples, rate, vad.SampleRate), vad.SampleRate
	if w.vad != nil {
		r, err := w.vad.Filter(samples)
		if err != nil {
			return Result{}, err
		}
		if !r.HasSpeech() {
			return Result{}, ErrNoSpeech
		}
		samples = r.Samples // only the stretches with speech: less audio, less hallucination
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rec == nil {
		return Result{}, errors.New("whisper fechado")
	}

	s := sherpa.NewOfflineStream(w.rec)
	defer sherpa.DeleteOfflineStream(s)
	if language != "" {
		s.SetOption("language", language)
	}
	s.SetOption("max_tokens_per_second", "12") // the default (6) cuts off fast speakers
	s.AcceptWaveform(rate, samples)
	w.rec.Decode(s)
	r := s.GetResult()

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	res := Result{Text: dedupe(strings.TrimSpace(r.Text)), Language: r.Lang}
	if res.Language == "" {
		res.Language = language
	}
	for _, f := range strings.Fields(res.Text) {
		res.Words = append(res.Words, Word{Text: f, Confidence: 1})
	}
	return res, nil
}

// dedupe cuts Whisper's classic "hallucination" of repeating the same
// sentence several times ("I go home. I go home. I go home."). It only acts when the
// whole text is a stretch of 3+ words repeated (the last repetition may
// be incomplete).
func dedupe(text string) string {
	fields := strings.Fields(text)
	norm := make([]string, len(fields))
	for i, c := range fields {
		norm[i] = strings.ToLower(strings.TrimFunc(c, func(r rune) bool {
			return strings.ContainsRune(".,!?;:\"'", r)
		}))
	}
	n := len(norm)
	for p := 3; 2*p <= n; p++ {
		repeats := true
		for i := p; i < n; i++ {
			if norm[i] != norm[i%p] {
				repeats = false
				break
			}
		}
		if repeats {
			return strings.Join(fields[:p], " ")
		}
	}
	return text
}
