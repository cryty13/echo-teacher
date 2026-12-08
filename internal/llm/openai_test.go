package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeOpenAI answers like an OpenAI-compatible server and records what it got.
type fakeOpenAI struct {
	requests []map[string]any
	auth     []string
}

func (f *fakeOpenAI) server(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"Incorrect API key"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"gpt-small"},{"id":"gpt-big"},{"id":"text-embedding-3"}]}`)
		case "/v1/chat/completions":
			b, _ := io.ReadAll(r.Body)
			var req map[string]any
			_ = json.Unmarshal(b, &req)
			f.requests = append(f.requests, req)
			if req["stream"] == true {
				w.Header().Set("Content-Type", "text/event-stream")
				for _, piece := range []string{"Hello", ", ", "student!"} {
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", piece)
				}
				fmt.Fprint(w, ": keep-alive comment\n\ndata: [DONE]\n\n")
				return
			}
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":" {\"ok\":true} "}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestOpenAIStreamChatAndJSON(t *testing.T) {
	f := &fakeOpenAI{}
	ts := f.server(t)
	c := NewOpenAI(ts.URL+"/v1/", "sk-test", "gpt-small").WithMemory(16384, "60m").WithLimit(150)
	ctx := context.Background()
	msgs := []Message{{Role: "user", Content: "hi"}}

	var pieces []string
	full, err := c.Stream(ctx, msgs, func(d string) { pieces = append(pieces, d) })
	if err != nil || full != "Hello, student!" || len(pieces) != 3 {
		t.Fatalf("stream: %q %v %v", full, pieces, err)
	}
	if got := f.requests[0]; got["model"] != "gpt-small" || got["max_tokens"] != float64(150) || got["stream"] != true {
		t.Fatalf("stream request: %v", got)
	}
	if _, has := f.requests[0]["options"]; has {
		t.Error("Ollama options must not be sent to an OpenAI server")
	}

	out, err := c.ChatJSON(ctx, msgs)
	if err != nil || out != `{"ok":true}` {
		t.Fatalf("ChatJSON: %q %v", out, err)
	}
	rf, _ := f.requests[1]["response_format"].(map[string]any)
	if rf["type"] != "json_object" || f.requests[1]["max_tokens"] != float64(MaxTokensJSON) {
		t.Fatalf("ChatJSON request: %v", f.requests[1])
	}

	if _, err := c.Chat(ctx, msgs, 0.7); err != nil {
		t.Fatal(err)
	}
	if f.requests[2]["temperature"] != 0.7 {
		t.Fatalf("Chat request: %v", f.requests[2])
	}

	if _, err := c.StreamFree(ctx, msgs, 0.9, 300, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if f.requests[3]["max_tokens"] != float64(300) || f.requests[3]["temperature"] != 0.9 {
		t.Fatalf("StreamFree request: %v", f.requests[3])
	}
}

func TestOpenAIModelsHealthAndSwitch(t *testing.T) {
	f := &fakeOpenAI{}
	ts := f.server(t)
	ctx := context.Background()
	c := NewOpenAI(ts.URL+"/v1", "sk-test", "gpt-small")

	if !c.Remote() || !strings.HasPrefix(c.Provider(), "127.0.0.1") {
		t.Fatalf("remote=%v provider=%q", c.Remote(), c.Provider())
	}
	names, err := c.Models(ctx)
	if err != nil || strings.Join(names, ",") != "gpt-small,gpt-big" {
		t.Fatalf("Models (without the embedding one): %v %v", names, err)
	}
	if err := c.Health(ctx); err != nil {
		t.Fatalf("Health: %v", err)
	}
	if err := c.Warm(ctx); err != nil {
		t.Fatal(err)
	}

	c.SetModel("gpt-big")
	if _, err := c.Chat(ctx, []Message{{Role: "user", Content: "x"}}, 0); err != nil {
		t.Fatal(err)
	}
	if got := f.requests[len(f.requests)-1]["model"]; got != "gpt-big" {
		t.Fatalf("after SetModel the request used %v", got)
	}

	bad := NewOpenAI(ts.URL+"/v1", "wrong", "gpt-small")
	if err := bad.Health(ctx); err == nil || !strings.Contains(err.Error(), "chave") {
		t.Fatalf("a refused key should be explained, got %v", err)
	}
	if _, err := bad.Chat(ctx, []Message{{Role: "user", Content: "x"}}, 0); err == nil || !strings.Contains(err.Error(), "Incorrect API key") {
		t.Fatalf("the server's message should reach the user, got %v", err)
	}
	if err := NewOpenAI(ts.URL+"/v1", "sk-test", "").Health(ctx); err == nil {
		t.Fatal("a model name is required")
	}
}

func TestLocalClientIsNotRemote(t *testing.T) {
	c := New("http://localhost:11434", "llama3.1:8b")
	if c.Remote() || c.Provider() != "Ollama" {
		t.Fatalf("remote=%v provider=%q", c.Remote(), c.Provider())
	}
}
