package config

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != "web" || c.Whisper != "small" || c.Transcription != "whisper" {
		t.Fatalf("padrões inesperados: %+v", c)
	}
}

func TestLoadFlags(t *testing.T) {
	c, err := Load([]string{"-mode", "terminal", "-whisper", "base", "-keep-alive", "-1"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != "terminal" || c.Whisper != "base" || c.KeepAliveFor != "-1" {
		t.Fatalf("flags não aplicadas: %+v", c)
	}
}

func TestLoadInvalid(t *testing.T) {
	cases := map[string][]string{
		"modo":        {"-mode", "celular"},
		"contexto":    {"-num-ctx", "100"},
		"manter":      {"-keep-alive", "sempre"},
		"transcricao": {"-transcription", "rapida"},
		"ao-vivo":     {"-transcription", "live", "-live=false"},
		"whisper":     {"-whisper", "gigante"},
		"flag":        {"-nao-existe"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(args)
			if err == nil {
				t.Fatalf("%v deveria dar erro", args)
			}
			if errors.Is(err, flag.ErrHelp) {
				t.Fatalf("%v não é pedido de ajuda", args)
			}
			if strings.TrimSpace(err.Error()) == "" {
				t.Fatal("erro sem mensagem")
			}
		})
	}
}

func TestLoadHelp(t *testing.T) {
	if _, err := Load([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("esperava flag.ErrHelp, veio %v", err)
	}
}

func writeConf(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.conf")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigFile(t *testing.T) {
	path := writeConf(t, `# my setup
model = qwen2.5:7b
whisper = "base"
-live = false

voice-speed = 0.85
`)
	c, err := Load([]string{"-config", path, "-whisper", "tiny"})
	if err != nil {
		t.Fatal(err)
	}
	if c.File != path || c.Model != "qwen2.5:7b" || c.Live || c.NeuralSpeed != 0.85 {
		t.Fatalf("values from the file: %+v", c)
	}
	if c.Whisper != "tiny" {
		t.Fatalf("the command line must win over the file, got whisper=%q", c.Whisper)
	}
}

func TestConfigFileErrors(t *testing.T) {
	cases := map[string]string{
		"unknown option": "modelo = x\n",
		"no equals sign": "model\n",
		"bad value":      "threads = many\n",
		"invalid combo":  "transcription = live\nlive = false\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]string{"-config", writeConf(t, content)}); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	if _, err := Load([]string{"-config", filepath.Join(t.TempDir(), "missing.conf")}); err == nil {
		t.Fatal("a file given with -config must exist")
	}
}

func TestAPINeedsAModel(t *testing.T) {
	if _, err := Load([]string{"-api-url", "https://api.example.com/v1"}); err == nil {
		t.Fatal("-api-url without -model should be refused")
	}
	c, err := Load([]string{"-api-url", "https://api.example.com/v1", "-model", "gpt-small", "-api-key", "sk-x"})
	if err != nil || c.APIURL == "" || c.APIKey != "sk-x" {
		t.Fatalf("%+v %v", c, err)
	}
	path := writeConf(t, "api-url = https://api.example.com/v1\nmodel = gpt-small\n")
	if _, err := Load([]string{"-config", path}); err != nil {
		t.Fatalf("model from the file should count: %v", err)
	}
}
