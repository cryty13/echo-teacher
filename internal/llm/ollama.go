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

// Message é uma mensagem do chat.
type Message struct {
	Role    string `json:"role"` // system, user, assistant
	Content string `json:"content"`
}

// Client conversa com o Ollama.
type Client struct {
	baseURL   string
	modelMu   sync.RWMutex
	model     string // read with Model(): it can be switched while running
	apiKey    string // OpenAI-compatible servers only
	openAI    bool   // speak the OpenAI chat API instead of Ollama's
	http      *http.Client
	numCtx    int    // janela de contexto (tokens); 0 = padrão do Ollama
	keepAlive string // quanto tempo o modelo fica na memória depois do último uso
	limit     int    // máximo de tokens por resposta da conversa (0 = sem limite)
}

// WithLimit corta respostas longas demais da conversa (num_predict). As
// instruções pedem 3 frases curtas; o limite garante, mesmo se o modelo esquecer.
func (c *Client) WithLimit(tokens int) *Client {
	c.limit = tokens
	return c
}

// New cria o cliente.
func New(baseURL, model string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), model: model, http: &http.Client{}}
}

// WithMemory define a janela de contexto (num_ctx) e por quanto tempo o Ollama
// mantém o modelo carregado (keep_alive: "60m", "2h", "-1" = para sempre).
//
// Todas as chamadas usam o mesmo num_ctx: se ele mudar de uma chamada para
// outra, o Ollama recarrega o modelo (vários segundos).
func (c *Client) WithMemory(numCtx int, keepAlive string) *Client {
	c.numCtx, c.keepAlive = numCtx, keepAlive
	return c
}

// NumCtx devolve a janela de contexto configurada.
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

// Warm carrega o modelo na memória (com a janela de contexto certa), para a
// primeira resposta não esperar o carregamento.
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

// Unload tira o modelo da memória na hora (keep_alive 0).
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

// Model devolve o nome do modelo em uso.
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

// Chat devolve a resposta inteira de uma vez.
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

// ChatJSON pede a resposta em JSON (o Ollama garante que a saída é um JSON válido).
func (c *Client) ChatJSON(ctx context.Context, msgs []Message) (string, error) {
	resp, err := c.post(ctx, chatRequest{
		Model: c.Model(), Messages: msgs, Stream: false, Format: "json",
		// Teto de tamanho: no modo JSON o modelo às vezes fica gerando espaços
		// em branco sem parar até encher o contexto (minutos ocupando uma vaga
		// do Ollama, e a resposta do professor esperando na fila).
		Options: map[string]any{"temperature": 0.2, "num_predict": MaxTokensJSON},
	})
	if err != nil {
		return "", err
	}
	return c.whole(resp)
}

// MaxTokensJSON é o tamanho máximo de uma resposta em JSON (correção,
// guardrail, tradução, resumo). Sobra para todos; corta só o que desandou.
const MaxTokensJSON = 800

// Stream chama onDelta a cada pedaço da resposta e devolve o texto completo.
// Se o contexto for cancelado, devolve o que chegou até ali e o erro do contexto.
func (c *Client) Stream(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	var extra map[string]any
	if c.limit > 0 {
		extra = map[string]any{"num_predict": c.limit}
	}
	return c.stream(ctx, msgs, extra, onDelta)
}

// StreamFree é o Stream sem o limite das respostas da conversa, com a
// temperatura e o máximo de tokens escolhidos por quem chama (para textos
// que não são a fala do professor, como as sugestões de resposta).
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

// Embedder gera embeddings (vetores de significado) com um modelo do Ollama.
type Embedder struct {
	c     *Client
	model string
}

// NewEmbedder usa o mesmo Ollama do chat, com outro modelo (ex.: nomic-embed-text).
func (c *Client) NewEmbedder(model string) *Embedder { return &Embedder{c: c, model: model} }

// Model devolve o modelo de embeddings.
func (e *Embedder) Model() string { return e.model }

// Embed devolve um vetor para cada texto.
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

// HasModel diz se um modelo já foi baixado no Ollama.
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

// Health confere se o Ollama está no ar e se o modelo foi baixado.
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
