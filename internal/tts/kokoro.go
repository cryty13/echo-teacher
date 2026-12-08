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

// kokoroVoices is the order of the voices in Kokoro 1.0's voices.bin (the index is the id).
var kokoroVoices = []string{
	"af_alloy", "af_aoede", "af_bella", "af_heart", "af_jessica", "af_kore", "af_nicole", "af_nova",
	"af_river", "af_sarah", "af_sky", "am_adam", "am_echo", "am_eric", "am_fenrir", "am_liam",
	"am_michael", "am_onyx", "am_puck", "am_santa", "bf_alice", "bf_emma", "bf_isabella", "bf_lily",
	"bm_daniel", "bm_fable", "bm_george", "bm_lewis", "ef_dora", "em_alex", "ff_siwis", "hf_alpha",
	"hf_beta", "hm_omega", "hm_psi", "if_sara", "im_nicola", "jf_alpha", "jf_gongitsune", "jf_nezumi",
	"jf_tebukuro", "jm_kumo", "pf_dora", "pm_alex", "pm_santa", "zf_xiaobei", "zf_xiaoni", "zf_xiaoxiao",
	"zf_xiaoyi", "zm_yunjian", "zm_yunxi", "zm_yunxia", "zm_yunyang", "em_santa",
}

// VoiceID returns the id of a Kokoro voice by name (e.g. af_heart → 3).
func VoiceID(name string) (int, error) {
	for i, v := range kokoroVoices {
		if strings.EqualFold(v, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("voz %q não existe no Kokoro (ex.: af_heart, am_michael, bf_emma, pf_dora)", name)
}

// Kokoro is the neural voice, running inside the program (sherpa-onnx).
//
// English: uses the model's pronunciation lexicon (best quality). If the sentence
// has a word outside the lexicon (proper name, number), it uses espeak-ng to
// generate the phonemes, so that no word is skipped.
// Portuguese: always through espeak-ng.
type Kokoro struct {
	mu      sync.Mutex // the model generates one audio clip at a time
	tts     *sherpa.OfflineTts
	lexicon map[string]struct{}
	voiceEN int
	voicePT int
	speed   float64
	nameEN  string
	namePT  string
}

// KokoroOptions configures the neural voice.
type KokoroOptions struct {
	Dir      string // model folder (e.g. modelos/kokoro)
	Model    string // model file inside the folder (default model.onnx)
	VoiceEN  string
	VoicePT  string
	Speed    float64
	Threads  int
	Provider string
}

var espeakOnce sync.Once

// NewKokoro loads the model. It takes a few seconds.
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

	espeakOnce.Do(func() { pp.Initialize("") }) // uses the embedded espeak-ng data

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

// Close releases the model.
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
		text = "" // the phonemes replace the text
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

// SynthesizeVoice speaks English with a chosen voice (e.g. am_michael), for
// dialogues with more than one character. "b..." voices (British) use the
// British pronunciation when they need espeak.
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

// outOfLexicon returns the words the Kokoro lexicon does not know.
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

var espeakMu sync.Mutex // espeak-ng is not safe for concurrent calls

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
