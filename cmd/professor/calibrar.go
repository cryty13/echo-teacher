package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cryty13/echo-teacher/internal/config"
	"github.com/cryty13/echo-teacher/internal/conhecimento"
	"github.com/cryty13/echo-teacher/internal/llm"
)

// abrirArmazem escolhe onde o conhecimento fica: o Postgres (se -banco ou
// DATABASE_URL estiver definido) ou o arquivo dados/conhecimento.json.
// Na primeira vez no Postgres, traz o que já estava no arquivo.
func abrirArmazem(ctx context.Context, cfg config.Config) (conhecimento.Armazem, string, error) {
	if cfg.Banco == "" {
		a, err := conhecimento.AbrirArmazemJSON(cfg.Dados)
		if err != nil {
			return nil, "", err
		}
		return a, a.Arquivo(), nil
	}
	pg, err := conhecimento.AbrirArmazemPostgres(ctx, cfg.Banco)
	if err != nil {
		return nil, "", err
	}
	onde := "Postgres " + semSenha(cfg.Banco)
	if js, err := conhecimento.AbrirArmazemJSON(cfg.Dados); err == nil {
		n, importou, err := conhecimento.ImportarDoJSON(ctx, js, pg)
		switch {
		case err != nil:
			fmt.Println("⚠ Não consegui importar", js.Arquivo(), "para o banco:", err)
		case importou:
			_ = os.Rename(js.Arquivo(), js.Arquivo()+".importado")
			fmt.Printf("→ Importei o seu perfil e %d materiais de %s para o Postgres (o arquivo virou %s.importado).\n",
				n, js.Arquivo(), filepath.Base(js.Arquivo()))
		}
	}
	return pg, onde, nil
}

func semSenha(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "(endereço inválido)"
	}
	return u.Redacted()
}

// descreverBusca diz quais números a busca está usando.
func descreverBusca(b *conhecimento.Base) string {
	a, calibrado := b.Ajustes()
	if !calibrado {
		return fmt.Sprintf("limiar %.2f (padrão; rode 'make calibrar' para medir com os seus materiais)", a.Limiar)
	}
	return fmt.Sprintf("limiar %.2f, margem %.2f (calibrado em %s com %d exemplos)",
		a.Limiar, a.Margem, a.Calibrado.Local().Format("02/01/2006"), a.Exemplos)
}

// calibrar é o comando "professor calibrar": mede a busca nos materiais com
// exemplos e guarda o melhor limiar e a melhor margem.
//
//	professor calibrar                     # usa dados/calibracao.json (cria se não existir)
//	professor calibrar -refazer-exemplos   # escreve os exemplos de novo com o LLM
//	professor calibrar -seco               # só mostra, não guarda
func calibrar(ctx context.Context, args []string) error {
	var refazer, seco bool
	var resto []string
	for _, a := range args {
		switch a {
		case "-refazer-exemplos", "--refazer-exemplos":
			refazer = true
		case "-seco", "--seco":
			seco = true
		default:
			resto = append(resto, a)
		}
	}
	cfg, err := config.Load(resto)
	if err != nil {
		return usoErrado(err)
	}
	if cfg.Embed == "" {
		return errors.New("o RAG está desligado (-embed vazio): não há o que calibrar")
	}
	chat := llm.New(cfg.OllamaURL, cfg.Modelo).ComMemoria(cfg.Contexto, cfg.Manter)
	if err := chat.Health(ctx); err != nil {
		return err
	}
	if !chat.HasModel(ctx, cfg.Embed) {
		return fmt.Errorf("rode 'ollama pull %s' antes de calibrar", cfg.Embed)
	}
	arm, onde, err := abrirArmazem(ctx, cfg)
	if err != nil {
		return err
	}
	base, err := conhecimento.AbrirCom(ctx, arm, cfg.Materiais, chat.NewEmbedder(cfg.Embed), chat)
	if err != nil {
		return err
	}
	defer base.Close()
	if err := base.Sincronizar(ctx, os.Stdout); err != nil {
		return err
	}
	fmt.Printf("Base: %s · %d materiais · modelo %s\n", onde, len(base.Materiais()), cfg.Embed)
	if len(base.Materiais()) == 0 {
		return fmt.Errorf("não há materiais: coloque arquivos (.txt, .md, .pdf) em %s/ ou envie pela página e rode de novo", cfg.Materiais)
	}

	arquivo := filepath.Join(cfg.Dados, "calibracao.json")
	exemplos, err := lerExemplos(arquivo)
	if refazer || errors.Is(err, os.ErrNotExist) {
		fmt.Println("→ Escrevendo exemplos a partir dos seus materiais (leva um minuto)...")
		exemplos, err = base.GerarExemplos(ctx, 6, func(s string) { fmt.Println("  ·", s) })
		if err != nil {
			return err
		}
		if err := gravarExemplos(arquivo, exemplos); err != nil {
			return err
		}
		fmt.Printf("→ %d exemplos em %s. Edite à vontade: acrescente falas reais suas e o material que deveria aparecer (\"material\": \"\" = nenhum).\n", len(exemplos), arquivo)
	} else if err != nil {
		return err
	} else {
		fmt.Printf("→ Usando os %d exemplos de %s\n", len(exemplos), arquivo)
	}

	fmt.Println("→ Medindo a busca...")
	rel, err := base.Calibrar(ctx, exemplos)
	if err != nil {
		return err
	}
	mostrarRelatorio(rel)

	if seco {
		fmt.Println("\n(-seco: nada foi guardado)")
		return nil
	}
	if err := base.SalvarAjustes(ctx, rel.Escolhido); err != nil {
		return err
	}
	fmt.Printf("\n✓ Guardei: limiar %.2f e margem %.2f. Reinicie o professor para valer.\n", rel.Escolhido.Limiar, rel.Escolhido.Margem)
	return nil
}

