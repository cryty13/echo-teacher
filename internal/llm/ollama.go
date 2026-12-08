// Package llm talks to the language model: Ollama on this machine (the
// default) or any server that speaks the OpenAI chat API (see openai.go).
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Message is one chat message.
type Message struct {
	Role    string `json:"role"` // system, user, assistant
	Content string `json:"content"`
}

// Client talks to the language model server.
type Client struct {
	baseURL   string
	modelMu   sync.RWMutex
	model     string // read with Model(): it can be switched while running
	apiKey    string // OpenAI-compatible servers only
	openAI    bool   // speak the OpenAI chat API instead of Ollama's
	http      *http.Client
	numCtx    int    // context window (tokens); 0 = Ollama's default
	keepAlive string // how long the model stays in memory after the last use
	limit     int    // maximum tokens per conversation answer (0 = no limit)
}

// WithLimit cuts conversation answers that are too long (num_predict). The
// instructions ask for 3 short sentences; the limit guarantees it, even if the model forgets.
func (c *Client) WithLimit(tokens int) *Client {
	c.limit = tokens
	return c
}

// New creates the client for a local Ollama.
func New(baseURL, model string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), model: model, http: &http.Client{}}
}

// WithMemory sets the context window (num_ctx) and how long Ollama keeps
// the model loaded (keep_alive: "60m", "2h", "-1" = forever).
//
// Every call uses the same num_ctx: if it changes from one call to the
// next, Ollama reloads the model (several seconds).
func (c *Client) WithMemory(numCtx int, keepAlive string) *Client {
	c.numCtx, c.keepAlive = numCtx, keepAlive
	return c
}

// NumCtx returns the configured context window.
func (c *Client) NumCtx() int { return c.numCtx }

func (c *Client) options(extra map[string]any) map[string]any {
	o := map[string]any{}
	if c.numCtx > 0 {
		o["num_ctx"] = c.numCtx
	}
	for k, v := range extra {
		o[k] = v
	}
	if len(o) == 0 {
		return nil
	}
	return o
}

