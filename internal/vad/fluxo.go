package vad

import (
	"errors"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// TipoEvento diz o que o VAD percebeu no microfone.
type TipoEvento int

const (
	ComecouFala TipoEvento = iota // a pessoa começou a falar
	AcabouFala                    // a pessoa parou de falar (silêncio maior que a pausa)
)

// Evento é algo que aconteceu no fluxo do microfone.
type Evento struct {
	Tipo TipoEvento
	// Em ComecouFala: o áudio do começo da fala que já chegou (inclui ~0,4 s antes),
	// para a transcrição ao vivo não perder a primeira palavra.
	// Em AcabouFala: a fala inteira (com um pouco antes do começo).
	Amostras []float32
}

// Fluxo acompanha o microfone ao vivo: avisa quando a fala começa e entrega a
// fala inteira quando ela termina. Cada aluno tem o seu (o VAD guarda estado).
type Fluxo struct {
	mu      sync.Mutex
	vad     *sherpa.VoiceActivityDetector
	resto   []float32 // pedaço que ainda não completou uma janela
	emFala  bool
	recente []float32 // últimos ~0,4 s antes da fala (para não cortar o começo da primeira palavra)
	inicio  []float32 // "recente" congelado quando a fala começou
}

const preFala = Taxa * 4 / 10

// NovoFluxo cria um detector ao vivo. pausa = segundos de silêncio que encerram a fala.
func (f *Filtro) NovoFluxo(pausa float32) (*Fluxo, error) {
	if pausa <= 0 {
		pausa = 0.7
	}
	c := sherpa.VadModelConfig{
		SileroVad: sherpa.SileroVadModelConfig{
			Model:              f.o.Modelo,
			Threshold:          f.o.Limiar,
			MinSilenceDuration: pausa,
			MinSpeechDuration:  f.o.MinFala,
			WindowSize:         512,
			MaxSpeechDuration:  30,
		},
		SampleRate: Taxa,
		NumThreads: 1,
	}
	v := sherpa.NewVoiceActivityDetector(&c, 60)
	if v == nil {
		return nil, errors.New("não consegui criar o detector de fala")
	}
	return &Fluxo{vad: v}, nil
}

// Close libera o detector.
func (fl *Fluxo) Close() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		sherpa.DeleteVoiceActivityDetector(fl.vad)
		fl.vad = nil
	}
}

// EmFala diz se a pessoa está falando agora.
func (fl *Fluxo) EmFala() bool {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	return fl.emFala
}

// Aceitar recebe mais áudio do microfone (16 kHz) e devolve o que aconteceu.
func (fl *Fluxo) Aceitar(amostras []float32) []Evento {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad == nil {
		return nil
	}
	var eventos []Evento
	dados := append(fl.resto, amostras...)
	const janela = 512
	i := 0
	for ; i+janela <= len(dados); i += janela {
		w := dados[i : i+janela]
		fl.vad.AcceptWaveform(w)
		if !fl.emFala {
			fl.recente = append(fl.recente, w...)
			if len(fl.recente) > preFala {
				fl.recente = fl.recente[len(fl.recente)-preFala:]
			}
		}
		if !fl.emFala && fl.vad.IsSpeech() {
			fl.emFala = true
			fl.inicio = append([]float32(nil), fl.recente...)
			comeco := append(append([]float32(nil), fl.inicio...), dados[i+janela:]...)
			eventos = append(eventos, Evento{Tipo: ComecouFala, Amostras: comeco})
		}
		for !fl.vad.IsEmpty() {
			seg := fl.vad.Front()
			fl.vad.Pop()
			fala := append(append([]float32(nil), fl.inicio...), seg.Samples...)
			eventos = append(eventos, Evento{Tipo: AcabouFala, Amostras: fala})
			fl.emFala, fl.inicio, fl.recente = false, nil, nil
		}
	}
	fl.resto = append([]float32(nil), dados[i:]...)
	return eventos
}

// Reiniciar descarta o que estava em andamento (ex.: o aluno desligou o mãos livres).
func (fl *Fluxo) Reiniciar() {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	if fl.vad != nil {
		fl.vad.Reset()
	}
	fl.resto, fl.emFala, fl.recente, fl.inicio = nil, false, nil, nil
}
