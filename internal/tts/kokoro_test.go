package tts

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/cryty13/echo-teacher/internal/audio"
)

// Teste com o modelo de verdade: PROFESSOR_MODELOS=/caminho/modelos go test ./internal/tts/
func kokoroDeVerdade(t *testing.T) *Kokoro {
	t.Helper()
	raiz := os.Getenv("PROFESSOR_MODELOS")
	if raiz == "" {
		t.Skip("defina PROFESSOR_MODELOS para testar com o modelo de verdade")
	}
	k, err := NewKokoro(KokoroOptions{Dir: filepath.Join(raiz, "kokoro"), VoiceEN: "af_heart", VoicePT: "pf_dora", Speed: 1, Threads: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	return k
}

func TestKokoroFala(t *testing.T) {
	k := kokoroDeVerdade(t)
	casos := []struct {
		texto string
		lang  Lang
		speed float64
	}{
		{"Hi! I'm your English teacher.", EN, 1},
		{"I have 2 cats and my friend Aulora has 3.", EN, 1}, // fora do dicionário: vai pelo espeak
		{"thought", EN, 0.6},
		{"Coloque a língua entre os dentes.", PT, 1.05},
	}
	for _, c := range casos {
		wav, err := k.Synthesize(context.Background(), c.texto, c.lang, c.speed)
		if err != nil {
			t.Fatalf("%q: %v", c.texto, err)
		}
		amostras, rate, err := audio.DecodeWAV(wav)
		if err != nil || rate != 24000 {
			t.Fatalf("%q: wav inválido (rate=%d): %v", c.texto, rate, err)
		}
		if seg := float64(len(amostras)) / float64(rate); seg < 0.3 {
			t.Fatalf("%q: áudio curto demais (%.2fs)", c.texto, seg)
		}
		if os.Getenv("SALVAR_AUDIO") != "" {
			_ = os.WriteFile(filepath.Join(os.TempDir(), "kokoro-"+string(c.lang)+"-"+c.texto[:4]+".wav"), wav, 0o644)
		}
	}
}

func TestVoiceID(t *testing.T) {
	if id, err := VoiceID("af_heart"); err != nil || id != 3 {
		t.Fatalf("af_heart: %d %v", id, err)
	}
	if id, err := VoiceID("pf_dora"); err != nil || id != 42 {
		t.Fatalf("pf_dora: %d %v", id, err)
	}
	if _, err := VoiceID("nao_existe"); err == nil {
		t.Fatal("esperava erro")
	}
}

func TestForaDoDicionario(t *testing.T) {
	k := &Kokoro{lexicon: map[string]struct{}{"i": {}, "have": {}, "cats": {}, "don't": {}}}
	got := k.outOfLexicon("I have 2 cats, Don’t I?")
	if len(got) != 1 || got[0] != "2" {
		t.Fatalf("veio %v", got)
	}
}
