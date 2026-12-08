package timing

import (
	"testing"
	"time"
)

func TestMeasures(t *testing.T) {
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	now := base
	r := NewWith(func() time.Time { return now })

	advance := func(ms int) { now = now.Add(time.Duration(ms) * time.Millisecond) }
	advance(800)
	r.Mark(Transcribed)
	advance(1200)
	r.Mark(FirstChunk)
	advance(300)
	r.Mark(FirstSentence)
	r.Mark(FirstChunk) // repeated: ignored
	advance(400)
	r.Mark(FirstVoice)
	advance(500)
	r.MarkAlways(LastChunk)

	m := r.Measure()
	expected := Measures{Listen: 800, Think: 1200, Sentence: 300, Voice: 400, ToVoice: 2700, Writing: 1200, Reply: 3200}
	if m != expected {
		t.Fatalf("veio %+v, esperava %+v", m, expected)
	}
	if s := m.String(); s != "ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · até a voz 2,7 s" {
		t.Fatalf("texto: %q", s)
	}
}

func TestTypedTextMeasuresThinkingFromStart(t *testing.T) {
	now := time.Unix(0, 0)
	r := NewWith(func() time.Time { return now })
	now = now.Add(time.Second)
	r.Mark(FirstChunk)
	if m := r.Measure(); m.Listen != 0 || m.Think != 1000 {
		t.Fatalf("%+v", m)
	}
	var none *Round
	none.Mark(Transcribed) // a nil round does not break
}
