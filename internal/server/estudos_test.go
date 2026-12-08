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

	"github.com/cryty13/echo-teacher/internal/conhecimento"
	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/tutor"
)

type embSimples struct{}

func (embSimples) Model() string { return "nomic-embed-text" }
func (embSimples) Embed(_ context.Context, ts []string) ([][]float32, error) {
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

type resumoSimples struct{}

func (resumoSimples) ChatJSON(context.Context, []llm.Message) (string, error) {
	return `{"resumo":"Past simple.","palavras":["went"]}`, nil
}

func servidorComEstudos(t *testing.T) (*httptest.Server, *conhecimento.Base) {
	t.Helper()
	dir := t.TempDir()
	base, err := conhecimento.Abrir(filepath.Join(dir, "dados"), filepath.Join(dir, "materiais"), embSimples{}, resumoSimples{})
	if err != nil {
		t.Fatal(err)
	}
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Knowledge: base})
	srv := New(tu, fakeVoz{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).ComEstudos(base, "")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, base
}

func pedir(t *testing.T, metodo, url, tipo string, corpo io.Reader, origem string) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(metodo, url, corpo)
	if tipo != "" {
		req.Header.Set("Content-Type", tipo)
	}
	if origem != "" {
		req.Header.Set("Origin", origem)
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

func multipartArquivo(nome, conteudo string) (string, *bytes.Buffer) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("arquivo", nome)
	_, _ = f.Write([]byte(conteudo))
	w.Close()
	return w.FormDataContentType(), &b
}

func TestEstudosPerfilEMateriais(t *testing.T) {
	ts, base := servidorComEstudos(t)
	origem := ts.URL

	resp, _ := pedir(t, "PUT", ts.URL+"/api/perfil", "application/json",
		strings.NewReader(`{"tempoEstudo":"2 anos","nivel":"B1","objetivo":"viajar"}`), origem)
	if resp.StatusCode != 200 || base.Perfil().Nivel != "B1" {
		t.Fatalf("perfil: %s %+v", resp.Status, base.Perfil())
	}

	tipo, corpo := multipartArquivo("unit3.txt", "Past simple: yesterday I went to the beach and saw my friends.")
	resp, m := pedir(t, "POST", ts.URL+"/api/materiais", tipo, corpo, origem)
	if resp.StatusCode != 201 || m["resumo"] != "Past simple." {
		t.Fatalf("upload: %s %v", resp.Status, m)
	}
	id := m["id"].(string)

	tipo, corpo = multipartArquivo("foto.jpg", "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx")
	if resp, _ := pedir(t, "POST", ts.URL+"/api/materiais", tipo, corpo, origem); resp.StatusCode != 400 {
		t.Fatalf("formato inválido deveria dar 400: %s", resp.Status)
	}

	resp, m = pedir(t, "GET", ts.URL+"/api/estudos", "", nil, "")
	if m["ativo"] != true || len(m["materiais"].([]any)) != 1 {
		t.Fatalf("listar: %v", m)
	}

	if resp, _ := pedir(t, "DELETE", ts.URL+"/api/materiais/"+id, "", nil, origem); resp.StatusCode != 204 {
		t.Fatalf("remover: %s", resp.Status)
	}
	if len(base.Materiais()) != 0 {
		t.Fatal("não removeu")
	}
}

func TestEstudosRecusaOutroSite(t *testing.T) {
	ts, _ := servidorComEstudos(t)
	resp, _ := pedir(t, "PUT", ts.URL+"/api/perfil", "application/json", strings.NewReader(`{"nivel":"C2"}`), "https://site-malicioso.com")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("esperava 403, veio %s", resp.Status)
	}
}

func TestEstudosDesligado(t *testing.T) {
	ts := novoServidor(t, 0)
	_, m := pedir(t, "GET", ts.URL+"/api/estudos", "", nil, "")
	if m["ativo"] != false {
		t.Fatalf("deveria estar desligado: %v", m)
	}
	tipo, corpo := multipartArquivo("a.txt", "texto qualquer com mais de vinte letras")
	if resp, _ := pedir(t, "POST", ts.URL+"/api/materiais", tipo, corpo, ts.URL); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("esperava 503, veio %s", resp.Status)
	}
}

func TestFalarDeNovoUmaFrase(t *testing.T) {
	c := conectar(t, novoServidor(t, 0), "")
	c.ler()
	c.lerAte("done")
	c.json(map[string]any{"type": "speak", "text": "Where did you go? Tell me.", "speed": 1})
	seq := strings.Join(tipos(c.lerAte("done")), " ")
	if !strings.Contains(seq, "<wav WAV:Where did you go?>") || !strings.Contains(seq, "<wav WAV:Tell me.>") {
		t.Fatalf("não falou de novo: %s", seq)
	}
}

func enviarComEtapas(t *testing.T, ts *httptest.Server, nome, conteudo string) []map[string]any {
	t.Helper()
	tipo, corpo := multipartArquivo(nome, conteudo)
	req, _ := http.NewRequest("POST", ts.URL+"/api/materiais", corpo)
	req.Header.Set("Content-Type", tipo)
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
	var linhas []map[string]any
	dec := json.NewDecoder(resp.Body)
	for dec.More() {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		linhas = append(linhas, m)
	}
	return linhas
}

func TestEnvioMostraAsEtapas(t *testing.T) {
	ts, base := servidorComEstudos(t)
	texto := strings.Repeat("Past simple: yesterday I went to the beach and saw my friends. ", 60)
	linhas := enviarComEtapas(t, ts, "unit3.txt", texto)
	var etapas []string
	for _, l := range linhas[:len(linhas)-1] {
		etapas = append(etapas, l["etapa"].(string))
	}
	tudo := strings.Join(etapas, " | ")
	for _, quer := range []string{"lendo o texto", "trechos para indexar", "gerando os vetores da busca", "resumindo", "guardando"} {
		if !strings.Contains(tudo, quer) {
			t.Fatalf("faltou a etapa %q em: %s", quer, tudo)
		}
	}
	fim := linhas[len(linhas)-1]
	if fim["pronto"] == nil || len(base.Materiais()) != 1 {
		t.Fatalf("fim: %v", fim)
	}

	// O mesmo arquivo de novo: avisa e não duplica.
	linhas = enviarComEtapas(t, ts, "unit3.txt", texto)
	if !strings.Contains(linhas[0]["etapa"].(string), "já estava") || linhas[len(linhas)-1]["pronto"] == nil || len(base.Materiais()) != 1 {
		t.Fatalf("repetido: %v", linhas)
	}

	// Arquivo sem texto: o erro vem na última linha.
	linhas = enviarComEtapas(t, ts, "vazio.txt", "   \n  ")
	if e, _ := linhas[len(linhas)-1]["erro"].(string); !strings.Contains(e, "texto no arquivo") {
		t.Fatalf("sem texto: %v", linhas)
	}
}
