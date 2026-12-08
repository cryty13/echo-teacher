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

// Streaming é a transcrição "ao vivo": um modelo online (zipformer, só inglês)
// que vai transcrevendo enquanto o aluno fala. Serve para as legendas ao vivo e,
// se você quiser, para a transcrição final (mais rápida, menos precisa que o Whisper).
type Streaming struct {
	mu  sync.Mutex // decodifica um pedaço por vez (vários alunos dividem o modelo)
	rec *sherpa.OnlineRecognizer
}

// Files do modelo online, dentro da pasta.
const (
	streamEncoder = "encoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
	streamDecoder = "decoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
	streamJoiner  = "joiner-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
	streamTokens  = "tokens.txt"
)

// StreamingFiles lista os arquivos necessários (para o download).
func StreamingFiles() []string {
	return []string{streamEncoder, streamDecoder, streamJoiner, streamTokens}
}

// NewStreaming carrega o modelo online.
func NewStreaming(dir string, threads int, provider string) (*Streaming, error) {
	arq := func(n string) string { return filepath.Join(dir, n) }
	for _, f := range StreamingFiles() {
		if _, err := os.Stat(arq(f)); err != nil {
			return nil, fmt.Errorf("modelo de transcrição ao vivo não encontrado (%s): rode 'make modelos'", arq(f))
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

// Close libera o modelo.
func (s *Streaming) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rec != nil {
		sherpa.DeleteOnlineRecognizer(s.rec)
		s.rec = nil
	}
}

// Utterance é uma fala sendo transcrita ao vivo.
type Utterance struct {
	s      *Streaming
	stream *sherpa.OnlineStream
	texto  string
}

// NewUtterance começa a transcrever uma fala.
func (s *Streaming) NewUtterance() *Utterance {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &Utterance{s: s, stream: sherpa.NewOnlineStream(s.rec)}
}

// Accept recebe mais áudio (16 kHz) e devolve o texto até agora e se ele mudou.
func (f *Utterance) Accept(amostras []float32) (string, bool) {
	if len(amostras) == 0 || f.stream == nil {
		return f.texto, false
	}
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.stream.AcceptWaveform(16000, amostras)
	return f.decodificar()
}

// Finish avisa que a fala acabou e devolve o texto final.
func (f *Utterance) Finish() string {
	if f.stream == nil {
		return f.texto
	}
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.stream.AcceptWaveform(16000, make([]float32, 16000*3/10)) // um pouco de silêncio ajuda a fechar a última palavra
	f.stream.InputFinished()
	f.decodificar()
	return f.texto
}

// Close libera a fala.
func (f *Utterance) Close() {
	if f.stream != nil {
		sherpa.DeleteOnlineStream(f.stream)
		f.stream = nil
	}
}

func (f *Utterance) decodificar() (string, bool) {
	for f.s.rec.IsReady(f.stream) {
		f.s.rec.Decode(f.stream)
	}
	novo := Tidy(f.s.rec.GetResult(f.stream).Text)
	mudou := novo != f.texto
	f.texto = novo
	return novo, mudou
}

// Tidy deixa o texto do modelo online (tudo em maiúsculas, sem pontuação)
// com cara de frase: minúsculas, "I" maiúsculo e a primeira letra maiúscula.
func Tidy(t string) string {
	palavras := strings.Fields(strings.ToLower(t))
	for i, p := range palavras {
		if p == "i" || strings.HasPrefix(p, "i'") {
			palavras[i] = "I" + p[1:]
		}
	}
	s := strings.Join(palavras, " ")
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
