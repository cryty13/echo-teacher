package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildQuery(t *testing.T) {
	prof := "Nice! Have you ever been to the beach in Rio? What did you do there?"
	cases := []struct {
		teacher, utterance, want string
	}{
		// an utterance with a subject: it goes alone
		{prof, "Yesterday I went to the beach with my friends and we played volleyball", "Yesterday I went to the beach with my friends and we played volleyball"},
		// an utterance with no subject: the subject comes from the teacher
		{prof, "Yes!", prof + "\nYes!"},
		{prof, "I don't know, maybe", prof + "\nI don't know, maybe"},
		{prof, "I swam a lot", prof + "\nI swam a lot"},
		// no teacher line: only the utterance, and nothing if it says nothing
		{"", "I swam a lot", "I swam a lot"},
		{"", "yes, okay, thanks", ""},
		{"", "   ", ""},
	}
	for _, c := range cases {
		if got := BuildQuery(c.teacher, c.utterance); got != c.want {
			t.Errorf("MontarConsulta(%q, %q) = %q, queria %q", c.teacher, c.utterance, got, c.want)
		}
	}
	// a very long teacher line: keep the end (where the question is)
	long := ""
	for len(long) < 1000 {
		long += "blah blah blah. "
	}
	long += "What is your favorite food?"
	got := BuildQuery(long, "pizza")
	if len([]rune(got)) > 420 || got[len(got)-len("What is your favorite food?\npizza"):] != "What is your favorite food?\npizza" {
		t.Fatalf("corte do professor: %q", got)
	}
}

func TestUsefulWords(t *testing.T) {
	for sentence, want := range map[string]int{
		"Yes":                                 0,
		"I don't know":                        0,
		"Yeah, I think so":                    0,
		"I went to the beach":                 2, // went, beach
		"My favorite food is pizza and sushi": 4, // favorite food pizza sushi
	} {
		if got := UsefulWords(sentence); got != want {
			t.Errorf("PalavrasUteis(%q) = %d, queria %d", sentence, got, want)
		}
	}
}

func TestSelectChunks(t *testing.T) {
	c := []Candidate{
		{Material: "a", Order: 3, Text: "a3", Score: 0.70},
		{Material: "a", Order: 4, Text: "a4 (vizinho do a3)", Score: 0.69},
		{Material: "b", Order: 0, Text: "b0", Score: 0.66},
		{Material: "a", Order: 9, Text: "a9", Score: 0.64},
		{Material: "c", Order: 0, Text: "c0 (longe do melhor)", Score: 0.55},
		{Material: "d", Order: 0, Text: "d0 (abaixo do limiar)", Score: 0.40},
	}
	texts := func(cs []Candidate) []string {
		var out []string
		for _, x := range cs {
			out = append(out, x.Text)
		}
		return out
	}
	got := texts(selectChunks(c, 3, 0.45, 0.10))
	if len(got) != 3 || got[0] != "a3" || got[1] != "b0" || got[2] != "a9" {
		t.Fatalf("seleção: %v", got)
	}
	if got := selectChunks(c, 3, 0.75, 0.10); got != nil {
		t.Fatalf("melhor abaixo do limiar: nada deveria passar, veio %v", texts(got))
	}
	if got := texts(selectChunks(c, 5, 0.45, 0.30)); len(got) != 4 || got[3] != "c0 (longe do melhor)" {
		t.Fatalf("margem larga: %v", got)
	}
	if got := selectChunks(c, 0, 0.45, 0.1); got != nil {
		t.Fatal("k=0 não devolve nada")
	}
	// out of order in the input: sorted first
	inv := []Candidate{c[2], c[0]}
	if got := texts(selectChunks(inv, 2, 0.45, 0.1)); got[0] != "a3" {
		t.Fatalf("ordem: %v", got)
	}
}

func TestCalibratedTuningAppliesToSearch(t *testing.T) {
	b, _ := newBase(t)
	ctx := context.Background()
	if _, err := b.Add(ctx, "unit3.txt", []byte(pastMaterial)); err != nil {
		t.Fatal(err)
	}
	a, calibrated := b.Tuning()
	if calibrated || a.Threshold != DefaultThreshold || a.Margin != DefaultMargin {
		t.Fatalf("sem calibração deveria usar o padrão: %+v %v", a, calibrated)
	}
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) == 0 {
		t.Fatal("com o padrão deveria achar")
	}
	// A very high calibrated threshold cuts everything...
	if err := b.SaveTuning(ctx, Tuning{Threshold: 0.99, Margin: 0.1}); err != nil {
		t.Fatal(err)
	}
	if a, ok := b.Tuning(); !ok || a.Threshold != 0.99 || a.Model != "nomic-embed-text" {
		t.Fatalf("ajustes: %+v %v", a, ok)
	}
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) != 0 {
		t.Fatalf("limiar 0.99 deveria cortar: %+v", res)
	}
	// ...and the flag (WithThreshold) wins over the calibration.
	b.WithThreshold(0.3)
	if res, _ := b.Search(ctx, "yesterday I went to the beach", 2); len(res) == 0 {
		t.Fatal("ComLimiar deveria valer mais que a calibração")
	}
}

func TestRemoveMovesToTrash(t *testing.T) {
	b, dir := newBase(t)
	m, err := b.Add(context.Background(), "unit3.txt", []byte(pastMaterial))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Remove(m.ID); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "materiais")
	if _, err := os.Stat(filepath.Join(folder, "unit3.txt")); err == nil {
		t.Fatal("o arquivo deveria ter saído da pasta")
	}
	trashed, _ := os.ReadDir(filepath.Join(folder, ".lixeira"))
	if len(trashed) != 1 {
		t.Fatalf("o arquivo deveria estar na lixeira: %v", trashed)
	}
	// The sync ignores the trash (a hidden folder).
	if err := b.Sync(context.Background(), os.Stderr); err != nil || len(b.Materials()) != 0 {
		t.Fatalf("a lixeira não pode voltar para a base: %v %+v", err, b.Materials())
	}
}

func TestStripControl(t *testing.T) {
	// PDF text in UTF-16: a 0x00 between each letter.
	if got := StripControl("\x00A\x00u\x00l\x00a\x00 \x001"); got != "Aula 1" {
		t.Fatalf("nulos: %q", got)
	}
	if got := StripControl("linha 1\r\nlinha\t2\x07fim\xff"); got != "linha 1\n\nlinha\t2 fim" {
		t.Fatalf("controle: %q", got)
	}
	text, err := ExtractText("aula.txt", []byte("\x00Y\x00e\x00s\x00t\x00e\x00r\x00d\x00a\x00y I went to the beach and saw my friends."))
	if err != nil || strings.ContainsRune(text, 0) || !strings.HasPrefix(text, "Yesterday") {
		t.Fatalf("extrair: %q %v", text, err)
	}
}
