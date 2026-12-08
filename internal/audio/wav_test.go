package audio

import "testing"

func TestWAVIdaEVolta(t *testing.T) {
	in := []float32{0, 0.5, -0.5, 1, -1}
	wav := EncodeWAV(FloatToPCM16(in), 22050, 1)
	out, rate, err := DecodeWAV(wav)
	if err != nil || rate != 22050 || len(out) != len(in) {
		t.Fatalf("rate=%d len=%d err=%v", rate, len(out), err)
	}
	for i := range in {
		if d := out[i] - in[i]; d > 0.001 || d < -0.001 {
			t.Fatalf("amostra %d: %v != %v", i, out[i], in[i])
		}
	}
}

func TestWAVEstereoViraMono(t *testing.T) {
	pcm := FloatToPCM16([]float32{0.5, -0.5, 0.2, 0.2}) // 2 quadros estéreo
	out, _, err := DecodeWAV(EncodeWAV(pcm, 16000, 2))
	if err != nil || len(out) != 2 || out[0] > 0.001 || out[1] < 0.19 {
		t.Fatalf("veio %v %v", out, err)
	}
}

func TestWAVInvalido(t *testing.T) {
	if _, _, err := DecodeWAV([]byte("não é wav")); err == nil {
		t.Fatal("esperava erro")
	}
}

func TestReamostrar(t *testing.T) {
	in := make([]float32, 24000) // 1 s a 24 kHz
	for i := range in {
		in[i] = float32(i % 2) // muda o tempo todo
	}
	out := Reamostrar(in, 24000, 16000)
	if len(out) != 16000 {
		t.Fatalf("esperava 16000 amostras, vieram %d", len(out))
	}
	if same := Reamostrar(in, 16000, 16000); len(same) != len(in) {
		t.Fatal("mesma taxa não deveria mudar nada")
	}
}
