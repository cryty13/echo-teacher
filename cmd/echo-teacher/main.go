// echo-teacher is a voice English teacher that runs on your own machine.
//
//	go run ./cmd/echo-teacher                 # web mode (browser + WebSocket)
//	go run ./cmd/echo-teacher -mode terminal  # terminal mode (sox + the system player)
//	go run ./cmd/echo-teacher models          # only downloads the speech models
//	go run ./cmd/echo-teacher calibrate       # calibrates the search over the materials (RAG)
//
// This is the only main: it reads the configuration, builds the parts and calls the chosen mode.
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
	"strings"
	"syscall"
	"time"

	"github.com/cryty13/echo-teacher/internal/config"
	"github.com/cryty13/echo-teacher/internal/knowledge"
	"github.com/cryty13/echo-teacher/internal/llm"
	"github.com/cryty13/echo-teacher/internal/memory"
	memorypg "github.com/cryty13/echo-teacher/internal/memory/postgres"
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
	case errors.As(err, new(usageError)):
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
		return calibrate(ctx, args[1:])
	}
	onlyModels := len(args) > 0 && args[0] == "models"
	if onlyModels {
		args = args[1:]
	}
	cfg, err := config.Load(args)
	if err != nil {
		return usageErr(err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 1. Speech models: downloaded the first time.
	whisperM, kokoroM, vadM := models.Whisper(cfg.Whisper), models.Kokoro(cfg.KokoroLight), models.VAD()
	streamM := models.Streaming(stt.StreamingFiles())
	toDownload := []models.Model{whisperM, kokoroM, vadM}
	if cfg.Live {
		toDownload = append(toDownload, streamM)
	}
	for _, m := range toDownload {
		if err := models.Ensure(ctx, cfg.ModelsDir, m, os.Stdout); err != nil {
			return err
		}
	}
	if onlyModels {
		fmt.Println("✓ Modelos prontos em", cfg.ModelsDir)
		return nil
	}

	// 2. Language model: a larger context window, kept loaded in memory.
	if cfg.File != "" {
		fmt.Println("Configuração:", cfg.File)
	}
	chat := newChat(cfg, cfg.Model).WithMemory(cfg.NumCtx, cfg.KeepAliveFor).WithLimit(cfg.ReplyLimit)
	if !cfg.ModelChosen {
		// No model was asked for: if the default one is not installed, use one
		// that is, instead of stopping.
		if other := chat.UseInstalled(ctx); other != "" {
			fmt.Printf("⚠ O modelo %q não está instalado: usando %q, que já está no Ollama. Para escolher outro: -model nome (ou Ajustes na tela).\n", cfg.Model, other)
			cfg.Model = other
		}
	}
	if err := chat.Health(ctx); err != nil {
		return err
	}
	// Embeddings (the study materials) always run on the local Ollama.
	ollama := chat
	if chat.Remote() {
		ollama = llm.New(cfg.OllamaURL, "")
		fmt.Printf("⚠ A conversa roda em %s: o texto das falas sai desta máquina. O áudio continua aqui.\n", chat.Provider())
	}
	// A model only for the analysis of corrections (optional). Being a different
	// model, Ollama really runs the analysis in parallel with the conversation.
	var analyzer *llm.Client
	if cfg.AnalysisModel != "" && cfg.AnalysisModel != cfg.Model {
		analyzer = newChat(cfg, cfg.AnalysisModel).WithMemory(8192, cfg.KeepAliveFor)
		if err := analyzer.Health(ctx); err != nil {
			return err
		}
	}

	// Load the models in parallel with Whisper and Kokoro.
	warmed := make(chan error, 2)
	go func() { warmed <- chat.Warm(ctx) }()
	if analyzer != nil {
		go func() { warmed <- analyzer.Warm(ctx) }()
	}
	if cfg.Unload {
		defer func() {
			c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if chat.Unload(c) == nil {
				fmt.Println("Llama descarregado da memória.")
			}
			if analyzer != nil {
				_ = analyzer.Unload(c)
			}
		}()
	}

	// 3. Ear (Whisper) and voice (Kokoro), inside the program.
	start := time.Now()
	ear, err := stt.New(stt.Options{
		Dir: whisperM.Dir(cfg.ModelsDir), Size: cfg.Whisper, Threads: cfg.Threads, Provider: cfg.Provider,
	})
	if err != nil {
		return err
	}
	defer ear.Close()
	var filter *vad.Filter
	if cfg.VAD {
		filter, err = vad.New(vad.Options{
			Model:     filepath.Join(vadM.Dir(cfg.ModelsDir), "silero_vad.onnx"),
			Threshold: float32(cfg.VADThreshold), Threads: 1,
		})
		if err != nil {
			return err
		}
		defer filter.Close()
		ear.WithVAD(filter)
	}
	var live *stt.Streaming
	if cfg.Live {
		if live, err = stt.NewStreaming(streamM.Dir(cfg.ModelsDir), 2, cfg.Provider); err != nil {
			return err
		}
		defer live.Close()
	}

	dir, cleanup, err := tts.TempDir()
	if err != nil {
		return err
	}
	defer cleanup()

	var voices tts.Chain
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
		voices = append(voices, k)
	}
	if say, err := tts.NewSay(cfg.MacVoice, cfg.MacVoicePT, cfg.MacRate, dir); err == nil {
		voices = append(voices, say) // fallback (macOS only)
	}
	var synth tts.Synthesizer
	if len(voices) > 0 {
		synth = voices
	}

	// 4. What the student has studied (RAG): profile and materials.
	studies, reason := openStudies(ctx, cfg, chat, ollama)
	if studies != nil {
		defer studies.Close()
	}

	// 4b. What the teacher remembers between lessons.
	mem := openMemory(ctx, cfg, chat, analyzer)
	if mem != nil {
		defer mem.Close()
	}

	// 5. The brain.
	opts := tutor.Options{
		Threshold:      cfg.Threshold,
		MaxHistory:     cfg.HistorySize,
		MaxAttempts:    cfg.Attempts,
		Corrections:    cfg.Corrections,
		EarlyWords:     cfg.EarlyVoice,
		SpeechLanguage: speechLanguage(cfg.SpeechLanguage),
		Guardrail:      cfg.Guardrail,
		Log:            log.Warn,
	}
	if studies != nil {
		opts.Knowledge = studies
	}
	if analyzer != nil {
		opts.Analyzer = analyzer
	}
	if mem != nil {
		opts.Memory = mem
	}
	teacher := tutor.New(chat, ear, opts)

	for range 1 + btoi(analyzer != nil) {
		if err := <-warmed; err != nil {
			fmt.Println("⚠ Não consegui pré-carregar um modelo (a primeira resposta vai demorar mais):", err)
		}
	}
	fmt.Printf("Modelo: %s (contexto %d tokens, fica na memória por %s) · Whisper: %s · Voz: %s (tudo carregado em %.1fs)\n",
		chat.Model(), cfg.NumCtx, cfg.KeepAliveFor, cfg.Whisper, voices.Name(), time.Since(start).Seconds())

	// 6. The chosen mode.
	switch cfg.Mode {
	case "terminal":
		return terminal.Run(ctx, teacher, synth, dir)
	default:
		srv := server.New(teacher, synth, cfg.Timeout, log).WithStudies(studies, reason).WithPrefetch(cfg.Prefetch).WithDialogue(chat).WithModels(chat)
		if mem != nil {
			srv.WithMemory(mem)
		}
		if filter != nil {
			srv.WithHandsFree(filter, float32(cfg.Pause), live, cfg.Transcription == "live")
		}
		return srv.Run(ctx, cfg.Addr, func(url string) {
			fmt.Printf("Professor no ar em %s  (Ctrl+C para sair)\n", url)
			if cfg.OpenBrowser {
				openBrowser(url)
			}
		})
	}
}