func mostrarRelatorio(r conhecimento.Relatorio) {
	pct := func(x float64) string { return fmt.Sprintf("%3.0f%%", x*100) }
	fmt.Printf("\nExemplos: %d com material, %d sem material\n", r.Positivos, r.Negativos)
	fmt.Printf("Similaridade do material certo (com material): %s\n", faixa(r.ScoresPositivos))
	fmt.Printf("Similaridade do melhor trecho (sem material):  %s\n", faixa(r.ScoresNegativos))
	if menor(r.ScoresPositivos) < maior(r.ScoresNegativos) {
		fmt.Println("  (as faixas se cruzam: nenhum corte acerta tudo; os exemplos errados estão abaixo)")
	}

	fmt.Println("\nMelhores combinações:")
	fmt.Println("  limiar  margem  acerto  precisão  cobertura  falsos")
	for _, l := range r.Melhores(5) {
		margem := fmt.Sprintf("%.2f", l.Margem)
		if l.Margem >= 1 {
			margem = "  —  "
		}
		fmt.Printf("  %.2f    %s    %s    %s      %s       %d\n", l.Limiar, margem, pct(l.Acerto), pct(l.Precisao), pct(l.Cobertura), l.Falsos)
	}
	fmt.Printf("\nAntes:     limiar %.2f, margem %.2f → acerto %s\n", r.Antes.Limiar, r.Antes.Margem, pct(r.AcertoAntes))
	fmt.Printf("Escolhido: limiar %.2f, margem %.2f → acerto %s\n", r.Escolhido.Limiar, r.Escolhido.Margem, pct(r.Escolhido.Acerto))
	fmt.Println("  (acerto = F0,5: trazer trecho errado pesa mais que deixar de trazer)")

	if len(r.Errados) > 0 {
		fmt.Printf("\nAinda erra %d exemplos:\n", len(r.Errados))
		for i, e := range r.Errados {
			if i == 8 {
				fmt.Printf("  … e mais %d\n", len(r.Errados)-8)
				break
			}
			esperado := e.Material
			if esperado == "" {
				esperado = "nenhum"
			}
			veio := strings.Join(e.Veio, ", ")
			if veio == "" {
				veio = "nada"
			}
			fala := e.Fala
			if e.Professor != "" {
				fala = "[prof: " + corta(e.Professor, 50) + "] " + fala
			}
			fmt.Printf("  · %q → esperava %s, veio %s\n", corta(fala, 90), esperado, veio)
		}
	}
}

func faixa(xs []float64) string {
	if len(xs) == 0 {
		return "—"
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return fmt.Sprintf("mín %.2f · mediana %.2f · máx %.2f", s[0], s[len(s)/2], s[len(s)-1])
}

func menor(xs []float64) float64 {
	m := 1.0
	for _, x := range xs {
		m = min(m, x)
	}
	return m
}

func maior(xs []float64) float64 {
	m := 0.0
	for _, x := range xs {
		m = max(m, x)
	}
	return m
}

func corta(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

type arquivoExemplos struct {
	Como     string                 `json:"_como_usar"`
	Exemplos []conhecimento.Exemplo `json:"exemplos"`
}

const comoUsar = `Cada exemplo é uma fala do aluno ("fala"), opcionalmente com a fala do professor antes ("professor"), e o nome do material que deveria aparecer ("material"; vazio = nenhum material deveria aparecer). Acrescente falas reais suas e rode "make calibrar" de novo.`

func lerExemplos(arquivo string) ([]conhecimento.Exemplo, error) {
	b, err := os.ReadFile(arquivo)
	if err != nil {
		return nil, err
	}
	var a arquivoExemplos
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", arquivo, err)
	}
	return a.Exemplos, nil
}

func gravarExemplos(arquivo string, ex []conhecimento.Exemplo) error {
	if err := os.MkdirAll(filepath.Dir(arquivo), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(arquivoExemplos{Como: comoUsar, Exemplos: ex}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(arquivo, append(b, '\n'), 0o644)
}
