# Configurações (flags)

`make iniciar ARGS="-limiar 0.6 -voz-neural bf_emma"` ou `go run ./cmd/professor -h` para ver todas.

| Flag | Padrão | O que faz |
|---|---|---|
| `-modo` | `web` | `web` (navegador) ou `terminal` |
| `-addr` | `localhost:8080` | endereço do servidor web |
| `-abrir` | `true` | abre o navegador ao iniciar |
| `-modelo` | `llama3.1:8b` | modelo do Ollama |
| `-contexto` | `16384` | janela de contexto do Ollama em tokens (`num_ctx`). O padrão do Ollama é pequeno e **corta o que passa sem avisar**. Cada 8k tokens a mais usa ~1 GB de RAM |
| `-manter` | `60m` | quanto tempo o Ollama mantém o Llama na memória depois do último uso (`30m`, `2h`, `-1` = sempre) |
| `-descarregar` | `true` | tira o Llama da memória quando você fecha o professor |
| `-voz-neural` | `af_heart` | voz em inglês: `af_heart`, `af_bella`, `am_michael`, `bf_emma`, `bm_george`… |
| `-voz-neural-pt` | `pf_dora` | voz das dicas: `pf_dora`, `pm_alex`, `pm_santa` |
| `-velocidade-neural` | `1.0` | velocidade base da voz neural (no navegador, o controle de velocidade multiplica este valor; no terminal, use esta flag: `make terminal ARGS="-velocidade-neural 0.85"`) |
| `-modelos` | `modelos` | pasta dos modelos de fala |
| `-whisper` | `small` | `tiny`, `base`, `small`, `medium` ou `turbo` (maior = mais preciso e mais lento) |
| `-threads` | `4` | threads do Whisper e do Kokoro |
| `-provider` | `cpu` | `cpu` ou `coreml` (tenta usar o acelerador do Mac) |
| `-sem-neural` | `false` | não usar a voz neural |
| `-voz` / `-voz-pt` | `Samantha` / `Luciana` | vozes do macOS (reserva) |
| `-velocidade` | `170` | palavras por minuto da voz do macOS |
| `-limiar` | `0.5` | confiança abaixo disso = pronúncia suspeita |
| `-tentativas` | `3` | tentativas por frase no treino |
| `-historico` | `40` | mensagens da conversa atual que ele lembra |
| `-timeout` | `3m` | tempo máximo de uma resposta |
| `-ollama` | `localhost:11434` | endereço do Ollama (ou a variável `OLLAMA_URL`) |
| `-embed` | `nomic-embed-text` | modelo de embeddings do RAG (`""` desliga) |
| `-materiais` / `-dados` | `materiais` / `dados` | pastas dos materiais e da base de conhecimento |
| `-banco` | `$DATABASE_URL` | Postgres com pgvector (ex.: `postgres://professor:professor@localhost:5433/professor`); vazio = arquivo `dados/conhecimento.json` |
| `-rag-limiar` | `0` | similaridade mínima da busca nos materiais; `0` = a da calibração (ou 0,45) |
| `-vad` | `true` | filtrar silêncio e ruído antes do Whisper (precisa estar ligado para o mãos livres) |
| `-vad-limiar` | `0.5` | sensibilidade do detector de voz (mais alto = exige fala mais clara) |
| `-pausa` | `0.7` | mãos livres: segundos de silêncio que encerram a sua fala |
| `-ao-vivo` | `true` | legendas ao vivo enquanto você fala (modelo de ~75 MB, só inglês) |
| `-transcricao` | `whisper` | transcrição final no mãos livres: `whisper` (mais precisa) ou `ao-vivo` (bem mais rápida, só inglês, um pouco menos precisa) |
| `-correcoes` | `true` | análise das correções em paralelo (cartão + correção falada) |
| `-guardrail` | `true` | verificar em paralelo se o pedido é sobre aprender inglês |
| `-modelo-analise` | *(vazio)* | modelo só para correções, guardrail e tradução (ex.: `llama3.2:3b`); vazio = o mesmo da conversa |
| `-limite-resposta` | `150` | máximo de tokens por resposta |
| `-preparar` | `true` | adianta a tradução e as sugestões de cada resposta, para o clique ser instantâneo |
| `-voz-cedo` | `6` | começa a falar na primeira vírgula depois de N palavras (`0` = só frases inteiras) |
| `-kokoro-leve` | `false` | Kokoro int8 (~130 MB em vez de ~330 MB) |

## Testando o que deixa mais rápido

Use a linha ⏱ de cada resposta para comparar. As receitas:

| Para testar | Comando | O que observar |
|---|---|---|
| LLM menor na conversa | `ollama pull llama3.2:3b` e `make iniciar ARGS="-modelo llama3.2:3b"` | "pensar" deve cair bastante; veja se a conversa continua boa |
| LLM menor só na análise | `make iniciar ARGS="-modelo-analise llama3.2:3b"` | "corrigir" cai e roda em paralelo de verdade |
| Transcrição ao vivo como final | `make iniciar ARGS="-transcricao ao-vivo"` (com mãos livres) | "ouvir" praticamente some |
| Kokoro leve | `make iniciar ARGS="-kokoro-leve"` | "voz" (no container de testes, Intel, o int8 foi *mais lento*; no Apple Silicon pode ser diferente: meça) |
| Acelerador do Mac | `make iniciar ARGS="-provider coreml"` | "ouvir" e "voz" |
| Sem a voz cedo | `make iniciar ARGS="-voz-cedo 0"` | "frase" sobe; compare a naturalidade |

Whisper mais rápido (e menos preciso): `make iniciar ARGS="-whisper base"`. O `tiny` às vezes repete a frase ("I go. I go. I go."); o programa corta essa repetição, mas o `small` quase não erra.