// Warm loads the model into memory (with the right context window), so the
// first answer does not wait for the loading.
func (c *Client) Warm(ctx context.Context) error {
	if c.openAI {
		return nil // nothing to load: the model lives on the other side
	}
	resp, err := c.post(ctx, chatRequest{Model: c.Model(), Messages: []Message{}})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// Unload takes the model out of memory right away (keep_alive 0).
func (c *Client) Unload(ctx context.Context) error {
	if c.openAI {
		return nil
	}
	body, _ := json.Marshal(map[string]any{"model": c.Model(), "messages": []Message{}, "keep_alive": 0})
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// Model returns the name of the model in use.
func (c *Client) Model() string {
	c.modelMu.RLock()
	defer c.modelMu.RUnlock()
	return c.model
}

// SetModel switches the model used from the next request on.
func (c *Client) SetModel(name string) {
	c.modelMu.Lock()
	c.model = name
	c.modelMu.Unlock()
}

type chatRequest struct {
	Model     string         `json:"model"`
	Messages  []Message      `json:"messages"`
	Stream    bool           `json:"stream"`
	Format    string         `json:"format,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
	KeepAlive string         `json:"keep_alive,omitempty"`
}

type chatChunk struct {
	Message Message `json:"message"`
	Done    bool    `json:"done"`
	Error   string  `json:"error"`
}

func (c *Client) post(ctx context.Context, req chatRequest) (*http.Response, error) {
	if c.openAI {
		return c.postOpenAI(ctx, req)
	}
	req.Options = c.options(req.Options)
	req.KeepAlive = c.keepAlive
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, fmt.Errorf("ollama não respondeu (ele está aberto?): %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return resp, nil
}

// Chat returns the whole answer at once.
func (c *Client) Chat(ctx context.Context, msgs []Message, temperature float64) (string, error) {
	resp, err := c.post(ctx, chatRequest{
		Model: c.Model(), Messages: msgs, Stream: false,
		Options: map[string]any{"temperature": temperature},
	})
	if err != nil {
		return "", err
	}
	return c.whole(resp)
}

// whole reads a non-streamed answer in the dialect of the server.
func (c *Client) whole(resp *http.Response) (string, error) {
	defer resp.Body.Close()
	if c.openAI {
		return wholeOpenAI(resp.Body)
	}
	var r chatChunk
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", errors.New(r.Error)
	}
	return strings.TrimSpace(r.Message.Content), nil
}

// ChatJSON asks for the answer in JSON (Ollama guarantees the output is valid JSON).
func (c *Client) ChatJSON(ctx context.Context, msgs []Message) (string, error) {
	resp, err := c.post(ctx, chatRequest{
		Model: c.Model(), Messages: msgs, Stream: false, Format: "json",
		// A size ceiling: in JSON mode the model sometimes keeps generating blank
		// space without stopping until the context is full (minutes holding an Ollama
		// slot, with the teacher's answer waiting in the queue).
		Options: map[string]any{"temperature": 0.2, "num_predict": MaxTokensJSON},
	})
	if err != nil {
		return "", err
	}
	return c.whole(resp)
}

// MaxTokensJSON is the maximum size of a JSON answer (correction,
// guardrail, translation, summary). Plenty for all of them; it only cuts what went wrong.
const MaxTokensJSON = 800

// Stream calls onDelta for each piece of the answer and returns the full text.
// If the context is cancelled, it returns what arrived so far and the context's error.
func (c *Client) Stream(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	var extra map[string]any
	if c.limit > 0 {
		extra = map[string]any{"num_predict": c.limit}
	}
	return c.stream(ctx, msgs, extra, onDelta)
}

// StreamFree is Stream without the limit of conversation answers, with the
// temperature and maximum tokens chosen by the caller (for texts
// that are not the teacher's speech, such as the reply suggestions).
func (c *Client) StreamFree(ctx context.Context, msgs []Message, temperature float64, maxTokens int, onDelta func(string)) (string, error) {
	extra := map[string]any{"temperature": temperature}
	if maxTokens > 0 {
		extra["num_predict"] = maxTokens
	}
	return c.stream(ctx, msgs, extra, onDelta)
}

func (c *Client) stream(ctx context.Context, msgs []Message, extra map[string]any, onDelta func(string)) (string, error) {
	resp, err := c.post(ctx, chatRequest{Model: c.Model(), Messages: msgs, Stream: true, Options: extra})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if c.openAI {
		return streamOpenAI(ctx, resp.Body, onDelta)
	}

	var full strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var ch chatChunk
		if err := json.Unmarshal(sc.Bytes(), &ch); err != nil {
			continue
		}
		if ch.Error != "" {
			return full.String(), errors.New(ch.Error)
		}
		if ch.Message.Content != "" {
			full.WriteString(ch.Message.Content)
			onDelta(ch.Message.Content)
		}
		if ch.Done {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return full.String(), err
	}
	return full.String(), sc.Err()
}

// Embedder produces embeddings (meaning vectors) with an Ollama model.
type Embedder struct {
	c     *Client
	model string
}

// NewEmbedder uses the same Ollama as the chat, with another model (e.g. nomic-embed-text).
func (c *Client) NewEmbedder(model string) *Embedder { return &Embedder{c: c, model: model} }

// Model returns the embeddings model.
func (e *Embedder) Model() string { return e.model }

// Embed returns one vector per text.
func (e *Embedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	payload := map[string]any{"model": e.model, "input": texts}
	if e.c.keepAlive != "" {
		payload["keep_alive"] = e.c.keepAlive
	}
	body, _ := json.Marshal(payload)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, e.c.baseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := e.c.http.Do(r)
	if err != nil {
		return nil, fmt.Errorf("ollama não respondeu: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
		Error      string      `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("embeddings: resposta inválida: %w", err)
	}
	if resp.StatusCode != http.StatusOK || out.Error != "" {
		return nil, fmt.Errorf("embeddings: %s %s", resp.Status, out.Error)
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("embeddings: pedi %d, vieram %d", len(texts), len(out.Embeddings))
	}
	return out.Embeddings, nil
}

// HasModel says whether a model is available on the server.
func (c *Client) HasModel(ctx context.Context, model string) bool {
	names, err := c.models(ctx)
	if c.openAI && (err != nil || len(names) == 0) {
		return true // not every server lists its models: let the first request tell
	}
	if err != nil {
		return false
	}
	for _, n := range names {
		if n == model || strings.TrimSuffix(n, ":latest") == model {
			return true
		}
	}
	return false
}

// Models lists the models that can be chosen for the conversation
// (embedding models are left out).
func (c *Client) Models(ctx context.Context) ([]string, error) {
	names, err := c.models(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if !strings.Contains(strings.ToLower(n), "embed") {
			out = append(out, n)
		}
	}
	return out, nil
}

func (c *Client) models(ctx context.Context) ([]string, error) {
	if c.openAI {
		return c.modelsOpenAI(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/tags", nil)
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return nil, err
	}
	names := make([]string, len(tags.Models))
	for i, m := range tags.Models {
		names[i] = m.Name
	}
	return names, nil
}

// UseInstalled switches to a model that is already installed when the current
// one is not. It returns the model it switched to ("" = nothing changed: the
// current one exists, the server did not answer, or nothing is installed).
func (c *Client) UseInstalled(ctx context.Context) string {
	if c.openAI || c.HasModel(ctx, c.Model()) {
		return ""
	}
	names, err := c.Models(ctx)
	if err != nil || len(names) == 0 {
		return ""
	}
	c.SetModel(names[0])
	return names[0]
}

// Health checks that the server is up and that the model exists.
func (c *Client) Health(ctx context.Context) error {
	if c.openAI {
		return c.healthOpenAI(ctx)
	}
	if _, err := c.models(ctx); err != nil {
		return fmt.Errorf("ollama não está rodando em %s (abra o app do Ollama)", c.baseURL)
	}
	if model := c.Model(); !c.HasModel(ctx, model) {
		return fmt.Errorf("modelo %q não encontrado: rode 'ollama pull %s'", model, model)
	}
	return nil
}
