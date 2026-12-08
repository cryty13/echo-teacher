// Package modelos baixa os modelos de fala (Whisper e Kokoro) na primeira vez.
// Tudo em Go: download, descompactação (bzip2) e extração (tar).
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

// Model é um pacote para baixar e os arquivos que interessam dentro dele.
type Model struct {
	Name   string   // pasta de destino dentro de modelos/
	URL    string   // .tar.bz2 (ou o próprio arquivo, se Direto)
	Files  []string // nomes dos arquivos a extrair (o resto é ignorado)
	Direct bool     // a URL é o arquivo em si (Arquivos[0]), sem pacote
}

// Streaming devolve o modelo de transcrição ao vivo (zipformer online, só
// inglês, int8: ~75 MB extraídos de um pacote de ~310 MB).
func Streaming(arquivos []string) Model {
	return Model{
		Name:  "streaming-en",
		URL:   base + "asr-models/sherpa-onnx-streaming-zipformer-en-2023-06-26.tar.bz2",
		Files: arquivos,
	}
}

// VAD devolve o Silero VAD (detecta fala; ~2 MB).
func VAD() Model {
	return Model{
		Name:   "vad",
		URL:    base + "asr-models/silero_vad.onnx",
		Files:  []string{"silero_vad.onnx"},
		Direct: true,
	}
}

// Whisper devolve o pacote do Whisper do tamanho pedido (tiny, base, small, medium, turbo).
func Whisper(tamanho string) Model {
	return Model{
		Name: "whisper-" + tamanho,
		URL:  base + "asr-models/sherpa-onnx-whisper-" + tamanho + ".tar.bz2",
		Files: []string{
			tamanho + "-encoder.int8.onnx",
			tamanho + "-decoder.int8.onnx",
			tamanho + "-tokens.txt",
		},
	}
}

// Kokoro devolve o pacote da voz neural (multilíngue, versão 1.0).
// leve=true usa a versão int8: ~130 MB em vez de ~330 MB e mais rápida, com
// uma pequena perda de qualidade.
func Kokoro(leve bool) Model {
	if leve {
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

// KokoroFile é o nome do arquivo do modelo dentro da pasta.
func KokoroFile(leve bool) string {
	if leve {
		return "model.int8.onnx"
	}
	return "model.onnx"
}

// Dir devolve onde o modelo fica.
func (m Model) Dir(raiz string) string { return filepath.Join(raiz, m.Name) }

// Ready diz se todos os arquivos já estão no disco.
func (m Model) Ready(raiz string) bool {
	for _, a := range m.Files {
		if _, err := os.Stat(filepath.Join(m.Dir(raiz), a)); err != nil {
			return false
		}
	}
	return true
}

// Ensure baixa o modelo se ele ainda não estiver no disco.
func Ensure(ctx context.Context, raiz string, m Model, saida io.Writer) error {
	if m.Ready(raiz) {
		return nil
	}
	fmt.Fprintf(saida, "→ Baixando %s (só na primeira vez)...\n", m.Name)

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

	tmp := m.Dir(raiz) + ".baixando"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	prog := &progresso{total: resp.ContentLength, nome: m.Name, saida: saida}
	corpo := io.TeeReader(resp.Body, prog)
	if m.Direct {
		f, err := os.Create(filepath.Join(tmp, m.Files[0]))
		if err != nil {
			return err
		}
		_, err = io.Copy(f, corpo)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("baixando %s: %w", m.Name, err)
		}
	} else if err := extrair(corpo, tmp, m.Files); err != nil {
		return fmt.Errorf("extraindo %s: %w", m.Name, err)
	}
	prog.fim()

	for _, a := range m.Files {
		if _, err := os.Stat(filepath.Join(tmp, a)); err != nil {
			return fmt.Errorf("o pacote de %s veio sem %s", m.Name, a)
		}
	}
	_ = os.RemoveAll(m.Dir(raiz))
	return os.Rename(tmp, m.Dir(raiz))
}

func extrair(r io.Reader, destino string, quero []string) error {
	return extrairTar(tar.NewReader(bzip2.NewReader(r)), destino, quero)
}

func extrairTar(tr *tar.Reader, destino string, quero []string) error {
	precisa := map[string]bool{}
	for _, q := range quero {
		precisa[q] = true
	}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		nome := path.Base(h.Name)
		if h.Typeflag != tar.TypeReg || !precisa[nome] {
			continue
		}
		f, err := os.Create(filepath.Join(destino, nome))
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

type progresso struct {
	total, lido int64
	nome        string
	saida       io.Writer
	ultimo      time.Time
}

func (p *progresso) Write(b []byte) (int, error) {
	p.lido += int64(len(b))
	if time.Since(p.ultimo) > 500*time.Millisecond {
		p.ultimo = time.Now()
		if p.total > 0 {
			fmt.Fprintf(p.saida, "\r  %s: %3.0f%% de %s", p.nome, 100*float64(p.lido)/float64(p.total), mb(p.total))
		} else {
			fmt.Fprintf(p.saida, "\r  %s: %s", p.nome, mb(p.lido))
		}
	}
	return len(b), nil
}

func (p *progresso) fim() {
	fmt.Fprintf(p.saida, "\r  %s: pronto (%s)%s\n", p.nome, mb(p.lido), strings.Repeat(" ", 10))
}

func mb(n int64) string { return fmt.Sprintf("%.0f MB", float64(n)/1e6) }
