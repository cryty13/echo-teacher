package tts

import (
	"context"
	"errors"
	"testing"
)

func TestPickVoice(t *testing.T) {
	voices := parseVoices("Albert              en_US    # Hello!\nAva (Premium)       en_US    # Hi\nLuciana             pt_BR    # Olá\n")
	if v := pickVoice(voices, "Samantha", "en_"); v != "Albert" {
		t.Fatalf("reserva em inglês: %q", v)
	}
	if v := pickVoice(voices, "ava (premium)", "en_"); v != "Ava (Premium)" {
		t.Fatalf("voz pedida: %q", v)
	}
	if v := pickVoice(nil, "Luciana", "pt_"); v != "" {
		t.Fatalf("sem vozes deveria usar a padrão: %q", v)
	}
}

func TestClean(t *testing.T) {
	if got := Clean("✅ **Great** job! 🎉"); got != "Great job!" {
		t.Fatalf("veio %q", got)
	}
	if got := Clean(`You can say "My favorite food is pizza" or “I don’t know”.`); got != "You can say My favorite food is pizza or I don't know." {
		t.Fatalf("quotes: %q", got)
	}
}

type fake struct {
	name string
	err  error
}

func (f fake) Name() string { return f.name }
func (f fake) Synthesize(context.Context, string, Lang, float64) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []byte(f.name), nil
}

func TestChainUsesFallback(t *testing.T) {
	c := Chain{fake{"neural", errors.New("caiu")}, fake{"mac", nil}}
	got, err := c.Synthesize(context.Background(), "hi", EN, 1)
	if err != nil || string(got) != "mac" {
		t.Fatalf("esperava a reserva, veio %q %v", got, err)
	}
}
