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

// ---------------------------------------------------------------- doubles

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

type fakeVoice struct{}

func (fakeVoice) Name() string { return "falsa" }
func (fakeVoice) Synthesize(_ context.Context, text string, _ tts.Lang, speed float64) ([]byte, error) {
	if speed != 1 {
		return []byte(fmt.Sprintf("WAV:%s@%.2f", text, speed)), nil
	}
	return []byte("WAV:" + text), nil
}

func newServer(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	tu := tutor.New(fakeLLM{delay: delay}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// ---------------------------------------------------------------- minimal client

type client struct {
	t  *testing.T
	nc net.Conn
	br *bufio.Reader
}

func connect(t *testing.T, ts *httptest.Server, origin string) *client {
	t.Helper()
	return connectWith(t, ts, "/ws", origin)
}

func connectTo(t *testing.T, ts *httptest.Server, route string) *client {
	t.Helper()
	return connectWith(t, ts, route, "")
}

func connectWith(t *testing.T, ts *httptest.Server, route, origin string) *client {
	t.Helper()
	nc, err := net.Dial("tcp", strings.TrimPrefix(ts.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	req := "GET " + route + " HTTP/1.1\r\nHost: " + strings.TrimPrefix(ts.URL, "http://") + "\r\n" +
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
	_ = resp.Body.Close() // a 101 response has no body
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake: %s", resp.Status)
	}
	return &client{t: t, nc: nc, br: br}
}

func (c *client) sendFrame(op byte, data []byte) {
	frame := []byte{0x80 | op}
	switch n := len(data); {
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
	for i, b := range data {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := c.nc.Write(frame); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) json(v any) {
	b, _ := json.Marshal(v)
	c.sendFrame(1, b)
}

type received struct {
	op   byte
	data []byte
	msg  outMsg
}

func (c *client) readMsg() received {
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
	r := received{op: h[0] & 0x0F, data: data}
	if r.op == 1 {
		_ = json.Unmarshal(data, &r.msg)
	}
	return r
}

// readUntil reads until a message of the given type arrives; returns everything it read.
func (c *client) readUntil(kind string) []received {
	var all []received
	for i := 0; i < 200; i++ {
		r := c.readMsg()
		all = append(all, r)
		if r.op == 1 && r.msg.Type == kind {
			return all
		}
	}
	c.t.Fatalf("não chegou %q", kind)
	return nil
}

func kinds(rs []received) []string {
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

// ---------------------------------------------------------------- tests

func TestVoiceConversation(t *testing.T) {
	c := connect(t, newServer(t, 3*time.Millisecond), "")
	if r := c.readMsg(); r.msg.Type != "ready" || r.msg.Voice != "falsa" {
		t.Fatalf("esperava ready, veio %+v", r.msg)
	}
	c.readUntil("done") // greeting

	c.json(map[string]any{"type": "audio_start", "sampleRate": 16000})
	c.sendFrame(2, make([]byte, 16000)) // 0.5 s of silence, in two chunks
	c.sendFrame(2, make([]byte, 16000))
	c.json(map[string]any{"type": "audio_end"})

	rs := c.readUntil("done")
	seq := strings.Join(kinds(rs), " ")
	var measures *timing.Measures
	for _, r := range rs {
		if r.msg.Type == "timing" {
			measures = r.msg.Timing
		}
	}
	if measures == nil || measures.ToVoice <= 0 || measures.Reply <= 0 {
		t.Fatalf("faltou a medição de tempo: %+v", measures)
	}
	for _, expected := range []string{"turn_start", "transcript", "delta", "timing done",
		"audio <wav WAV:Small correction: say went.>", "audio <wav WAV:Where did you go?>", "audio <wav WAV:Tell me more.>"} {
		if !strings.Contains(seq, expected) {
			t.Fatalf("faltou %q em: %s", expected, seq)
		}
	}
	// the audio always arrives right after its header
	for i, r := range rs {
		if r.op == 1 && r.msg.Type == "audio" && (i+1 >= len(rs) || rs[i+1].op != 2) {
			t.Fatalf("cabeçalho de áudio sem o WAV logo depois: %s", seq)
		}
	}
}

func TestTalkingOverInterrupts(t *testing.T) {
	c := connect(t, newServer(t, 30*time.Millisecond), "")
	c.readMsg()
	c.readUntil("done") // greeting

	c.json(map[string]any{"type": "text", "text": "hello"})
	c.readUntil("delta")
	c.json(map[string]any{"type": "audio_start"}) // the student starts talking over the teacher
	c.sendFrame(2, make([]byte, 16000))
	c.json(map[string]any{"type": "audio_end"})

	rs := c.readUntil("transcript") // the new turn has started
	var fresh int
	for _, r := range rs {
		if r.msg.Type == "turn_start" {
			fresh = r.msg.Turn
		}
	}
	for _, r := range c.readUntil("done") {
		if r.op == 1 && r.msg.Turn != 0 && r.msg.Turn < fresh {
			t.Fatalf("chegou mensagem da rodada interrompida: %+v", r.msg)
		}
	}
}

func TestPronunciationDrill(t *testing.T) {
	c := connect(t, newServer(t, 0), "")
	c.readMsg()
	c.readUntil("done")

	c.json(map[string]any{"type": "drill"})
	rs := c.readUntil("done")
	var sentence string
	for _, r := range rs {
		if r.msg.Type == "drill_sentence" {
			sentence = r.msg.Text
		}
	}
	if sentence != "I thought so." || !rs[len(rs)-1].msg.InDrill {
		t.Fatalf("treino não começou: %v", kinds(rs))
	}

	c.json(map[string]any{"type": "audio_start"})
	c.sendFrame(2, make([]byte, 16000))
	c.json(map[string]any{"type": "audio_end"})
	rs = c.readUntil("drill_result")
	res := rs[len(rs)-1].msg.Result
	if res == nil || res.Passed || len(res.Mistakes) == 0 {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}

func TestAudioTooShort(t *testing.T) {
	c := connect(t, newServer(t, 0), "")
	c.readMsg()
	c.readUntil("done")
	c.json(map[string]any{"type": "audio_start"})
	c.sendFrame(2, make([]byte, 100))
	c.json(map[string]any{"type": "audio_end"})
	if r := c.readUntil("error"); !strings.Contains(r[len(r)-1].msg.Message, "curto") {
		t.Fatalf("esperava erro de áudio curto: %+v", r[len(r)-1].msg)
	}
}

func TestRejectsOtherOrigin(t *testing.T) {
	ts := newServer(t, 0)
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

func TestEmbeddedPage(t *testing.T) {
	ts := newServer(t, 0)
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "Professor de inglês") {
		t.Fatal("página não foi servida")
	}
}

func TestVoiceSpeedAndRepeatSlowly(t *testing.T) {
	c := connect(t, newServer(t, 0), "")
	c.readMsg()
	c.readUntil("done")

	c.json(map[string]any{"type": "settings", "speed": 0.8})
	if r := c.readUntil("settings"); r[len(r)-1].msg.Speed != 0.8 {
		t.Fatalf("velocidade não foi aceita: %+v", r[len(r)-1].msg)
	}
	c.json(map[string]any{"type": "text", "text": "hello"})
	seq := strings.Join(kinds(c.readUntil("done")), " ")
	if !strings.Contains(seq, "<wav WAV:Where did you go?@0.80>") {
		t.Fatalf("a voz não ficou mais lenta: %s", seq)
	}

	c.json(map[string]any{"type": "repeat", "speed": 0.7})
	seq = strings.Join(kinds(c.readUntil("done")), " ")
	if !strings.Contains(seq, "<wav WAV:Tell me more.@0.56>") || strings.Contains(seq, "delta") {
		t.Fatalf("repetir devagar não funcionou: %s", seq)
	}

	c.json(map[string]any{"type": "settings", "speed": 9})
	if r := c.readUntil("settings"); r[len(r)-1].msg.Speed != 1.5 {
		t.Fatalf("deveria limitar a 1.5: %+v", r[len(r)-1].msg)
	}
}

func TestSuggestionsDoNotInterruptTeacher(t *testing.T) {
	c := connect(t, newServer(t, 0), "")
	c.readMsg()
	c.readUntil("done")
	c.json(map[string]any{"type": "suggest", "text": "Where did you go?", "id": "b7"})
	r := c.readUntil("suggestions")
	m := r[len(r)-1].msg
	partial := false
	for _, x := range r {
		if x.msg.Type == "suggestion" && x.msg.ID == "b7" && len(x.msg.Suggestions) == 1 {
			partial = true
		}
	}
	if !partial {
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

func TestTranslateWholeSpeech(t *testing.T) {
	ts := newServer(t, 0)
	resp, m := request(t, "POST", ts.URL+"/api/translate-speech", "application/json", strings.NewReader(`{"text":"Where did you go?"}`), ts.URL)
	if resp.StatusCode != 200 || m["translation"] != "Onde você foi?" {
		t.Fatalf("%s %v", resp.Status, m)
	}
}

func TestHowToSay(t *testing.T) {
	ts := newServer(t, 0)
	resp, m := request(t, "POST", ts.URL+"/api/how-to-say", "application/json", strings.NewReader(`{"text":"eu nadei no mar","context":"What did you do?"}`), ts.URL)
	if resp.StatusCode != 200 || m["english"] != "I thought so." {
		t.Fatalf("%s %v", resp.Status, m)
	}
	resp, _ = request(t, "POST", ts.URL+"/api/how-to-say", "application/json", strings.NewReader(`{"text":"  "}`), ts.URL)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("empty text: %s", resp.Status)
	}
}

func TestPrefetchesTranslationAndSuggestions(t *testing.T) {
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithPrefetch(true)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := connect(t, ts, "")
	if r := c.readMsg(); !r.msg.Prepare {
		t.Fatalf("ready deveria avisar que o preparo está ligado: %+v", r.msg)
	}
	var preparing, translation, suggestions *outMsg
	for i := 0; i < 200 && (translation == nil || suggestions == nil); i++ {
		r := c.readMsg()
		if r.op != 1 {
			continue
		}
		m := r.msg
		switch m.Type {
		case "preparing":
			preparing = &m
		case "translation":
			translation = &m
		case "suggestions":
			suggestions = &m
		}
	}
	if preparing == nil || preparing.Turn != 1 {
		t.Fatalf("faltou o aviso de preparo: %+v", preparing)
	}
	if translation == nil || translation.Turn != 1 || translation.Text != "Onde você foi?" {
		t.Fatalf("tradução: %+v", translation)
	}
	if suggestions == nil || suggestions.Turn != 1 || len(suggestions.Suggestions) != 1 {
		t.Fatalf("sugestões: %+v", suggestions)
	}
}

// fakeDialogue writes a short dialogue, line by line.
type fakeDialogue struct{}

func (fakeDialogue) StreamFree(_ context.Context, msgs []llm.Message, _ float64, _ int, onDelta func(string)) (string, error) {
	resp := "CAST: Sarah (interviewer, woman) | Lucas (candidate, man)\nSarah: Tell me about yourself.\nLucas: I'm a backend developer.\n"
	if strings.Contains(msgs[0].Content, "Continue this same conversation") {
		resp = "Sarah: Why Go?\nLucas: It is simple and fast.\n"
	}
	for _, l := range strings.SplitAfter(resp, "\n") {
		onDelta(l)
	}
	return resp, nil
}

func TestDialogueByTopic(t *testing.T) {
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithDialogue(fakeDialogue{})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Get(ts.URL + "/dialogue")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("página do diálogo: %v %v", resp.Status, err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Diálogos") {
		t.Fatal("a página do diálogo não veio")
	}

	c := connectTo(t, ts, "/dialogue/ws")
	ready := string(c.readMsg().data)
	if !strings.Contains(ready, `"ready"`) || !strings.Contains(ready, `"audio":true`) {
		t.Fatalf("ready: %s", ready)
	}
	c.json(map[string]any{"type": "start", "gen": 7, "topic": "entrevista de TI", "lines": 2})
	var cast, lines, audios int
	for lines < 2 || audios < 2 {
		r := c.readMsg()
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
			lines++
		case "error":
			t.Fatalf("erro: %s", r.data)
		}
	}
	if cast != 1 {
		t.Fatal("faltou o elenco")
	}
	c.json(map[string]any{"type": "continue", "gen": 8, "lines": 2})
	for {
		r := c.readMsg()
		if r.op == 1 && strings.Contains(string(r.data), `"Why Go?"`) {
			if !strings.Contains(string(r.data), `"index":2`) || !strings.Contains(string(r.data), `"voice":"af_heart"`) {
				t.Fatalf("continuação: %s", r.data)
			}
			break
		}
	}
}

func TestTogglesFromPage(t *testing.T) {
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5, Corrections: true, Guardrail: true})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithPrefetch(true)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := connect(t, ts, "")

	ready := c.readMsg().msg
	if o := ready.Options; o == nil || !o.Corrections || !o.AIFilter || !o.Prefetch {
		t.Fatalf("o ready deveria trazer as chaves ligadas: %+v", ready.Options)
	}
	c.readUntil("done") // greeting

	c.json(map[string]any{"type": "settings", "speed": 1, "corrections": false, "aiFilter": false, "prefetch": false})
	r := c.readUntil("settings")
	if o := r[len(r)-1].msg.Options; o == nil || o.Corrections || o.AIFilter || o.Prefetch {
		t.Fatalf("as chaves deveriam ter desligado: %+v", o)
	}

	c.json(map[string]any{"type": "text", "text": "Yesterday I go to the beach"})
	for _, x := range c.readUntil("done") {
		switch x.msg.Type {
		case "preparing", "translation", "corrections":
			t.Fatalf("com as chaves desligadas não deveria vir %q", x.msg.Type)
		}
	}

	// Only the speed: the toggles stay as they were.
	c.json(map[string]any{"type": "settings", "speed": 0.8})
	r = c.readUntil("settings")
	if m := r[len(r)-1].msg; m.Speed != 0.8 || m.Options.Corrections || m.Options.Prefetch {
		t.Fatalf("mudar a velocidade não pode religar as chaves: %+v %+v", m, m.Options)
	}
}
