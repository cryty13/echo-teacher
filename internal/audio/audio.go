// Package audio cuida de WAV, gravação (sox) e reprodução (afplay) no Mac.
package audio

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// SampleRate é a taxa usada na gravação (a mesma que o Whisper usa).
const SampleRate = 16000

// EncodeWAV embrulha áudio PCM 16 bits little-endian num arquivo WAV.
func EncodeWAV(pcm []byte, sampleRate, channels int) []byte {
	const bits = 16
	byteRate := sampleRate * channels * bits / 8
	blockAlign := channels * bits / 8

	b := make([]byte, 0, 44+len(pcm))
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+len(pcm)))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, uint16(channels))
	b = binary.LittleEndian.AppendUint32(b, uint32(sampleRate))
	b = binary.LittleEndian.AppendUint32(b, uint32(byteRate))
	b = binary.LittleEndian.AppendUint16(b, uint16(blockAlign))
	b = binary.LittleEndian.AppendUint16(b, bits)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(pcm)))
	return append(b, pcm...)
}

// DurationPCM devolve a duração (em segundos) de um áudio PCM 16 bits mono.
func DurationPCM(pcm []byte, sampleRate int) float64 {
	return float64(len(pcm)/2) / float64(sampleRate)
}

// Recorder grava o microfone com o `rec` (sox).
type Recorder struct {
	dir string
}

// NewRecorder confere se o sox está instalado.
func NewRecorder(dir string) (*Recorder, error) {
	if _, err := exec.LookPath("rec"); err != nil {
		return nil, errors.New("comando 'rec' não encontrado: rode 'brew install sox'")
	}
	return &Recorder{dir: dir}, nil
}

// RecordUntilEnter grava até o usuário apertar Enter e devolve o WAV.
func (r *Recorder) RecordUntilEnter(stdin *bufio.Reader) ([]byte, error) {
	path := filepath.Join(r.dir, "gravacao.wav")
	_ = os.Remove(path)

	cmd := exec.Command("rec", "-q", "-c", "1", "-b", "16", path, "rate", "16k")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("não consegui abrir o microfone: %w", err)
	}
	fmt.Print("● Gravando... [Enter] para parar ")
	_, _ = stdin.ReadString('\n')

	_ = cmd.Process.Signal(os.Interrupt) // o sox fecha o arquivo direitinho
	_ = cmd.Wait()

	wav, err := os.ReadFile(path)
	if err != nil || len(wav) < 12_000 { // ~0,4 s
		return nil, errors.New("áudio muito curto, fale um pouco mais")
	}
	return wav, nil
}

// Player toca WAVs com o `afplay` do macOS.
type Player struct {
	dir string
}

// NewPlayer cria o player.
func NewPlayer(dir string) *Player { return &Player{dir: dir} }

// Play toca o áudio e espera terminar (ou o contexto ser cancelado).
func (p *Player) Play(ctx context.Context, wav []byte) error {
	path := filepath.Join(p.dir, "fala.wav")
	if err := os.WriteFile(path, wav, 0o600); err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, "afplay", path).CombinedOutput()
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("afplay: %v %s", err, out)
	}
	return nil
}
