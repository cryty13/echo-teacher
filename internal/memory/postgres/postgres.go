// Package postgres keeps the teacher's memory in Postgres.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cryty13/echo-teacher/internal/memory"
)

// Store implements memory.Store on Postgres.
type Store struct {
	db *pgxpool.Pool
}

var _ memory.Store = (*Store)(nil)

// migrations run in order, once each (table memory_migrations). Never change
// one that has been published: add another.
var migrations = []string{
	// 1: lessons, their mistakes and words, and facts about the student
	`CREATE TABLE lessons (
		id         bigserial PRIMARY KEY,
		started_at timestamptz NOT NULL,
		ended_at   timestamptz NOT NULL,
		mode       text NOT NULL DEFAULT '',
		turns      integer NOT NULL DEFAULT 0,
		summary    text NOT NULL DEFAULT ''
	);
	CREATE TABLE lesson_mistakes (
		id          bigserial PRIMARY KEY,
		lesson_id   bigint NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
		wrong       text NOT NULL,
		correct     text NOT NULL,
		kind        text NOT NULL DEFAULT '',
		explanation text NOT NULL DEFAULT '',
		sentence    text NOT NULL DEFAULT '',
		created_at  timestamptz NOT NULL
	);
	CREATE INDEX lesson_mistakes_created ON lesson_mistakes (created_at);
	CREATE TABLE lesson_words (
		id          bigserial PRIMARY KEY,
		lesson_id   bigint NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
		word        text NOT NULL,
		translation text NOT NULL,
		created_at  timestamptz NOT NULL
	);
	CREATE TABLE student_facts (
		id         bigserial PRIMARY KEY,
		fact       text NOT NULL,
		created_at timestamptz NOT NULL DEFAULT now()
	);`,
	// 2: spaced repetition
	`CREATE TABLE review_items (
		id         bigserial PRIMARY KEY,
		kind       text NOT NULL,
		front      text NOT NULL,
		back       text NOT NULL,
		detail     text NOT NULL DEFAULT '',
		sentence   text NOT NULL DEFAULT '',
		created_at timestamptz NOT NULL,
		due_at     timestamptz NOT NULL,
		stage      integer NOT NULL DEFAULT 0,
		reviews    integer NOT NULL DEFAULT 0,
		lapses     integer NOT NULL DEFAULT 0
	);
	CREATE INDEX review_items_due ON review_items (due_at);`,
}

// Open connects and applies the migrations that are missing.
func Open(ctx context.Context, url string) (*Store, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("endereço do banco inválido: %w", err)
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("não consegui falar com o Postgres: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	conn, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	// A lock so two teachers starting together do not migrate at the same time.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(727002)`); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(727002)`) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS memory_migrations (
		version    integer PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("criando memory_migrations: %w", err)
	}
	var current int
	if err := conn.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM memory_migrations`).Scan(&current); err != nil {
		return err
	}
	for i := current; i < len(migrations); i++ {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, migrations[i]); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migração da memória %d: %w", i+1, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memory_migrations (version) VALUES ($1)`, i+1); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// SaveLesson implements memory.Store.
