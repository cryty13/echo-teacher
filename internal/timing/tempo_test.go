package timing

import (
	"testing"
	"time"
)

func TestMedidas(t *testing.T) {
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	agora := base
	r := NovaCom(func() time.Time { return agora })

	passa := func(ms int) { agora = agora.Add(time.Duration(ms) * time.Millisecond) }
	passa(800)
	r.Marcar(Transcrito)
	passa(1200)
	r.Marcar(PrimeiroPedaco)
	passa(300)
	r.Marcar(PrimeiraFrase)
	r.Marcar(PrimeiroPedaco) // repetida: ignora
	passa(400)
	r.Marcar(PrimeiraVoz)
	passa(500)
	r.MarcarSempre(UltimoPedaco)

	m := r.Medir()
	esperado := Medidas{Ouvir: 800, Pensar: 1200, Frase: 300, Voz: 400, AteAVoz: 2700, Escrita: 1200, Resposta: 3200}
	if m != esperado {
		t.Fatalf("veio %+v, esperava %+v", m, esperado)
	}
	if s := m.String(); s != "ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · até a voz 2,7 s" {
		t.Fatalf("texto: %q", s)
	}
}

func TestTextoDigitadoMedePensarDesdeOInicio(t *testing.T) {
	agora := time.Unix(0, 0)
	r := NovaCom(func() time.Time { return agora })
	agora = agora.Add(time.Second)
	r.Marcar(PrimeiroPedaco)
	if m := r.Medir(); m.Ouvir != 0 || m.Pensar != 1000 {
		t.Fatalf("%+v", m)
	}
	var nada *Rodada
	nada.Marcar(Transcrito) // rodada nil não quebra
}
