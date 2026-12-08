// Package models downloads the speech models (Whisper and Kokoro) the first time.
// All in Go: download, decompression (bzip2) and extraction (tar).
package models

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const base = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"

// Model is a package to download and the files that matter inside it.
type Model struct {
	Name   string   // destination folder inside modelos/
	URL    string   // .tar.bz2 (or the file itself, when Direct)
	Files  []string // names of the files to extract (the rest is ignored)
	Direct bool     // the URL is the file itself (Files[0]), not a package
}

// Streaming returns the live transcription model (online zipformer, English
// only, int8: ~75 MB extracted from a ~310 MB package).
func Streaming(files []string) Model {
	return Model{
		Name:  "streaming-en",
		URL:   base + "asr-models/sherpa-onnx-streaming-zipformer-en-2023-06-26.tar.bz2",
		Files: files,
	}
}

// VAD returns the Silero VAD (detects speech; ~2 MB).
func VAD() Model {
	return Model{
		Name:   "vad",
		URL:    base + "asr-models/silero_vad.onnx",
		Files:  []string{"silero_vad.onnx"},
		Direct: true,
	}
}

// Whisper returns the Whisper package of the requested size (tiny, base, small, medium, turbo).
func Whisper(size string) Model {
	return Model{
		Name: "whisper-" + size,
		URL:  base + "asr-models/sherpa-onnx-whisper-" + size + ".tar.bz2",
		Files: []string{
			size + "-encoder.int8.onnx",
			size + "-decoder.int8.onnx",
			size + "-tokens.txt",
		},
	}
}

// Kokoro returns the neural voice package (multilingual, version 1.0).
// light=true uses the int8 version: ~130 MB instead of ~330 MB and faster, with
// a small loss of quality.
func Kokoro(light bool) Model {
	if light {
		return Model{
			Name:  "kokoro-int8",
			URL:   base + "tts-models/kokoro-int8-multi-lang-v1_0.tar.bz2",
			Files: []string{KokoroFile(true), "voices.bin", "tokens.txt", "lexicon-us-en.txt", "LICENSE"},
		}
	}
	return Model{
		Name:  "kokoro",
		URL:   base + "tts-models/kokoro-multi-lang-v1_0.tar.bz2",
		Files: []string{KokoroFile(false), "voices.bin", "tokens.txt", "lexicon-us-en.txt", "LICENSE"},
	}
}

// KokoroFile is the name of the model file inside the folder.
func KokoroFile(light bool) string {
	if light {
		return "model.int8.onnx"
	}
	return "model.onnx"
}

// Dir returns where the model is kept.
func (m Model) Dir(root string) string { return filepath.Join(root, m.Name) }

// Ready says whether every file is already on disk.
func (m Model) Ready(root string) bool {
	for _, a := range m.Files {
		if _, err := os.Stat(filepath.Join(m.Dir(root), a)); err != nil {
			return false
		}
	}
	return true
}

// Ensure downloads the model if it is not on disk yet.
func Ensure(ctx context.Context, root string, m Model, out io.Writer) error {
	if m.Ready(root) {
		return nil
	}
	fmt.Fprintf(out, "→ Baixando %s (só na primeira vez)...\n", m.Name)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("download de %s falhou: %w", m.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download de %s falhou: %s", m.Name, resp.Status)
	}

	tmp := m.Dir(root) + ".baixando"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	prog := &progress{total: resp.ContentLength, name: m.Name, out: out}
	body := io.TeeReader(resp.Body, prog)
	if m.Direct {
		f, err := os.Create(filepath.Join(tmp, m.Files[0]))
		if err != nil {
			return err
		}
		_, err = io.Copy(f, body)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("baixando %s: %w", m.Name, err)
		}
	} else if err := extract(body, tmp, m.Files); err != nil {
		return fmt.Errorf("extraindo %s: %w", m.Name, err)
	}
	prog.end()

	for _, a := range m.Files {
		if _, err := os.Stat(filepath.Join(tmp, a)); err != nil {
			return fmt.Errorf("o pacote de %s veio sem %s", m.Name, a)
		}
	}
	_ = os.RemoveAll(m.Dir(root))
	return os.Rename(tmp, m.Dir(root))
}

func extract(r io.Reader, dest string, wanted []string) error {
	return extractTar(tar.NewReader(bzip2.NewReader(r)), dest, wanted)
}

func extractTar(tr *tar.Reader, dest string, wanted []string) error {
	needed := map[string]bool{}
	for _, q := range wanted {
		needed[q] = true
	}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Base(h.Name)
		if h.Typeflag != tar.TypeReg || !needed[name] {
			continue
		}
		f, err := os.Create(filepath.Join(dest, name))
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, tr); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
}

type progress struct {
	total, read int64
	name        string
	out         io.Writer
	last        time.Time
}

func (p *progress) Write(b []byte) (int, error) {
	p.read += int64(len(b))
	if time.Since(p.last) > 500*time.Millisecond {
		p.last = time.Now()
		if p.total > 0 {
			fmt.Fprintf(p.out, "\r  %s: %3.0f%% de %s", p.name, 100*float64(p.read)/float64(p.total), mb(p.total))
		} else {
			fmt.Fprintf(p.out, "\r  %s: %s", p.name, mb(p.read))
		}
	}
	return len(b), nil
}

func (p *progress) end() {
	fmt.Fprintf(p.out, "\r  %s: pronto (%s)%s\n", p.name, mb(p.read), strings.Repeat(" ", 10))
}

func mb(n int64) string { return fmt.Sprintf("%.0f MB", float64(n)/1e6) }
