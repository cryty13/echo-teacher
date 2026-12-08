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
	a := make([]float32, 10*Taxa)
	// dois trechos que se encostam com a margem + um separado
	out := juntar(a, [][2]int{{Taxa, 2 * Taxa}, {2*Taxa + 100, 3 * Taxa}, {6 * Taxa, 7 * Taxa}}, Taxa/10)
	esperado := (3*Taxa + Taxa/10 - (Taxa - Taxa/10)) + Taxa/5 + (Taxa + 2*Taxa/10)
	if len(out) != esperado {
		t.Fatalf("tamanho %d, esperava %d", len(out), esperado)
	}
	// margem não passa das bordas
	if out := juntar(a[:Taxa], [][2]int{{0, Taxa}}, Taxa); len(out) != Taxa {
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
	f, err := Novo(Opcoes{Modelo: filepath.Join(raiz, "vad", "silero_vad.onnx")})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	// 3 s de silêncio com chiado e um clique: não é fala.
	ruido := make([]float32, 3*Taxa)
	for i := range ruido {
		ruido[i] = float32(rand.NormFloat64() * 0.01)
	}
	for i := Taxa; i < Taxa+200; i++ {
		ruido[i] = float32(math.Sin(float64(i))) * 0.8
	}
	if r, _ := f.Filtrar(ruido); r.TemFala() {
		t.Fatalf("achou fala no ruído: %+v", r.Falas)
	}

	// Fala de verdade com 1,5 s de silêncio antes e depois: acha a fala e corta o silêncio.
	wav, _ := os.ReadFile(wavPath)
	fala, taxa, err := audio.DecodeWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	fala = audio.Reamostrar(fala, taxa, Taxa)
	silencio := make([]float32, Taxa*3/2)
	entrada := append(append(append([]float32{}, silencio...), fala...), silencio...)
	r, err := f.Filtrar(entrada)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fala: %d trecho(s), %.2fs de fala, %.2fs → %.2fs", r.Falas, r.SegFala, r.SegTotal, float64(len(r.Amostras))/Taxa)
	if !r.TemFala() || len(r.Amostras) >= len(entrada)-Taxa || r.SegFala < 1 {
		t.Fatalf("resultado inesperado: %+v", r.Falas)
	}
}

func TestFluxoDeVerdade(t *testing.T) {
	raiz, wavPath := os.Getenv("PROFESSOR_MODELOS"), os.Getenv("PROFESSOR_WAV_EN")
	if raiz == "" || wavPath == "" {
		t.Skip("defina PROFESSOR_MODELOS e PROFESSOR_WAV_EN")
	}
	f, err := Novo(Opcoes{Modelo: filepath.Join(raiz, "vad", "silero_vad.onnx")})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fl, err := f.NovoFluxo(0.7)
	if err != nil {
		t.Fatal(err)
	}
	defer fl.Close()

	wav, _ := os.ReadFile(wavPath)
	fala, taxa, _ := audio.DecodeWAV(wav)
	fala = audio.Reamostrar(fala, taxa, Taxa)
	silencio := make([]float32, Taxa)
	microfone := append(append(append(append([]float32{}, silencio...), fala...), silencio...), fala...)
	microfone = append(microfone, silencio...)

	var eventos []Evento
	for i := 0; i < len(microfone); i += 1600 { // 100 ms por vez
		eventos = append(eventos, fl.Aceitar(microfone[i:min(i+1600, len(microfone))])...)
	}
	var tipos []TipoEvento
	for _, e := range eventos {
		tipos = append(tipos, e.Tipo)
	}
	t.Logf("eventos: %v", tipos)
	if len(eventos) != 4 || eventos[0].Tipo != ComecouFala || eventos[1].Tipo != AcabouFala || eventos[3].Tipo != AcabouFala {
		t.Fatalf("esperava começou/acabou duas vezes: %v", tipos)
	}
	orig := float64(len(fala)) / Taxa
	if seg := float64(len(eventos[1].Amostras)) / Taxa; seg < 0.7*orig || seg > orig+1.2 {
		t.Fatalf("a fala entregue tem %.2fs (a original tem %.2fs)", seg, orig)
	}
}
