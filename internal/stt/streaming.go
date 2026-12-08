package stt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// Streaming is the "live" transcription: an online model (zipformer, English only)
// that transcribes while the student speaks. It feeds the live captions and,
// if you want, the final transcript (faster, less accurate than Whisper).
type Streaming struct {
	mu  sync.Mutex // decodes one chunk at a time (several students share the model)
	rec *sherpa.OnlineRecognizer
}

// Files of the online model, inside the folder.
const (
	streamEncoder = "encoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
	streamDecoder = "decoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
	streamJoiner  = "joiner-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
	streamTokens  = "tokens.txt"
)

// StreamingFiles lists the files needed (for the download).
func StreamingFiles() []string {
	return []string{streamEncoder, streamDecoder, streamJoiner, streamTokens}
}

// NewStreaming loads the online model.
func NewStreaming(dir string, threads int, provider string) (*Streaming, error) {
	arq := func(n string) string { return filepath.Join(dir, n) }
	for _, f := range StreamingFiles() {
		if _, err := os.Stat(arq(f)); err != nil {
			return nil, fmt.Errorf("modelo de transcrição ao vivo não encontrado (%s): rode 'make models'", arq(f))
		}
	}
	c := sherpa.OnlineRecognizerConfig{}
	c.FeatConfig = sherpa.FeatureConfig{SampleRate: 16000, FeatureDim: 80}
	c.ModelConfig.Transducer = sherpa.OnlineTransducerModelConfig{
		Encoder: arq(streamEncoder), Decoder: arq(streamDecoder), Joiner: arq(streamJoiner),
	}
	c.ModelConfig.Tokens = arq(streamTokens)
	c.ModelConfig.NumThreads = max(1, threads)
	c.ModelConfig.Provider = provider
	c.DecodingMethod = "greedy_search"
	rec := sherpa.NewOnlineRecognizer(&c)
	if rec == nil {
		return nil, errors.New("não consegui carregar o modelo de transcrição ao vivo")
	}
	return &Streaming{rec: rec}, nil
}

// Close releases the model.
func (s *Streaming) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec != nil {
		sherpa.DeleteOnlineRecognizer(s.rec)
		s.rec = nil
	}
}

// Utterance is an utterance being transcribed live.
type Utterance struct {
	s      *Streaming
	stream *sherpa.OnlineStream
	text   string
}

// NewUtterance starts transcribing an utterance.
func (s *Streaming) NewUtterance() *Utterance {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &Utterance{s: s, stream: sherpa.NewOnlineStream(s.rec)}
}

// Accept takes more audio (16 kHz) and returns the text so far and whether it changed.
func (f *Utterance) Accept(samples []float32) (string, bool) {
	if len(samples) == 0 || f.stream == nil {
		return f.text, false
	}
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.stream.AcceptWaveform(16000, samples)
	return f.decode()
}

// Finish signals that the utterance is over and returns the final text.
func (f *Utterance) Finish() string {
	if f.stream == nil {
		return f.text
	}
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.stream.AcceptWaveform(16000, make([]float32, 16000*3/10)) // a little silence helps close the last word
	f.stream.InputFinished()
	f.decode()
	return f.text
}

// Close releases the utterance.
func (f *Utterance) Close() {
	if f.stream != nil {
		sherpa.DeleteOnlineStream(f.stream)
		f.stream = nil
	}
}

func (f *Utterance) decode() (string, bool) {
	for f.s.rec.IsReady(f.stream) {
		f.s.rec.Decode(f.stream)
	}
	fresh := Tidy(f.s.rec.GetResult(f.stream).Text)
	changed := fresh != f.text
	f.text = fresh
	return fresh, changed
}

// Tidy makes the online model's text (all caps, no punctuation)
// look like a sentence: lower case, capital "I" and a capital first letter.
func Tidy(t string) string {
	wordList := strings.Fields(strings.ToLower(t))
	for i, p := range wordList {
		if p == "i" || strings.HasPrefix(p, "i'") {
			wordList[i] = "I" + p[1:]
		}
	}
	s := strings.Join(wordList, " ")
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
