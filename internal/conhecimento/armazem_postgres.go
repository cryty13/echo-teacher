package conhecimento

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

// ArmazemPostgres guarda o conhecimento no Postgres, com os vetores na
// extensão pgvector. A busca (distância de cosseno) roda dentro do banco, com
// um índice HNSW por tamanho de vetor.
type ArmazemPostgres struct {
	db *pgxpool.Pool
}

// migracoes são aplicadas em ordem, uma vez cada (tabela schema_migrations).
// Nunca mude uma migração que já foi publicada: acrescente outra.
var migracoes = []string{
	// 1: conhecimento (perfil, ajustes e modelo ficam em "meta")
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

// AbrirArmazemPostgres conecta (ex.: postgres://professor:senha@db:5432/professor)
// e aplica as migrações que faltam.
func AbrirArmazemPostgres(ctx context.Context, url string) (*ArmazemPostgres, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("endereço do banco inválido: %w", err)
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("não consegui falar com o Postgres: %w", err)
	}
	a := &ArmazemPostgres{db: db}
	if err := a.migrar(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *ArmazemPostgres) migrar(ctx context.Context) error {
	conn, err := a.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	// Trava para dois professores subindo juntos não migrarem ao mesmo tempo.
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(727001)`); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(727001)`) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		versao   integer PRIMARY KEY,
		aplicada timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("criando schema_migrations: %w", err)
	}
	var atual int
	if err := conn.QueryRow(ctx, `SELECT coalesce(max(versao), 0) FROM schema_migrations`).Scan(&atual); err != nil {
		return err
	}
	for i := atual; i < len(migracoes); i++ {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, migracoes[i]); err != nil {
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

func (a *ArmazemPostgres) Carregar(ctx context.Context) (Estado, error) {
	var e Estado
	rows, err := a.db.Query(ctx, `SELECT chave, valor FROM meta WHERE chave IN ('modelo', 'perfil', 'ajustes')`)
	if err != nil {
		return e, err
	}
	for rows.Next() {
		var chave string
		var valor []byte
		if err := rows.Scan(&chave, &valor); err != nil {
			rows.Close()
			return e, err
		}
		var destino any
		switch chave {
		case "modelo":
			destino = &e.Modelo
		case "perfil":
			destino = &e.Perfil
		case "ajustes":
			destino = &e.Ajustes
		}
		if err := json.Unmarshal(valor, destino); err != nil {
			rows.Close()
			return e, fmt.Errorf("meta %q corrompido: %w", chave, err)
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
		if err := rows.Scan(&m.ID, &m.Nome, &m.Arquivo, &m.Hash, &m.Resumo, &m.Palavras, &m.Trechos, &m.Criado); err != nil {
			return e, err
		}
		e.Materiais = append(e.Materiais, m)
	}
	return e, rows.Err()
}

// executor é o que uma transação e o pool têm em comum.
type executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func salvarMeta(ctx context.Context, q executor, chave string, valor any) error {
	b, err := json.Marshal(valor)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO meta (chave, valor) VALUES ($1, $2)
		ON CONFLICT (chave) DO UPDATE SET valor = excluded.valor`, chave, b)
	return err
}

func (a *ArmazemPostgres) TrocarModelo(ctx context.Context, modelo string) error {
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM materiais`); err != nil { // trechos vão junto (cascade)
			return err
		}
		return salvarMeta(ctx, tx, "modelo", modelo)
	})
}

func (a *ArmazemPostgres) SalvarPerfil(ctx context.Context, p Perfil) error {
	return salvarMeta(ctx, a.db, "perfil", p)
}

func (a *ArmazemPostgres) SalvarAjustes(ctx context.Context, aj Ajustes) error {
	return salvarMeta(ctx, a.db, "ajustes", aj)
}

