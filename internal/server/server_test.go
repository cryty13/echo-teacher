package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/stt"
	"github.com/cryty13/echo-teacher/internal/timing"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/tutor"
)

// ---------------------------------------------------------------- dublês

type fakeLLM struct{ delay time.Duration }

func (f fakeLLM) Chat(context.Context, []llm.Message, float64) (string, error) {
	return "I thought so.", nil
}

func (f fakeLLM) ChatJSON(_ context.Context, msgs []llm.Message) (string, error) {
	if strings.Contains(msgs[0].Content, "3 different answers") {
		return `{"sugestoes":[{"ingles":"I went to the beach.","portugues":"Fui à praia."}]}`, nil
	}
	if strings.Contains(msgs[0].Content, "Translate the English teacher") {
		return `{"traducao":"Onde você foi?"}`, nil
	}
	return `{"erros":[{"errado":"I go","certo":"I went","tipo":"gramatica","explicacao":"passado"}],"corrigida":"Yesterday I went to the beach"}`, nil
}

func (f fakeLLM) Stream(ctx context.Context, msgs []llm.Message, onDelta func(string)) (string, error) {
	resp := "Small correction: say went. Where did you go? Tell me more."
	if strings.Contains(msgs[0].Content, "3 different answers") {
		resp = "EN: I went to the beach. || PT: Fui à praia.\n"
	}
	for _, p := range strings.SplitAfter(resp, " ") {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(f.delay):
		}
		onDelta(p)
	}
	return resp, nil
}

type fakeSTT struct{}

func (fakeSTT) Transcribe(_ context.Context, wav []byte, _ string) (stt.Result, error) {
	if string(wav[:4]) != "RIFF" {
		return stt.Result{}, io.ErrUnexpectedEOF
	}
	return stt.Result{Text: "Yesterday I go to the beach", Language: "en",
		Words: []stt.Word{{Text: "Yesterday", Confidence: .9}, {Text: "go", Confidence: .9}}}, nil
}

type fakeVoz struct{}

func (fakeVoz) Name() string { return "falsa" }
func (fakeVoz) Synthesize(_ context.Context, text string, _ tts.Lang, speed float64) ([]byte, error) {
	if speed != 1 {
		return []byte(fmt.Sprintf("WAV:%s@%.2f", text, speed)), nil
	}
	return []byte("WAV:" + text), nil
}

