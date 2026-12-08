// Package terminal is the command-line mode: it records with sox, plays with the
// system player and uses the same tutor as the web mode.
package terminal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/cryty13/echo-teacher/internal/audio"
	"github.com/cryty13/echo-teacher/internal/timing"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/tutor"
)

// Run runs the terminal loop until the user quits or the context ends.
func Run(ctx context.Context, t *tutor.Tutor, synth tts.Synthesizer, dir string) error {
	rec, err := audio.NewRecorder(dir)
	if err != nil {
		return err
	}
	if synth == nil {
		return errors.New("o modo terminal precisa de uma voz (Kokoro ou say do macOS)")
	}

	stdin := bufio.NewReader(os.Stdin)
	ev := &events{ctx: ctx, synth: synth, player: audio.NewPlayer(dir)}
	sess := t.NewSession()

	fmt.Print("Professor: ")
	sess.Greet(ev)
	fmt.Println()

	for ctx.Err() == nil {
		if sess.InDrill() {
			fmt.Print("\n[Enter] repetir a frase · [s] sair do treino · [q] sair > ")
		} else {
			fmt.Print("\n[Enter] falar · [p] treino de pronúncia · [m] modo de aula · [q] sair > ")
		}
		line, err := stdin.ReadString('\n')
		if err != nil {
			return nil //nolint:nilerr // end of input (Ctrl+D) is a normal way out
		}

		switch strings.ToLower(strings.TrimSpace(line)) {
		case "q", "sair":
			ev.Speak("Bye! See you next class.", tts.EN, 1)
			return nil
		case "p":
			err = sess.StartDrill(ctx, ev)
		case "s":
			sess.StopDrill()
			continue
		case "m":
			list := tutor.Modes()
			for i, m := range list {
				fmt.Printf("  %d. %s — %s\n", i+1, m.Name, m.Description)
			}
			fmt.Print("Escolha o número > ")
			choice, _ := stdin.ReadString('\n')
			var n int
			if _, e := fmt.Sscan(strings.TrimSpace(choice), &n); e != nil || n < 1 || n > len(list) {
				fmt.Println("✗ número inválido")
				continue
			}
			err = sess.StartMode(ctx, list[n-1].ID, ev)
		default:
			var wav []byte
			wav, err = rec.RecordUntilEnter(stdin)
			if err == nil {
				fmt.Println()
				ev.round = timing.New()
				err = sess.HandleAudio(ctx, wav, ev)
			}
		}
		ev.endLine()
		if ev.round.HasMeasures() {
			fmt.Println("  ⏱", ev.round.Measure())
		}
		ev.round = nil
		if err != nil && ctx.Err() == nil {
			fmt.Println("✗", err)
		}
	}
	return nil
}

// events prints to the terminal and speaks right away (one sentence at a time).
type events struct {
	ctx     context.Context
	synth   tts.Synthesizer
	player  *audio.Player
	writing bool
	round   *timing.Round
}

func (e *events) endLine() {
	if e.writing {
		fmt.Println()
		e.writing = false
	}
}

func (e *events) Status(stage string) {
	switch stage {
	case tutor.StageTranscribing:
		fmt.Println("  (transcrevendo...)")
	case tutor.StageThinking:
		if !e.writing {
			fmt.Println("  (pensando...)")
		}
	}
}

func (e *events) Transcript(text, language string, suspects []string) {
	e.round.Mark(timing.Transcribed)
	fmt.Println("Você:", text)
	if len(suspects) > 0 {
		fmt.Printf("  ⚠ pronúncia a conferir: %s\n", strings.Join(suspects, ", "))
	}
}

func (e *events) Delta(text string) {
	e.round.Mark(timing.FirstChunk)
	e.round.MarkAlways(timing.LastChunk)
	if !e.writing {
		fmt.Print("Professor: ")
		e.writing = true
	}
	fmt.Print(text)
}

func (e *events) Speak(text string, lang tts.Lang, speed float64) {
	if text == "" || e.ctx.Err() != nil {
		return
	}
	e.round.Mark(timing.FirstSentence)
	wav, err := e.synth.Synthesize(e.ctx, text, lang, speed)
	if err != nil {
		fmt.Printf("\n✗ voz: %v\n", err)
		return
	}
	e.round.Mark(timing.FirstVoice)
	if err := e.player.Play(e.ctx, wav); err != nil {
		fmt.Printf("\n✗ %v\n", err)
	}
}

func (e *events) DrillSentence(sentence string, attempt, max int) {
	e.endLine()
	fmt.Printf("\nRepita (%d/%d): \"%s\"\n", attempt, max, sentence)
}

func (e *events) Corrections(c tutor.Correction) {
	e.round.Mark(timing.Analyzed)
	if len(c.Mistakes) == 0 {
		fmt.Println("  ✓ sem erros")
		return
	}
	for _, er := range c.Mistakes {
		fmt.Printf("  ✎ %s → %s  (%s)\n", er.Wrong, er.Right, er.Explanation)
	}
	fmt.Println("  Frase corrigida:", c.Corrected)
}

func (e *events) Sources(materials []string) {
	fmt.Printf("  📚 usando seus materiais: %s\n", strings.Join(materials, ", "))
}

func (e *events) DrillResult(r tutor.DrillResult) {
	e.endLine()
	fmt.Printf("Nota: %.0f%%\n", r.Score*100)
	for _, d := range r.Mistakes {
		if d.Heard == "" {
			fmt.Printf("  ✗ %s (não ouvi)\n", d.Expected)
		} else {
			fmt.Printf("  ✗ %s → ouvi \"%s\"\n", d.Expected, d.Heard)
		}
	}
	if len(r.Suspects) > 0 {
		fmt.Printf("  ⚠ capriche em: %s\n", strings.Join(r.Suspects, ", "))
	}
	if r.Tip != "" {
		fmt.Println("Dica:", r.Tip)
	}
	if r.Passed && len(r.Suspects) == 0 {
		fmt.Println("✓ Perfeito!")
	}
}
