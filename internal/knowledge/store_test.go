package knowledge

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The store tests always run on JSON, and on Postgres when the variable
// PROFESSOR_TEST_PG exists, for example:
//
//	PROFESSOR_TEST_PG=postgres://postgres@127.0.0.1:5432/postgres go test ./internal/knowledge
//
// Each test gets a new database (created and dropped at the end). Postgres needs
// the pgvector extension (the pgvector/pgvector image has it).
type factory struct {
	name string
	open func(t *testing.T) (open func() Store)
}

func factories(t *testing.T) []factory {
	out := []factory{{"json", func(t *testing.T) func() Store {
		dir := t.TempDir()
		return func() Store {
			a, err := OpenJSONStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
	}}}
	dsn := os.Getenv("PROFESSOR_TEST_PG")
	if dsn == "" {
		t.Log("PROFESSOR_TEST_PG vazio: pulando os testes no Postgres")
		return out
	}
	return append(out, factory{"postgres", func(t *testing.T) func() Store {
		database := testDatabase(t, dsn)
		return func() Store {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			a, err := OpenPostgresStore(ctx, database)
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
	}})
}

// testDatabase creates an empty database and returns its address.
func testDatabase(t *testing.T, dsn string) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("PROFESSOR_TEST_PG: %v", err)
	}
	name := fmt.Sprintf("teste_professor_%d_%d", time.Now().UnixNano(), rand.IntN(1000))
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
	return u.String()
}

func vector(xs ...float32) []float32 { return normalize(xs) }

func TestStores(t *testing.T) {
	for _, f := range factories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			open := f.open(t)
			a := open()

			e, err := a.Load(ctx)
			if err != nil || e.Model != "" || len(e.Materials) != 0 {
				t.Fatalf("vazio: %+v %v", e, err)
			}
			if err := a.SwitchModel(ctx, "nomic-embed-text"); err != nil {
				t.Fatal(err)
			}
			if err := a.SaveProfile(ctx, Profile{Level: "B1", Goal: "viajar"}); err != nil {
				t.Fatal(err)
			}
			aj := Tuning{Model: "nomic-embed-text", Threshold: 0.52, Margin: 0.08, Examples: 40, Accuracy: 0.9,
				CalibratedAt: time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)}
			if err := a.SaveTuning(ctx, aj); err != nil {
				t.Fatal(err)
			}

			created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
			m1 := Material{ID: "aaa", Name: "unit3.txt", File: "unit3.txt", Hash: "h1", Summary: "past", Words: []string{"went"}, Chunks: 2, CreatedAt: created}
			m2 := Material{ID: "bbb", Name: "unit5.md", File: "unit5.md", Hash: "h2", Chunks: 1, CreatedAt: created.Add(time.Hour)}
			if err := a.AddMaterial(ctx, m1, []Chunk{
				{Material: "aaa", Order: 0, Text: "past simple", Vector: vector(1, 0, 0)},
				{Material: "aaa", Order: 1, Text: "irregular verbs", Vector: vector(0.9, 0.1, 0)},
			}); err != nil {
				t.Fatal(err)
			}
			if err := a.AddMaterial(ctx, m2, []Chunk{
				{Material: "bbb", Order: 0, Text: "menu and bill", Vector: vector(0, 1, 0)},
			}); err != nil {
				t.Fatal(err)
			}

			c, err := a.Candidates(ctx, vector(1, 0.05, 0), 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(c) != 3 || c[0].Text != "past simple" || c[0].Material != "aaa" || c[1].Order != 1 || c[2].Material != "bbb" {
				t.Fatalf("candidatos: %+v", c)
			}
			if c[0].Score < 0.99 || c[0].Score > 1.0001 || c[2].Score > 0.1 {
				t.Fatalf("scores fora do esperado (cosseno): %+v", c)
			}
			if c, _ := a.Candidates(ctx, vector(1, 0, 0), 1); len(c) != 1 {
				t.Fatalf("limite n: %+v", c)
			}

			// Reopen: everything must have been stored.
			_ = a.Close()
			a = open()
			defer a.Close()
			e, err = a.Load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if e.Model != "nomic-embed-text" || e.Profile.Level != "B1" || e.Tuning.Threshold != 0.52 ||
				!e.Tuning.CalibratedAt.Equal(aj.CalibratedAt) || len(e.Materials) != 2 {
				t.Fatalf("depois de reabrir: %+v", e)
			}
			if got := e.Materials[0]; got.Name != "unit3.txt" || got.Words[0] != "went" || !got.CreatedAt.Equal(created) {
				t.Fatalf("material: %+v", got)
			}
			tr, err := a.Chunks(ctx)
			if err != nil || len(tr) != 3 || len(tr[0].Vector) != 3 {
				t.Fatalf("trechos: %+v %v", tr, err)
			}

			if err := a.RemoveMaterial(ctx, "aaa"); err != nil {
				t.Fatal(err)
			}
			if err := a.RemoveMaterial(ctx, "aaa"); !os.IsNotExist(err) {
				t.Fatalf("remover de novo deveria dar 'não existe': %v", err)
			}
			if c, _ := a.Candidates(ctx, vector(1, 0, 0), 10); len(c) != 1 || c[0].Material != "bbb" {
				t.Fatalf("os trechos do material removido deveriam ir junto: %+v", c)
			}

			// Switching the model erases materials and chunks, but not the profile.
			if err := a.SwitchModel(ctx, "outro-modelo"); err != nil {
				t.Fatal(err)
			}
			e, _ = a.Load(ctx)
			if e.Model != "outro-modelo" || len(e.Materials) != 0 || e.Profile.Level != "B1" {
				t.Fatalf("depois de trocar o modelo: %+v", e)
			}
			if c, _ := a.Candidates(ctx, vector(1, 0, 0), 10); len(c) != 0 {
				t.Fatalf("sobraram trechos: %+v", c)
			}
		})
	}
}

