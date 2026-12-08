package server

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"time"

	"github.com/cryty13/echo-teacher/internal/audio"
	"github.com/cryty13/echo-teacher/internal/stt"
	"github.com/cryty13/echo-teacher/internal/tutor"
	"github.com/cryty13/echo-teacher/internal/vad"
)

// escuta é o modo "mãos livres": o microfone fica aberto, o VAD percebe quando
// o aluno começa e para de falar, e a fala é enviada sozinha. Enquanto ele fala,
// a transcrição ao vivo manda legendas parciais.
type escuta struct {
	c       *session
	fluxo   *vad.Stream
	taxa    int
	entrada chan []float32
	fim     chan struct{}
}

func novaEscuta(c *session, taxa int) (*escuta, error) {
	if c.srv.ouvido.vad == nil {
		return nil, errors.New("o modo mãos livres precisa do VAD (não use -vad=false)")
	}
	fluxo, err := c.srv.ouvido.vad.NewStream(c.srv.ouvido.pausa)
	if err != nil {
		return nil, err
	}
	if taxa <= 0 {
		taxa = audio.SampleRate
	}
	e := &escuta{c: c, fluxo: fluxo, taxa: taxa, entrada: make(chan []float32, 256), fim: make(chan struct{})}
	go e.loop()
	return e, nil
}

// receber recebe PCM 16 bits do microfone. Nunca bloqueia a leitura do WebSocket.
func (e *escuta) receber(pcm []byte) {
	amostras := make([]float32, len(pcm)/2)
	for i := range amostras {
		amostras[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	amostras = audio.Resample(amostras, e.taxa, vad.SampleRate)
	select {
	case e.entrada <- amostras:
	default: // atrasado demais: descarta (melhor perder 100 ms do que travar)
	}
}

func (e *escuta) parar() {
	close(e.entrada)
	<-e.fim
}

func (e *escuta) loop() {
	defer close(e.fim)
	defer e.fluxo.Close()

	ao := e.c.srv.ouvido
	var fala *stt.Utterance
	var ultimoParcial time.Time
	// Se o aluno faz uma pausa e continua falando antes de o professor começar a
	// responder, é a mesma fala: junta com a anterior em vez de perder o começo.
	var (
		anterior      []float32
		textoAnterior string
		continuando   bool
	)
	defer func() {
		if fala != nil {
			fala.Close()
		}
	}()

	for amostras := range e.entrada {
		eventos := e.fluxo.Accept(amostras)

		// Legendas ao vivo enquanto o aluno fala (o pedaço em que a fala começou
		// já entra pelo evento SpeechStarted).
		if fala != nil && !comecouAgora(eventos) {
			if txt, mudou := fala.Accept(amostras); mudou && time.Since(ultimoParcial) > 150*time.Millisecond {
				ultimoParcial = time.Now()
				e.c.send(outMsg{Type: "partial", Text: txt})
			}
		}

		for _, ev := range eventos {
			switch ev.Kind {
			case vad.SpeechStarted:
				continuando = anterior != nil && e.c.ultimaVoz.Load() < int64(e.c.turnoAtual())
				if !continuando {
					anterior, textoAnterior = nil, ""
				}
				e.c.cancelTurn("mãos livres: o microfone ouviu fala") // falar por cima interrompe o professor
				e.c.send(outMsg{Type: "vad", State: "speech"})
				if ao.streaming != nil {
					fala = ao.streaming.NewUtterance()
					fala.Accept(ev.Samples)
				}

			case vad.SpeechEnded:
				e.c.send(outMsg{Type: "vad", State: "silence"})
				texto := ""
				if fala != nil {
					texto = fala.Finish()
					fala.Close()
					fala = nil
				}
				amostras := ev.Samples
				if continuando {
					amostras = append(append(append([]float32{}, anterior...), make([]float32, vad.SampleRate*3/10)...), amostras...)
					texto = strings.TrimSpace(textoAnterior + " " + texto)
				}
				anterior, textoAnterior = amostras, texto
				wav := audio.EncodeWAV(audio.FloatToPCM16(amostras), vad.SampleRate, 1)
				sess := e.c.sess
				if ao.finalStreaming && texto != "" && !sess.InDrill() {
					// Transcrição final do modelo ao vivo: sem esperar o Whisper.
					e.c.startTurn(func(ctx context.Context, evs tutor.Events) error {
						return sess.HandleTranscript(ctx, texto, "en", evs)
					})
				} else {
					e.c.startTurn(func(ctx context.Context, evs tutor.Events) error {
						return sess.HandleAudio(ctx, wav, evs)
					})
				}
			}
		}
	}
}

func comecouAgora(eventos []vad.Event) bool {
	for _, e := range eventos {
		if e.Kind == vad.SpeechStarted {
			return true
		}
	}
	return false
}
