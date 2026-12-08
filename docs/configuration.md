# Configurações (flags)

`make run ARGS="-threshold 0.6 -voice bf_emma"` ou `go run ./cmd/echo-teacher -h` para ver todas.

| Flag | Padrão | O que faz |
|---|---|---|
| `-mode` | `web` | `web` (navegador) ou `terminal` |
| `-addr` | `localhost:8080` | endereço do servidor web |
| `-open` | `true` | abre o navegador ao iniciar |
| `-model` | `llama3.1:8b` | modelo do Ollama |
| `-num-ctx` | `16384` | janela de contexto do Ollama em tokens (`num_ctx`). O padrão do Ollama é pequeno e **corta o que passa sem avisar**. Cada 8k tokens a mais usa ~1 GB de RAM |
| `-keep-alive` | `60m` | quanto tempo o Ollama mantém o Llama na memória depois do último uso (`30m`, `2h`, `-1` = sempre) |
| `-unload` | `true` | tira o Llama da memória quando você fecha o professor |
| `-voice` | `af_heart` | voz em inglês: `af_heart`, `af_bella`, `am_michael`, `bf_emma`, `bm_george`… |
| `-voice-pt` | `pf_dora` | voz das dicas: `pf_dora`, `pm_alex`, `pm_santa` |
| `-voice-speed` | `1.0` | velocidade base da voz neural (no navegador, o controle de velocidade multiplica este valor; no terminal, use esta flag: `make terminal ARGS="-voice-speed 0.85"`) |
| `-models` | `modelos` | pasta dos modelos de fala |
| `-whisper` | `small` | `tiny`, `base`, `small`, `medium` ou `turbo` (maior = mais preciso e mais lento) |
| `-threads` | `4` | threads do Whisper e do Kokoro |
| `-provider` | `cpu` | `cpu` ou `coreml` (tenta usar o acelerador do Mac) |
| `-no-neural` | `false` | não usar a voz neural |
| `-mac-voice` / `-mac-voice-pt` | `Samantha` / `Luciana` | vozes do macOS (reserva) |
| `-mac-rate` | `170` | palavras por minuto da voz do macOS |
| `-threshold` | `0.5` | confiança abaixo disso = pronúncia suspeita |
| `-attempts` | `3` | tentativas por frase no treino |
| `-history` | `40` | mensagens da conversa atual que ele lembra |
| `-timeout` | `3m` | tempo máximo de uma resposta |
| `-ollama` | `localhost:11434` | endereço do Ollama (ou a variável `OLLAMA_URL`) |
| `-embed` | `nomic-embed-text` | modelo de embeddings do RAG (`""` desliga) |
| `-config` | `echo-teacher.conf` (se existir) | arquivo de configuração |
| `-api-url` | vazio | servidor compatível com a API da OpenAI para a conversa (vazio = Ollama local) |
| `-api-key` | `$ECHO_API_KEY` | chave da API |
| `-memory` | `true` | lembrar entre as aulas: erros, vocabulário, resumos e fatos que você contou |
| `-materials` / `-data` | `materiais` / `dados` | pastas dos materiais e da base de conhecimento |
| `-db` | `$DATABASE_URL` | Postgres com pgvector (ex.: `postgres://professor:professor@localhost:5433/professor`); vazio = arquivo `dados/conhecimento.json` |
| `-rag-threshold` | `0` | similaridade mínima da busca nos materiais; `0` = a da calibração (ou 0,45) |
| `-vad` | `true` | filtrar silêncio e ruído antes do Whisper (precisa estar ligado para o mãos livres) |
| `-vad-threshold` | `0.5` | sensibilidade do detector de voz (mais alto = exige fala mais clara) |
| `-pause` | `0.7` | mãos livres: segundos de silêncio que encerram a sua fala |
| `-live` | `true` | legendas ao vivo enquanto você fala (modelo de ~75 MB, só inglês) |
| `-transcription` | `whisper` | transcrição final no mãos livres: `whisper` (mais precisa) ou `ao-vivo` (bem mais rápida, só inglês, um pouco menos precisa) |
| `-corrections` | `true` | análise das correções em paralelo (cartão + correção falada) |
| `-guardrail` | `true` | verificar em paralelo se o pedido é sobre aprender inglês |
| `-analysis-model` | *(vazio)* | modelo só para correções, guardrail e tradução (ex.: `llama3.2:3b`); vazio = o mesmo da conversa |
| `-reply-limit` | `150` | máximo de tokens por resposta |
| `-prefetch` | `true` | adianta a tradução e as sugestões de cada resposta, para o clique ser instantâneo |
| `-early-voice` | `6` | começa a falar na primeira vírgula depois de N palavras (`0` = só frases inteiras) |
| `-kokoro-light` | `false` | Kokoro int8 (~130 MB em vez de ~330 MB) |

