package tts

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	pp "github.com/csukuangfj/piper-phonemize-go/piper_phonemize"
	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"

	"github.com/cryty13/echo-teacher/internal/audio"
)

// kokoroVoices é a ordem das vozes no voices.bin do Kokoro 1.0 (o índice é o id).
var kokoroVoices = []string{
	"af_alloy", "af_aoede", "af_bella", "af_heart", "af_jessica", "af_kore", "af_nicole", "af_nova",
	"af_river", "af_sarah", "af_sky", "am_adam", "am_echo", "am_eric", "am_fenrir", "am_liam",
	"am_michael", "am_onyx", "am_puck", "am_santa", "bf_alice", "bf_emma", "bf_isabella", "bf_lily",
	"bm_daniel", "bm_fable", "bm_george", "bm_lewis", "ef_dora", "em_alex", "ff_siwis", "hf_alpha",
	"hf_beta", "hm_omega", "hm_psi", "if_sara", "im_nicola", "jf_alpha", "jf_gongitsune", "jf_nezumi",
	"jf_tebukuro", "jm_kumo", "pf_dora", "pm_alex", "pm_santa", "zf_xiaobei", "zf_xiaoni", "zf_xiaoxiao",
	"zf_xiaoyi", "zm_yunjian", "zm_yunxi", "zm_yunxia", "zm_yunyang", "em_santa",
}

// VoiceID devolve o id de uma voz do Kokoro pelo nome (ex.: af_heart → 3).
func VoiceID(name string) (int, error) {
	for i, v := range kokoroVoices {
		if strings.EqualFold(v, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("voz %q não existe no Kokoro (ex.: af_heart, am_michael, bf_emma, pf_dora)", name)
}

// Kokoro é a voz neural, rodando dentro do programa (sherpa-onnx).
//
// Inglês: usa o dicionário de pronúncia do modelo (melhor qualidade). Se a frase
// tiver palavra fora do dicionário (nome próprio, número), usa o espeak-ng para
// gerar os fonemas, para nenhuma palavra ser pulada.
// Português: sempre pelo espeak-ng.
type Kokoro struct {
	mu      sync.Mutex // o modelo gera um áudio por vez
	tts     *sherpa.OfflineTts
	lexicon map[string]struct{}
	voiceEN int
	voicePT int
	speed   float64
	nameEN  string
	namePT  string
}

// KokoroOptions configura a voz neural.
type KokoroOptions struct {
	Dir      string // pasta do modelo (ex.: modelos/kokoro)
	Model    string // arquivo do modelo dentro da pasta (padrão model.onnx)
	VoiceEN  string
	VoicePT  string
	Speed    float64
	Threads  int
	Provider string
}

var espeakOnce sync.Once

// NewKokoro carrega o modelo. Demora alguns segundos.
func NewKokoro(o KokoroOptions) (*Kokoro, error) {
	en, err := VoiceID(o.VoiceEN)
	if err != nil {
		return nil, err
	}
	pt, err := VoiceID(o.VoicePT)
	if err != nil {
		return nil, err
	}

	arq := func(n string) string { return filepath.Join(o.Dir, n) }
	if o.Model == "" {
		o.Model = "model.onnx"
	}
	lexicon := arq("lexicon-us-en.txt")
	for _, f := range []string{arq(o.Model), arq("voices.bin"), arq("tokens.txt"), lexicon} {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("modelo do Kokoro não encontrado (%s): rode 'make models'", f)
		}
	}

	words, err := loadLexicon(lexicon)
	if err != nil {
		return nil, err
	}

	c := sherpa.OfflineTtsConfig{MaxNumSentences: 1}
	c.Model.Kokoro = sherpa.OfflineTtsKokoroModelConfig{
		Model: arq(o.Model), Voices: arq("voices.bin"), Tokens: arq("tokens.txt"),
		Lexicon: lexicon, LengthScale: 1,
	}
	c.Model.NumThreads = max(1, o.Threads)
	c.Model.Provider = o.Provider
	tts := sherpa.NewOfflineTts(&c)
	if tts == nil {
		return nil, errors.New("não consegui carregar o Kokoro (veja as mensagens acima)")
	}

	espeakOnce.Do(func() { pp.Initialize("") }) // usa os dados do espeak-ng embutidos

	speed := o.Speed
	if speed <= 0 {
		speed = 1
	}
	return &Kokoro{tts: tts, lexicon: words, voiceEN: en, voicePT: pt, speed: speed,
		nameEN: kokoroVoices[en], namePT: kokoroVoices[pt]}, nil
}

func loadLexicon(path string) (map[string]struct{}, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	words := make(map[string]struct{}, 200_000)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if w, _, ok := strings.Cut(sc.Text(), " "); ok {
			words[w] = struct{}{}
		}
	}
	return words, sc.Err()
}

