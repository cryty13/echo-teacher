package audio

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestPickPlayer(t *testing.T) {
	has := func(names ...string) func(string) bool {
		return func(n string) bool {
			for _, x := range names {
				if x == n {
					return true
				}
			}
			return false
		}
	}
	cases := []struct {
		system string
		exists func(string) bool
		want   []string
	}{
		{"darwin", has("afplay", "play"), []string{"afplay"}},
		{"darwin", has("play"), nil},
		{"linux", has("aplay", "play"), []string{"aplay", "-q"}},
		{"linux", has("paplay", "aplay"), []string{"paplay"}},
		{"linux", has("play"), []string{"play", "-q"}},
		{"linux", has(), nil},
	}
	for _, c := range cases {
		if got := pickPlayer(c.system, c.exists); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: veio %v, esperava %v", c.system, got, c.want)
		}
	}
}

func TestPlayWithoutPlayer(t *testing.T) {
	p := &Player{dir: t.TempDir()}
	err := p.Play(context.Background(), []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "nenhum tocador") {
		t.Fatalf("esperava erro de tocador ausente, veio %v", err)
	}
}

func TestSoxInstallHint(t *testing.T) {
	if !strings.Contains(soxInstallHint("darwin"), "brew") {
		t.Error("no macOS a dica é o Homebrew")
	}
	if strings.Contains(soxInstallHint("linux"), "brew") {
		t.Error("no Linux a dica não é o Homebrew")
	}
}
