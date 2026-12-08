// Package config junta todas as configurações do professor (flags da linha de comando).
package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"time"
)

// Config é a configuração da aplicação inteira.
type Config struct {
	Modo  string // "web" ou "terminal"
	Addr  string // endereço do servidor web
	Abrir bool   // abrir o navegador ao subir (web)

	OllamaURL   string
	Modelo      string
	Contexto    int    // num_ctx do Ollama (tokens)
	Manter      string // keep_alive do Ollama
	Descarregar bool   // tirar o modelo da memória ao sair

	Embed     string  // modelo de embeddings do Ollama (RAG)
	Dados     string  // pasta do perfil e da base de conhecimento
	Materiais string  // pasta dos materiais estudados
	Banco     string  // Postgres com pgvector (vazio = arquivo dados/conhecimento.json)
	RAGLimiar float64 // similaridade mínima da busca (0 = a calibrada, ou o padrão)

	Modelos  string // pasta dos modelos de fala
	Whisper  string // tamanho do Whisper
	Threads  int
	Provider string // cpu ou coreml

	VozNeural   string
	VozNeuralPT string
	VelNeural   float64
	SemNeural   bool

	VozMac   string
	VozMacPT string
	VelMac   int

	VAD            bool    // filtrar silêncio e ruído antes do Whisper
	VADLimiar      float64 // sensibilidade do VAD
	Correcoes      bool    // análise das correções em paralelo
	ModeloAnalise  string  // modelo do Ollama para a análise (vazio = o mesmo da conversa)
	VozCedo        int     // começa a falar na vírgula depois de N palavras (0 = desliga)
	KokoroLeve     bool    // Kokoro int8
	Pausa          float64 // mãos livres: silêncio que encerra a fala
	Guardrail      bool    // verificar se o pedido é sobre aprender inglês
	LimiteResposta int     // máximo de tokens por resposta
	Preparar       bool    // adianta tradução e sugestões de cada resposta
	AoVivo         bool    // legendas ao vivo (modelo online)
	Transcricao    string  // whisper ou ao-vivo (transcrição final no mãos livres)
	Limiar         float64
	MaxHistorico   int
	Tentativas     int

	Timeout time.Duration
}