func (s *Store) SaveLesson(ctx context.Context, l memory.Lesson) (int64, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit

	var id int64
	err = tx.QueryRow(ctx,
		`INSERT INTO lessons (started_at, ended_at, mode, turns, summary) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		l.StartedAt, l.EndedAt, l.Mode, l.Turns, l.Summary).Scan(&id)
	if err != nil {
		return 0, err
	}
	for _, e := range l.Mistakes {
		if _, err := tx.Exec(ctx,
			`INSERT INTO lesson_mistakes (lesson_id, wrong, correct, kind, explanation, sentence, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, e.Wrong, e.Right, e.Kind, e.Explanation, e.Sentence, e.At); err != nil {
			return 0, err
		}
	}
	for _, w := range l.Words {
		if _, err := tx.Exec(ctx,
			`INSERT INTO lesson_words (lesson_id, word, translation, created_at) VALUES ($1, $2, $3, $4)`,
			id, w.Text, w.Translation, w.At); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit(ctx)
}

// Lessons implements memory.Store.
func (s *Store) Lessons(ctx context.Context, n int) ([]memory.Lesson, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, started_at, ended_at, mode, turns, summary FROM lessons ORDER BY ended_at DESC, id DESC LIMIT $1`, n)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (memory.Lesson, error) {
		var l memory.Lesson
		err := row.Scan(&l.ID, &l.StartedAt, &l.EndedAt, &l.Mode, &l.Turns, &l.Summary)
		return l, err
	})
}

// Mistakes implements memory.Store.
func (s *Store) Mistakes(ctx context.Context, since time.Time) ([]memory.Mistake, error) {
	rows, err := s.db.Query(ctx,
		`SELECT wrong, correct, kind, explanation, sentence, created_at FROM lesson_mistakes WHERE created_at >= $1 ORDER BY created_at, id`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (memory.Mistake, error) {
		var e memory.Mistake
		err := row.Scan(&e.Wrong, &e.Right, &e.Kind, &e.Explanation, &e.Sentence, &e.At)
		return e, err
	})
}

// Facts implements memory.Store.
func (s *Store) Facts(ctx context.Context) ([]memory.Fact, error) {
	rows, err := s.db.Query(ctx, `SELECT id, fact, created_at FROM student_facts ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (memory.Fact, error) {
		var f memory.Fact
		err := row.Scan(&f.ID, &f.Text, &f.At)
		return f, err
	})
}

// AddFacts implements memory.Store.
func (s *Store) AddFacts(ctx context.Context, facts []string) error {
	for _, f := range facts {
		if _, err := s.db.Exec(ctx, `INSERT INTO student_facts (fact) VALUES ($1)`, f); err != nil {
			return err
		}
	}
	return nil
}

// DeleteFact implements memory.Store.
func (s *Store) DeleteFact(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM student_facts WHERE id = $1`, id)
	return err
}

// Reviews implements memory.Store.
func (s *Store) Reviews(ctx context.Context) ([]memory.ReviewItem, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, kind, front, back, detail, sentence, created_at, due_at, stage, reviews, lapses FROM review_items ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (memory.ReviewItem, error) {
		var it memory.ReviewItem
		err := row.Scan(&it.ID, &it.Kind, &it.Front, &it.Back, &it.Detail, &it.Sentence, &it.CreatedAt, &it.DueAt, &it.Stage, &it.Reviews, &it.Lapses)
		return it, err
	})
}

// AddReviews implements memory.Store.
func (s *Store) AddReviews(ctx context.Context, items []memory.ReviewItem) error {
	for _, it := range items {
		if _, err := s.db.Exec(ctx,
			`INSERT INTO review_items (kind, front, back, detail, sentence, created_at, due_at, stage, reviews, lapses) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			it.Kind, it.Front, it.Back, it.Detail, it.Sentence, it.CreatedAt, it.DueAt, it.Stage, it.Reviews, it.Lapses); err != nil {
			return err
		}
	}
	return nil
}

// UpdateReview implements memory.Store.
func (s *Store) UpdateReview(ctx context.Context, it memory.ReviewItem) error {
	tag, err := s.db.Exec(ctx,
		`UPDATE review_items SET detail = $2, sentence = $3, due_at = $4, stage = $5, reviews = $6, lapses = $7 WHERE id = $1`,
		it.ID, it.Detail, it.Sentence, it.DueAt, it.Stage, it.Reviews, it.Lapses)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return memory.ErrNoReview
	}
	return nil
}

// Clear implements memory.Store.
func (s *Store) Clear(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `TRUNCATE lessons, lesson_mistakes, lesson_words, student_facts, review_items RESTART IDENTITY`)
	return err
}

// Close implements memory.Store.
func (s *Store) Close() error {
	s.db.Close()
	return nil
}
