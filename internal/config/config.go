// Package config gathers every setting of the teacher (command-line flags and the config file).
package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

// Config is the configuration of the whole application.
type Config struct {
	Mode        string // "web" or "terminal"
	Addr        string // address of the web server
	OpenBrowser bool   // open the browser at start (web)

	// File is the configuration file that was read ("" = none).
	File string

	OllamaURL    string
	APIURL       string // OpenAI-compatible server for the conversation ("" = Ollama)
	APIKey       string
	Model        string
	ModelChosen  bool   // -model came from the command line or the config file
	NumCtx       int    // Ollama's num_ctx (tokens)
	KeepAliveFor string // Ollama's keep_alive
	Unload       bool   // take the model out of memory on exit

	Embed        string  // Ollama embeddings model (RAG)
	DataDir      string  // folder of the profile and the knowledge base
	MaterialsDir string  // folder of the studied materials
	DatabaseURL  string  // Postgres with pgvector (empty = the file dados/conhecimento.json)
	Memory       bool    // remember mistakes, vocabulary, summaries and personal facts between lessons
	RAGThreshold float64 // minimum similarity of the search (0 = the calibrated one, or the default)

	ModelsDir string // folder of the speech models
	Whisper   string // Whisper size
	Threads   int
	Provider  string // cpu or coreml

	NeuralVoice   string
	NeuralVoicePT string
	NeuralSpeed   float64
	NoNeural      bool

	MacVoice   string
	MacVoicePT string
	MacRate    int

	VAD            bool    // filter silence and noise before Whisper
	VADThreshold   float64 // VAD sensitivity
	Corrections    bool    // analyse corrections in parallel
	AnalysisModel  string  // model for the analysis (empty = the same as the conversation)
	EarlyVoice     int     // start speaking at the comma after N words (0 = off)
	KokoroLight    bool    // Kokoro int8
	Pause          float64 // hands-free: the silence that ends the speech
	Guardrail      bool    // check that the request is about learning English
	ReplyLimit     int     // maximum tokens per answer
	Prefetch       bool    // prepare translation and suggestions of each answer ahead
	Live           bool    // live captions (online model)
	Transcription  string  // whisper or live (final transcription in hands-free)
	SpeechLanguage string  // language the student speaks: en, or auto to detect
	Threshold      float64
	HistorySize    int
	Attempts       int

	Timeout time.Duration
}