// The whole Base (read file, split, embeddings, search, remove) on each store.
func TestBaseOnEachStore(t *testing.T) {
	for _, f := range factories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			open := f.open(t)
			folder := filepath.Join(t.TempDir(), "materiais")
			b, err := OpenWith(ctx, open(), folder, &fakeEmb{}, fakeSummary{})
			if err != nil {
				t.Fatal(err)
			}
			m, err := b.Add(ctx, "unit3.txt", []byte(pastMaterial))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.Add(ctx, "unit5.md", []byte(foodMaterial)); err != nil {
				t.Fatal(err)
			}
			res, err := b.Search(ctx, "yesterday I went to the beach", 3)
			if err != nil || len(res) == 0 || res[0].Material != "unit3.txt" {
				t.Fatalf("busca: %+v %v", res, err)
			}
			_ = b.Close()

			// Reopen with the same model: still there.
			b, err = OpenWith(ctx, open(), folder, &fakeEmb{}, fakeSummary{})
			if err != nil {
				t.Fatal(err)
			}
			if len(b.Materials()) != 2 {
				t.Fatalf("materiais: %+v", b.Materials())
			}
			if err := b.Remove(m.ID); err != nil {
				t.Fatal(err)
			}
			if res, _ := b.Search(ctx, "yesterday I went to the beach", 3); len(res) > 0 && res[0].Material == "unit3.txt" {
				t.Fatalf("o material removido continua na busca: %+v", res)
			}
			_ = b.Close()

			// Reopen with another embeddings model: starts from zero.
			b, err = OpenWith(ctx, open(), folder, &otherEmb{}, fakeSummary{})
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			if len(b.Materials()) != 0 {
				t.Fatal("vetores de outro modelo não se comparam: deveria ter limpado")
			}
		})
	}
}

type otherEmb struct{ fakeEmb }

func (*otherEmb) Model() string { return "mxbai-embed-large" }

func TestImportFromJSON(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	js, _ := OpenJSONStore(dir)
	b, err := OpenWith(ctx, js, filepath.Join(dir, "materiais"), &fakeEmb{}, fakeSummary{})
	if err != nil {
		t.Fatal(err)
	}
	_ = b.SaveProfile(Profile{Level: "B2"})
	if _, err := b.Add(ctx, "unit3.txt", []byte(pastMaterial)); err != nil {
		t.Fatal(err)
	}
	_ = b.SaveTuning(ctx, Tuning{Threshold: 0.6, Margin: 0.05})

	for _, f := range factories(t) {
		if f.name == "json" {
			continue
		}
		t.Run(f.name, func(t *testing.T) {
			para := f.open(t)()
			defer para.Close()
			n, ok, err := ImportFromJSON(ctx, js, para)
			if err != nil || !ok || n != 1 {
				t.Fatalf("importação: %d %v %v", n, ok, err)
			}
			b2, err := OpenWith(ctx, para, filepath.Join(dir, "materiais"), &fakeEmb{}, fakeSummary{})
			if err != nil {
				t.Fatal(err)
			}
			if b2.Profile().Level != "B2" || len(b2.Materials()) != 1 {
				t.Fatalf("depois de importar: %+v %+v", b2.Profile(), b2.Materials())
			}
			if a, ok := b2.Tuning(); !ok || a.Threshold != 0.6 {
				t.Fatalf("ajustes não vieram: %+v", a)
			}
			// (with the imported 0.6 threshold the search may cut; the candidates show the vectors)
			if c, _ := b2.Candidates(ctx, "yesterday I went to the beach", 5); len(c) == 0 || c[0].Score < 0.3 {
				t.Fatalf("os vetores não vieram: %+v", c)
			}
			// Again: the destination already has data, do not mix.
			if _, ok, _ := ImportFromJSON(ctx, js, para); ok {
				t.Fatal("não deveria importar duas vezes")
			}
		})
	}
}

func TestPostgresAcceptsTextWithNUL(t *testing.T) {
	for _, f := range factories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			a := f.open(t)()
			defer a.Close()
			_ = a.SwitchModel(ctx, "nomic-embed-text")
			m := Material{ID: "nul", Name: "Aula\x00 1.pdf", Hash: "hnul", Summary: "Past\x00 simple", Words: []string{"went\x00", "\x00"}, Chunks: 1, CreatedAt: time.Now().UTC()}
			if err := a.AddMaterial(ctx, m, []Chunk{{Material: "nul", Text: "I\x00 went", Vector: vector(1, 0)}}); err != nil {
				t.Fatalf("o caractere nulo não pode derrubar o envio: %v", err)
			}
			e, _ := a.Load(ctx)
			if f.name == "postgres" && (e.Materials[0].Name != "Aula 1.pdf" || len(e.Materials[0].Words) != 1) {
				t.Fatalf("limpeza: %+v", e.Materials[0])
			}
		})
	}
}
