package memory

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
)

type fakeLLM struct {
	reply string
	err   error
	asked []llm.Message
}

func (f *fakeLLM) ChatJSON(_ context.Context, msgs []llm.Message) (string, error) {
	f.asked = msgs
	return f.reply, f.err
}

func newMemory(t *testing.T, model *fakeLLM) (*Memory, *JSONStore) {
	t.Helper()
	store, err := OpenJSONStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(context.Background(), store, model)
	if err != nil {
		t.Fatal(err)
	}
	return m, store
}

func lesson(start time.Time) Record {
	return Record{
		StartedAt: start,
		Mode:      "conversa",
		Messages: []llm.Message{
			{Role: "assistant", Content: "Hi! How was your day?"},
			{Role: "user", Content: "Yesterday I go to the beach with my wife."},
			{Role: "assistant", Content: "Nice! Did you swim?"},
			{Role: "user", Content: "Yes. I work as a nurse, so I am tired."},
		},
		Mistakes: []Mistake{{Wrong: "go", Right: "went", Kind: "gramatica", Sentence: "Yesterday I went to the beach with my wife.", At: start.Add(time.Minute)}},
	}
}

func TestEndSavesLessonFactsAndBuildsContext(t *testing.T) {
	model := &fakeLLM{reply: `{"resumo":"Você contou da praia.","fatos":["The student works as a nurse.","The student is married."]}`}
	m, store := newMemory(t, model)
	if m.Context() != "" {
		t.Fatalf("empty memory should add nothing to the prompt, got %q", m.Context())
	}
	m.NoteWord("beach", "praia")
	m.NoteWord("Beach", "praia") // same word again

	start := time.Now().Add(-12 * time.Minute)
	rep, err := m.End(context.Background(), lesson(start))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Saved || rep.Turns != 2 || rep.Minutes != 12 || rep.Summary != "Você contou da praia." {
		t.Fatalf("report: %+v", rep)
	}
	if len(rep.Words) != 1 || len(rep.Mistakes) != 1 || len(rep.Review) != 1 {
		t.Fatalf("report lists: %+v", rep)
	}
	if !strings.Contains(model.asked[1].Content, "Student: Yesterday I go") {
		t.Fatalf("transcript sent to the model: %q", model.asked[1].Content)
	}

	ctx := m.Context()
	for _, want := range []string{"works as a nurse", "Você contou da praia.", `"go" → "went"`} {
		if !strings.Contains(ctx, want) {
			t.Errorf("prompt context lacks %q:\n%s", want, ctx)
		}
	}

	// It survives a restart.
	again, err := OpenJSONStore(strings.TrimSuffix(store.File(), "/memory.json"))
	if err != nil {
		t.Fatal(err)
	}
	m2, err := New(context.Background(), again, model)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Context() != ctx {
		t.Errorf("context after reopening differs:\n%s", m2.Context())
	}
}

func TestShortLessonIsNotKept(t *testing.T) {
	model := &fakeLLM{reply: `{"resumo":"x","fatos":[]}`}
	m, store := newMemory(t, model)
	rec := lesson(time.Now())
	rec.Messages = rec.Messages[:1] // only the teacher's greeting
	rep, err := m.End(context.Background(), rec)
	if err != nil || rep.Saved {
		t.Fatalf("saved=%v err=%v", rep.Saved, err)
	}
	if ls, _ := store.Lessons(context.Background(), 5); len(ls) != 0 {
		t.Fatalf("lesson was stored: %+v", ls)
	}
	if model.asked != nil {
		t.Error("the model should not be called for a lesson that is not kept")
	}
}

func TestLessonIsKeptWhenSummaryFails(t *testing.T) {
	m, store := newMemory(t, &fakeLLM{err: errors.New("ollama fora do ar")})
	rep, err := m.End(context.Background(), lesson(time.Now().Add(-time.Minute)))
	if err == nil {
		t.Error("the failure should be reported")
	}
	if !rep.Saved || rep.Summary != "" {
		t.Fatalf("report: %+v", rep)
	}
	if ls, _ := store.Lessons(context.Background(), 5); len(ls) != 1 {
		t.Fatalf("lessons: %+v", ls)
	}
	if !strings.Contains(m.Context(), `"go" → "went"`) {
		t.Errorf("mistakes should still be remembered:\n%s", m.Context())
	}
}

