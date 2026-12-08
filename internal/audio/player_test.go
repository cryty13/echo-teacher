package audio

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestEscolherTocador(t *testing.T) {
	tem := func(nomes ...string) func(string) bool {
		return func(n string) bool {
			for _, x := range nomes {
				if x == n {
					return true
				}
			}
			return false
		}
	}
	casos := []struct {
		sistema string
		existe  func(string) bool
		quer    []string
	}{
		{"darwin", tem("afplay", "play"), []string{"afplay"}},
		{"darwin", tem("play"), nil},
		{"linux", tem("aplay", "play"), []string{"aplay", "-q"}},
		{"linux", tem("paplay", "aplay"), []string{"paplay"}},
		{"linux", tem("play"), []string{"play", "-q"}},
		{"linux", tem(), nil},
	}
	for _, c := range casos {
		if got := escolherTocador(c.sistema, c.existe); !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s: veio %v, esperava %v", c.sistema, got, c.quer)
		}
	}
}

func TestPlaySemTocador(t *testing.T) {
	p := &Player{dir: t.TempDir()}
	err := p.Play(context.Background(), []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "nenhum tocador") {
		t.Fatalf("esperava erro de tocador ausente, veio %v", err)
	}
}

func TestComoInstalarSox(t *testing.T) {
	if !strings.Contains(comoInstalarSox("darwin"), "brew") {
		t.Error("no macOS a dica é o Homebrew")
	}
	if strings.Contains(comoInstalarSox("linux"), "brew") {
		t.Error("no Linux a dica não é o Homebrew")
	}
}
