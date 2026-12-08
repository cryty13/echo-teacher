// Package tts turns text into WAV audio: neural voice (Kokoro, inside the
// program) with the macOS voice (`say`) as a fallback.
package tts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Lang is the language of the speech.
type Lang string

const (
	EN Lang = "en"
	PT Lang = "pt"
)

// Synthesizer generates WAV audio. speed is a factor: 1 = normal, 0.6 = slow.
type Synthesizer interface {
	Name() string
	Synthesize(ctx context.Context, text string, lang Lang, speed float64) ([]byte, error)
}

var reClean = regexp.MustCompile(`[^\p{L}\p{N}\s.,!?;:'()\-]`)

// curlyApostrophes become straight ones, so "don’t" is not read as "dont".
var curlyApostrophes = strings.NewReplacer("’", "'", "‘", "'")

// Clean strips emojis, markdown and symbols that should not be read aloud.
func Clean(text string) string {
	// Quotation marks go too: glued to a word ("My) they make the Kokoro
	// lexicon miss it, and the word is skipped.
	text = reClean.ReplaceAllString(curlyApostrophes.Replace(text), "")
	return strings.TrimLeft(strings.TrimSpace(text), "-")
}

// ---------------------------------------------------------------- say (macOS)

// Say uses the macOS `say` command and writes the result to a WAV.
type Say struct {
	VoiceEN string
	VoicePT string
	Rate    int
	dir     string
}

// NewSay creates the macOS synthesizer, swapping voices that are not installed for others.
// It returns an error if `say` does not exist (outside macOS).
func NewSay(voiceEN, voicePT string, rate int, dir string) (*Say, error) {
	if _, err := exec.LookPath("say"); err != nil {
		return nil, errors.New("comando 'say' não encontrado (só existe no macOS)")
	}
	voices := listVoices()
	return &Say{
		VoiceEN: pickVoice(voices, voiceEN, "en_"),
		VoicePT: pickVoice(voices, voicePT, "pt_"),
		Rate:    rate,
		dir:     dir,
	}, nil
}

func (s *Say) Name() string {
	return fmt.Sprintf("macOS (%s · %s)", orDefault(s.VoiceEN), orDefault(s.VoicePT))
}

func (s *Say) Synthesize(ctx context.Context, text string, lang Lang, speed float64) ([]byte, error) {
	f, err := os.CreateTemp(s.dir, "say-*.wav")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)

	voice := s.VoiceEN
	if lang == PT {
		voice = s.VoicePT
	}
	args := []string{"-r", strconv.Itoa(int(float64(s.Rate) * speed)), "-o", path,
		"--file-format=WAVE", "--data-format=LEI16@22050"}
	if voice != "" {
		args = append(args, "-v", voice)
	}
	if out, err := exec.CommandContext(ctx, "say", append(args, text)...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("say: %v %s", err, strings.TrimSpace(string(out)))
	}
	return os.ReadFile(path)
}

type installedVoice struct{ Name, Locale string }

func listVoices() []installedVoice {
	out, err := exec.Command("say", "-v", "?").Output()
	if err != nil {
		return nil
	}
	return parseVoices(string(out))
}

func parseVoices(out string) []installedVoice {
	var vs []installedVoice
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.SplitN(line, "#", 2)[0])
		if len(f) < 2 {
			continue
		}
		vs = append(vs, installedVoice{Name: strings.Join(f[:len(f)-1], " "), Locale: f[len(f)-1]})
	}
	return vs
}

func pickVoice(voices []installedVoice, wanted, localePrefix string) string {
	for _, v := range voices {
		if strings.EqualFold(v.Name, wanted) {
			return v.Name
		}
	}
	for _, v := range voices {
		if strings.HasPrefix(strings.ToLower(v.Locale), localePrefix) {
			return v.Name
		}
	}
	return "" // system default voice
}

func orDefault(v string) string {
	if v == "" {
		return "padrão do sistema"
	}
	return v
}

// ---------------------------------------------------------------- chain

// Chain tries each synthesizer in order until one works.
type Chain []Synthesizer

func (c Chain) Name() string {
	if len(c) == 0 {
		return "nenhuma (o navegador fala)"
	}
	names := make([]string, len(c))
	for i, s := range c {
		names[i] = s.Name()
	}
	return strings.Join(names, " → reserva: ")
}

// MultiVoice is a voice that lets you choose the speaker (Kokoro).
type MultiVoice interface {
	SynthesizeVoice(ctx context.Context, text, voice string, speed float64) ([]byte, error)
}

// SynthesizeVoice uses the first voice in the chain that lets you choose the speaker;
// if none does, it speaks with the default English voice.
func (c Chain) SynthesizeVoice(ctx context.Context, text, voice string, speed float64) ([]byte, error) {
	for _, s := range c {
		if v, ok := s.(MultiVoice); ok {
			if wav, err := v.SynthesizeVoice(ctx, text, voice, speed); err == nil || ctx.Err() != nil {
				return wav, err
			}
		}
	}
	return c.Synthesize(ctx, text, EN, speed)
}

// HasVoices reports whether each character can have a different speaker.
func (c Chain) HasVoices() bool {
	for _, s := range c {
		if _, ok := s.(MultiVoice); ok {
			return true
		}
	}
	return false
}

func (c Chain) Synthesize(ctx context.Context, text string, lang Lang, speed float64) ([]byte, error) {
	var errs []error
	for _, s := range c {
		wav, err := s.Synthesize(ctx, text, lang, speed)
		if err == nil {
			return wav, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		errs = append(errs, fmt.Errorf("%s: %w", s.Name(), err))
	}
	if len(errs) == 0 {
		return nil, errors.New("nenhuma voz disponível")
	}
	return nil, errors.Join(errs...)
}

// TempDir creates a temporary folder for the audio files.
func TempDir() (string, func(), error) {
	dir, err := os.MkdirTemp("", "professor-voz")
	if err != nil {
		return "", nil, err
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}