func novoServidor(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	tu := tutor.New(fakeLLM{delay: delay}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoz{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// ---------------------------------------------------------------- cliente mínimo

type cliente struct {
	t  *testing.T
	nc net.Conn
	br *bufio.Reader
}

func conectar(t *testing.T, ts *httptest.Server, origin string) *cliente {
	t.Helper()
	return conectarCom(t, ts, "/ws", origin)
}

func conectarEm(t *testing.T, ts *httptest.Server, caminho string) *cliente {
	t.Helper()
	return conectarCom(t, ts, caminho, "")
}

func conectarCom(t *testing.T, ts *httptest.Server, caminho, origin string) *cliente {
	t.Helper()
	nc, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	req := "GET " + caminho + " HTTP/1.1\r\nHost: " + strings.TrimPrefix(ts.URL, "http://") + "\r\n" +
		"Upgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + base64.StdEncoding.EncodeToString(key) + "\r\n"
	if origin != "" {
		req += "Origin: " + origin + "\r\n"
	}
	_, _ = nc.Write([]byte(req + "\r\n"))
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake: %s", resp.Status)
	}
	return &cliente{t: t, nc: nc, br: br}
}

func (c *cliente) enviar(op byte, dados []byte) {
	frame := []byte{0x80 | op}
	switch n := len(dados); {
	case n <= 125:
		frame = append(frame, 0x80|byte(n))
	case n <= 0xFFFF:
		frame = append(frame, 0x80|126, byte(n>>8), byte(n))
	default:
		frame = append(frame, 0x80|127)
		frame = binary.BigEndian.AppendUint64(frame, uint64(n))
	}
	mask := []byte{1, 2, 3, 4}
	frame = append(frame, mask...)
	for i, b := range dados {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := c.nc.Write(frame); err != nil {
		c.t.Fatal(err)
	}
}

func (c *cliente) json(v any) {
	b, _ := json.Marshal(v)
	c.enviar(1, b)
}

type recebido struct {
	op   byte
	data []byte
	msg  outMsg
}

func (c *cliente) ler() recebido {
	_ = c.nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	var h [2]byte
	if _, err := io.ReadFull(c.br, h[:]); err != nil {
		c.t.Fatal(err)
	}
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		io.ReadFull(c.br, b[:])
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		io.ReadFull(c.br, b[:])
		n = binary.BigEndian.Uint64(b[:])
	}
	data := make([]byte, n)
	io.ReadFull(c.br, data)
	r := recebido{op: h[0] & 0x0F, data: data}
	if r.op == 1 {
		_ = json.Unmarshal(data, &r.msg)
	}
	return r
}

// lerAte lê até chegar uma mensagem do tipo pedido; devolve tudo o que leu.
func (c *cliente) lerAte(tipo string) []recebido {
	var tudo []recebido
	for i := 0; i < 200; i++ {
		r := c.ler()
		tudo = append(tudo, r)
		if r.op == 1 && r.msg.Type == tipo {
			return tudo
		}
	}
	c.t.Fatalf("não chegou %q", tipo)
	return nil
}

func tipos(rs []recebido) []string {
	var out []string
	for _, r := range rs {
		if r.op == 2 {
			out = append(out, "<wav "+string(r.data)+">")
		} else {
			out = append(out, r.msg.Type)
		}
	}
	return out
}

// ---------------------------------------------------------------- testes

func TestConversaPorVoz(t *testing.T) {
	c := conectar(t, novoServidor(t, 3*time.Millisecond), "")
	if r := c.ler(); r.msg.Type != "ready" || r.msg.Voice != "falsa" {
		t.Fatalf("esperava ready, veio %+v", r.msg)
	}
	c.lerAte("done") // saudação

	c.json(map[string]any{"type": "audio_start", "sampleRate": 16000})
	c.enviar(2, make([]byte, 16000)) // 0,5 s de silêncio, em dois pedaços
	c.enviar(2, make([]byte, 16000))
	c.json(map[string]any{"type": "audio_end"})

	rs := c.lerAte("done")
	seq := strings.Join(tipos(rs), " ")
	var medidas *timing.Measures
	for _, r := range rs {
		if r.msg.Type == "timing" {
			medidas = r.msg.Timing
		}
	}
	if medidas == nil || medidas.ToVoice <= 0 || medidas.Reply <= 0 {
		t.Fatalf("faltou a medição de tempo: %+v", medidas)
	}
	for _, esperado := range []string{"turn_start", "transcript", "delta", "timing done",
		"audio <wav WAV:Small correction: say went.>", "audio <wav WAV:Where did you go?>", "audio <wav WAV:Tell me more.>"} {
		if !strings.Contains(seq, esperado) {
			t.Fatalf("faltou %q em: %s", esperado, seq)
		}
	}
	// o áudio sempre chega logo depois do seu cabeçalho
	for i, r := range rs {
		if r.op == 1 && r.msg.Type == "audio" && (i+1 >= len(rs) || rs[i+1].op != 2) {
			t.Fatalf("cabeçalho de áudio sem o WAV logo depois: %s", seq)
		}
	}
}

func TestFalarPorCimaInterrompe(t *testing.T) {
	c := conectar(t, novoServidor(t, 30*time.Millisecond), "")
	c.ler()
	c.lerAte("done") // saudação

	c.json(map[string]any{"type": "text", "text": "hello"})
	c.lerAte("delta")
	c.json(map[string]any{"type": "audio_start"}) // aluno começa a falar por cima
	c.enviar(2, make([]byte, 16000))
	c.json(map[string]any{"type": "audio_end"})

	rs := c.lerAte("transcript") // a rodada nova começou
	var novo int
	for _, r := range rs {
		if r.msg.Type == "turn_start" {
			novo = r.msg.Turn
		}
	}
	for _, r := range c.lerAte("done") {
		if r.op == 1 && r.msg.Turn != 0 && r.msg.Turn < novo {
			t.Fatalf("chegou mensagem da rodada interrompida: %+v", r.msg)
		}
	}
}

func TestTreinoDePronuncia(t *testing.T) {
	c := conectar(t, novoServidor(t, 0), "")
	c.ler()
	c.lerAte("done")

	c.json(map[string]any{"type": "drill"})
	rs := c.lerAte("done")
	var frase string
	for _, r := range rs {
		if r.msg.Type == "drill_sentence" {
			frase = r.msg.Text
		}
	}
	if frase != "I thought so." || !rs[len(rs)-1].msg.InDrill {
		t.Fatalf("treino não começou: %v", tipos(rs))
	}

	c.json(map[string]any{"type": "audio_start"})
	c.enviar(2, make([]byte, 16000))
	c.json(map[string]any{"type": "audio_end"})
	rs = c.lerAte("drill_result")
	res := rs[len(rs)-1].msg.Result
	if res == nil || res.Passed || len(res.Mistakes) == 0 {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}

func TestAudioCurtoDemais(t *testing.T) {
	c := conectar(t, novoServidor(t, 0), "")
	c.ler()
	c.lerAte("done")
	c.json(map[string]any{"type": "audio_start"})
	c.enviar(2, make([]byte, 100))
	c.json(map[string]any{"type": "audio_end"})
	if r := c.lerAte("error"); !strings.Contains(r[len(r)-1].msg.Message, "curto") {
		t.Fatalf("esperava erro de áudio curto: %+v", r[len(r)-1].msg)
	}
}

func TestRecusaOutraOrigem(t *testing.T) {
	ts := novoServidor(t, 0)
	req, _ := http.NewRequest("GET", ts.URL+"/ws", nil)
	req.Header.Set("Origin", "https://site-qualquer.com")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("esperava 403, veio %s", resp.Status)
	}
}

func TestPaginaEmbutida(t *testing.T) {
	ts := novoServidor(t, 0)
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "Professor de inglês") {
		t.Fatal("página não foi servida")
	}
}

func TestVelocidadeDaVozERepetirDevagar(t *testing.T) {
	c := conectar(t, novoServidor(t, 0), "")
	c.ler()
	c.lerAte("done")

	c.json(map[string]any{"type": "settings", "speed": 0.8})
	if r := c.lerAte("settings"); r[len(r)-1].msg.Speed != 0.8 {
		t.Fatalf("velocidade não foi aceita: %+v", r[len(r)-1].msg)
	}
	c.json(map[string]any{"type": "text", "text": "hello"})
	seq := strings.Join(tipos(c.lerAte("done")), " ")
	if !strings.Contains(seq, "<wav WAV:Where did you go?@0.80>") {
		t.Fatalf("a voz não ficou mais lenta: %s", seq)
	}

	c.json(map[string]any{"type": "repeat", "speed": 0.7})
	seq = strings.Join(tipos(c.lerAte("done")), " ")
	if !strings.Contains(seq, "<wav WAV:Tell me more.@0.56>") || strings.Contains(seq, "delta") {
		t.Fatalf("repetir devagar não funcionou: %s", seq)
	}

	c.json(map[string]any{"type": "settings", "speed": 9})
	if r := c.lerAte("settings"); r[len(r)-1].msg.Speed != 1.5 {
		t.Fatalf("deveria limitar a 1.5: %+v", r[len(r)-1].msg)
	}
}

func TestSugestoesNaoInterrompemOProfessor(t *testing.T) {
	c := conectar(t, novoServidor(t, 0), "")
	c.ler()
	c.lerAte("done")
	c.json(map[string]any{"type": "suggest", "text": "Where did you go?", "id": "b7"})
	r := c.lerAte("suggestions")
	m := r[len(r)-1].msg
	parcial := false
	for _, x := range r {
		if x.msg.Type == "suggestion" && x.msg.ID == "b7" && len(x.msg.Suggestions) == 1 {
			parcial = true
		}
	}
	if !parcial {
		t.Fatal("cada sugestão deveria chegar sozinha antes da lista final")
	}
	if m.ID != "b7" || len(m.Suggestions) != 1 || m.Suggestions[0].English != "I went to the beach." {
		t.Fatalf("sugestões: %+v", m)
	}
	for _, x := range r {
		if x.msg.Type == "turn_start" {
			t.Fatal("pedir sugestões não deveria abrir uma rodada nova")
		}
	}
}

func TestTraduzirFalaInteira(t *testing.T) {
	ts := novoServidor(t, 0)
	resp, m := pedir(t, "POST", ts.URL+"/api/traduzir-fala", "application/json", strings.NewReader(`{"texto":"Where did you go?"}`), ts.URL)
	if resp.StatusCode != 200 || m["traducao"] != "Onde você foi?" {
		t.Fatalf("%s %v", resp.Status, m)
	}
}

func TestPreparaTraducaoESugestoesSozinho(t *testing.T) {
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoz{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithPrefetch(true)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := conectar(t, ts, "")
	if r := c.ler(); !r.msg.Prepare {
		t.Fatalf("ready deveria avisar que o preparo está ligado: %+v", r.msg)
	}
	var preparing, traducao, sugestoes *outMsg
	for i := 0; i < 200 && (traducao == nil || sugestoes == nil); i++ {
		r := c.ler()
		if r.op != 1 {
			continue
		}
		m := r.msg
		switch m.Type {
		case "preparing":
			preparing = &m
		case "translation":
			traducao = &m
		case "suggestions":
			sugestoes = &m
		}
	}
	if preparing == nil || preparing.Turn != 1 {
		t.Fatalf("faltou o aviso de preparo: %+v", preparing)
	}
	if traducao == nil || traducao.Turn != 1 || traducao.Text != "Onde você foi?" {
		t.Fatalf("tradução: %+v", traducao)
	}
	if sugestoes == nil || sugestoes.Turn != 1 || len(sugestoes.Suggestions) != 1 {
		t.Fatalf("sugestões: %+v", sugestoes)
	}
}

// fakeDialogo escreve um diálogo curto, linha a linha.
type fakeDialogo struct{}

func (fakeDialogo) StreamFree(_ context.Context, msgs []llm.Message, _ float64, _ int, onDelta func(string)) (string, error) {
	resp := "CAST: Sarah (interviewer, woman) | Lucas (candidate, man)\nSarah: Tell me about yourself.\nLucas: I'm a backend developer.\n"
	if strings.Contains(msgs[0].Content, "Continue this same conversation") {
		resp = "Sarah: Why Go?\nLucas: It is simple and fast.\n"
	}
	for _, l := range strings.SplitAfter(resp, "\n") {
		onDelta(l)
	}
	return resp, nil
}

func TestDialogoPorTema(t *testing.T) {
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoz{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithDialogue(fakeDialogo{})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Get(ts.URL + "/dialogo")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("página do diálogo: %v %v", resp.Status, err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Diálogos") {
		t.Fatal("a página do diálogo não veio")
	}

	c := conectarEm(t, ts, "/dialogo/ws")
	pronto := string(c.ler().data)
	if !strings.Contains(pronto, `"ready"`) || !strings.Contains(pronto, `"audio":true`) {
		t.Fatalf("ready: %s", pronto)
	}
	c.json(map[string]any{"type": "start", "gen": 7, "tema": "entrevista de TI", "linhas": 2})
	var cast, linhas, audios int
	for linhas < 2 || audios < 2 {
		r := c.ler()
		if r.op == 2 {
			audios++
			continue
		}
		var m map[string]any
		_ = json.Unmarshal(r.data, &m)
		if m["gen"] != nil && m["gen"].(float64) != 7 {
			t.Fatalf("mensagem com a geração errada: %s", r.data)
		}
		switch m["type"] {
		case "cast":
			cast++
		case "line":
			linhas++
		case "error":
			t.Fatalf("erro: %s", r.data)
		}
	}
	if cast != 1 {
		t.Fatal("faltou o elenco")
	}
	c.json(map[string]any{"type": "continue", "gen": 8, "linhas": 2})
	for {
		r := c.ler()
		if r.op == 1 && strings.Contains(string(r.data), `"Why Go?"`) {
			if !strings.Contains(string(r.data), `"indice":2`) || !strings.Contains(string(r.data), `"voz":"af_heart"`) {
				t.Fatalf("continuação: %s", r.data)
			}
			break
		}
	}
}

func TestChavesPelaPagina(t *testing.T) {
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5, Corrections: true, Guardrail: true})
	srv := New(tu, fakeVoz{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithPrefetch(true)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := conectar(t, ts, "")

	pronto := c.ler().msg
	if o := pronto.Options; o == nil || !o.Corrections || !o.AIFilter || !o.Prefetch {
		t.Fatalf("o ready deveria trazer as chaves ligadas: %+v", pronto.Options)
	}
	c.lerAte("done") // saudação

	c.json(map[string]any{"type": "settings", "speed": 1, "corrections": false, "filterAI": false, "prepare": false})
	r := c.lerAte("settings")
	if o := r[len(r)-1].msg.Options; o == nil || o.Corrections || o.AIFilter || o.Prefetch {
		t.Fatalf("as chaves deveriam ter desligado: %+v", o)
	}

	c.json(map[string]any{"type": "text", "text": "Yesterday I go to the beach"})
	for _, x := range c.lerAte("done") {
		switch x.msg.Type {
		case "preparing", "translation", "corrections":
			t.Fatalf("com as chaves desligadas não deveria vir %q", x.msg.Type)
		}
	}

	// Só a velocidade: as chaves ficam como estavam.
	c.json(map[string]any{"type": "settings", "speed": 0.8})
	r = c.lerAte("settings")
	if m := r[len(r)-1].msg; m.Speed != 0.8 || m.Options.Corrections || m.Options.Prefetch {
		t.Fatalf("mudar a velocidade não pode religar as chaves: %+v %+v", m, m.Options)
	}
}