func TestFactsAreNotDuplicatedAndCanBeForgotten(t *testing.T) {
	model := &fakeLLM{reply: `{"resumo":"ok","fatos":["The student works as a nurse."]}`}
	m, _ := newMemory(t, model)
	ctx := context.Background()
	for range 2 {
		if _, err := m.End(ctx, lesson(time.Now().Add(-time.Minute))); err != nil {
			t.Fatal(err)
		}
	}
	o, err := m.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Facts) != 1 || len(o.Lessons) != 2 {
		t.Fatalf("overview: %d facts, %d lessons", len(o.Facts), len(o.Lessons))
	}
	if len(o.Mistakes) != 1 || o.Mistakes[0].Count != 2 {
		t.Fatalf("grouped mistakes: %+v", o.Mistakes)
	}
	if !strings.Contains(m.Context(), "(2 times)") {
		t.Errorf("repeated mistake not counted:\n%s", m.Context())
	}

	if err := m.DeleteFact(ctx, o.Facts[0].ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.Context(), "nurse") {
		t.Error("deleted fact is still in the prompt")
	}
	if err := m.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if m.Context() != "" {
		t.Errorf("after Clear the prompt should be empty, got:\n%s", m.Context())
	}
}

func TestOldestFactsGoWhenThereAreTooMany(t *testing.T) {
	m, store := newMemory(t, &fakeLLM{})
	ctx := context.Background()
	var many []string
	for i := range maxFacts {
		many = append(many, "The student likes thing number "+string(rune('A'+i%26))+string(rune('a'+i/26))+".")
	}
	if err := m.addFacts(ctx, many); err != nil {
		t.Fatal(err)
	}
	if err := m.addFacts(ctx, []string{"The student moved to Lisbon."}); err != nil {
		t.Fatal(err)
	}
	facts, _ := store.Facts(ctx)
	if len(facts) != maxFacts {
		t.Fatalf("want %d facts, got %d", maxFacts, len(facts))
	}
	if facts[len(facts)-1].Text != "The student moved to Lisbon." {
		t.Errorf("newest fact missing: %q", facts[len(facts)-1].Text)
	}
}

func TestGroupOrdersByCountThenRecency(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	got := group([]Mistake{
		{Wrong: "go", Right: "went", At: t0},
		{Wrong: "I have 20 years", Right: "I am 20 years old", At: t0.Add(time.Hour)},
		{Wrong: "Go.", Right: "went", At: t0.Add(2 * time.Hour)},
		{Wrong: "informations", Right: "information", At: t0.Add(3 * time.Hour)},
	}, 2)
	if len(got) != 2 || got[0].Right != "went" || got[0].Count != 2 || got[1].Right != "information" {
		t.Fatalf("group: %+v", got)
	}
}

func TestSpacedRepetition(t *testing.T) {
	model := &fakeLLM{reply: `{"resumo":"ok","fatos":[]}`}
	m, _ := newMemory(t, model)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }

	m.NoteWord("beach", "praia")
	if _, err := m.End(ctx, lesson(now.Add(-10*time.Minute))); err != nil {
		t.Fatal(err)
	}
	due, total, err := m.Due(ctx, false)
	if err != nil || len(due) != 0 || total != 2 {
		t.Fatalf("right after the lesson nothing is due: due=%d total=%d err=%v", len(due), total, err)
	}

	if early, _, _ := m.Due(ctx, true); len(early) != 2 {
		t.Fatalf("practising ahead should offer both items: %+v", early)
	}

	now = now.Add(25 * time.Hour) // next day
	due, _, _ = m.Due(ctx, false)
	if len(due) != 2 {
		t.Fatalf("next day both items are due, got %+v", due)
	}
	var mistake, word ReviewItem
	for _, it := range due {
		if it.Kind == ReviewMistake {
			mistake = it
		} else {
			word = it
		}
	}
	if mistake.Front != "go" || mistake.Back != "went" || word.Front != "praia" || word.Back != "beach" {
		t.Fatalf("items: %+v %+v", mistake, word)
	}

	// Remembered: 3 days, then 7. Forgotten: back to tomorrow.
	it, err := m.Grade(ctx, mistake.ID, true)
	if err != nil || it.Stage != 1 || it.DueAt.Sub(now) != 3*24*time.Hour {
		t.Fatalf("first success: %+v %v", it, err)
	}
	it, _ = m.Grade(ctx, mistake.ID, true)
	if it.Stage != 2 || it.DueAt.Sub(now) != 7*24*time.Hour {
		t.Fatalf("second success: %+v", it)
	}
	it, _ = m.Grade(ctx, word.ID, false)
	if it.Stage != 0 || it.Lapses != 1 || it.DueAt.Sub(now) != 24*time.Hour {
		t.Fatalf("forgotten: %+v", it)
	}
	if due, _, _ = m.Due(ctx, false); len(due) != 0 {
		t.Fatalf("everything was graded, nothing should be due: %+v", due)
	}
	if _, err := m.Grade(ctx, 9999, true); !errors.Is(err, ErrNoReview) {
		t.Fatalf("unknown item: %v", err)
	}

	// Making the same mistake again restarts its schedule instead of duplicating it.
	if _, err := m.End(ctx, lesson(now.Add(-5*time.Minute))); err != nil {
		t.Fatal(err)
	}
	_, total, _ = m.Due(ctx, false)
	if total != 2 {
		t.Fatalf("items should not be duplicated, total=%d", total)
	}
	now = now.Add(25 * time.Hour)
	due, _, _ = m.Due(ctx, false)
	if len(due) != 2 {
		t.Fatalf("the repeated mistake should be due again tomorrow: %+v", due)
	}

	// The last gap is the ceiling.
	for range 10 {
		it, _ = m.Grade(ctx, mistake.ID, true)
	}
	if it.Stage != len(reviewGaps)-1 || it.DueAt.Sub(now) != reviewGaps[len(reviewGaps)-1] {
		t.Fatalf("ceiling: %+v", it)
	}
}

