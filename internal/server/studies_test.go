package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/tutor"
)

type simpleEmb struct{}

func (simpleEmb) Model() string { return "nomic-embed-text" }
func (simpleEmb) Embed(_ context.Context, ts []string) ([][]float32, error) {
	out := make([][]float32, len(ts))
	for i, t := range ts {
		v := make([]float32, 8)
		for j, r := range strings.ToLower(t) {
			v[(int(r)+j)%8]++
		}
		out[i] = v
	}
	return out, nil
}

type simpleSummary struct{}

func (simpleSummary) ChatJSON(context.Context, []llm.Message) (string, error) {
	return `{"resumo":"Past simple.","palavras":["went"]}`, nil
}

func serverWithStudies(t *testing.T) (*httptest.Server, *knowledge.Base) {
	t.Helper()
	dir := t.TempDir()
	base, err := knowledge.Open(filepath.Join(dir, "dados"), filepath.Join(dir, "materiais"), simpleEmb{}, simpleSummary{})
	if err != nil {
		t.Fatal(err)
	}
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Knowledge: base})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithStudies(base, "")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, base
}

func request(t *testing.T, method, url, kind string, body io.Reader, source string) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, body)
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	if source != "" {
		req.Header.Set("Origin", source)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp, m
}

func multipartFile(name, content string) (string, *bytes.Buffer) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("file", name)
	_, _ = f.Write([]byte(content))
	w.Close()
	return w.FormDataContentType(), &b
}

func TestStudiesProfileAndMaterials(t *testing.T) {
	ts, base := serverWithStudies(t)
	source := ts.URL

	resp, _ := request(t, "PUT", ts.URL+"/api/profile", "application/json",
		strings.NewReader(`{"studyTime":"2 anos","level":"B1","goal":"viajar"}`), source)
	if resp.StatusCode != 200 || base.Profile().Level != "B1" {
		t.Fatalf("perfil: %s %+v", resp.Status, base.Profile())
	}

	kind, body := multipartFile("unit3.txt", "Past simple: yesterday I went to the beach and saw my friends.")
	resp, m := request(t, "POST", ts.URL+"/api/materials", kind, body, source)
	if resp.StatusCode != 201 || m["summary"] != "Past simple." {
		t.Fatalf("upload: %s %v", resp.Status, m)
	}
	id := m["id"].(string)

	kind, body = multipartFile("foto.jpg", "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx")
	if resp, _ := request(t, "POST", ts.URL+"/api/materials", kind, body, source); resp.StatusCode != 400 {
		t.Fatalf("formato inválido deveria dar 400: %s", resp.Status)
	}

	resp, m = request(t, "GET", ts.URL+"/api/studies", "", nil, "")
	if m["enabled"] != true || len(m["materials"].([]any)) != 1 {
		t.Fatalf("listar: %v", m)
	}

	if resp, _ := request(t, "DELETE", ts.URL+"/api/materials/"+id, "", nil, source); resp.StatusCode != 204 {
		t.Fatalf("remover: %s", resp.Status)
	}
	if len(base.Materials()) != 0 {
		t.Fatal("não removeu")
	}
}

func TestStudiesRejectOtherSite(t *testing.T) {
	ts, _ := serverWithStudies(t)
	resp, _ := request(t, "PUT", ts.URL+"/api/profile", "application/json", strings.NewReader(`{"level":"C2"}`), "https://site-malicioso.com")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("esperava 403, veio %s", resp.Status)
	}
}

func TestStudiesOff(t *testing.T) {
	ts := newServer(t, 0)
	_, m := request(t, "GET", ts.URL+"/api/studies", "", nil, "")
	if m["enabled"] != false {
		t.Fatalf("deveria estar desligado: %v", m)
	}
	kind, body := multipartFile("a.txt", "texto qualquer com mais de vinte letras")
	if resp, _ := request(t, "POST", ts.URL+"/api/materials", kind, body, ts.URL); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("esperava 503, veio %s", resp.Status)
	}
}

func TestSayOneSentenceAgain(t *testing.T) {
	c := connect(t, newServer(t, 0), "")
	c.readMsg()
	c.readUntil("done")
	c.json(map[string]any{"type": "speak", "text": "Where did you go? Tell me.", "speed": 1})
	seq := strings.Join(kinds(c.readUntil("done")), " ")
	if !strings.Contains(seq, "<wav WAV:Where did you go?>") || !strings.Contains(seq, "<wav WAV:Tell me.>") {
		t.Fatalf("não falou de novo: %s", seq)
	}
}

func uploadWithSteps(t *testing.T, ts *httptest.Server, name, content string) []map[string]any {
	t.Helper()
	kind, body := multipartFile(name, content)
	req, _ := http.NewRequest("POST", ts.URL+"/api/materials", body)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Origin", ts.URL)
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "ndjson") {
		t.Fatalf("envio com etapas: %s %s", resp.Status, resp.Header.Get("Content-Type"))
	}
	var lines []map[string]any
	dec := json.NewDecoder(resp.Body)
	for dec.More() {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, m)
	}
	return lines
}

func TestUploadShowsSteps(t *testing.T) {
	ts, base := serverWithStudies(t)
	text := strings.Repeat("Past simple: yesterday I went to the beach and saw my friends. ", 60)
	lines := uploadWithSteps(t, ts, "unit3.txt", text)
	var steps []string
	for _, l := range lines[:len(lines)-1] {
		steps = append(steps, l["step"].(string))
	}
	all := strings.Join(steps, " | ")
	for _, want := range []string{"lendo o texto", "trechos para indexar", "gerando os vetores da busca", "resumindo", "guardando"} {
		if !strings.Contains(all, want) {
			t.Fatalf("faltou a etapa %q em: %s", want, all)
		}
	}
	end := lines[len(lines)-1]
	if end["done"] == nil || len(base.Materials()) != 1 {
		t.Fatalf("fim: %v", end)
	}

	// The same file again: warns and does not duplicate.
	lines = uploadWithSteps(t, ts, "unit3.txt", text)
	if !strings.Contains(lines[0]["step"].(string), "já estava") || lines[len(lines)-1]["done"] == nil || len(base.Materials()) != 1 {
		t.Fatalf("repetido: %v", lines)
	}

	// File with no text: the error comes on the last line.
	lines = uploadWithSteps(t, ts, "vazio.txt", "   \n  ")
	if e, _ := lines[len(lines)-1]["error"].(string); !strings.Contains(e, "texto no arquivo") {
		t.Fatalf("sem texto: %v", lines)
	}
}
