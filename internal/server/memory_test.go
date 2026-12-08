package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/memory"
	"github.com/cryty13/echo-teacher/internal/tutor"
)

type fakeSummarizer struct{}

func (fakeSummarizer) ChatJSON(context.Context, []llm.Message) (string, error) {
	return `{"resumo":"Você falou do seu dia.","fatos":["The student works as a nurse."]}`, nil
}

func serverWithMemory(t *testing.T) (*httptest.Server, *memory.Memory) {
	t.Helper()
	store, err := memory.OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mem, err := memory.New(context.Background(), store, fakeSummarizer{})
	if err != nil {
		t.Fatal(err)
	}
	tu := tutor.New(fakeLLM{}, fakeSTT{}, tutor.Options{Threshold: .5, Memory: mem})
	srv := New(tu, fakeVoice{}, 10*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).WithMemory(mem)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.waitPending(5 * time.Second)
	})
	return ts, mem
}

func TestEndLessonSendsReportAndRemembers(t *testing.T) {
	ts, mem := serverWithMemory(t)
	c := connect(t, ts, "")

	ready := c.readUntil("ready")
	if !ready[len(ready)-1].msg.Memory {
		t.Fatal("ready should say the memory is on")
	}
	c.readUntil("done") // greeting

	for _, text := range []string{"I work as a nurse", "Yesterday I go to the beach"} {
		c.json(map[string]any{"type": "text", "text": text})
		c.readUntil("done")
	}
	c.json(map[string]any{"type": "end_lesson"})
	got := c.readUntil("lesson_report")
	rep := got[len(got)-1].msg.Report
	if rep == nil || !rep.Saved || rep.Turns != 2 || rep.Summary != "Você falou do seu dia." {
		t.Fatalf("report: %+v", rep)
	}
	if !strings.Contains(mem.Context(), "works as a nurse") {
		t.Fatalf("the fact should be in the next lesson's prompt:\n%s", mem.Context())
	}

	// The corrected mistake is scheduled for review (due tomorrow, so nothing is due now).
	resp0, err := http.Get(ts.URL + "/api/memory/reviews")
	if err != nil {
		t.Fatal(err)
	}
	var rv struct {
		Due   []memory.ReviewItem `json:"due"`
		Total int                 `json:"total"`
	}
	if err := json.NewDecoder(resp0.Body).Decode(&rv); err != nil {
		t.Fatal(err)
	}
	resp0.Body.Close()
	if len(rv.Due) != 0 || rv.Total != len(rep.Mistakes) {
		t.Fatalf("reviews: due=%d total=%d, mistakes in the report=%d", len(rv.Due), rv.Total, len(rep.Mistakes))
	}
	bad, err := http.Post(ts.URL+"/api/memory/reviews/9999", "application/json", strings.NewReader(`{"remembered":true}`))
	if err != nil || bad.StatusCode != http.StatusNotFound {
		t.Fatalf("grading a missing item: %v %v", bad, err)
	}
	bad.Body.Close()

	prog, err := http.Get(ts.URL + "/api/memory/progress")
	if err != nil {
		t.Fatal(err)
	}
	var pr memory.Progress
	if err := json.NewDecoder(prog.Body).Decode(&pr); err != nil {
		t.Fatal(err)
	}
	prog.Body.Close()
	if pr.Lessons != 1 || pr.Turns != 2 || pr.Streak != 1 || len(pr.Weeks) != 8 {
		t.Fatalf("progress: %+v", pr)
	}

	// The student can see and erase what is kept.
	resp, err := http.Get(ts.URL + "/api/memory")
	if err != nil {
		t.Fatal(err)
	}
	var o struct {
		Enabled bool             `json:"enabled"`
		Facts   []memory.Fact    `json:"facts"`
		Lessons []memory.Lesson  `json:"lessons"`
		Mistake []memory.Mistake `json:"mistakes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&o); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !o.Enabled || len(o.Facts) != 1 || len(o.Lessons) != 1 {
		t.Fatalf("overview: %+v", o)
	}
	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/memory", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("erase: %v %v", resp, err)
	}
	resp.Body.Close()
	if mem.Context() != "" {
		t.Fatalf("after erasing, nothing should be remembered:\n%s", mem.Context())
	}
}

func TestClosingThePageKeepsTheLesson(t *testing.T) {
	ts, mem := serverWithMemory(t)
	c := connect(t, ts, "")
	c.readUntil("done")
	for _, text := range []string{"Hello teacher", "I like coffee"} {
		c.json(map[string]any{"type": "text", "text": text})
		c.readUntil("done")
	}
	c.nc.Close()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if o, _ := mem.Overview(context.Background()); len(o.Lessons) == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the lesson was not stored after the page closed")
}

func TestMemoryOffAnswersDisabled(t *testing.T) {
	ts := newServer(t, 0)
	resp, err := http.Get(ts.URL + "/api/memory")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"enabled":false`) {
		t.Fatalf("got %s", b)
	}
}
