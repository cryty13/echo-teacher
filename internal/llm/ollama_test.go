package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Todas as chamadas precisam mandar o mesmo num_ctx e o keep_alive:
// se o num_ctx variar, o Ollama recarrega o modelo a cada pedido.
func TestTodasAsChamadasMandamContextoEKeepAlive(t *testing.T) {
	var mu sync.Mutex
	var pedidos []map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		p["_rota"] = r.URL.Path
		mu.Lock()
		pedidos = append(pedidos, p)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/embed":
			_, _ = w.Write([]byte(`{"embeddings":[[1,0]]}`))
		default:
			_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"{}"},"done":true}` + "\n"))
		}
	}))
	defer ts.Close()

	c := New(ts.URL, "llama3.1:8b").ComMemoria(16384, "60m")
	ctx := context.Background()
	msgs := []Message{{Role: "user", Content: "hi"}}
	_ = c.Aquecer(ctx)
	_, _ = c.Chat(ctx, msgs, 0.5)
	_, _ = c.ChatJSON(ctx, msgs)
	_, _ = c.Stream(ctx, msgs, func(string) {})
	_, _ = c.NewEmbedder("nomic-embed-text").Embed(ctx, []string{"x"})
	_ = c.Descarregar(ctx)

	if len(pedidos) != 6 {
		t.Fatalf("esperava 6 pedidos, vieram %d", len(pedidos))
	}
	for i, p := range pedidos[:4] {
		opts, _ := p["options"].(map[string]any)
		if opts["num_ctx"] != float64(16384) || p["keep_alive"] != "60m" {
			t.Fatalf("pedido %d sem num_ctx/keep_alive: %v", i, p)
		}
	}
	if pedidos[1]["options"].(map[string]any)["temperature"] != 0.5 {
		t.Fatal("perdeu a temperatura ao juntar as opções")
	}
	if pedidos[2]["options"].(map[string]any)["num_predict"] != float64(MaxTokensJSON) {
		t.Fatalf("o JSON precisa de teto de tamanho (o modelo pode gerar espaços sem parar): %v", pedidos[2])
	}
	if pedidos[4]["_rota"] != "/api/embed" || pedidos[4]["keep_alive"] != "60m" {
		t.Fatalf("embeddings sem keep_alive: %v", pedidos[4])
	}
	if pedidos[5]["keep_alive"] != float64(0) {
		t.Fatalf("descarregar deveria mandar keep_alive 0: %v", pedidos[5])
	}
}
