// Teacher de inglês por voz — tudo em Go.
//
//	go run ./cmd/echo-teacher                 # modo web (navegador + WebSocket)
//	go run ./cmd/echo-teacher -mode terminal  # modo terminal (sox + afplay)
//	go run ./cmd/echo-teacher models         # só baixa os modelos de fala
//	go run ./cmd/echo-teacher calibrate        # calibra a busca nos materiais (RAG)
//
// Este é o único main: lê a configuração, monta as peças e chama o modo escolhido.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/cryty13/echo-teacher/internal/config"
	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/models"
	"github.com/cryty13/echo-teacher/internal/server"
	"github.com/cryty13/echo-teacher/internal/stt"
	"github.com/cryty13/echo-teacher/internal/terminal"
	"github.com/cryty13/echo-teacher/internal/tts"
	"github.com/cryty13/echo-teacher/internal/tutor"
	"github.com/cryty13/echo-teacher/internal/vad"
)

func main() {
	err := run()
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.As(err, new(erroDeUso)):
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func run() error {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "calibrate" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return calibrar(ctx, args[1:])
	}
	soModelos := len(args) > 0 && args[0] == "models"
	if soModelos {
		args = args[1:]
	}
	cfg, err := config.Load(args)
	if err != nil {
		return usoErrado(err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 1. Modelos de fala: baixa na primeira vez.
	whisperM, kokoroM, vadM := models.Whisper(cfg.Whisper), models.Kokoro(cfg.KokoroLight), models.VAD()
	streamM := models.Streaming(stt.StreamingFiles())
	baixar := []models.Model{whisperM, kokoroM, vadM}
	if cfg.Live {
		baixar = append(baixar, streamM)
	}
	for _, m := range baixar {
		if err := models.Ensure(ctx, cfg.ModelsDir, m, os.Stdout); err != nil {
			return err
		}
	}
	if soModelos {
		fmt.Println("✓ Modelos prontos em", cfg.ModelsDir)
		return nil
	}

	// 2. LLM (Ollama): janela de contexto maior e modelo mantido na memória.
	chat := llm.New(cfg.OllamaURL, cfg.Model).WithMemory(cfg.NumCtx, cfg.KeepAliveFor).WithLimit(cfg.ReplyLimit)
	if err := chat.Health(ctx); err != nil {
		return err
	}
	// Model só para a análise das correções (opcional). Sendo outro modelo,
	// o Ollama roda a análise de verdade em paralelo com a conversa.
	var analisador *llm.Client
	if cfg.AnalysisModel != "" && cfg.AnalysisModel != cfg.Model {
		analisador = llm.New(cfg.OllamaURL, cfg.AnalysisModel).WithMemory(8192, cfg.KeepAliveFor)
		if err := analisador.Health(ctx); err != nil {
			return err
		}
	}

	// Carrega os modelos em paralelo com o Whisper e o Kokoro.
	aquecido := make(chan error, 2)
	go func() { aquecido <- chat.Warm(ctx) }()
	if analisador != nil {
		go func() { aquecido <- analisador.Warm(ctx) }()
	}
	if cfg.Unload {
		defer func() {
			c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if chat.Unload(c) == nil {
				fmt.Println("Llama descarregado da memória.")
			}
			if analisador != nil {
				_ = analisador.Unload(c)
			}
		}()
	}

	// 3. Ouvido (Whisper) e voz (Kokoro), dentro do programa.
	inicio := time.Now()
	ouvido, err := stt.New(stt.Options{
		Dir: whisperM.Dir(cfg.ModelsDir), Size: cfg.Whisper, Threads: cfg.Threads, Provider: cfg.Provider,
	})
	if err != nil {
		return err
	}
	defer ouvido.Close()
	var filtro *vad.Filter
	if cfg.VAD {
		filtro, err = vad.New(vad.Opcoes{
			Model:     filepath.Join(vadM.Dir(cfg.ModelsDir), "silero_vad.onnx"),
			Threshold: float32(cfg.VADThreshold), Threads: 1,
		})
		if err != nil {
			return err
		}
		defer filtro.Close()
		ouvido.WithVAD(filtro)
	}
	var aoVivo *stt.Streaming
	if cfg.Live {
		if aoVivo, err = stt.NewStreaming(streamM.Dir(cfg.ModelsDir), 2, cfg.Provider); err != nil {
			return err
		}
		defer aoVivo.Close()
	}

	dir, limpar, err := tts.TempDir()
	if err != nil {
		return err
	}
	defer limpar()

	var vozes tts.Chain
	if !cfg.NoNeural {
		k, err := tts.NewKokoro(tts.KokoroOptions{
			Dir: kokoroM.Dir(cfg.ModelsDir), Model: models.KokoroFile(cfg.KokoroLight),
			VoiceEN: cfg.NeuralVoice, VoicePT: cfg.NeuralVoicePT,
			Speed: cfg.NeuralSpeed, Threads: cfg.Threads, Provider: cfg.Provider,
		})
		if err != nil {
			return err
		}
		defer k.Close()
		vozes = append(vozes, k)
	}
	if say, err := tts.NewSay(cfg.MacVoice, cfg.MacVoicePT, cfg.MacRate, dir); err == nil {
		vozes = append(vozes, say) // reserva (só existe no macOS)
	}
	var synth tts.Synthesizer
	if len(vozes) > 0 {
		synth = vozes
	}

	// 4. O que você já estudou (RAG): perfil + materiais.
	estudos, motivo := abrirEstudos(ctx, cfg, chat)
	if estudos != nil {
		defer estudos.Close()
	}

	// 5. O cérebro.
	opts := tutor.Options{
		Threshold:   cfg.Threshold,
		MaxHistory:  cfg.HistorySize,
		MaxAttempts: cfg.Attempts,
		Corrections: cfg.Corrections,
		EarlyWords:  cfg.EarlyVoice,
		Guardrail:   cfg.Guardrail,
		Log:         log.Warn,
	}
	if estudos != nil {
		opts.Knowledge = estudos
	}
	if analisador != nil {
		opts.Analyzer = analisador
	}
	professor := tutor.New(chat, ouvido, opts)

	for range 1 + btoi(analisador != nil) {
		if err := <-aquecido; err != nil {
			fmt.Println("⚠ Não consegui pré-carregar um modelo (a primeira resposta vai demorar mais):", err)
		}
	}
	fmt.Printf("Modelo: %s (contexto %d tokens, fica na memória por %s) · Whisper: %s · Voz: %s (tudo carregado em %.1fs)\n",
		chat.Model(), cfg.NumCtx, cfg.KeepAliveFor, cfg.Whisper, vozes.Name(), time.Since(inicio).Seconds())

	// 6. O modo escolhido.
	switch cfg.Mode {
	case "terminal":
		return terminal.Run(ctx, professor, synth, dir)
	default:
		srv := server.New(professor, synth, cfg.Timeout, log).WithStudies(estudos, motivo).WithPrefetch(cfg.Prefetch).WithDialogue(chat)
		if filtro != nil {
			srv.WithHandsFree(filtro, float32(cfg.Pause), aoVivo, cfg.Transcription == "live")
		}
		return srv.Run(ctx, cfg.Addr, func(url string) {
			fmt.Printf("Professor no ar em %s  (Ctrl+C para sair)\n", url)
			if cfg.OpenBrowser {
				abrirNavegador(url)
			}
		})
	}
}

// abrirEstudos liga o RAG se o modelo de embeddings estiver no Ollama e lê os
// materiais novos da pasta. Sem ele, o professor funciona igual, só não usa os materiais.
func abrirEstudos(ctx context.Context, cfg config.Config, chat *llm.Client) (*knowledge.Base, string) {
	if cfg.Embed == "" {
		return nil, "desligado pela flag -embed"
	}
	if !chat.HasModel(ctx, cfg.Embed) {
		motivo := fmt.Sprintf("rode 'ollama pull %s' e reinicie", cfg.Embed)
		fmt.Println("⚠ Seus estudos (RAG) estão desligados:", motivo)
		return nil, motivo
	}
	arm, onde, err := abrirArmazem(ctx, cfg)
	if err != nil {
		fmt.Println("⚠ Seus estudos (RAG) estão desligados:", err)
		return nil, err.Error()
	}
	base, err := knowledge.OpenWith(ctx, arm, cfg.MaterialsDir, chat.NewEmbedder(cfg.Embed), chat)
	if err != nil {
		_ = arm.Close()
		fmt.Println("⚠ Seus estudos (RAG) estão desligados:", err)
		return nil, err.Error()
	}
	base.WithThreshold(cfg.RAGThreshold)
	if err := base.Sync(ctx, os.Stdout); err != nil {
		fmt.Println("⚠ Não consegui ler a pasta de materiais:", err)
	}
	fmt.Printf("Seus estudos: %d materiais (pasta %s/) · guardados em %s\n", len(base.Materials()), cfg.MaterialsDir, onde)
	fmt.Println("Busca nos materiais:", descreverBusca(base))
	return base, ""
}

// erroDeUso marca um erro de flags ou configuração: o programa sai com o
// código 2, como é o costume em linha de comando.
type erroDeUso struct{ error }

func (e erroDeUso) Unwrap() error { return e.error }

// usoErrado embrulha o erro da configuração; a ajuda (-h) passa direto.
func usoErrado(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	return erroDeUso{err}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func abrirNavegador(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	_ = cmd.Start()
}
