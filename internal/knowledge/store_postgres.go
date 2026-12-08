package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore keeps the knowledge in Postgres, with the vectors in the
// pgvector extension. The search (cosine distance) runs inside the database, with
// one HNSW index per vector size.
type PostgresStore struct {
	db *pgxpool.Pool
}

// migrations are applied in order, once each (table schema_migrations).
// Never change a migration that has been published: add another.
var migrations = []string{
	// 1: knowledge (profile, tuning and model live in "meta")
	`CREATE EXTENSION IF NOT EXISTS vector;
	CREATE TABLE IF NOT EXISTS meta (
		chave text PRIMARY KEY,
		valor jsonb NOT NULL
	);
	CREATE TABLE IF NOT EXISTS materiais (
		id       text PRIMARY KEY,
		nome     text NOT NULL,
		arquivo  text NOT NULL DEFAULT '',
		hash     text NOT NULL UNIQUE,
		resumo   text NOT NULL DEFAULT '',
		palavras text[] NOT NULL DEFAULT '{}',
		trechos  integer NOT NULL DEFAULT 0,
		criado   timestamptz NOT NULL DEFAULT now()
	);
	CREATE TABLE IF NOT EXISTS trechos (
		id          bigserial PRIMARY KEY,
		material_id text NOT NULL REFERENCES materiais(id) ON DELETE CASCADE,
		ordem       integer NOT NULL,
		texto       text NOT NULL,
		vetor       vector NOT NULL
	);
	CREATE INDEX IF NOT EXISTS trechos_material ON trechos (material_id);`,
}

// OpenPostgresStore connects (e.g. postgres://professor:senha@db:5432/professor)
// and applies the migrations that are missing.
func OpenPostgresStore(ctx context.Context, url string) (*PostgresStore, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("endereço do banco inválido: %w", err)
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("não consegui falar com o Postgres: %w", err)
	}
	a := &PostgresStore{db: db}
	if err := a.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *PostgresStore) migrate(ctx context.Context) error {
	conn, err := a.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	// A lock so two teachers starting together do not migrate at the same time.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(727001)`); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(727001)`) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		versao   integer PRIMARY KEY,
		aplicada timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("criando schema_migrations: %w", err)
	}
	var current int
	if err := conn.QueryRow(ctx, `SELECT coalesce(max(versao), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	for i := current; i < len(migrations); i++ {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, migrations[i]); err != nil {
			_ = tx.Rollback(ctx)
			if strings.Contains(err.Error(), `extension "vector"`) {
				return fmt.Errorf("o Postgres não tem a extensão pgvector (use a imagem pgvector/pgvector): %w", err)
			}
			return fmt.Errorf("migração %d: %w", i+1, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (versao) VALUES ($1)`, i+1); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (a *PostgresStore) Load(ctx context.Context) (State, error) {
	var e State
	rows, err := a.db.Query(ctx, `SELECT chave, valor FROM meta WHERE chave IN ('modelo', 'perfil', 'ajustes')`)
	if err != nil {
		return e, err
	}
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return e, err
		}
		var dest any
		switch key {
		case "modelo":
			dest = &e.Model
		case "perfil":
			dest = &e.Profile
		case "ajustes":
			dest = &e.Tuning
		}
		if err := json.Unmarshal(value, dest); err != nil {
			rows.Close()
			return e, fmt.Errorf("meta %q corrompido: %w", key, err)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return e, err
	}

	rows, err = a.db.Query(ctx, `SELECT id, nome, arquivo, hash, resumo, palavras, trechos, criado FROM materiais ORDER BY criado`)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	for rows.Next() {
		var m Material
		if err := rows.Scan(&m.ID, &m.Name, &m.File, &m.Hash, &m.Summary, &m.Words, &m.Chunks, &m.CreatedAt); err != nil {
			return e, err
		}
		e.Materials = append(e.Materials, m)
	}
	return e, rows.Err()
}

// executor is what a transaction and the pool have in common.
type executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func saveMeta(ctx context.Context, q executor, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO meta (chave, valor) VALUES ($1, $2)
		ON CONFLICT (chave) DO UPDATE SET valor = excluded.valor`, key, b)
	return err
}

func (a *PostgresStore) SwitchModel(ctx context.Context, model string) error {
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM materiais`); err != nil { // chunks go along (cascade)
			return err
		}
		return saveMeta(ctx, tx, "modelo", model)
	})
}

func (a *PostgresStore) SaveProfile(ctx context.Context, p Profile) error {
	return saveMeta(ctx, a.db, "perfil", p)
}

