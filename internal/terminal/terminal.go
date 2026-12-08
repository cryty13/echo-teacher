// Package terminal é o modo de linha de comando: grava com o sox, toca com o
// tocador do sistema e usa o mesmo tutor do modo web.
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

// Run roda o loop do terminal até o usuário sair ou o contexto acabar.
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
			return nil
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
			lista := tutor.Modes()
			for i, m := range lista {
				fmt.Printf("  %d. %s — %s\n", i+1, m.Name, m.Description)
			}
			fmt.Print("Escolha o número > ")
			escolha, _ := stdin.ReadString('\n')
			var n int
			if _, e := fmt.Sscan(strings.TrimSpace(escolha), &n); e != nil || n < 1 || n > len(lista) {
				fmt.Println("✗ número inválido")
				continue
			}
			err = sess.StartMode(ctx, lista[n-1].ID, ev)
		default:
			var wav []byte
			wav, err = rec.RecordUntilEnter(stdin)
			if err == nil {
				fmt.Println()
				ev.rodada = timing.New()
				err = sess.HandleAudio(ctx, wav, ev)
			}
		}
		ev.endLine()
		if ev.rodada.HasMeasures() {
			fmt.Println("  ⏱", ev.rodada.Measure())
		}
		ev.rodada = nil
		if err != nil && ctx.Err() == nil {
			fmt.Println("✗", err)
		}
	}
	return nil
}

// events mostra no terminal e fala na hora (uma frase por vez).
type events struct {
	ctx        context.Context
	synth      tts.Synthesizer
	player     *audio.Player
	escrevendo bool
	rodada     *timing.Round
}

func (e *events) endLine() {
	if e.escrevendo {
		fmt.Println()
		e.escrevendo = false
	}
}

func (e *events) Status(stage string) {
	switch stage {
	case tutor.StageTranscribing:
		fmt.Println("  (transcrevendo...)")
	case tutor.StageThinking:
		if !e.escrevendo {
			fmt.Println("  (pensando...)")
		}
	}
}

func (e *events) Transcript(text, language string, suspects []string) {
	e.rodada.Mark(timing.Transcribed)
	fmt.Println("Você:", text)
	if len(suspects) > 0 {
		fmt.Printf("  ⚠ pronúncia a conferir: %s\n", strings.Join(suspects, ", "))
	}
}

func (e *events) Delta(text string) {
	e.rodada.Mark(timing.FirstChunk)
	e.rodada.MarkAlways(timing.LastChunk)
	if !e.escrevendo {
		fmt.Print("Professor: ")
		e.escrevendo = true
	}
	fmt.Print(text)
}

func (e *events) Speak(text string, lang tts.Lang, speed float64) {
	if text == "" || e.ctx.Err() != nil {
		return
	}
	e.rodada.Mark(timing.FirstSentence)
	wav, err := e.synth.Synthesize(e.ctx, text, lang, speed)
	if err != nil {
		fmt.Printf("\n✗ voz: %v\n", err)
		return
	}
	e.rodada.Mark(timing.FirstVoice)
	if err := e.player.Play(e.ctx, wav); err != nil {
		fmt.Printf("\n✗ %v\n", err)
	}
}

func (e *events) DrillSentence(sentence string, attempt, max int) {
	e.endLine()
	fmt.Printf("\nRepita (%d/%d): \"%s\"\n", attempt, max, sentence)
}

func (e *events) Corrections(c tutor.Correction) {
	e.rodada.Mark(timing.Analyzed)
	if len(c.Mistakes) == 0 {
		fmt.Println("  ✓ sem erros")
		return
	}
	for _, er := range c.Mistakes {
		fmt.Printf("  ✎ %s → %s  (%s)\n", er.Wrong, er.Right, er.Explanation)
	}
	fmt.Println("  Frase corrigida:", c.Corrected)
}

func (e *events) Sources(materiais []string) {
	fmt.Printf("  📚 usando seus materiais: %s\n", strings.Join(materiais, ", "))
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
