// Package stt transforma fala em texto com o Whisper, rodando dentro do
// próprio programa (sherpa-onnx), sem serviço externo.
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

// Word é uma palavra transcrita.
//
// Confidence vai de 0 a 1. O Whisper do sherpa-onnx não informa a confiança
// por palavra, então hoje ela vem sempre 1 (a interface já está pronta para
// um reconhecedor que informe).
type Word struct {
	Text       string  `json:"word"`
	Confidence float64 `json:"prob"`
}

// Result é a transcrição de um áudio.
type Result struct {
	Text     string `json:"text"`
	Language string `json:"language"`
	Words    []Word `json:"words"`
}

// ErrNoSpeech indica que o VAD não achou fala no áudio (silêncio ou ruído).
var ErrNoSpeech = errors.New("não ouvi nenhuma fala: fale um pouco mais perto do microfone, segurando o botão enquanto fala")

// SpeechFilter separa fala de silêncio (o pacote vad implementa).
type SpeechFilter interface {
	Filter(amostras []float32) (vad.Result, error)
}

// Whisper é o reconhecedor de fala.
type Whisper struct {
	mu  sync.Mutex // o reconhecedor decodifica um áudio por vez
	rec *sherpa.OfflineRecognizer
	vad SpeechFilter
}

// WithVAD liga o filtro de silêncio e ruído antes da transcrição.
func (w *Whisper) WithVAD(f SpeechFilter) *Whisper {
	w.vad = f
	return w
}

// Options configura o Whisper.
type Options struct {
	Dir      string // pasta do modelo (ex.: modelos/whisper-small)
	Size     string // tiny, base, small, medium, turbo
	Threads  int
	Provider string // cpu ou coreml
}

// New carrega o modelo. Demora alguns segundos.
func New(o Options) (*Whisper, error) {
	arq := func(nome string) string { return filepath.Join(o.Dir, o.Size+"-"+nome) }
	enc, dec, tok := arq("encoder.int8.onnx"), arq("decoder.int8.onnx"), arq("tokens.txt")
	for _, f := range []string{enc, dec, tok} {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("modelo do Whisper não encontrado (%s): rode 'make modelos'", f)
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

// Close libera o modelo.
func (w *Whisper) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rec != nil {
		sherpa.DeleteOfflineRecognizer(w.rec)
		w.rec = nil
	}
}

// Transcribe transcreve um WAV PCM 16 bits. language "" = detectar sozinho.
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
		samples = r.Samples // só os trechos com fala: menos áudio, menos alucinação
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
	s.SetOption("max_tokens_per_second", "12") // o padrão (6) corta quem fala rápido
	s.AcceptWaveform(rate, samples)
	w.rec.Decode(s)
	r := s.GetResult()

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	res := Result{Text: semRepeticao(strings.TrimSpace(r.Text)), Language: r.Lang}
	if res.Language == "" {
		res.Language = language
	}
	for _, f := range strings.Fields(res.Text) {
		res.Words = append(res.Words, Word{Text: f, Confidence: 1})
	}
	return res, nil
}

// semRepeticao corta a "alucinação" clássica do Whisper de repetir a mesma
// frase várias vezes ("I go home. I go home. I go home."). Só age quando o
// texto inteiro é um trecho de 3+ palavras repetido (a última repetição pode
// estar incompleta).
func semRepeticao(text string) string {
	campos := strings.Fields(text)
	norm := make([]string, len(campos))
	for i, c := range campos {
		norm[i] = strings.ToLower(strings.TrimFunc(c, func(r rune) bool {
			return strings.ContainsRune(".,!?;:\"'", r)
		}))
	}
	n := len(norm)
	for p := 3; 2*p <= n; p++ {
		repete := true
		for i := p; i < n; i++ {
			if norm[i] != norm[i%p] {
				repete = false
				break
			}
		}
		if repete {
			return strings.Join(campos[:p], " ")
		}
	}
	return text
}
