package models

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractsOnlyWhatIsNeeded(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range []struct{ name, content string }{
		{"pacote/model.onnx", "modelo"},
		{"pacote/README.md", "ignorar"},
		{"pacote/sub/tokens.txt", "tokens"},
	} {
		_ = tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.content)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(f.content))
	}
	tw.Close()

	dir := t.TempDir()
	// extract expects bzip2; here we test the tar part by calling the inner reader directly
	if err := extractTar(tar.NewReader(&buf), dir, []string{"model.onnx", "tokens.txt"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "model.onnx")); string(b) != "modelo" {
		t.Fatalf("model.onnx: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err == nil {
		t.Fatal("README.md não deveria ser extraído")
	}
	m := Model{Name: "x", Files: []string{"model.onnx", "tokens.txt"}}
	if m.Ready(filepath.Dir(dir)) {
		t.Fatal("a pasta x não existe, não deveria estar pronto")
	}
}