func (a *PostgresStore) SaveTuning(ctx context.Context, aj Tuning) error {
	return saveMeta(ctx, a.db, "ajustes", aj)
}

func (a *PostgresStore) AddMaterial(ctx context.Context, m Material, chunks []Chunk) error {
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		// Postgres refuses the null character (0x00) in text: clean everything first.
		m.Name, m.File, m.Summary = StripControl(m.Name), StripControl(m.File), StripControl(m.Summary)
		wordList := make([]string, 0, len(m.Words))
		for _, p := range m.Words {
			if p = strings.TrimSpace(StripControl(p)); p != "" {
				wordList = append(wordList, p)
			}
		}
		m.Words = wordList
		if _, err := tx.Exec(ctx, `INSERT INTO materiais (id, nome, arquivo, hash, resumo, palavras, trechos, criado)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			m.ID, m.Name, m.File, m.Hash, m.Summary, m.Words, m.Chunks, m.CreatedAt); err != nil {
			return err
		}
		var batch pgx.Batch
		for _, t := range chunks {
			batch.Queue(`INSERT INTO trechos (material_id, ordem, texto, vetor) VALUES ($1, $2, $3, $4::vector)`,
				m.ID, t.Order, StripControl(t.Text), vectorText(t.Vector))
		}
		return tx.SendBatch(ctx, &batch).Close()
	})
	if err != nil || len(chunks) == 0 {
		return err
	}
	return a.ensureIndex(ctx, len(chunks[0].Vector))
}

// ensureIndex creates the HNSW index for the vector size of the current model
// (pgvector only indexes fixed-size vectors; the search uses the same cast).
func (a *PostgresStore) ensureIndex(ctx context.Context, dim int) error {
	if dim <= 0 || dim > 2000 {
		return nil // pgvector's HNSW goes up to 2000 dimensions; above that the search is exact
	}
	_, err := a.db.Exec(ctx, fmt.Sprintf(
		`CREATE INDEX IF NOT EXISTS trechos_vetor_%d ON trechos USING hnsw ((vetor::vector(%d)) vector_cosine_ops)`, dim, dim))
	return err
}

func (a *PostgresStore) RemoveMaterial(ctx context.Context, id string) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM materiais WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return os.ErrNotExist
	}
	return nil
}

func (a *PostgresStore) Candidates(ctx context.Context, vector []float32, n int) ([]Candidate, error) {
	dim := len(vector)
	if dim == 0 {
		return nil, nil
	}
	// The cast to vector(dim) is what lets Postgres use the HNSW index.
	q := fmt.Sprintf(`SELECT material_id, ordem, texto, 1 - ((vetor::vector(%[1]d)) <=> $1::vector(%[1]d)) AS score
		FROM trechos
		ORDER BY (vetor::vector(%[1]d)) <=> $1::vector(%[1]d)
		LIMIT $2`, dim)
	rows, err := a.db.Query(ctx, q, vectorText(vector), n)
	if err != nil {
		if strings.Contains(err.Error(), "expected") && strings.Contains(err.Error(), "dimensions") {
			return nil, errors.New("os vetores guardados são de outro tamanho: troque o modelo de embeddings ou reindexe")
		}
		return nil, err
	}
	defer rows.Close()
	var out []Candidate
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(&c.Material, &c.Order, &c.Text, &c.Score); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (a *PostgresStore) Chunks(ctx context.Context) ([]Chunk, error) {
	rows, err := a.db.Query(ctx, `SELECT material_id, ordem, texto, vetor::text FROM trechos ORDER BY material_id, ordem`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Chunk
	for rows.Next() {
		var t Chunk
		var v string
		if err := rows.Scan(&t.Material, &t.Order, &t.Text, &v); err != nil {
			return nil, err
		}
		if t.Vector, err = parseVector(v); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (a *PostgresStore) Close() error {
	a.db.Close()
	return nil
}

// vectorText writes in pgvector's format: [0.1,0.2,0.3]
func vectorText(v []float32) string {
	var sb strings.Builder
	sb.Grow(len(v) * 10)
	sb.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.FormatFloat(float64(x), 'g', -1, 32))
	}
	sb.WriteByte(']')
	return sb.String()
}

func parseVector(s string) ([]float32, error) {
	s = strings.Trim(strings.TrimSpace(s), "[]")
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	out := make([]float32, len(parts))
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
		if err != nil {
			return nil, fmt.Errorf("vetor inválido: %w", err)
		}
		out[i] = float32(f)
	}
	return out, nil
}