// openStudies turns the RAG on when the embeddings model is in Ollama and reads
// the new materials in the folder. Without it the teacher works the same, it just does not use the materials.
func openStudies(ctx context.Context, cfg config.Config, chat, ollama *llm.Client) (*knowledge.Base, string) {
	if cfg.Embed == "" {
		return nil, "desligado pela flag -embed"
	}
	if !ollama.HasModel(ctx, cfg.Embed) {
		reason := fmt.Sprintf("os materiais usam o Ollama local: rode 'ollama pull %s' e reinicie", cfg.Embed)
		fmt.Println("⚠ Seus estudos (RAG) estão desligados:", reason)
		return nil, reason
	}
	arm, where, err := openStore(ctx, cfg)
	if err != nil {
		fmt.Println("⚠ Seus estudos (RAG) estão desligados:", err)
		return nil, err.Error()
	}
	base, err := knowledge.OpenWith(ctx, arm, cfg.MaterialsDir, ollama.NewEmbedder(cfg.Embed), chat)
	if err != nil {
		_ = arm.Close()
		fmt.Println("⚠ Seus estudos (RAG) estão desligados:", err)
		return nil, err.Error()
	}
	base.WithThreshold(cfg.RAGThreshold)
	if err := base.Sync(ctx, os.Stdout); err != nil {
		fmt.Println("⚠ Não consegui ler a pasta de materiais:", err)
	}
	fmt.Printf("Seus estudos: %d materiais (pasta %s/) · guardados em %s\n", len(base.Materials()), cfg.MaterialsDir, where)
	fmt.Println("Busca nos materiais:", describeSearch(base))
	return base, ""
}

