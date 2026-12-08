// Package audio handles WAV, recording (sox) and playback: afplay on macOS;
// on Linux, the first that exists among paplay, aplay and play (sox).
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
	"runtime"
)

// SampleRate is the rate used for recording (the same Whisper uses).
const SampleRate = 16000

// EncodeWAV wraps 16-bit little-endian PCM audio in a WAV file.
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

// DurationPCM returns the length (in seconds) of 16-bit mono PCM audio.
func DurationPCM(pcm []byte, sampleRate int) float64 {
	return float64(len(pcm)/2) / float64(sampleRate)
}

// Recorder records the microphone with `rec` (sox).
type Recorder struct {
	dir string
}

// NewRecorder checks that sox is installed.
func NewRecorder(dir string) (*Recorder, error) {
	if _, err := exec.LookPath("rec"); err != nil {
		return nil, errors.New("comando 'rec' não encontrado: " + soxInstallHint(runtime.GOOS))
	}
	return &Recorder{dir: dir}, nil
}

// RecordUntilEnter records until the user presses Enter and returns the WAV.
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

	_ = cmd.Process.Signal(os.Interrupt) // sox closes the file properly
	_ = cmd.Wait()

	wav, err := os.ReadFile(path)
	if err != nil || len(wav) < 12_000 { // ~0.4 s
		return nil, errors.New("áudio muito curto, fale um pouco mais")
	}
	return wav, nil
}

// soxInstallHint gives the command that installs sox on each system.
func soxInstallHint(system string) string {
	if system == "darwin" {
		return "rode 'brew install sox'"
	}
	return "instale o sox (ex.: 'sudo apt install sox')"
}

// Player plays WAVs with the system's player.
type Player struct {
	dir string
	cmd []string // command and arguments; the WAV path goes last
}

// players lists, per system, the commands that play a WAV, in order of preference.
func players(system string) [][]string {
	if system == "darwin" {
		return [][]string{{"afplay"}}
	}
	return [][]string{{"paplay"}, {"aplay", "-q"}, {"play", "-q"}}
}

// pickPlayer returns the first installed command (nil when there is none).
func pickPlayer(system string, exists func(string) bool) []string {
	for _, c := range players(system) {
		if exists(c[0]) {
			return c
		}
	}
	return nil
}

func installed(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// NewPlayer creates the player with the system's command. With none installed,
// Play returns an error saying what is missing.
func NewPlayer(dir string) *Player {
	return &Player{dir: dir, cmd: pickPlayer(runtime.GOOS, installed)}
}

// Play plays the audio and waits for it to end (or for the context to be cancelled).
func (p *Player) Play(ctx context.Context, wav []byte) error {
	if p.cmd == nil {
		return errors.New("nenhum tocador de áudio encontrado: instale paplay, aplay ou sox")
	}
	path := filepath.Join(p.dir, "fala.wav")
	if err := os.WriteFile(path, wav, 0o600); err != nil {
		return err
	}
	args := append(append([]string{}, p.cmd[1:]...), path)
	out, err := exec.CommandContext(ctx, p.cmd[0], args...).CombinedOutput()
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("%s: %w %s", p.cmd[0], err, out)
	}
	return nil
}
