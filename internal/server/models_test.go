package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cryty13/echo-teacher/internal/tutor"
)

type fakeModels struct {
	mu      sync.Mutex
	current string
	warmed  int
}

func (f *fakeModels) Model() string { f.mu.Lock(); defer f.mu.Unlock(); return f.current }
func (f *fakeModels) SetModel(n string) {
	f.mu.Lock()
	f.current = n
	f.mu.Unlock()
}
func (f *fakeModels) Models(context.Context) ([]string, error) {
	return []string{"llama3.1:8b", "qwen2.5:7b"}, nil
}
func (f *fakeModels) Provider() string { return "Ollama" }
func (f *fakeModels) Remote() bool     { return false }
func (f *fakeModels) Warm(context.Context) error {
	f.mu.Lock()
	f.warmed++
	f.mu.Unlock()
	return nil
}

func TestListAndSwitchModel(t *testing.T) {
	models := &fakeModels{current: "llama3.1:8b"}
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithModels(models)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Get(ts.URL + "/api/models")
	if err != nil {
		t.Fatal(err)
	}
	var got modelsReply
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got.Current != "llama3.1:8b" || len(got.Models) != 2 || got.Remote || got.Provider != "Ollama" {
		t.Fatalf("list: %+v", got)
	}

	put := func(model string) *http.Response {
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/model", strings.NewReader(`{"model":"`+model+`"}`))
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r
	}
	if r := put("does-not-exist"); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown model: %s", r.Status)
	}
	if r := put("qwen2.5:7b"); r.StatusCode != http.StatusOK {
		t.Fatalf("switch: %s", r.Status)
	}
	srv.waitPending(5 * time.Second)
	if models.Model() != "qwen2.5:7b" || models.warmed != 1 {
		t.Fatalf("after the switch: model=%q warmed=%d", models.Model(), models.warmed)
	}
}

func TestLevelChangesThePrompt(t *testing.T) {
	ts := newServer(t, 0)
	c := connect(t, ts, "")
	c.readUntil("done")
	c.json(map[string]any{"type": "settings", "level": "beginner"})
	c.readUntil("settings")
	c.json(map[string]any{"type": "settings", "level": "nonsense"})
	if got := c.readUntil("error"); !strings.Contains(got[len(got)-1].msg.Message, "nível desconhecido") {
		t.Fatalf("unknown level: %+v", got[len(got)-1].msg)
	}
}
