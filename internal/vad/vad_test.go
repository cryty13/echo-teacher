package vad

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/cryty13/echo-teacher/internal/audio"
)

func TestJuntar(t *testing.T) {
	a := make([]float32, 10*SampleRate)
	// dois trechos que se encostam com a margem + um separado
	out := juntar(a, [][2]int{{SampleRate, 2 * SampleRate}, {2*SampleRate + 100, 3 * SampleRate}, {6 * SampleRate, 7 * SampleRate}}, SampleRate/10)
	esperado := (3*SampleRate + SampleRate/10 - (SampleRate - SampleRate/10)) + SampleRate/5 + (SampleRate + 2*SampleRate/10)
	if len(out) != esperado {
		t.Fatalf("tamanho %d, esperava %d", len(out), esperado)
	}
	// margem não passa das bordas
	if out := juntar(a[:SampleRate], [][2]int{{0, SampleRate}}, SampleRate); len(out) != SampleRate {
		t.Fatalf("passou da borda: %d", len(out))
	}
}

// Teste com o modelo de verdade:
//
//	PROFESSOR_MODELOS=/caminho/modelos PROFESSOR_WAV_EN=fala.wav go test ./internal/vad/
func TestSileroDeVerdade(t *testing.T) {
	raiz, wavPath := os.Getenv("PROFESSOR_MODELOS"), os.Getenv("PROFESSOR_WAV_EN")
	if raiz == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_MODELOS e PROFESSOR_WAV_EN para testar com o modelo de verdade")
	}
	f, err := New(Opcoes{Model: filepath.Join(raiz, "vad", "silero_vad.onnx")})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	// 3 s de silêncio com chiado e um clique: não é fala.
	ruido := make([]float32, 3*SampleRate)
	for i := range ruido {
		ruido[i] = float32(rand.NormFloat64() * 0.01)
	}
	for i := SampleRate; i < SampleRate+200; i++ {
		ruido[i] = float32(math.Sin(float64(i))) * 0.8
	}
	if r, _ := f.Filter(ruido); r.HasSpeech() {
		t.Fatalf("achou fala no ruído: %+v", r.Utterances)
	}

	// Utterance de verdade com 1,5 s de silêncio antes e depois: acha a fala e corta o silêncio.
	wav, _ := os.ReadFile(wavPath)
	fala, taxa, err := audio.DecodeWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	fala = audio.Resample(fala, taxa, SampleRate)
	silencio := make([]float32, SampleRate*3/2)
	entrada := append(append(append([]float32{}, silencio...), fala...), silencio...)
	r, err := f.Filter(entrada)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fala: %d trecho(s), %.2fs de fala, %.2fs → %.2fs", r.Utterances, r.SpeechSeconds, r.TotalSeconds, float64(len(r.Samples))/SampleRate)
	if !r.HasSpeech() || len(r.Samples) >= len(entrada)-SampleRate || r.SpeechSeconds < 1 {
		t.Fatalf("resultado inesperado: %+v", r.Utterances)
	}
}

func TestFluxoDeVerdade(t *testing.T) {
	raiz, wavPath := os.Getenv("PROFESSOR_MODELOS"), os.Getenv("PROFESSOR_WAV_EN")
	if raiz == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_MODELOS e PROFESSOR_WAV_EN")
	}
	f, err := New(Opcoes{Model: filepath.Join(raiz, "vad", "silero_vad.onnx")})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fl, err := f.NewStream(0.7)
	if err != nil {
		t.Fatal(err)
	}
	defer fl.Close()

	wav, _ := os.ReadFile(wavPath)
	fala, taxa, _ := audio.DecodeWAV(wav)
	fala = audio.Resample(fala, taxa, SampleRate)
	silencio := make([]float32, SampleRate)
	microfone := append(append(append(append([]float32{}, silencio...), fala...), silencio...), fala...)
	microfone = append(microfone, silencio...)

	var eventos []Event
	for i := 0; i < len(microfone); i += 1600 { // 100 ms por vez
		eventos = append(eventos, fl.Accept(microfone[i:min(i+1600, len(microfone))])...)
	}
	var tipos []EventKind
	for _, e := range eventos {
		tipos = append(tipos, e.Kind)
	}
	t.Logf("eventos: %v", tipos)
	if len(eventos) != 4 || eventos[0].Kind != SpeechStarted || eventos[1].Kind != SpeechEnded || eventos[3].Kind != SpeechEnded {
		t.Fatalf("esperava começou/acabou duas vezes: %v", tipos)
	}
	orig := float64(len(fala)) / SampleRate
	if seg := float64(len(eventos[1].Samples)) / SampleRate; seg < 0.7*orig || seg > orig+1.2 {
		t.Fatalf("a fala entregue tem %.2fs (a original tem %.2fs)", seg, orig)
	}
}
