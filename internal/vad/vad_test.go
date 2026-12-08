package vad

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/cryty13/echo-teacher/internal/audio"
)

func TestJoin(t *testing.T) {
	a := make([]float32, 10*SampleRate)
	// two stretches that touch with the margin + a separate one
	out := join(a, [][2]int{{SampleRate, 2 * SampleRate}, {2*SampleRate + 100, 3 * SampleRate}, {6 * SampleRate, 7 * SampleRate}}, SampleRate/10)
	expected := (3*SampleRate + SampleRate/10 - (SampleRate - SampleRate/10)) + SampleRate/5 + (SampleRate + 2*SampleRate/10)
	if len(out) != expected {
		t.Fatalf("tamanho %d, esperava %d", len(out), expected)
	}
	// the margin does not go past the edges
	if out := join(a[:SampleRate], [][2]int{{0, SampleRate}}, SampleRate); len(out) != SampleRate {
		t.Fatalf("passou da borda: %d", len(out))
	}
}

// Test with the real model:
//
//	PROFESSOR_MODELOS=/path/to/models PROFESSOR_WAV_EN=speech.wav go test ./internal/vad/
func TestRealSilero(t *testing.T) {
	root, wavPath := os.Getenv("PROFESSOR_MODELOS"), os.Getenv("PROFESSOR_WAV_EN")
	if root == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_MODELOS e PROFESSOR_WAV_EN para testar com o modelo de verdade")
	}
	f, err := New(Options{Model: filepath.Join(root, "vad", "silero_vad.onnx")})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	// 3 s of silence with hiss and a click: not speech.
	noise := make([]float32, 3*SampleRate)
	for i := range noise {
		noise[i] = float32(rand.NormFloat64() * 0.01)
	}
	for i := SampleRate; i < SampleRate+200; i++ {
		noise[i] = float32(math.Sin(float64(i))) * 0.8
	}
	if r, _ := f.Filter(noise); r.HasSpeech() {
		t.Fatalf("achou fala no ruído: %+v", r.Utterances)
	}

	// Real utterance with 1.5 s of silence before and after: finds the speech and trims the silence.
	wav, _ := os.ReadFile(wavPath)
	utterance, rate, err := audio.DecodeWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	utterance = audio.Resample(utterance, rate, SampleRate)
	silence := make([]float32, SampleRate*3/2)
	input := append(append(append([]float32{}, silence...), utterance...), silence...)
	r, err := f.Filter(input)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fala: %d trecho(s), %.2fs de fala, %.2fs → %.2fs", r.Utterances, r.SpeechSeconds, r.TotalSeconds, float64(len(r.Samples))/SampleRate)
	if !r.HasSpeech() || len(r.Samples) >= len(input)-SampleRate || r.SpeechSeconds < 1 {
		t.Fatalf("resultado inesperado: %+v", r.Utterances)
	}
}

func TestRealStream(t *testing.T) {
	root, wavPath := os.Getenv("PROFESSOR_MODELOS"), os.Getenv("PROFESSOR_WAV_EN")
	if root == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_MODELOS e PROFESSOR_WAV_EN")
	}
	f, err := New(Options{Model: filepath.Join(root, "vad", "silero_vad.onnx")})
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
	utterance, rate, _ := audio.DecodeWAV(wav)
	utterance = audio.Resample(utterance, rate, SampleRate)
	silence := make([]float32, SampleRate)
	mic := append(append(append(append([]float32{}, silence...), utterance...), silence...), utterance...)
	mic = append(mic, silence...)

	var evts []Event
	for i := 0; i < len(mic); i += 1600 { // 100 ms at a time
		evts = append(evts, fl.Accept(mic[i:min(i+1600, len(mic))])...)
	}
	var kinds []EventKind
	for _, e := range evts {
		kinds = append(kinds, e.Kind)
	}
	t.Logf("eventos: %v", kinds)
	if len(evts) != 4 || evts[0].Kind != SpeechStarted || evts[1].Kind != SpeechEnded || evts[3].Kind != SpeechEnded {
		t.Fatalf("esperava começou/acabou duas vezes: %v", kinds)
	}
	orig := float64(len(utterance)) / SampleRate
	if seg := float64(len(evts[1].Samples)) / SampleRate; seg < 0.7*orig || seg > orig+1.2 {
		t.Fatalf("a fala entregue tem %.2fs (a original tem %.2fs)", seg, orig)
	}
}