func (a *ArmazemPostgres) AdicionarMaterial(ctx context.Context, m Material, trechos []Trecho) error {
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		// O Postgres recusa o caractere nulo (0x00) em texto: limpa tudo antes.
		m.Nome, m.Arquivo, m.Resumo = SemControle(m.Nome), SemControle(m.Arquivo), SemControle(m.Resumo)
		palavras := make([]string, 0, len(m.Palavras))
		for _, p := range m.Palavras {
			if p = strings.TrimSpace(SemControle(p)); p != "" {
				palavras = append(palavras, p)
			}
		}
		m.Palavras = palavras
		if _, err := tx.Exec(ctx, `INSERT INTO materiais (id, nome, arquivo, hash, resumo, palavras, trechos, criado)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			m.ID, m.Nome, m.Arquivo, m.Hash, m.Resumo, m.Palavras, m.Trechos, m.Criado); err != nil {
			return err
		}
		var lote pgx.Batch
		for _, t := range trechos {
			lote.Queue(`INSERT INTO trechos (material_id, ordem, texto, vetor) VALUES ($1, $2, $3, $4::vector)`,
				m.ID, t.Ordem, SemControle(t.Texto), textoVetor(t.Vetor))
		}
		return tx.SendBatch(ctx, &lote).Close()
	})
	if err != nil || len(trechos) == 0 {
		return err
	}
	return a.garantirIndice(ctx, len(trechos[0].Vetor))
}

// garantirIndice cria o índice HNSW para o tamanho de vetor do modelo atual
// (o pgvector só indexa vetores de tamanho fixo; a busca usa o mesmo cast).
func (a *ArmazemPostgres) garantirIndice(ctx context.Context, dim int) error {
	if dim <= 0 || dim > 2000 {
		return nil // o HNSW do pgvector vai até 2000 dimensões; acima disso a busca é exata
	}
	_, err := a.db.Exec(ctx, fmt.Sprintf(
		`CREATE INDEX IF NOT EXISTS trechos_vetor_%d ON trechos USING hnsw ((vetor::vector(%d)) vector_cosine_ops)`, dim, dim))
	return err
}

func (a *ArmazemPostgres) RemoverMaterial(ctx context.Context, id string) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM materiais WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return os.ErrNotExist
	}
	return nil
}

func (a *ArmazemPostgres) Candidatos(ctx context.Context, vetor []float32, n int) ([]Candidato, error) {
	dim := len(vetor)
	if dim == 0 {
		return nil, nil
	}
	// O cast para vector(dim) é o que deixa o Postgres usar o índice HNSW.
	q := fmt.Sprintf(`SELECT material_id, ordem, texto, 1 - ((vetor::vector(%[1]d)) <=> $1::vector(%[1]d)) AS score
		FROM trechos
		ORDER BY (vetor::vector(%[1]d)) <=> $1::vector(%[1]d)
		LIMIT $2`, dim)
	rows, err := a.db.Query(ctx, q, textoVetor(vetor), n)
	if err != nil {
		if strings.Contains(err.Error(), "expected") && strings.Contains(err.Error(), "dimensions") {
			return nil, errors.New("os vetores guardados são de outro tamanho: troque o modelo de embeddings ou reindexe")
		}
		return nil, err
	}
	defer rows.Close()
	var out []Candidato
	for rows.Next() {
		var c Candidato
		if err := rows.Scan(&c.Material, &c.Ordem, &c.Texto, &c.Score); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (a *ArmazemPostgres) Trechos(ctx context.Context) ([]Trecho, error) {
	rows, err := a.db.Query(ctx, `SELECT material_id, ordem, texto, vetor::text FROM trechos ORDER BY material_id, ordem`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Trecho
	for rows.Next() {
		var t Trecho
		var v string
		if err := rows.Scan(&t.Material, &t.Ordem, &t.Texto, &v); err != nil {
			return nil, err
		}
		if t.Vetor, err = lerVetor(v); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (a *ArmazemPostgres) Close() error {
	a.db.Close()
	return nil
}

// textoVetor escreve no formato do pgvector: [0.1,0.2,0.3]
func textoVetor(v []float32) string {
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

func lerVetor(s string) ([]float32, error) {
	s = strings.Trim(strings.TrimSpace(s), "[]")
	if s == "" {
		return nil, nil
	}
	partes := strings.Split(s, ",")
	out := make([]float32, len(partes))
	for i, p := range partes {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
		if err != nil {
			return nil, fmt.Errorf("vetor inválido: %w", err)
		}
		out[i] = float32(f)
	}
	return out, nil
}
