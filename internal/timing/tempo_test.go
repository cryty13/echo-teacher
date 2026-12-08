package timing

import (
	"testing"
	"time"
)

func TestMedidas(t *testing.T) {
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	agora := base
	r := NewWith(func() time.Time { return agora })

	passa := func(ms int) { agora = agora.Add(time.Duration(ms) * time.Millisecond) }
	passa(800)
	r.Mark(Transcribed)
	passa(1200)
	r.Mark(FirstChunk)
	passa(300)
	r.Mark(FirstSentence)
	r.Mark(FirstChunk) // repetida: ignora
	passa(400)
	r.Mark(FirstVoice)
	passa(500)
	r.MarkAlways(LastChunk)

	m := r.Measure()
	esperado := Measures{Listen: 800, Think: 1200, Sentence: 300, Voice: 400, ToVoice: 2700, Writing: 1200, Reply: 3200}
	if m != esperado {
		t.Fatalf("veio %+v, esperava %+v", m, esperado)
	}
	if s := m.String(); s != "ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · até a voz 2,7 s" {
		t.Fatalf("texto: %q", s)
	}
}

func TestTextoDigitadoMedePensarDesdeOInicio(t *testing.T) {
	agora := time.Unix(0, 0)
	r := NewWith(func() time.Time { return agora })
	agora = agora.Add(time.Second)
	r.Mark(FirstChunk)
	if m := r.Measure(); m.Listen != 0 || m.Think != 1000 {
		t.Fatalf("%+v", m)
	}
	var nada *Round
	nada.Mark(Transcribed) // rodada nil não quebra
}