// usageError marks an error in the flags or configuration: the program exits
// with code 2, as command-line tools do.
type usageError struct{ error }

func (e usageError) Unwrap() error { return e.error }

// usageErr wraps a configuration error; the help (-h) passes through.
func usageErr(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	return usageError{err}
}

// newChat creates the client for the conversation: an OpenAI-compatible
// server when -api-url is set, the local Ollama otherwise.
// speechLanguage turns the flag into what the recogniser expects ("" = detect).
func speechLanguage(flag string) string {
	if l := strings.ToLower(strings.TrimSpace(flag)); l != "auto" {
		return l
	}
	return ""
}

func newChat(cfg config.Config, model string) *llm.Client {
	if cfg.APIURL != "" {
		return llm.NewOpenAI(cfg.APIURL, cfg.APIKey, model)
	}
	return llm.New(cfg.OllamaURL, model)
}

// openMemory opens the memory between lessons: in Postgres when there is a
// database, otherwise in dados/memory.json. Without it the teacher works the
// same, it just starts every lesson from zero.
func openMemory(ctx context.Context, cfg config.Config, chat, analyzer *llm.Client) *memory.Memory {
	if !cfg.Memory {
		return nil
	}
	var (
		store memory.Store
		where string
		err   error
	)
	if cfg.DatabaseURL != "" {
		store, err = memorypg.Open(ctx, cfg.DatabaseURL)
		where = "Postgres"
	} else {
		var js *memory.JSONStore
		if js, err = memory.OpenJSONStore(cfg.DataDir); err == nil {
			store, where = js, js.File()
		}
	}
	if err != nil {
		fmt.Println("⚠ A memória entre aulas está desligada:", err)
		return nil
	}
	summarizer := chat
	if analyzer != nil {
		summarizer = analyzer
	}
	mem, err := memory.New(ctx, store, summarizer)
	if err != nil {
		_ = store.Close()
		fmt.Println("⚠ A memória entre aulas está desligada:", err)
		return nil
	}
	fmt.Println("Memória entre aulas: ligada · guardada em", where)
	return mem
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func openBrowser(url string) {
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