## Testando o que deixa mais rápido

Use a linha ⏱ de cada resposta para comparar. As receitas:

| Para testar | Comando | O que observar |
|---|---|---|
| LLM menor na conversa | `ollama pull llama3.2:3b` e `make run ARGS="-model llama3.2:3b"` | "pensar" deve cair bastante; veja se a conversa continua boa |
| LLM menor só na análise | `make run ARGS="-analysis-model llama3.2:3b"` | "corrigir" cai e roda em paralelo de verdade |
| Transcrição ao vivo como final | `make run ARGS="-transcription live"` (com mãos livres) | "ouvir" praticamente some |
| Kokoro leve | `make run ARGS="-kokoro-light"` | "voz" (no container de testes, Intel, o int8 foi *mais lento*; no Apple Silicon pode ser diferente: meça) |
| Acelerador do Mac | `make run ARGS="-provider coreml"` | "ouvir" e "voz" |
| Sem a voz cedo | `make run ARGS="-early-voice 0"` | "frase" sobe; compare a naturalidade |

Whisper mais rápido (e menos preciso): `make run ARGS="-whisper base"`. O `tiny` às vezes repete a frase ("I go. I go. I go."); o programa corta essa repetição, mas o `small` quase não erra.

## Arquivo de configuração

Em vez de repetir flags, crie um `echo-teacher.conf` na pasta de onde você sobe o professor (ou aponte outro com `-config`). Uma linha `flag = valor` por opção, com os mesmos nomes das flags; `#` começa um comentário. O que vier na linha de comando vale mais que o arquivo. Há um modelo em `echo-teacher.conf.example`.

```
model = llama3.1:8b
whisper = base
voice-speed = 0.9
```

## Outro modelo na conversa

**Na tela:** em Ajustes → "Modelo da conversa" aparecem os modelos instalados no Ollama; trocar vale a partir da próxima fala (o primeiro uso carrega o modelo e demora um pouco). Para baixar outro: `ollama pull nome-do-modelo`.

**API compatível com a OpenAI** (OpenAI, Groq, OpenRouter, LM Studio, vLLM...):

```
api-url = https://api.openai.com/v1
api-key = sk-...
model = gpt-4o-mini
```

Com `-api-url` é obrigatório dizer o `-model`. A chave também pode vir da variável `ECHO_API_KEY`. Nesse modo **o texto das suas falas sai da sua máquina** e vai para esse servidor (conversa, correções, traduções e o resumo da aula); o áudio continua local, e o professor avisa disso ao subir e nos Ajustes. Os materiais de estudo continuam usando o Ollama local para os embeddings.

## Nível

Em Ajustes → "Nível do inglês do professor": iniciante (frases curtas, palavras comuns, dicas em português), intermediário (conversa natural) ou avançado (expressões, sem português). Ao trocar, a velocidade da voz acompanha (0,80×, 0,90× e 1,00×) e você pode ajustar depois. "Do meu perfil" usa o nível de Meus estudos.
