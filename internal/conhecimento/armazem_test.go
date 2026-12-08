package conhecimento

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

// Os testes de armazém rodam no JSON sempre e no Postgres quando existe a
// variável PROFESSOR_TEST_PG, por exemplo:
//
//	PROFESSOR_TEST_PG=postgres://postgres@127.0.0.1:5432/postgres go test ./internal/conhecimento
//
// Cada teste ganha um banco novo (criado e apagado no fim). O Postgres precisa
// ter a extensão pgvector (a imagem pgvector/pgvector já tem).
type fabrica struct {
	nome  string
	abrir func(t *testing.T) (abrir func() Armazem)
}

func fabricas(t *testing.T) []fabrica {
	out := []fabrica{{"json", func(t *testing.T) func() Armazem {
		dir := t.TempDir()
		return func() Armazem {
			a, err := AbrirArmazemJSON(dir)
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
	return append(out, fabrica{"postgres", func(t *testing.T) func() Armazem {
		banco := bancoDeTeste(t, dsn)
		return func() Armazem {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			a, err := AbrirArmazemPostgres(ctx, banco)
			if err != nil {
				t.Fatal(err)
			}
			return a
		}
	}})
}

// bancoDeTeste cria um banco vazio e devolve o endereço dele.
func bancoDeTeste(t *testing.T, dsn string) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("PROFESSOR_TEST_PG: %v", err)
	}
	nome := fmt.Sprintf("teste_professor_%d_%d", time.Now().UnixNano(), rand.IntN(1000))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+nome); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+nome+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + nome
	return u.String()
}

func vetor(xs ...float32) []float32 { return normalizar(xs) }

func TestArmazens(t *testing.T) {
	for _, f := range fabricas(t) {
		t.Run(f.nome, func(t *testing.T) {
			ctx := context.Background()
			abrir := f.abrir(t)
			a := abrir()

			e, err := a.Carregar(ctx)
			if err != nil || e.Modelo != "" || len(e.Materiais) != 0 {
				t.Fatalf("vazio: %+v %v", e, err)
			}
			if err := a.TrocarModelo(ctx, "nomic-embed-text"); err != nil {
				t.Fatal(err)
			}
			if err := a.SalvarPerfil(ctx, Perfil{Nivel: "B1", Objetivo: "viajar"}); err != nil {
				t.Fatal(err)
			}
			aj := Ajustes{Modelo: "nomic-embed-text", Limiar: 0.52, Margem: 0.08, Exemplos: 40, Acerto: 0.9,
				Calibrado: time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)}
			if err := a.SalvarAjustes(ctx, aj); err != nil {
				t.Fatal(err)
			}

			criado := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
			m1 := Material{ID: "aaa", Nome: "unit3.txt", Arquivo: "unit3.txt", Hash: "h1", Resumo: "past", Palavras: []string{"went"}, Trechos: 2, Criado: criado}
			m2 := Material{ID: "bbb", Nome: "unit5.md", Arquivo: "unit5.md", Hash: "h2", Trechos: 1, Criado: criado.Add(time.Hour)}
			if err := a.AdicionarMaterial(ctx, m1, []Trecho{
				{Material: "aaa", Ordem: 0, Texto: "past simple", Vetor: vetor(1, 0, 0)},
				{Material: "aaa", Ordem: 1, Texto: "irregular verbs", Vetor: vetor(0.9, 0.1, 0)},
			}); err != nil {
				t.Fatal(err)
			}
			if err := a.AdicionarMaterial(ctx, m2, []Trecho{
				{Material: "bbb", Ordem: 0, Texto: "menu and bill", Vetor: vetor(0, 1, 0)},
			}); err != nil {
				t.Fatal(err)
			}

			c, err := a.Candidatos(ctx, vetor(1, 0.05, 0), 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(c) != 3 || c[0].Texto != "past simple" || c[0].Material != "aaa" || c[1].Ordem != 1 || c[2].Material != "bbb" {
				t.Fatalf("candidatos: %+v", c)
			}
			if c[0].Score < 0.99 || c[0].Score > 1.0001 || c[2].Score > 0.1 {
				t.Fatalf("scores fora do esperado (cosseno): %+v", c)
			}
			if c, _ := a.Candidatos(ctx, vetor(1, 0, 0), 1); len(c) != 1 {
				t.Fatalf("limite n: %+v", c)
			}

			// Reabre: tudo tem que ter ficado guardado.
			_ = a.Close()
			a = abrir()
			defer a.Close()
			e, err = a.Carregar(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if e.Modelo != "nomic-embed-text" || e.Perfil.Nivel != "B1" || e.Ajustes.Limiar != 0.52 ||
				!e.Ajustes.Calibrado.Equal(aj.Calibrado) || len(e.Materiais) != 2 {
				t.Fatalf("depois de reabrir: %+v", e)
			}
			if got := e.Materiais[0]; got.Nome != "unit3.txt" || got.Palavras[0] != "went" || !got.Criado.Equal(criado) {
				t.Fatalf("material: %+v", got)
			}
			tr, err := a.Trechos(ctx)
			if err != nil || len(tr) != 3 || len(tr[0].Vetor) != 3 {
				t.Fatalf("trechos: %+v %v", tr, err)
			}

			if err := a.RemoverMaterial(ctx, "aaa"); err != nil {
				t.Fatal(err)
			}
			if err := a.RemoverMaterial(ctx, "aaa"); !os.IsNotExist(err) {
				t.Fatalf("remover de novo deveria dar 'não existe': %v", err)
			}
			if c, _ := a.Candidatos(ctx, vetor(1, 0, 0), 10); len(c) != 1 || c[0].Material != "bbb" {
				t.Fatalf("os trechos do material removido deveriam ir junto: %+v", c)
			}

			// Trocar o modelo apaga materiais e trechos, mas não o perfil.
			if err := a.TrocarModelo(ctx, "outro-modelo"); err != nil {
				t.Fatal(err)
			}
			e, _ = a.Carregar(ctx)
			if e.Modelo != "outro-modelo" || len(e.Materiais) != 0 || e.Perfil.Nivel != "B1" {
				t.Fatalf("depois de trocar o modelo: %+v", e)
			}
			if c, _ := a.Candidatos(ctx, vetor(1, 0, 0), 10); len(c) != 0 {
				t.Fatalf("sobraram trechos: %+v", c)
			}
		})
	}
}

// A Base inteira (ler arquivo, dividir, embeddings, buscar, remover) em cada armazém.
func TestBaseEmCadaArmazem(t *testing.T) {
	for _, f := range fabricas(t) {
		t.Run(f.nome, func(t *testing.T) {
			ctx := context.Background()
			abrir := f.abrir(t)
			pasta := filepath.Join(t.TempDir(), "materiais")
			b, err := AbrirCom(ctx, abrir(), pasta, &fakeEmb{}, fakeResumo{})
			if err != nil {
				t.Fatal(err)
			}
			m, err := b.Adicionar(ctx, "unit3.txt", []byte(materialPassado))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.Adicionar(ctx, "unit5.md", []byte(materialComida)); err != nil {
				t.Fatal(err)
			}
			res, err := b.Buscar(ctx, "yesterday I went to the beach", 3)
			if err != nil || len(res) == 0 || res[0].Material != "unit3.txt" {
				t.Fatalf("busca: %+v %v", res, err)
			}
			_ = b.Close()

			// Reabre com o mesmo modelo: continua lá.
			b, err = AbrirCom(ctx, abrir(), pasta, &fakeEmb{}, fakeResumo{})
			if err != nil {
				t.Fatal(err)
			}
			if len(b.Materiais()) != 2 {
				t.Fatalf("materiais: %+v", b.Materiais())
			}
			if err := b.Remover(m.ID); err != nil {
				t.Fatal(err)
			}
			if res, _ := b.Buscar(ctx, "yesterday I went to the beach", 3); len(res) > 0 && res[0].Material == "unit3.txt" {
				t.Fatalf("o material removido continua na busca: %+v", res)
			}
			_ = b.Close()

			// Reabre com outro modelo de embeddings: começa do zero.
			b, err = AbrirCom(ctx, abrir(), pasta, &outroEmb{}, fakeResumo{})
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			if len(b.Materiais()) != 0 {
				t.Fatal("vetores de outro modelo não se comparam: deveria ter limpado")
			}
		})
	}
}

type outroEmb struct{ fakeEmb }

func (*outroEmb) Model() string { return "mxbai-embed-large" }

func TestImportarDoJSON(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	js, _ := AbrirArmazemJSON(dir)
	b, err := AbrirCom(ctx, js, filepath.Join(dir, "materiais"), &fakeEmb{}, fakeResumo{})
	if err != nil {
		t.Fatal(err)
	}
	_ = b.SalvarPerfil(Perfil{Nivel: "B2"})
	if _, err := b.Adicionar(ctx, "unit3.txt", []byte(materialPassado)); err != nil {
		t.Fatal(err)
	}
	_ = b.SalvarAjustes(ctx, Ajustes{Limiar: 0.6, Margem: 0.05})

	for _, f := range fabricas(t) {
		if f.nome == "json" {
			continue
		}
		t.Run(f.nome, func(t *testing.T) {
			para := f.abrir(t)()
			defer para.Close()
			n, ok, err := ImportarDoJSON(ctx, js, para)
			if err != nil || !ok || n != 1 {
				t.Fatalf("importação: %d %v %v", n, ok, err)
			}
			b2, err := AbrirCom(ctx, para, filepath.Join(dir, "materiais"), &fakeEmb{}, fakeResumo{})
			if err != nil {
				t.Fatal(err)
			}
			if b2.Perfil().Nivel != "B2" || len(b2.Materiais()) != 1 {
				t.Fatalf("depois de importar: %+v %+v", b2.Perfil(), b2.Materiais())
			}
			if a, ok := b2.Ajustes(); !ok || a.Limiar != 0.6 {
				t.Fatalf("ajustes não vieram: %+v", a)
			}
			// (com o limiar 0,6 importado a busca pode cortar; os candidatos mostram os vetores)
			if c, _ := b2.Candidatos(ctx, "yesterday I went to the beach", 5); len(c) == 0 || c[0].Score < 0.3 {
				t.Fatalf("os vetores não vieram: %+v", c)
			}
			// De novo: o destino já tem dados, não mistura.
			if _, ok, _ := ImportarDoJSON(ctx, js, para); ok {
				t.Fatal("não deveria importar duas vezes")
			}
		})
	}
}

func TestPostgresAceitaTextoComNulo(t *testing.T) {
	for _, f := range fabricas(t) {
		t.Run(f.nome, func(t *testing.T) {
			ctx := context.Background()
			a := f.abrir(t)()
			defer a.Close()
			_ = a.TrocarModelo(ctx, "nomic-embed-text")
			m := Material{ID: "nul", Nome: "Aula\x00 1.pdf", Hash: "hnul", Resumo: "Past\x00 simple", Palavras: []string{"went\x00", "\x00"}, Trechos: 1, Criado: time.Now().UTC()}
			if err := a.AdicionarMaterial(ctx, m, []Trecho{{Material: "nul", Texto: "I\x00 went", Vetor: vetor(1, 0)}}); err != nil {
				t.Fatalf("o caractere nulo não pode derrubar o envio: %v", err)
			}
			e, _ := a.Carregar(ctx)
			if f.nome == "postgres" && (e.Materiais[0].Nome != "Aula 1.pdf" || len(e.Materiais[0].Palavras) != 1) {
				t.Fatalf("limpeza: %+v", e.Materiais[0])
			}
		})
	}
}
