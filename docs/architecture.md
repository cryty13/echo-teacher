# Estrutura do projeto

> A página agora é um app React + TypeScript em `web/` (Vite). O build fica em `internal/server/web/` e vai embutido no binário; `make web` recompila.


Layout padrão de Go: **um único `main`** em `cmd/`, e todo o resto em pacotes dentro de `internal/`, cada um com uma responsabilidade.

```
echo-teacher/
├── cmd/
│   └── professor/
│       └── main.go          ← único main: lê a config, monta as peças, escolhe o modo
├── internal/
│   ├── config/              ← flags da linha de comando
│   ├── models/              ← baixa e extrai os modelos de fala (http + bzip2 + tar)
│   ├── llm/                 ← cliente do Ollama (com streaming)
│   ├── stt/                 ← Whisper (sherpa-onnx) + transcrição ao vivo (zipformer)
│   ├── vad/                 ← detector de voz (Silero): filtra silêncio e acha o fim da fala
│   ├── timing/              ← mede quanto cada etapa leva
│   ├── tts/                 ← Kokoro dentro do programa, say do macOS e a cadeia com reserva
│   ├── audio/               ← WAV (ler e gravar), gravação (sox) e reprodução (afplay)
│   ├── pronunciation/       ← compara a frase-alvo com o que foi ouvido
│   ├── tutor/               ← o CÉREBRO: conversa, correções, guardrail, modos, treino, tradução
│   ├── knowledge/           ← RAG: perfil, materiais, embeddings, busca, calibração;
│   │                          guardado em JSON ou no Postgres com pgvector
│   ├── dialogue/            ← 🎧 diálogos: roteiro por tema, elenco e uma voz por personagem
│   ├── ws/                  ← servidor WebSocket (RFC 6455) só com a biblioteca padrão
│   ├── server/              ← HTTP + WebSocket + mãos livres (escuta.go) + a página web
│   │   └── web/index.html
│   └── terminal/            ← o modo terminal
├── scripts/
│   ├── instalar.sh
│   ├── ollama-paralelo.sh   ← Ollama com 3 pedidos ao mesmo tempo
│   ├── bibliotecas-nativas.sh ← copia as .so do sherpa-onnx para a imagem Docker
├── docker-compose.yml       ← só o banco: Postgres com pgvector
├── Dockerfile               ← o professor numa imagem: guardado para um servidor Linux (não usado hoje)
├── modelos/                 ← Whisper e Kokoro (baixados pelo programa; fora do git)
├── materiais/               ← seus materiais de estudo (fora do git)
├── dados/                   ← perfil e base de conhecimento (fora do git)
├── Makefile
└── go.mod
```

### Quem depende de quem

```
cmd/echo-teacher ──► config, models, llm, stt, tts, knowledge, tutor, server, terminal

server ───┐
          ├──► tutor ──► pronunciation, llm, stt, tts (só tipos)
terminal ─┘
server ──► ws, audio
terminal ──► audio
stt, tts ──► sherpa-onnx (cgo) + audio;  tts ──► espeak-ng (cgo)
```

**A ideia central:** o `tutor` não sabe se está falando com um navegador ou com um terminal. Ele só avisa o que aconteceu, pela interface `tutor.Events` ("transcrevi isto", "escrevi este pedaço", "fale esta frase", "resultado do treino"). O `server` transforma esses avisos em mensagens do WebSocket, e o `terminal` transforma em texto na tela e som no alto-falante. Para criar um app de celular, por exemplo, bastaria outro cliente do mesmo WebSocket, sem tocar no cérebro.

O `tutor` também depende de **interfaces** (`Chatter`, `Transcriber`), não do Ollama nem do Whisper. Por isso os testes usam dublês e rodam sem nenhum serviço no ar, e trocar o Llama por outro LLM é só escrever outro cliente. Foi assim que o Python saiu: só o `stt` e o `tts` mudaram por dentro; o `tutor`, o `server` e a página ficaram iguais.

### Dependências

| Pacote | Para quê |
|---|---|
| `github.com/k2-fsa/sherpa-onnx-go/v2` | rodar o Whisper e o Kokoro (ONNX) dentro do Go; traz as bibliotecas já compiladas para macOS (Intel e Apple Silicon) |
| `github.com/csukuangfj/piper-phonemize-go` | espeak-ng: transforma texto em fonemas para o Kokoro falar português e palavras fora do dicionário inglês; traz os dados embutidos |
| `github.com/ledongthuc/pdf` | ler o texto dos materiais em PDF (Go puro) |

As duas usam **cgo** (chamam código C/C++), por isso o Mac precisa das ferramentas de linha de comando da Apple. O resto (WebSocket, download, WAV) é biblioteca padrão.

### Como a voz escolhe o caminho

- **Inglês:** usa o dicionário de pronúncia do Kokoro (melhor qualidade). Se a frase tiver uma palavra fora dele (nome próprio, número como "2"), a frase inteira vai pelo espeak-ng, para nenhuma palavra ser pulada.
- **Português** (as dicas do treino): sempre pelo espeak-ng, com a voz `pf_dora`.

## Arquitetura

```
 navegador (microfone)                         Go — cmd/echo-teacher
 ─────────────────────                         ─────────────────────────────────────────
 segura o botão ─ audio_start ───────────────► server/session (1 por aluno)
 PCM 16 kHz em pedaços (binário) ────────────►   junta o áudio, vira WAV
 solta o botão ─ audio_end ──────────────────►   tutor.HandleAudio
                                                    │
                                                    ├─► stt (Whisper, no próprio processo)
                                                    └─► llm ──► Ollama /api/chat (streaming)
                                                           │  cada frase completa ↓
 ◄── transcript, delta (texto sendo escrito) ──────────────┘
                                                 fila de fala (goroutine "speaker")
                                                    └─► tts (Kokoro, no próprio processo)
                                                         └─ reserva: say do macOS
 ◄── audio + WAV (binário), frase por frase ─────┘
 toca em sequência, sem buracos
```

**Por que fica rápido:**

- **Streaming do LLM:** a primeira frase vai para a voz assim que termina, sem esperar a resposta inteira.
- **Fila de fala em paralelo:** enquanto o navegador toca a frase 1, o Go já gera o áudio da frase 2, e o LLM já escreve a 3.
- **Áudio em pedaços:** o microfone sobe enquanto você fala, então quando você solta, o áudio já está quase todo no servidor.

**Interrupção (barge-in):** cada resposta é uma **rodada** com número próprio. Quando você começa a falar (`audio_start`), o servidor cancela o contexto da rodada atual. Isso corta o LLM, a voz e a fila de fala. O navegador para o áudio na hora e ignora qualquer mensagem de rodadas antigas.
