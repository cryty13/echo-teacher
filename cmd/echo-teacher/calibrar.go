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
	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/llm"
)

// abrirArmazem escolhe onde o conhecimento fica: o Postgres (se -db ou
// DATABASE_URL estiver definido) ou o arquivo dados/conhecimento.json.
// Na primeira vez no Postgres, traz o que já estava no arquivo.
func abrirArmazem(ctx context.Context, cfg config.Config) (knowledge.Store, string, error) {
	if cfg.DatabaseURL == "" {
		a, err := knowledge.OpenJSONStore(cfg.DataDir)
		if err != nil {
			return nil, "", err
		}
		return a, a.File(), nil
	}
	pg, err := knowledge.OpenPostgresStore(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, "", err
	}
	onde := "Postgres " + semSenha(cfg.DatabaseURL)
	if js, err := knowledge.OpenJSONStore(cfg.DataDir); err == nil {
		n, importou, err := knowledge.ImportFromJSON(ctx, js, pg)
		switch {
		case err != nil:
			fmt.Println("⚠ Não consegui importar", js.File(), "para o banco:", err)
		case importou:
			_ = os.Rename(js.File(), js.File()+".importado")
			fmt.Printf("→ Importei o seu perfil e %d materiais de %s para o Postgres (o arquivo virou %s.importado).\n",
				n, js.File(), filepath.Base(js.File()))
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
func descreverBusca(b *knowledge.Base) string {
	a, calibrado := b.Tuning()
	if !calibrado {
		return fmt.Sprintf("limiar %.2f (padrão; rode 'make calibrate' para medir com os seus materiais)", a.Threshold)
	}
	return fmt.Sprintf("limiar %.2f, margem %.2f (calibrado em %s com %d exemplos)",
		a.Threshold, a.Margin, a.CalibratedAt.Local().Format("02/01/2006"), a.Examples)
}

// calibrar é o comando "echo-teacher calibrate": mede a busca nos materiais com
// exemplos e guarda o melhor limiar e a melhor margem.
//
//	echo-teacher calibrate                     # usa dados/calibracao.json (cria se não existir)
//	echo-teacher calibrate -regenerate   # escreve os exemplos de novo com o LLM
//	echo-teacher calibrate -dry-run               # só mostra, não guarda
func calibrar(ctx context.Context, args []string) error {
	var refazer, seco bool
	var resto []string
	for _, a := range args {
		switch a {
		case "-regenerate", "--regenerate":
			refazer = true
		case "-dry-run", "--dry-run":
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
	chat := llm.New(cfg.OllamaURL, cfg.Model).WithMemory(cfg.NumCtx, cfg.KeepAliveFor)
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
	base, err := knowledge.OpenWith(ctx, arm, cfg.MaterialsDir, chat.NewEmbedder(cfg.Embed), chat)
	if err != nil {
		return err
	}
	defer base.Close()
	if err := base.Sync(ctx, os.Stdout); err != nil {
		return err
	}
	fmt.Printf("Base: %s · %d materiais · modelo %s\n", onde, len(base.Materials()), cfg.Embed)
	if len(base.Materials()) == 0 {
		return fmt.Errorf("não há materiais: coloque arquivos (.txt, .md, .pdf) em %s/ ou envie pela página e rode de novo", cfg.MaterialsDir)
	}

	arquivo := filepath.Join(cfg.DataDir, "calibracao.json")
	exemplos, err := lerExemplos(arquivo)
	if refazer || errors.Is(err, os.ErrNotExist) {
		fmt.Println("→ Escrevendo exemplos a partir dos seus materiais (leva um minuto)...")
		exemplos, err = base.GenerateExamples(ctx, 6, func(s string) { fmt.Println("  ·", s) })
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
	rel, err := base.Calibrate(ctx, exemplos)
	if err != nil {
		return err
	}
	mostrarRelatorio(rel)

	if seco {
		fmt.Println("\n(-dry-run: nada foi guardado)")
		return nil
	}
	if err := base.SaveTuning(ctx, rel.Chosen); err != nil {
		return err
	}
	fmt.Printf("\n✓ Guardei: limiar %.2f e margem %.2f. Reinicie o professor para valer.\n", rel.Chosen.Threshold, rel.Chosen.Margin)
	return nil
}

func mostrarRelatorio(r knowledge.Report) {
	pct := func(x float64) string { return fmt.Sprintf("%3.0f%%", x*100) }
	fmt.Printf("\nExemplos: %d com material, %d sem material\n", r.Positives, r.Negatives)
	fmt.Printf("Similaridade do material certo (com material): %s\n", faixa(r.PositiveScores))
	fmt.Printf("Similaridade do melhor trecho (sem material):  %s\n", faixa(r.NegativeScores))
	if menor(r.PositiveScores) < maior(r.NegativeScores) {
		fmt.Println("  (as faixas se cruzam: nenhum corte acerta tudo; os exemplos errados estão abaixo)")
	}

	fmt.Println("\nMelhores combinações:")
	fmt.Println("  limiar  margem  acerto  precisão  cobertura  falsos")
	for _, l := range r.Best(5) {
		margem := fmt.Sprintf("%.2f", l.Margin)
		if l.Margin >= 1 {
			margem = "  —  "
		}
		fmt.Printf("  %.2f    %s    %s    %s      %s       %d\n", l.Threshold, margem, pct(l.Accuracy), pct(l.Precision), pct(l.Coverage), l.FalsePositives)
	}
	fmt.Printf("\nAntes:     limiar %.2f, margem %.2f → acerto %s\n", r.Before.Threshold, r.Before.Margin, pct(r.AccuracyBefore))
	fmt.Printf("Escolhido: limiar %.2f, margem %.2f → acerto %s\n", r.Chosen.Threshold, r.Chosen.Margin, pct(r.Chosen.Accuracy))
	fmt.Println("  (acerto = F0,5: trazer trecho errado pesa mais que deixar de trazer)")

	if len(r.StillWrong) > 0 {
		fmt.Printf("\nAinda erra %d exemplos:\n", len(r.StillWrong))
		for i, e := range r.StillWrong {
			if i == 8 {
				fmt.Printf("  … e mais %d\n", len(r.StillWrong)-8)
				break
			}
			esperado := e.Material
			if esperado == "" {
				esperado = "nenhum"
			}
			veio := strings.Join(e.Got, ", ")
			if veio == "" {
				veio = "nada"
			}
			fala := e.Utterance
			if e.Teacher != "" {
				fala = "[prof: " + corta(e.Teacher, 50) + "] " + fala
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
	HowTo    string              `json:"_como_usar"`
	Examples []knowledge.Example `json:"exemplos"`
}

const comoUsar = `Cada exemplo é uma fala do aluno ("fala"), opcionalmente com a fala do professor antes ("professor"), e o nome do material que deveria aparecer ("material"; vazio = nenhum material deveria aparecer). Acrescente falas reais suas e rode "make calibrate" de novo.`

func lerExemplos(arquivo string) ([]knowledge.Example, error) {
	b, err := os.ReadFile(arquivo)
	if err != nil {
		return nil, err
	}
	var a arquivoExemplos
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", arquivo, err)
	}
	return a.Examples, nil
}

func gravarExemplos(arquivo string, ex []knowledge.Example) error {
	if err := os.MkdirAll(filepath.Dir(arquivo), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(arquivoExemplos{HowTo: comoUsar, Examples: ex}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(arquivo, append(b, '\n'), 0o644)
}
