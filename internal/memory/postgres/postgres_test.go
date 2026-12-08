package postgres

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cryty13/echo-teacher/internal/memory"
)

// Runs only when PROFESSOR_TEST_PG points at a Postgres, for example:
//
//	PROFESSOR_TEST_PG=postgres://postgres@127.0.0.1:5432/postgres go test ./internal/memory/postgres
//
// Each test gets a fresh database, dropped at the end.
func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("PROFESSOR_TEST_PG")
	if dsn == "" {
		t.Skip("PROFESSOR_TEST_PG is empty: skipping the Postgres tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("PROFESSOR_TEST_PG: %v", err)
	}
	name := fmt.Sprintf("test_memory_%d_%d", time.Now().UnixNano(), rand.IntN(1000))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	s, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestMemoryStore(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	start := time.Now().Add(-10 * time.Minute).Truncate(time.Millisecond)

	id, err := s.SaveLesson(ctx, memory.Lesson{
		StartedAt: start, EndedAt: start.Add(10 * time.Minute), Mode: "conversa", Turns: 4, Summary: "Você contou da praia.",
		Mistakes: []memory.Mistake{{Wrong: "go", Right: "went", Kind: "gramatica", Sentence: "I went.", At: start.Add(time.Minute)}},
		Words:    []memory.Word{{Text: "beach", Translation: "praia", At: start.Add(2 * time.Minute)}},
	})
	if err != nil || id == 0 {
		t.Fatalf("SaveLesson: id=%d err=%v", id, err)
	}
	if _, err := s.SaveLesson(ctx, memory.Lesson{StartedAt: start.Add(time.Hour), EndedAt: start.Add(2 * time.Hour), Turns: 2}); err != nil {
		t.Fatal(err)
	}

	lessons, err := s.Lessons(ctx, 1)
	if err != nil || len(lessons) != 1 || lessons[0].Turns != 2 {
		t.Fatalf("Lessons should return the newest first: %+v %v", lessons, err)
	}
	mistakes, err := s.Mistakes(ctx, start)
	if err != nil || len(mistakes) != 1 || mistakes[0].Right != "went" || !mistakes[0].At.Equal(start.Add(time.Minute)) {
		t.Fatalf("Mistakes: %+v %v", mistakes, err)
	}
	if old, _ := s.Mistakes(ctx, start.Add(time.Hour)); len(old) != 0 {
		t.Fatalf("Mistakes should respect the time window: %+v", old)
	}

	if err := s.AddFacts(ctx, []string{"The student works as a nurse.", "The student is married."}); err != nil {
		t.Fatal(err)
	}
	facts, err := s.Facts(ctx)
	if err != nil || len(facts) != 2 {
		t.Fatalf("Facts: %+v %v", facts, err)
	}
	if err := s.DeleteFact(ctx, facts[0].ID); err != nil {
		t.Fatal(err)
	}
	if facts, _ = s.Facts(ctx); len(facts) != 1 || facts[0].Text != "The student is married." {
		t.Fatalf("after DeleteFact: %+v", facts)
	}

	// Spaced repetition items.
	due := start.Add(24 * time.Hour)
	if err := s.AddReviews(ctx, []memory.ReviewItem{{Kind: memory.ReviewMistake, Front: "go", Back: "went", CreatedAt: start, DueAt: due}}); err != nil {
		t.Fatal(err)
	}
	items, err := s.Reviews(ctx)
	if err != nil || len(items) != 1 || items[0].ID == 0 || !items[0].DueAt.Equal(due) {
		t.Fatalf("Reviews: %+v %v", items, err)
	}
	items[0].Stage, items[0].Reviews, items[0].DueAt = 2, 1, due.Add(72*time.Hour)
	if err := s.UpdateReview(ctx, items[0]); err != nil {
		t.Fatal(err)
	}
	if items, _ = s.Reviews(ctx); items[0].Stage != 2 || !items[0].DueAt.Equal(due.Add(72*time.Hour)) {
		t.Fatalf("after UpdateReview: %+v", items)
	}
	if err := s.UpdateReview(ctx, memory.ReviewItem{ID: 9999}); err == nil {
		t.Fatal("updating a missing item should fail")
	}

	// Opening again must not run the migrations twice.
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	if err := s.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	lessons, _ = s.Lessons(ctx, 5)
	facts, _ = s.Facts(ctx)
	if len(lessons) != 0 || len(facts) != 0 {
		t.Fatalf("after Clear: %d lessons, %d facts", len(lessons), len(facts))
	}
}

// The whole memory, with summary and prompt text, over a real Postgres.
func TestMemoryOverPostgres(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	m, err := memory.New(ctx, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Context() != "" {
		t.Fatalf("empty memory: %q", m.Context())
	}
}
