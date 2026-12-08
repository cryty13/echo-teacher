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

// listener is the "hands-free" mode: the microphone stays open, the VAD notices when
// the student starts and stops speaking, and the speech is sent on its own. While they speak,
// the live transcription sends partial captions.
type listener struct {
	c      *session
	stream *vad.Stream
	rate   int
	input  chan []float32
	end    chan struct{}
}

func newListener(c *session, rate int) (*listener, error) {
	if c.srv.ear.vad == nil {
		return nil, errors.New("o modo mãos livres precisa do VAD (não use -vad=false)")
	}
	stream, err := c.srv.ear.vad.NewStream(c.srv.ear.pause)
	if err != nil {
		return nil, err
	}
	if rate <= 0 {
		rate = audio.SampleRate
	}
	e := &listener{c: c, stream: stream, rate: rate, input: make(chan []float32, 256), end: make(chan struct{})}
	go e.loop()
	return e, nil
}

// receive takes 16-bit PCM from the microphone. It never blocks the WebSocket reader.
func (e *listener) receive(pcm []byte) {
	samples := make([]float32, len(pcm)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	samples = audio.Resample(samples, e.rate, vad.SampleRate)
	select {
	case e.input <- samples:
	default: // too far behind: drop it (better to lose 100 ms than to stall)
	}
}

func (e *listener) stop() {
	close(e.input)
	<-e.end
}

func (e *listener) loop() {
	defer close(e.end)
	defer e.stream.Close()

	listenOpts := e.c.srv.ear
	var utterance *stt.Utterance
	var lastPartial time.Time
	// If the student pauses and goes on speaking before the teacher starts to
	// answer, it is the same utterance: join it with the previous one instead of losing the start.
	var (
		previous     []float32
		previousText string
		continuing   bool
	)
	defer func() {
		if utterance != nil {
			utterance.Close()
		}
	}()

	for samples := range e.input {
		evts := e.stream.Accept(samples)

		// Live captions while the student speaks (the piece where the speech started
		// already comes in through the SpeechStarted event).
		if utterance != nil && !justStarted(evts) {
			if txt, changed := utterance.Accept(samples); changed && time.Since(lastPartial) > 150*time.Millisecond {
				lastPartial = time.Now()
				e.c.send(outMsg{Type: "partial", Text: txt})
			}
		}

		for _, ev := range evts {
			switch ev.Kind {
			case vad.SpeechStarted:
				continuing = previous != nil && e.c.lastVoice.Load() < int64(e.c.currentTurn())
				if !continuing {
					previous, previousText = nil, ""
				}
				e.c.cancelTurn("mãos livres: o microfone ouviu fala") // talking over interrupts the teacher
				e.c.send(outMsg{Type: "vad", State: "speech"})
				if listenOpts.streaming != nil {
					utterance = listenOpts.streaming.NewUtterance()
					utterance.Accept(ev.Samples)
				}

			case vad.SpeechEnded:
				e.c.send(outMsg{Type: "vad", State: "silence"})
				text := ""
				if utterance != nil {
					text = utterance.Finish()
					utterance.Close()
					utterance = nil
				}
				samples := ev.Samples
				if continuing {
					samples = append(append(append([]float32{}, previous...), make([]float32, vad.SampleRate*3/10)...), samples...)
					text = strings.TrimSpace(previousText + " " + text)
				}
				previous, previousText = samples, text
				wav := audio.EncodeWAV(audio.FloatToPCM16(samples), vad.SampleRate, 1)
				sess := e.c.sess
				if listenOpts.finalStreaming && text != "" && !sess.InDrill() {
					// Final transcription from the live model: no waiting for Whisper.
					e.c.startTurn(func(ctx context.Context, evs tutor.Events) error {
						return sess.HandleTranscript(ctx, text, "en", evs)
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

func justStarted(evts []vad.Event) bool {
	for _, e := range evts {
		if e.Kind == vad.SpeechStarted {
			return true
		}
	}
	return false
}