func TestProgress(t *testing.T) {
	m, store := newMemory(t, &fakeLLM{})
	ctx := context.Background()
	// Wednesday 9 December 2026, 10:00.
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }

	save := func(end time.Time, minutes, turns int, mistakes ...Mistake) {
		t.Helper()
		if _, err := store.SaveLesson(ctx, Lesson{StartedAt: end.Add(-time.Duration(minutes) * time.Minute), EndedAt: end, Turns: turns, Mistakes: mistakes}); err != nil {
			t.Fatal(err)
		}
	}
	gram := func(at time.Time) Mistake { return Mistake{Wrong: "go", Right: "went", Kind: "gramatica", At: at} }
	save(now.Add(-1*time.Hour), 10, 6, gram(now.Add(-time.Hour)))                                                               // today (this week)
	save(now.AddDate(0, 0, -1), 20, 8, gram(now.AddDate(0, 0, -1)), Mistake{Wrong: "a", Right: "b", At: now.AddDate(0, 0, -1)}) // yesterday (this week)
	save(now.AddDate(0, 0, -2), 5, 2)                                                                                           // Monday (this week)
	save(now.AddDate(0, 0, -4), 15, 4)                                                                                          // Saturday (last week): breaks the streak
	save(now.AddDate(0, 0, -100), 30, 10, gram(now.AddDate(0, 0, -100)))                                                        // too old for the chart

	p, err := m.Progress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Lessons != 5 || p.Minutes != 80 || p.Turns != 30 || p.Mistakes != 4 {
		t.Fatalf("totals: %+v", p)
	}
	if p.Streak != 3 {
		t.Fatalf("streak: want 3 (Mon, Tue, Wed), got %d", p.Streak)
	}
	if len(p.Weeks) != 8 {
		t.Fatalf("weeks: %d", len(p.Weeks))
	}
	this, last := p.Weeks[7], p.Weeks[6]
	if this.Start != time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) || this.Lessons != 3 || this.Minutes != 35 || this.Mistakes != 3 {
		t.Fatalf("this week: %+v", this)
	}
	if last.Lessons != 1 || last.Minutes != 15 || last.Mistakes != 0 {
		t.Fatalf("last week: %+v", last)
	}
	if p.Kinds["gramatica"] != 2 || p.Kinds["outros"] != 1 {
		t.Fatalf("kinds: %+v", p.Kinds)
	}
}

func TestStreakCountsFromYesterdayWhenTodayIsEmpty(t *testing.T) {
	m, store := newMemory(t, &fakeLLM{})
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	for _, back := range []int{1, 2} {
		end := now.AddDate(0, 0, -back)
		if _, err := store.SaveLesson(ctx, Lesson{StartedAt: end.Add(-5 * time.Minute), EndedAt: end, Turns: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if p, _ := m.Progress(ctx); p.Streak != 2 {
		t.Fatalf("streak: %d", p.Streak)
	}
}

func TestContextListsRecentLessonsAsCovered(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	lessons := []Lesson{
		{EndedAt: now.Add(-2 * time.Hour), Summary: "Você falou de comida e pizza."},
		{EndedAt: now.Add(-26 * time.Hour), Summary: "Você contou da viagem."},
		{EndedAt: now.Add(-80 * time.Hour)}, // no summary: left out
	}
	got := buildContext(nil, lessons, nil, now)
	for _, want := range []string{"ALREADY covered", "- earlier today: Você falou de comida e pizza.", "- yesterday: Você contou da viagem.", "fresh topic"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "3 days ago") {
		t.Errorf("a lesson without a summary should not be listed:\n%s", got)
	}
}
