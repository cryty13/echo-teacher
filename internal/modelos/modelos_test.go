package modelos

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestExtraiSoOQuePrecisa(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range []struct{ nome, conteudo string }{
		{"pacote/model.onnx", "modelo"},
		{"pacote/README.md", "ignorar"},
		{"pacote/sub/tokens.txt", "tokens"},
	} {
		_ = tw.WriteHeader(&tar.Header{Name: f.nome, Mode: 0o644, Size: int64(len(f.conteudo)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(f.conteudo))
	}
	tw.Close()

	dir := t.TempDir()
	// extrair espera bzip2; aqui testamos a parte do tar chamando direto o leitor interno
	if err := extrairTar(tar.NewReader(&buf), dir, []string{"model.onnx", "tokens.txt"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "model.onnx")); string(b) != "modelo" {
		t.Fatalf("model.onnx: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err == nil {
		t.Fatal("README.md não deveria ser extraído")
	}
	m := Modelo{Nome: "x", Arquivos: []string{"model.onnx", "tokens.txt"}}
	if m.Pronto(filepath.Dir(dir)) {
		t.Fatal("a pasta x não existe, não deveria estar pronto")
	}
}
