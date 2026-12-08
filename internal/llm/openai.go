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
	"net/url"
	"strings"
	"time"
)

// NewOpenAI creates a client for a server that speaks the OpenAI chat API
// (OpenAI, Groq, OpenRouter, LM Studio, vLLM...). baseURL is the API root, for
// example https://api.openai.com/v1. With such a server the text of the
// conversation leaves this machine; the audio never does.
func NewOpenAI(baseURL, apiKey, model string) *Client {
	c := New(baseURL, model)
	c.openAI, c.apiKey = true, apiKey
	return c
}

// Remote says whether the conversation is sent to a server other than the
// local Ollama.
func (c *Client) Remote() bool { return c.openAI }

// Provider names where the model runs, for the page: "Ollama" or the host of
// the API.
func (c *Client) Provider() string {
	if !c.openAI {
		return "Ollama"
	}
	if u, err := url.Parse(c.baseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return c.baseURL
}

type openAIRequest struct {
	Model          string            `json:"model"`
	Messages       []Message         `json:"messages"`
	Stream         bool              `json:"stream,omitempty"`
	Temperature    *float64          `json:"temperature,omitempty"`
	MaxTokens      int               `json:"max_tokens,omitempty"`
	ResponseFormat map[string]string `json:"response_format,omitempty"`
}

type openAIResponse struct {
	Choices []struct {
		Message Message `json:"message"`
		Delta   Message `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) authorize(r *http.Request) {
	if c.apiKey != "" {
		r.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
}

// postOpenAI sends the same request the Ollama path builds, translated.
func (c *Client) postOpenAI(ctx context.Context, req chatRequest) (*http.Response, error) {
	out := openAIRequest{Model: req.Model, Messages: req.Messages, Stream: req.Stream}
	if t, ok := req.Options["temperature"].(float64); ok {
		out.Temperature = &t
	}
	if n, ok := req.Options["num_predict"].(int); ok {
		out.MaxTokens = n
	}
	if req.Format == "json" {
		out.ResponseFormat = map[string]string{"type": "json_object"}
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	c.authorize(r)
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, fmt.Errorf("%s não respondeu: %w", c.Provider(), err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return nil, fmt.Errorf("%s: %s: %s", c.Provider(), resp.Status, apiErrorText(b))
	}
	return resp, nil
}

// apiErrorText pulls the message out of {"error":{"message":"..."}} when it is there.
func apiErrorText(b []byte) string {
	var r openAIResponse
	if json.Unmarshal(b, &r) == nil && r.Error != nil && r.Error.Message != "" {
		return r.Error.Message
	}
	return strings.TrimSpace(string(b))
}

func wholeOpenAI(body io.Reader) (string, error) {
	var r openAIResponse
	if err := json.NewDecoder(body).Decode(&r); err != nil {
		return "", err
	}
	if r.Error != nil {
		return "", errors.New(r.Error.Message)
	}
	if len(r.Choices) == 0 {
		return "", errors.New("resposta sem conteúdo")
	}
	return strings.TrimSpace(r.Choices[0].Message.Content), nil
}

// streamOpenAI reads server-sent events: "data: {json}" lines, then "data: [DONE]".
func streamOpenAI(ctx context.Context, body io.Reader, onDelta func(string)) (string, error) {
	var full strings.Builder
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var ch openAIResponse
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil {
			return full.String(), errors.New(ch.Error.Message)
		}
		if len(ch.Choices) > 0 && ch.Choices[0].Delta.Content != "" {
			full.WriteString(ch.Choices[0].Delta.Content)
			onDelta(ch.Choices[0].Delta.Content)
		}
	}
	if err := ctx.Err(); err != nil {
		return full.String(), err
	}
	return full.String(), sc.Err()
}

func (c *Client) modelsOpenAI(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	c.authorize(r)
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return nil, &statusError{code: resp.StatusCode, text: apiErrorText(b)}
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	names := make([]string, len(out.Data))
	for i, m := range out.Data {
		names[i] = m.ID
	}
	return names, nil
}

type statusError struct {
	code int
	text string
}

func (e *statusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.code, e.text) }

// healthOpenAI checks that the server answers and accepts the key. Servers
// that do not list their models are fine: the first request will tell.
func (c *Client) healthOpenAI(ctx context.Context) error {
	if c.Model() == "" {
		return errors.New("com -api-url é preciso dizer o modelo: -model nome-do-modelo")
	}
	_, err := c.modelsOpenAI(ctx)
	var se *statusError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &se) && (se.code == http.StatusUnauthorized || se.code == http.StatusForbidden):
		return fmt.Errorf("%s recusou a chave da API (confira -api-key ou a variável ECHO_API_KEY): %s", c.Provider(), se.text)
	case errors.As(err, &se):
		return nil
	default:
		return fmt.Errorf("%s não respondeu em %s: %w", c.Provider(), c.baseURL, err)
	}
}