// Load lê as flags e confere os valores. Devolve flag.ErrHelp quando o pedido
// foi só a ajuda (-h), e um erro com mensagem clara se algo estiver errado.
func Load(args []string) (Config, error) {
	var c Config
	fs := flag.NewFlagSet("professor", flag.ContinueOnError)

	fs.StringVar(&c.Modo, "modo", "web", "web (navegador + WebSocket) ou terminal")
	fs.StringVar(&c.Addr, "addr", "localhost:8080", "endereço do servidor web")
	fs.BoolVar(&c.Abrir, "abrir", true, "abrir o navegador ao iniciar (modo web)")

	fs.StringVar(&c.OllamaURL, "ollama", envOu("OLLAMA_URL", "http://localhost:11434"), "URL do Ollama (padrão: $OLLAMA_URL)")
	fs.StringVar(&c.Modelo, "modelo", "llama3.1:8b", "modelo do Ollama")
	fs.IntVar(&c.Contexto, "contexto", 16384, "janela de contexto do Ollama em tokens (num_ctx); cada 8k usa ~1 GB de RAM a mais")
	fs.StringVar(&c.Manter, "manter", "60m", "quanto tempo o Ollama mantém o modelo carregado (ex.: 30m, 2h, -1 = sempre)")
	fs.BoolVar(&c.Descarregar, "descarregar", true, "tirar o modelo da memória ao fechar o professor")
	fs.StringVar(&c.Embed, "embed", "nomic-embed-text", "modelo de embeddings do Ollama para o RAG (\"\" desliga)")
	fs.StringVar(&c.Dados, "dados", "dados", "pasta do seu perfil e da base de conhecimento")
	fs.StringVar(&c.Materiais, "materiais", "materiais", "pasta dos materiais que você estudou (.txt, .md, .pdf)")
	fs.StringVar(&c.Banco, "banco", os.Getenv("DATABASE_URL"), "Postgres com pgvector, ex.: postgres://professor:senha@localhost:5432/professor (padrão: $DATABASE_URL; vazio = arquivo JSON)")
	fs.Float64Var(&c.RAGLimiar, "rag-limiar", 0, "similaridade mínima da busca nos materiais (0 = a da calibração; rode 'professor calibrar')")
	fs.StringVar(&c.Modelos, "modelos", "modelos", "pasta dos modelos de fala (baixados na primeira vez)")
	fs.StringVar(&c.Whisper, "whisper", "small", "tamanho do Whisper: tiny, base, small, medium, turbo")
	fs.IntVar(&c.Threads, "threads", 4, "threads para o Whisper e o Kokoro")
	fs.StringVar(&c.Provider, "provider", "cpu", "onde rodar os modelos de fala: cpu ou coreml")

	fs.StringVar(&c.VozNeural, "voz-neural", "af_heart", "voz neural em inglês (af_heart, af_bella, am_michael, bf_emma, bm_george…)")
	fs.StringVar(&c.VozNeuralPT, "voz-neural-pt", "pf_dora", "voz neural em português (pf_dora, pm_alex, pm_santa)")
	fs.Float64Var(&c.VelNeural, "velocidade-neural", 1.0, "velocidade da voz neural (0.5 a 2)")
	fs.BoolVar(&c.SemNeural, "sem-neural", false, "não usar a voz neural")

	fs.StringVar(&c.VozMac, "voz", "Samantha", "voz em inglês do macOS (reserva)")
	fs.StringVar(&c.VozMacPT, "voz-pt", "Luciana", "voz em português do macOS (reserva)")
	fs.IntVar(&c.VelMac, "velocidade", 170, "palavras por minuto da voz do macOS")

	fs.BoolVar(&c.VAD, "vad", true, "filtrar silêncio e ruído antes do Whisper (evita frases inventadas)")
	fs.Float64Var(&c.VADLimiar, "vad-limiar", 0.5, "sensibilidade do VAD (0 a 1; mais alto = exige fala mais clara)")
	fs.BoolVar(&c.Correcoes, "correcoes", true, "analisar cada fala em paralelo e mostrar/falar as correções")
	fs.StringVar(&c.ModeloAnalise, "modelo-analise", "", "modelo do Ollama só para a análise das correções (ex.: llama3.2:3b); vazio = o mesmo da conversa")
	fs.IntVar(&c.VozCedo, "voz-cedo", 6, "começa a falar na primeira vírgula depois de N palavras (0 = só frases inteiras)")
	fs.BoolVar(&c.Guardrail, "guardrail", true, "verificar em paralelo se o pedido é sobre aprender inglês (recusa receitas, código etc.)")
	fs.BoolVar(&c.Preparar, "preparar", true, "adianta a tradução e as sugestões de cada resposta (melhor com OLLAMA_NUM_PARALLEL=3)")
	fs.IntVar(&c.LimiteResposta, "limite-resposta", 150, "máximo de tokens por resposta da conversa (garante respostas curtas)")
	fs.Float64Var(&c.Pausa, "pausa", 0.7, "mãos livres: segundos de silêncio que encerram a sua fala")
	fs.BoolVar(&c.AoVivo, "ao-vivo", true, "legendas ao vivo enquanto você fala (baixa um modelo de ~75 MB, só inglês)")
	fs.StringVar(&c.Transcricao, "transcricao", "whisper", "transcrição final no mãos livres: whisper (mais precisa) ou ao-vivo (mais rápida, só inglês)")
	fs.BoolVar(&c.KokoroLeve, "kokoro-leve", false, "usar o Kokoro int8 (~130 MB, mais rápido, um pouco menos natural)")
	fs.Float64Var(&c.Limiar, "limiar", 0.5, "confiança abaixo disso = pronúncia suspeita (0 a 1)")
	fs.IntVar(&c.MaxHistorico, "historico", 40, "quantas mensagens da conversa atual o professor lembra")
	fs.IntVar(&c.Tentativas, "tentativas", 3, "tentativas por frase no treino de pronúncia")
	fs.DurationVar(&c.Timeout, "timeout", 3*time.Minute, "tempo máximo de uma resposta")

	if err := fs.Parse(args); err != nil {
		return Config{}, err // flag.ErrHelp quando o pedido foi -h
	}
	if err := c.validar(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// validar confere as combinações que as flags sozinhas não garantem.
func (c Config) validar() error {
	if c.Modo != "web" && c.Modo != "terminal" {
		return fmt.Errorf("modo inválido %q: use web ou terminal", c.Modo)
	}
	if c.Contexto != 0 && (c.Contexto < 2048 || c.Contexto > 131072) {
		return errors.New("contexto inválido: use de 2048 a 131072 tokens")
	}
	if c.Manter != "-1" && c.Manter != "0" {
		if _, err := time.ParseDuration(c.Manter); err != nil {
			return fmt.Errorf("manter inválido %q: use algo como 30m, 2h ou -1", c.Manter)
		}
	}
	if c.Transcricao != "whisper" && c.Transcricao != "ao-vivo" {
		return errors.New("transcricao inválida: use whisper ou ao-vivo")
	}
	if c.Transcricao == "ao-vivo" && !c.AoVivo {
		return errors.New("-transcricao ao-vivo precisa de -ao-vivo=true")
	}
	switch c.Whisper {
	case "tiny", "base", "small", "medium", "turbo":
	default:
		return fmt.Errorf("whisper inválido %q: use tiny, base, small, medium ou turbo", c.Whisper)
	}
	return nil
}

func envOu(nome, padrao string) string {
	if v := os.Getenv(nome); v != "" {
		return v
	}
	return padrao
}