func (k *Kokoro) Name() string { return fmt.Sprintf("neural Kokoro (%s · %s)", k.nameEN, k.namePT) }

// Close libera o modelo.
func (k *Kokoro) Close() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tts != nil {
		sherpa.DeleteOfflineTts(k.tts)
		k.tts = nil
	}
}

func (k *Kokoro) Synthesize(ctx context.Context, text string, lang Lang, speed float64) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("texto vazio")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cfg := &sherpa.GenerationConfig{Speed: float32(k.speed * speed), Sid: k.voiceEN}
	if lang == PT {
		cfg.Sid = k.voicePT
		cfg.PhonemeCodepoints = phonemize(text, "pt-br")
	} else if oov := k.outOfLexicon(text); len(oov) > 0 {
		cfg.PhonemeCodepoints = phonemize(text, "en-us")
	}
	if cfg.PhonemeCodepoints != nil {
		text = "" // os fonemas substituem o texto
	}

	k.mu.Lock()
	if k.tts == nil {
		k.mu.Unlock()
		return nil, errors.New("kokoro fechado")
	}
	a := k.tts.GenerateWithConfig(text, cfg, nil)
	k.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a == nil || len(a.Samples) == 0 {
		return nil, errors.New("kokoro não gerou áudio")
	}
	return audio.EncodeWAV(audio.FloatToPCM16(a.Samples), a.SampleRate, 1), nil
}

// SynthesizeVoice fala em inglês com uma voz escolhida (ex.: am_michael), para
// diálogos com mais de um personagem. Vozes "b..." (britânicas) usam a
// pronúncia britânica quando precisam do espeak.
func (k *Kokoro) SynthesizeVoice(ctx context.Context, text, voice string, speed float64) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("texto vazio")
	}
	sid, err := VoiceID(voice)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg := &sherpa.GenerationConfig{Speed: float32(k.speed * speed), Sid: sid}
	if oov := k.outOfLexicon(text); len(oov) > 0 {
		accent := "en-us"
		if strings.HasPrefix(strings.ToLower(voice), "b") {
			accent = "en-gb"
		}
		cfg.PhonemeCodepoints = phonemize(text, accent)
		text = ""
	}
	k.mu.Lock()
	if k.tts == nil {
		k.mu.Unlock()
		return nil, errors.New("kokoro fechado")
	}
	a := k.tts.GenerateWithConfig(text, cfg, nil)
	k.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a == nil || len(a.Samples) == 0 {
		return nil, errors.New("kokoro não gerou áudio")
	}
	return audio.EncodeWAV(audio.FloatToPCM16(a.Samples), a.SampleRate, 1), nil
}

// outOfLexicon devolve as palavras que o dicionário do Kokoro não conhece.
func (k *Kokoro) outOfLexicon(text string) []string {
	var outside []string
	for _, f := range strings.Fields(text) {
		w := strings.ToLower(strings.ReplaceAll(f, "’", "'"))
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
		w = strings.Trim(w, "'")
		if w == "" {
			continue
		}
		if _, ok := k.lexicon[w]; !ok {
			outside = append(outside, w)
		}
	}
	return outside
}

var espeakMu sync.Mutex // o espeak-ng não é seguro para chamadas simultâneas

func phonemize(text, voice string) [][]int32 {
	espeakMu.Lock()
	defer espeakMu.Unlock()
	r := pp.Phonemize(text, voice)
	if r == nil {
		return nil
	}
	defer pp.DeletePhonemizeResult(r)
	var out [][]int32
	for i := 0; i < r.GetNumSentences(); i++ {
		ph := r.GetPhonemes(i)
		s := make([]int32, len(ph))
		for j, p := range ph {
			s[j] = int32(p)
		}
		out = append(out, s)
	}
	return out
}