// Load reads the flags and checks the values. It returns flag.ErrHelp when only
// the help (-h) was asked for, and an error with a clear message when something is wrong.
func Load(args []string) (Config, error) {
	var c Config
	fs := flag.NewFlagSet("echo-teacher", flag.ContinueOnError)

	var file string
	fs.StringVar(&file, "config", "", "arquivo de configuração: uma linha \"flag = valor\" por opção (padrão: "+DefaultFile+", se existir)")
	fs.StringVar(&c.APIURL, "api-url", os.Getenv("ECHO_API_URL"), "servidor compatível com a API da OpenAI para a conversa, ex.: https://api.openai.com/v1 (o texto da conversa sai da sua máquina; vazio = Ollama local)")
	fs.StringVar(&c.APIKey, "api-key", os.Getenv("ECHO_API_KEY"), "chave da API (melhor na variável ECHO_API_KEY ou no arquivo de configuração)")
	fs.StringVar(&c.Mode, "mode", "web", "web (navegador + WebSocket) ou terminal")
	fs.StringVar(&c.Addr, "addr", "localhost:8080", "endereço do servidor web")
	fs.BoolVar(&c.OpenBrowser, "open", true, "abrir o navegador ao iniciar (modo web)")

	fs.StringVar(&c.OllamaURL, "ollama", envOr("OLLAMA_URL", "http://localhost:11434"), "URL do Ollama (padrão: $OLLAMA_URL)")
	fs.StringVar(&c.Model, "model", "llama3.1:8b", "modelo do Ollama")
	fs.IntVar(&c.NumCtx, "num-ctx", 16384, "janela de contexto do Ollama em tokens (num_ctx); cada 8k usa ~1 GB de RAM a mais")
	fs.StringVar(&c.KeepAliveFor, "keep-alive", "60m", "quanto tempo o Ollama mantém o modelo carregado (ex.: 30m, 2h, -1 = sempre)")
	fs.BoolVar(&c.Unload, "unload", true, "tirar o modelo da memória ao fechar o professor")
	fs.StringVar(&c.Embed, "embed", "nomic-embed-text", "modelo de embeddings do Ollama para o RAG (\"\" desliga)")
	fs.StringVar(&c.DataDir, "data", "dados", "pasta do seu perfil e da base de conhecimento")
	fs.StringVar(&c.MaterialsDir, "materials", "materiais", "pasta dos materiais que você estudou (.txt, .md, .pdf)")
	fs.StringVar(&c.DatabaseURL, "db", os.Getenv("DATABASE_URL"), "Postgres com pgvector, ex.: postgres://professor:senha@localhost:5432/professor (padrão: $DATABASE_URL; vazio = arquivo JSON)")
	fs.BoolVar(&c.Memory, "memory", true, "lembrar entre as aulas: erros, vocabulário, resumo de cada aula e fatos que você contou (fica no seu banco ou em dados/memory.json)")
	fs.Float64Var(&c.RAGThreshold, "rag-threshold", 0, "similaridade mínima da busca nos materiais (0 = a da calibração; rode 'echo-teacher calibrate')")
	fs.StringVar(&c.ModelsDir, "models", "modelos", "pasta dos modelos de fala (baixados na primeira vez)")
	fs.StringVar(&c.Whisper, "whisper", "small", "tamanho do Whisper: tiny, base, small, medium, turbo")
	fs.IntVar(&c.Threads, "threads", 4, "threads para o Whisper e o Kokoro")
	fs.StringVar(&c.Provider, "provider", "cpu", "onde rodar os modelos de fala: cpu ou coreml")

	fs.StringVar(&c.NeuralVoice, "voice", "af_heart", "voz neural em inglês (af_heart, af_bella, am_michael, bf_emma, bm_george…)")
	fs.StringVar(&c.NeuralVoicePT, "voice-pt", "pf_dora", "voz neural em português (pf_dora, pm_alex, pm_santa)")
	fs.Float64Var(&c.NeuralSpeed, "voice-speed", 1.0, "velocidade da voz neural (0.5 a 2)")
	fs.BoolVar(&c.NoNeural, "no-neural", false, "não usar a voz neural")

	fs.StringVar(&c.MacVoice, "mac-voice", "Samantha", "voz em inglês do macOS (reserva)")
	fs.StringVar(&c.MacVoicePT, "mac-voice-pt", "Luciana", "voz em português do macOS (reserva)")
	fs.IntVar(&c.MacRate, "mac-rate", 170, "palavras por minuto da voz do macOS")

	fs.BoolVar(&c.VAD, "vad", true, "filtrar silêncio e ruído antes do Whisper (evita frases inventadas)")
	fs.Float64Var(&c.VADThreshold, "vad-threshold", 0.5, "sensibilidade do VAD (0 a 1; mais alto = exige fala mais clara)")
	fs.BoolVar(&c.Corrections, "corrections", true, "analisar cada fala em paralelo e mostrar/falar as correções")
	fs.StringVar(&c.AnalysisModel, "analysis-model", "", "modelo do Ollama só para a análise das correções (ex.: llama3.2:3b); vazio = o mesmo da conversa")
	fs.IntVar(&c.EarlyVoice, "early-voice", 6, "começa a falar na primeira vírgula depois de N palavras (0 = só frases inteiras)")
	fs.BoolVar(&c.Guardrail, "guardrail", true, "verificar em paralelo se o pedido é sobre aprender inglês (recusa receitas, código etc.)")
	fs.BoolVar(&c.Prefetch, "prefetch", true, "adianta a tradução e as sugestões de cada resposta (melhor com OLLAMA_NUM_PARALLEL=3)")
	fs.IntVar(&c.ReplyLimit, "reply-limit", 150, "máximo de tokens por resposta da conversa (garante respostas curtas)")
	fs.Float64Var(&c.Pause, "pause", 0.7, "mãos livres: segundos de silêncio que encerram a sua fala")
	fs.BoolVar(&c.Live, "live", true, "legendas ao vivo enquanto você fala (baixa um modelo de ~75 MB, só inglês)")
	fs.StringVar(&c.SpeechLanguage, "speech-language", "en", "idioma em que você fala na aula: en (sempre inglês) ou auto (detecta; às vezes entende inglês como português)")
	fs.StringVar(&c.Transcription, "transcription", "whisper", "transcrição final no mãos livres: whisper (mais precisa) ou live (mais rápida, só inglês)")
	fs.BoolVar(&c.KokoroLight, "kokoro-light", false, "usar o Kokoro int8 (~130 MB, mais rápido, um pouco menos natural)")
	fs.Float64Var(&c.Threshold, "threshold", 0.5, "confiança abaixo disso = pronúncia suspeita (0 a 1)")
	fs.IntVar(&c.HistorySize, "history", 40, "quantas mensagens da conversa atual o professor lembra")
	fs.IntVar(&c.Attempts, "attempts", 3, "tentativas por frase no treino de pronúncia")
	fs.DurationVar(&c.Timeout, "timeout", 3*time.Minute, "tempo máximo de uma resposta")

	if err := fs.Parse(args); err != nil {
		return Config{}, err // flag.ErrHelp when the request was -h
	}
	onCommandLine := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { onCommandLine[f.Name] = true })
	used, fromFile, err := applyFile(fs, file, onCommandLine)
	if err != nil {
		return Config{}, err
	}
	c.File = used
	c.ModelChosen = onCommandLine["model"] || fromFile["model"]
	if c.APIURL != "" && !c.ModelChosen {
		return Config{}, errors.New("com -api-url é preciso escolher o modelo: -model nome-do-modelo")
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// validate checks the combinations the flags alone do not guarantee.
func (c Config) validate() error {
	if c.Mode != "web" && c.Mode != "terminal" {
		return fmt.Errorf("modo inválido %q: use web ou terminal", c.Mode)
	}
	if c.NumCtx != 0 && (c.NumCtx < 2048 || c.NumCtx > 131072) {
		return errors.New("contexto inválido: use de 2048 a 131072 tokens")
	}
	if c.KeepAliveFor != "-1" && c.KeepAliveFor != "0" {
		if _, err := time.ParseDuration(c.KeepAliveFor); err != nil {
			return fmt.Errorf("manter inválido %q: use algo como 30m, 2h ou -1", c.KeepAliveFor)
		}
	}
	if c.Transcription != "whisper" && c.Transcription != "live" {
		return errors.New("transcription inválida: use whisper ou live")
	}
	if c.Transcription == "live" && !c.Live {
		return errors.New("-transcription live precisa de -live=true")
	}
	switch c.Whisper {
	case "tiny", "base", "small", "medium", "turbo":
	default:
		return fmt.Errorf("whisper inválido %q: use tiny, base, small, medium ou turbo", c.Whisper)
	}
	return nil
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// DefaultFile is read from the current folder when -config is not given.
const DefaultFile = "echo-teacher.conf"

// applyFile sets the options found in the configuration file, except the
// ones given on the command line (the command line wins). Each line is
// "flag = value"; blank lines and lines starting with # are ignored. It
// returns the file that was read and which options came from it.
func applyFile(fs *flag.FlagSet, path string, onCommandLine map[string]bool) (string, map[string]bool, error) {
	explicit := path != ""
	if !explicit {
		path = DefaultFile
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return "", nil, nil
		}
		return "", nil, fmt.Errorf("arquivo de configuração: %w", err)
	}
	fromFile := map[string]bool{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimLeft(strings.TrimSpace(name), "-")
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if !ok || name == "" {
			return "", nil, fmt.Errorf("%s, linha %d: esperava \"flag = valor\", veio %q", path, i+1, line)
		}
		if name == "config" || fs.Lookup(name) == nil {
			return "", nil, fmt.Errorf("%s, linha %d: opção desconhecida %q (veja as opções com -h)", path, i+1, name)
		}
		fromFile[name] = true
		if onCommandLine[name] {
			continue
		}
		if err := fs.Set(name, value); err != nil {
			return "", nil, fmt.Errorf("%s, linha %d: valor inválido para %q: %w", path, i+1, name, err)
		}
	}
	return path, fromFile, nil
}
