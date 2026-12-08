package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Every call must send the same num_ctx and the keep_alive:
// if num_ctx varies, Ollama reloads the model on every request.
func TestEveryCallSendsContextAndKeepAlive(t *testing.T) {
	var mu sync.Mutex
	var requests []map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		p["_rota"] = r.URL.Path
		mu.Lock()
		requests = append(requests, p)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/embed":
			_, _ = w.Write([]byte(`{"embeddings":[[1,0]]}`))
		default:
			_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"{}"},"done":true}` + "\n"))
		}
	}))
	defer ts.Close()

	c := New(ts.URL, "llama3.1:8b").WithMemory(16384, "60m")
	ctx := context.Background()
	msgs := []Message{{Role: "user", Content: "hi"}}
	_ = c.Warm(ctx)
	_, _ = c.Chat(ctx, msgs, 0.5)
	_, _ = c.ChatJSON(ctx, msgs)
	_, _ = c.Stream(ctx, msgs, func(string) {})
	_, _ = c.NewEmbedder("nomic-embed-text").Embed(ctx, []string{"x"})
	_ = c.Unload(ctx)

	if len(requests) != 6 {
		t.Fatalf("esperava 6 pedidos, vieram %d", len(requests))
	}
	for i, p := range requests[:4] {
		opts, _ := p["options"].(map[string]any)
		if opts["num_ctx"] != float64(16384) || p["keep_alive"] != "60m" {
			t.Fatalf("pedido %d sem num_ctx/keep_alive: %v", i, p)
		}
	}
	if requests[1]["options"].(map[string]any)["temperature"] != 0.5 {
		t.Fatal("perdeu a temperatura ao juntar as opções")
	}
	if requests[2]["options"].(map[string]any)["num_predict"] != float64(MaxTokensJSON) {
		t.Fatalf("o JSON precisa de teto de tamanho (o modelo pode gerar espaços sem parar): %v", requests[2])
	}
	if requests[4]["_rota"] != "/api/embed" || requests[4]["keep_alive"] != "60m" {
		t.Fatalf("embeddings sem keep_alive: %v", requests[4])
	}
	if requests[5]["keep_alive"] != float64(0) {
		t.Fatalf("descarregar deveria mandar keep_alive 0: %v", requests[5])
	}
}

func TestUseInstalledPicksAModelThatExists(t *testing.T) {
	tags := `{"models":[{"name":"nomic-embed-text:latest"},{"name":"gemma3:12b"},{"name":"llama3.2:3b"}]}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(tags))
	}))
	defer ts.Close()
	ctx := context.Background()

	c := New(ts.URL, "llama3.1:8b")
	if got := c.UseInstalled(ctx); got != "gemma3:12b" || c.Model() != "gemma3:12b" {
		t.Fatalf("should switch to the first chat model installed, got %q (model %q)", got, c.Model())
	}
	if err := c.Health(ctx); err != nil {
		t.Fatal(err)
	}
	if got := New(ts.URL, "llama3.2:3b").UseInstalled(ctx); got != "" {
		t.Fatalf("an installed model must be kept, switched to %q", got)
	}

	tags = `{"models":[{"name":"nomic-embed-text:latest"}]}`
	c = New(ts.URL, "llama3.1:8b")
	if got := c.UseInstalled(ctx); got != "" {
		t.Fatalf("nothing to switch to, got %q", got)
	}
	if err := c.Health(ctx); err == nil {
		t.Fatal("with no chat model installed the start must stop")
	}
}
