package stt

import (
	"context"
	"os"

	"github.com/cryty13/echo-teacher/internal/audio"
	"path/filepath"
	"strings"
	"testing"
)

// Teste com o modelo de verdade:
//
//	PROFESSOR_MODELOS=/caminho/modelos PROFESSOR_WHISPER=tiny PROFESSOR_WAV_EN=fala.wav go test ./internal/stt/
func TestWhisperTranscreve(t *testing.T) {
	raiz, wavPath := os.Getenv("PROFESSOR_MODELOS"), os.Getenv("PROFESSOR_WAV_EN")
	if raiz == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_MODELOS e PROFESSOR_WAV_EN para testar com o modelo de verdade")
	}
	tam := os.Getenv("PROFESSOR_WHISPER")
	if tam == "" {
		tam = "small"
	}
	w, err := New(Options{Dir: filepath.Join(raiz, "whisper-"+tam), Size: tam, Threads: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	wav, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.Transcribe(context.Background(), wav, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ouvi: %q (%s)", res.Text, res.Language)
	if res.Language != "en" || len(res.Words) < 3 {
		t.Fatalf("transcrição inesperada: %+v", res)
	}

	if _, err := w.Transcribe(context.Background(), []byte("lixo"), ""); err == nil {
		t.Fatal("esperava erro com áudio inválido")
	}
}

func TestSemRepeticao(t *testing.T) {
	casos := map[string]string{
		"Yesterday, I go to the beach. Yesterday, I go to the beach. Yesterday, I go": "Yesterday, I go to the beach.",
		"I think so. I think so.":               "I think so.",
		"I go, I go.":                           "I go, I go.", // curto demais para mexer
		"Hello there, how are you?":             "Hello there, how are you?",
		"The cat sat. The dog ran. The cat sat": "The cat sat. The dog ran. The cat sat",
	}
	for in, want := range casos {
		if got := semRepeticao(in); got != want {
			t.Errorf("%q: veio %q, esperava %q", in, got, want)
		}
	}
}

func TestArrumar(t *testing.T) {
	if got := Arrumar("YESTERDAY I GO TO THE BEACH I'M HAPPY"); got != "Yesterday I go to the beach I'm happy" {
		t.Fatalf("veio %q", got)
	}
	if Arrumar("  ") != "" {
		t.Fatal("vazio deveria continuar vazio")
	}
}

// PROFESSOR_STREAMING=/pasta/do/modelo PROFESSOR_WAV_EN=fala.wav go test ./internal/stt/
func TestStreamingDeVerdade(t *testing.T) {
	dir, wavPath := os.Getenv("PROFESSOR_STREAMING"), os.Getenv("PROFESSOR_WAV_EN")
	if dir == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_STREAMING e PROFESSOR_WAV_EN")
	}
	s, err := NewStreaming(dir, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	wav, _ := os.ReadFile(wavPath)
	amostras, taxa, err := audio.DecodeWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	amostras = audio.Reamostrar(amostras, taxa, 16000)
	f := s.NovaFala()
	defer f.Close()
	var parciais []string
	for i := 0; i < len(amostras); i += 1600 { // pedaços de 100 ms, como o microfone
		if txt, mudou := f.Aceitar(amostras[i:min(i+1600, len(amostras))]); mudou {
			parciais = append(parciais, txt)
		}
	}
	final := f.Terminar()
	t.Logf("parciais: %d, última: %q, final: %q", len(parciais), parciais[len(parciais)-1], final)
	if len(parciais) < 2 || len(strings.Fields(final)) < 3 {
		t.Fatalf("streaming não funcionou: %v / %q", parciais, final)
	}
}
