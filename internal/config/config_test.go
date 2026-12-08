package config

import (
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestLoadPadroes(t *testing.T) {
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

func TestLoadInvalido(t *testing.T) {
	casos := map[string][]string{
		"modo":        {"-mode", "celular"},
		"contexto":    {"-num-ctx", "100"},
		"manter":      {"-keep-alive", "sempre"},
		"transcricao": {"-transcription", "rapida"},
		"ao-vivo":     {"-transcription", "live", "-live=false"},
		"whisper":     {"-whisper", "gigante"},
		"flag":        {"-nao-existe"},
	}
	for nome, args := range casos {
		t.Run(nome, func(t *testing.T) {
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

func TestLoadAjuda(t *testing.T) {
	if _, err := Load([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("esperava flag.ErrHelp, veio %v", err)
	}
}
