// Package tts transforma texto em áudio WAV: voz neural (Kokoro, dentro do
// programa) com a voz do macOS (`say`) como reserva.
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

// Lang é o idioma da fala.
type Lang string

const (
	EN Lang = "en"
	PT Lang = "pt"
)

// Synthesizer gera áudio WAV. speed é um fator: 1 = normal, 0.6 = devagar.
type Synthesizer interface {
	Name() string
	Synthesize(ctx context.Context, text string, lang Lang, speed float64) ([]byte, error)
}

var reClean = regexp.MustCompile(`[^\p{L}\p{N}\s.,!?;:'()\-]`)

// curlyApostrophes become straight ones, so "don’t" is not read as "dont".
var curlyApostrophes = strings.NewReplacer("’", "'", "‘", "'")

// Clean tira emojis, markdown e símbolos que não devem ser lidos em voz alta.
func Clean(text string) string {
	// Quotation marks go too: glued to a word ("My) they make the Kokoro
	// lexicon miss it, and the word is skipped.
	text = reClean.ReplaceAllString(curlyApostrophes.Replace(text), "")
	return strings.TrimLeft(strings.TrimSpace(text), "-")
}

// ---------------------------------------------------------------- say (macOS)

// Say usa o comando `say` do macOS e grava o resultado num WAV.
type Say struct {
	VoiceEN string
	VoicePT string
	Rate    int
	dir     string
}

// NewSay cria o sintetizador do macOS, trocando vozes não instaladas por outras.
// Devolve erro se o `say` não existir (fora do macOS).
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
	return "" // voz padrão do sistema
}

func orDefault(v string) string {
	if v == "" {
		return "padrão do sistema"
	}
	return v
}

// ---------------------------------------------------------------- cadeia

// Chain tenta cada sintetizador em ordem até um funcionar.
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

// MultiVoice é uma voz que deixa escolher o locutor (o Kokoro).
type MultiVoice interface {
	SynthesizeVoice(ctx context.Context, text, voice string, speed float64) ([]byte, error)
}

// SynthesizeVoice usa a primeira voz da corrente que aceita escolher o locutor;
// se nenhuma aceitar, fala com a voz padrão em inglês.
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

// HasVoices diz se dá para ter um locutor diferente por personagem.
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

// TempDir cria uma pasta temporária para os áudios.
func TempDir() (string, func(), error) {
	dir, err := os.MkdirTemp("", "professor-voz")
	if err != nil {
		return "", nil, err
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}
