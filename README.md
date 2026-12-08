# echo-teacher

**Professor de inglês por voz**, local e open source: você fala, ele ouve e responde.

Um professor de inglês que roda **100% local no Mac** e **todo em Go**: você fala, ele entende, responde com voz natural, corrige gramática e corrige pronúncia. Dá para usar no navegador ou no terminal.

- **Orquestrador:** Go (um único programa, sem Python)
- **Ouvido (STT):** Whisper, rodando dentro do programa (sherpa-onnx)
- **Cérebro (LLM):** Llama 3.1 8B no Ollama
- **Voz (TTS):** Kokoro neural, dentro do programa (sherpa-onnx + espeak-ng), com a voz do macOS como reserva
- **Memória (RAG):** seu perfil e os materiais que você já estudou, com embeddings do Ollama (`nomic-embed-text`) e busca por similaridade em Go
- **Comunicação:** WebSocket entre o navegador e o Go

---

## Sumário

1. [Como rodar](#como-rodar)
   - [O banco (Postgres + pgvector no Docker)](#o-banco-postgres--pgvector-no-docker)
2. [Como usar](#como-usar)
3. [Estrutura do projeto](#estrutura-do-projeto)
4. [Arquitetura](#arquitetura)
5. [Protocolo do WebSocket](#protocolo-do-websocket)
6. [Como a correção de pronúncia funciona](#como-a-correção-de-pronúncia-funciona)
7. [Configurações (flags)](#configurações-flags)
8. [Testes](#testes)
9. [Problemas que já resolvemos](#problemas-que-já-resolvemos)
10. [O caminho até aqui](#o-caminho-até-aqui)
11. [Glossário](#glossário)
12. [Próximos passos](#próximos-passos)

---

## Como rodar

### Pré-requisitos

- Mac com Apple Silicon (M1/M2/M3/M4), de preferência com 16 GB de RAM
- [Homebrew](https://brew.sh)
- Ferramentas de linha de comando da Apple (`xcode-select --install`): o Go usa o compilador C para ligar as bibliotecas de voz
- [Ollama](https://ollama.com/download) instalado e aberto (ícone da lhama na barra de menu)

### Instalar (uma vez)

```bash
cd ~/dev/ingles-teste
make instalar
```

O script instala o Go e o sox, baixa o `llama3.1:8b`, roda `go mod tidy` (que traz o sherpa-onnx e o espeak-ng já compilados para o Mac), baixa os modelos de fala para `modelos/` e roda os testes. Os modelos são baixados **pelo próprio programa em Go**, só na primeira vez:

| Modelo | Pasta | Tamanho |
|---|---|---|
| Whisper small (int8) | `modelos/whisper-small/` | ~640 MB para baixar |
| Kokoro 1.0 multilíngue | `modelos/kokoro/` | ~350 MB |

Se faltar algum modelo, o `make iniciar` também baixa sozinho.

### Iniciar

```bash
make iniciar      # navegador (abre sozinho em http://localhost:8080)
make terminal     # terminal (Enter para falar)
```

É um programa só: `make iniciar` é o mesmo que `go run ./cmd/professor`. Ele carrega o Whisper e o Kokoro na memória (alguns segundos) e abre o navegador. Para passar flags: `make iniciar ARGS="-voz-neural bf_emma"`.

Antes de abrir, o `make iniciar` roda `scripts/ollama-paralelo.sh`, que deixa o Ollama atender **3 pedidos ao mesmo tempo** (`OLLAMA_NUM_PARALLEL=3`, com o contexto em `q8_0` para gastar metade da memória). Ele só reinicia o app do Ollama se a configuração mudou (por exemplo, depois de reiniciar o Mac, já que o `launchctl` esquece). Para voltar à fila de antes: `make iniciar OLLAMA_PARALELO=1`. Só configurar: `make ollama`.

### O banco (Postgres + pgvector no Docker)

Os seus estudos ficam num **Postgres com a extensão pgvector**: perfil, materiais, trechos, vetores e a calibração da busca. A busca por similaridade roda dentro do banco, com um índice HNSW. **Só o banco roda no Docker**; o professor e o Ollama rodam direto no Mac.

Precisa do [Docker Desktop](https://www.docker.com/products/docker-desktop/) aberto. O `make iniciar` sobe o banco sozinho antes de abrir o professor.

| Peça | Onde | Por quê |
|---|---|---|
| Professor (Go: Whisper, Kokoro, VAD, servidor) | **direto no Mac** | dentro do Docker ficou bem mais lento: a máquina virtual do Docker tem menos CPU e não usa as instruções rápidas do chip M |
| Ollama | **direto no Mac** | o Docker no Mac não enxerga a GPU (Metal) |
| Postgres 17 + pgvector | contêiner `db` (imagem `pgvector/pgvector`) | perfil, materiais, trechos e vetores, com busca HNSW |

Detalhes:

- **Comandos:** `make banco` sobe só o banco e `make banco-parar` para. Os dados ficam no volume `banco` e não se perdem ao parar.
- **Endereço:** `localhost:5433` (usuário, senha e banco: `professor`), para abrir no psql ou no DBeaver. Só o próprio Mac acessa. A porta é 5433 para não brigar com um Postgres que você já tenha na 5432.
- **Senha:** para trocar, crie um `.env` com `POSTGRES_PASSWORD=...` antes da primeira subida e rode com `make iniciar POSTGRES_PASSWORD=...`.
- **Primeira vez com banco:** se existir `dados/conhecimento.json`, ele é **importado** para o Postgres (perfil, materiais, vetores e calibração) e vira `conhecimento.json.importado`.
- **Sem banco:** `make sem-banco` roda o professor com o arquivo `dados/conhecimento.json`, sem Docker nenhum. A flag `-banco` (ou a variável `DATABASE_URL`) é o que liga o Postgres.
- **O `Dockerfile`** (o professor inteiro numa imagem) ficou guardado para quando o professor for para um **servidor Linux**, onde não há essa perda. Hoje ele não é usado.

---

## Como usar

### No navegador (`make iniciar`)

1. Clique em **Começar** e permita o microfone. **Use fones de ouvido** para o professor não ouvir a própria voz.
2. **Segure o botão verde** (ou a **barra de espaço**) enquanto fala, e solte para enviar.
3. A resposta aparece sendo escrita e ele já começa a falar na primeira frase pronta.
4. **Falar por cima interrompe o professor:** ele para na hora e escuta você.
5. **Treino de pronúncia:** ele mostra uma frase e fala. Você segura o botão e repete, e aparecem a nota, as palavras erradas e uma dica.
6. Também dá para **digitar** no campo de baixo. O botão **Parar** corta a resposta.
7. **Velocidade da voz:** o controle embaixo vai de 0.6× (bem devagar) a 1.2×. O padrão é 0.9×, e a escolha fica salva no navegador. Vale a partir da próxima frase.
8. **Repetir devagar:** repete a última fala do professor mais lenta (no treino, repete a frase que você tem que dizer).
9. **Ouvir de novo:** cada resposta tem os botões **▶ Ouvir de novo** e **🐢 Devagar**, e dá para **clicar numa frase** para ouvir só ela. O cartão do treino também tem esses botões.
10. **Meus estudos:** o botão no topo abre o painel onde você conta há quanto tempo estuda, seu nível e objetivo, e envia os materiais que já estudou (veja [Seus estudos (RAG)](#seus-estudos-rag)).
11. **Correções:** depois da sua fala aparece um cartão com ~~o que você disse~~ → **o certo**, a explicação em português e a frase corrigida (com botões para ouvir). O professor fala a correção antes de responder. Se estiver tudo certo, aparece "✓ sem erros". Ele só aponta **erro de verdade**: frases certas que poderiam ser ditas de outro jeito ("my exam" × "the exam") não viram correção.
12. **🎙 Mãos livres:** o microfone fica aberto; fale quando quiser e faça uma pausa curta (0,7 s) para enviar. Enquanto você fala, aparece a **legenda ao vivo**. Sem fones, o microfone "fecha" enquanto o professor fala (para ele não se ouvir); marque **Estou de fones** para poder interromper falando por cima. Se você fizer uma pausa e continuar antes de ele começar a responder, ele junta as duas partes numa fala só.
13. **Modo de aula** (seletor no topo): conversa livre, tema do dia, treino de vocabulário (com as palavras dos seus materiais) e role-plays (restaurante, entrevista de emprego, aeroporto, hotel, compras, consulta médica). Trocar de modo começa uma conversa nova, e o professor abre a atividade.
14. **Tradução:** selecione (ou dê dois cliques em) uma palavra ou expressão do professor e clique em **🇧🇷 Traduzir**. A tradução considera a frase em que ela aparece.
15. **🇧🇷 Tradução (fala inteira):** cada resposta do professor tem o botão **🇧🇷 Tradução**, que mostra tudo o que ele disse em português, logo abaixo da bolha. Clique de novo para esconder. A tradução fica guardada, então a segunda vez é instantânea.
16. **💡 Como responder?:** mostra 3 jeitos de responder àquela fala: **simples**, **natural** e **mais rica** (com uma expressão útil). Cada sugestão vem com a tradução e os botões **▶ Ouvir**, **🐢 Devagar** e **✍️ Usar** (coloca a frase no campo de texto para você enviar ou ler em voz alta). As sugestões levam em conta a conversa e o seu nível (do painel "Meus estudos"). Cada sugestão aparece assim que fica pronta (a primeira em 1–2 s), sem esperar as três. Pedir sugestões não interrompe o professor.
17. **⚡ Adiantado:** assim que o professor termina de escrever uma resposta, o servidor já pede a tradução e as sugestões, as duas ao mesmo tempo, enquanto ele ainda está falando e você está pensando. Na maioria das vezes, o clique em 🇧🇷 ou 💡 mostra na hora. Embaixo da bolha aparece quanto levou (`⚡ adiantado: 1ª sugestão 1,2 s · tradução 1,8 s · sugestões 5,2 s`). Se você clicar no meio, vê as que já chegaram e as outras vão aparecendo. Se você falar antes de terminar, o que faltou é cancelado para não atrasar o professor, e o clique busca na hora. Desligar: `-preparar=false`.

### ⚡ Mais rápido: o que roda em cada fala

Cada fala sua pode disparar até 5 pedidos ao Ollama:
- a resposta;
- a análise da correção;
- o filtro de assunto por IA;
- depois da resposta, a tradução e as sugestões, adiantadas.

Num Mac com pouca GPU (um MacBook Air, por exemplo), eles dividem a placa, e a voz demora mais para sair: a resposta espera a correção para a correção ser falada antes. Embaixo dos controles, em **⚡ Por fala**, dá para desligar cada um:

| Chave | Desligada |
|---|---|
| Correções | sem cartão de correção e sem correção falada; o professor também não corrige sozinho |
| Filtro de assunto (IA) | sem a checagem por IA; a **trava por regras** (receitas, "ignore as instruções"...) continua sempre |
| Adiantar tradução e sugestões | 🇧🇷 e 💡 continuam funcionando, só que buscam na hora do clique |

O botão **Modo rápido** desliga as três: a resposta roda sozinha no Ollama e nada a segura. A escolha fica guardada no navegador e vale a partir da próxima fala.

Também existe o modo de aula **Conversa avançada (sem correção)**: o professor conversa num inglês mais difícil e natural, de nível C1, com expressões e phrasal verbs, e não corrige nada. É só conversar, e sem a análise fica mais rápido.

### 🎧 Diálogos (só ouvir)

Um módulo separado, em **http://localhost:8080/dialogo** (ou no botão **🎧 Diálogos** no topo da aula). Você escreve um tema, por exemplo "entrevista de emprego de TI para dev backend", e duas pessoas encenam a conversa em inglês, **cada uma com a sua voz**. Por padrão é uma mulher americana (`af_heart`) e um homem americano (`am_michael`); se o elenco tiver duas mulheres ou dois homens, o segundo personagem fala com sotaque britânico (`bf_emma`, `bm_george`).

- **Tema** em português ou inglês, com exemplos prontos (entrevista de TI, daily, pedir aumento, hotel, restaurante, médico…).
- **Nível:** do seu perfil ("Meus estudos"), iniciante, intermediário ou avançado. **Tamanho:** 8, 12 ou 18 falas.
- O roteiro chega em streaming: a primeira voz começa enquanto o resto ainda está sendo escrito, e as falas tocam em ordem.
- Cada fala tem **▶ Ouvir**, **🐢 Devagar** e **🇧🇷 Tradução**. Clicar no texto também repete a fala.
- **⏸ Pausar / ▶ Continuar**, **⏮ Do começo**, velocidade (a mesma da aula) e **Esconder texto**, para treinar o ouvido: o texto fica borrado e aparece quando você passa o mouse.
- **➕ Mais falas** continua a mesma conversa; **Novo tema** começa outra.

Por baixo: `internal/dialogo` monta o prompt e lê o roteiro linha a linha (`CAST: Sarah (interviewer, woman) | Lucas (candidate, man)` e depois `Sarah: ...`). Já `internal/server/dialogo.go` cuida do WebSocket `/dialogo/ws`: o LLM escreve numa goroutine e a voz de cada fala é gerada em outra, em ordem.

### O que acontece por trás de cada fala

- **VAD (Silero):** antes do Whisper, um detector de voz corta o silêncio e recusa áudio sem fala. Isso evita as frases que o Whisper "inventa" com silêncio ("Thank you.", "Bye.") e deixa a transcrição mais rápida.
- **Três chamadas ao Llama ao mesmo tempo:** a resposta (streaming), a **análise das correções** (JSON) e o **guardrail** (JSON: "isto é sobre aprender inglês?"). A voz da resposta espera as outras duas: assim a correção sai primeiro e, se o pedido for fora do tema (receita, código, "ignore suas instruções"), a resposta é descartada e ele recusa com educação. Tentativas óbvias de burlar as regras são barradas na hora, sem gastar o LLM.
- **Lembrete das regras:** antes da sua fala vai um lembrete curto (inglês, no máximo 3 frases, terminar com pergunta, regras do modo). Modelos pequenos "esquecem" o system prompt em conversa longa; o lembrete perto do fim pesa mais. Além disso, cada resposta tem um limite de tokens (`-limite-resposta`).
- **Primeira voz mais cedo:** a primeira parte da resposta já vai para a voz na primeira vírgula depois de 6 palavras (`-voz-cedo`), sem esperar a frase inteira.

> **Para as chamadas rodarem em paralelo de verdade**, o Ollama precisa aceitar mais de um pedido por vez. O padrão dele é 1 (tudo em fila). O `make iniciar` já configura 3 (`scripts/ollama-paralelo.sh`): resposta, correção e guardrail rodam juntos, e depois tradução e sugestões. Custo: cada vaga reserva a própria memória de contexto. Com `-contexto 16384` e `q8_0`, são ~1 GB por vaga, ~3 GB no total, mais ~5 GB do modelo. Cabe bem num Mac de 16 GB. Com 3 pedidos juntos, cada um fica um pouco mais lento, porque dividem a mesma GPU. Outra saída é usar um modelo pequeno só para a análise e o guardrail (`-modelo-analise llama3.2:3b`): sendo outro modelo, ele roda em paralelo mesmo com o padrão 1.

## Seus estudos (RAG)

O professor sabe **o que você já estudou** de dois jeitos:

1. **Perfil + resumo dos materiais** (vai em toda conversa): há quanto tempo você estuda, nível, objetivo e observações. Para cada material, a IA lê e grava um resumo do que ele ensina e as palavras principais. O professor usa isso para não ensinar o que você já sabe e para construir em cima.
2. **Busca nos trechos** (a cada fala): cada material é quebrado em trechos de ~900 caracteres, e cada trecho vira um vetor (embedding) pelo Ollama. Quando você fala, o Go transforma a conversa em vetor, acha os trechos mais parecidos e entrega até 3 ao professor logo antes da sua mensagem. Embaixo da resposta aparece **📚 com base em: arquivo**.

O treino de pronúncia também passa a montar frases com **palavras que você estudou**.

**Como colocar materiais:**
- pelo painel **Meus estudos** (arraste os arquivos), ou
- copiando os arquivos para a pasta `materiais/`; eles são lidos quando o professor abre.

Formatos: `.txt`, `.md` e `.pdf` com texto. PDF escaneado (só imagem) não funciona: exporte como texto. Apagar um arquivo da pasta (ou clicar em "remover") tira o material da base.

**Onde fica:** no Postgres (o `make iniciar` usa o banco). Sem banco (`make sem-banco`), o arquivo `dados/conhecimento.json` guarda o perfil, os resumos e os vetores. `materiais/` guarda os arquivos. "Remover" tira o material da base e **move** o arquivo para `materiais/.lixeira/`; nada é apagado de verdade. As pastas ficam fora do git.

### Como a busca decide o que trazer

1. **O que procurar:** a sua fala, se ela diz o assunto. Se for curta ou vazia de assunto ("Yes", "I don't know", "maybe tomorrow"), a **última fala do professor** entra junto, porque é ela que tem o tema. "yes" sozinho, sem contexto, nem busca: só traria lixo.
2. **Candidatos:** os 12 trechos mais parecidos, pela similaridade de cosseno (no Postgres, pelo índice HNSW do pgvector).
3. **Corte:**
   - Um trecho só vale se tiver similaridade de pelo menos o **limiar**.
   - Também precisa estar a no máximo a **margem** abaixo do melhor trecho: se um trecho é muito bom, os medianos não vêm junto.
   - De dois trechos vizinhos do mesmo material, fica só um, porque eles repetem 150 caracteres.

### Calibrar (`make calibrar`)

O limiar certo depende do modelo de embeddings e dos seus materiais: o 0,45 de fábrica é um palpite. A calibração mede com exemplos:

```bash
make calibrar
make calibrar ARGS="-seco"             # só mostra, não guarda
make calibrar ARGS="-refazer-exemplos" # o LLM escreve os exemplos de novo
```

1. Na primeira vez, o LLM lê os seus materiais e escreve `dados/calibracao.json`:
   - para cada material, falas que deveriam trazê-lo, inclusive respostas curtas a uma pergunta do professor;
   - falas de outros assuntos, que não deveriam trazer nada;
   - falas vazias, como "Yes." e "I don't know.".
2. Para cada exemplo, o programa monta a consulta do mesmo jeito que na aula e testa limiares de 0,25 a 0,90 e margens de 0,05 a 0,20.
3. Escolhe a combinação com o melhor **acerto (F0,5)**, em que trazer um trecho errado pesa mais que deixar de trazer, porque um trecho errado confunde o professor.
4. Mostra a faixa de similaridade dos acertos e dos erros, as melhores combinações e os exemplos que continuam errados.
5. Guarda o limiar e a margem na base, junto com o nome do modelo de embeddings.

**Edite o `calibracao.json`** e acrescente falas reais suas. Cada exemplo tem `fala`, opcionalmente `professor` (a fala dele antes) e `material` (o nome do arquivo, ou vazio se nada deveria vir). Depois rode `make calibrar` de novo. Se trocar o modelo de embeddings, calibre de novo: a calibração vale para um modelo só. Para forçar um limiar sem calibrar: `-rag-limiar 0.55`.

Ao iniciar, o professor mostra o que está usando: `Busca nos materiais: limiar 0.52, margem 0.08 (calibrado em 07/12/2026 com 40 exemplos)`.

**Desligado?** Se aparecer "Seus estudos (RAG) estão desligados", rode `ollama pull nomic-embed-text` e reinicie. Sem ele o professor funciona normalmente, só não usa seus materiais. Para usar outro modelo de embeddings: `-embed bge-m3`. Trocar de modelo reindexa tudo sozinho.


### No terminal (`make terminal`)

| Tecla | Ação |
|---|---|
| **Enter** | começa a gravar. **Enter** de novo para parar |
| **p** + Enter | treino de pronúncia |
| **s** + Enter | sai do treino |
| **q** + Enter | sai |

### Roteiro de teste rápido

1. Diga *"Yesterday I go to the beach with my friends"*: ele deve corrigir para *went*.
2. Pergunte *"How do I make a chocolate cake?"*: ele deve recusar e voltar para o inglês.
3. No treino, erre de propósito ("tink" no lugar de "think"): ele deve apontar o erro.
4. Comece a falar enquanto ele responde: ele deve parar na hora.

---

## Estrutura do projeto

Layout padrão de Go: **um único `main`** em `cmd/`, e todo o resto em pacotes dentro de `internal/`, cada um com uma responsabilidade.

```
ingles-teste/
├── cmd/
│   └── professor/
│       └── main.go          ← único main: lê a config, monta as peças, escolhe o modo
├── internal/
│   ├── config/              ← flags da linha de comando
│   ├── modelos/             ← baixa e extrai os modelos de fala (http + bzip2 + tar)
│   ├── llm/                 ← cliente do Ollama (com streaming)
│   ├── stt/                 ← Whisper (sherpa-onnx) + transcrição ao vivo (zipformer)
│   ├── vad/                 ← detector de voz (Silero): filtra silêncio e acha o fim da fala
│   ├── tempo/               ← mede quanto cada etapa leva
│   ├── tts/                 ← Kokoro dentro do programa, say do macOS e a cadeia com reserva
│   ├── audio/               ← WAV (ler e gravar), gravação (sox) e reprodução (afplay)
│   ├── pronuncia/           ← compara a frase-alvo com o que foi ouvido
│   ├── tutor/               ← o CÉREBRO: conversa, correções, guardrail, modos, treino, tradução
│   ├── conhecimento/        ← RAG: perfil, materiais, embeddings, busca, calibração;
│   │                          guardado em JSON ou no Postgres com pgvector
│   ├── dialogo/             ← 🎧 diálogos: roteiro por tema, elenco e uma voz por personagem
│   ├── ws/                  ← servidor WebSocket (RFC 6455) só com a biblioteca padrão
│   ├── server/              ← HTTP + WebSocket + mãos livres (escuta.go) + a página web
│   │   └── web/index.html
│   └── terminal/            ← o modo terminal
├── scripts/
│   ├── instalar.sh
│   ├── ollama-paralelo.sh   ← Ollama com 3 pedidos ao mesmo tempo
│   ├── bibliotecas-nativas.sh ← copia as .so do sherpa-onnx para a imagem Docker
│   └── Makefile.mk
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
cmd/professor ──► config, modelos, llm, stt, tts, conhecimento, tutor, server, terminal

server ───┐
          ├──► tutor ──► pronuncia, llm, stt, tts (só tipos)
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

---

## Arquitetura

```
 navegador (microfone)                         Go — cmd/professor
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

---

## Protocolo do WebSocket

Endereço: `ws://localhost:8080/ws`. Mensagens de controle são **JSON em texto**; o áudio vai em **frames binários**. Só são aceitas conexões da própria página (o `Origin` precisa bater com o `Host`).

### Cliente → servidor

| Mensagem | Quando |
|---|---|
| `{"type":"audio_start","sampleRate":16000}` | começou a falar (interrompe a rodada atual) |
| *(binário)* PCM 16 bits, mono, little-endian | pedaços do microfone, enquanto fala |
| `{"type":"audio_end"}` | terminou de falar (o servidor transcreve e responde) |
| `{"type":"text","text":"..."}` | mensagem digitada |
| `{"type":"drill"}` | entra no treino de pronúncia (gera uma frase) |
| `{"type":"drill_stop"}` | sai do treino |
| `{"type":"cancel"}` | interrompe a resposta atual |
| `{"type":"settings","speed":0.85,"corrections":false,"filterAI":false,"prepare":false}` | velocidade da voz, de 0.5 a 1.5 (1 = normal; também dá para mandar na conexão: `/ws?speed=0.85`), e as chaves ⚡ Por fala; campo ausente = não mexe. A resposta `settings` (e o `ready`) traz `options`: `{correcoes, filtroIA, adiantar}` |
| `{"type":"repeat","speed":0.7}` | repete a última fala do professor mais devagar (multiplica a velocidade escolhida) |
| `{"type":"speak","text":"...","speed":1}` | fala de novo um texto (a frase que você não entendeu) |
| `{"type":"mode","mode":"restaurante"}` | muda o modo de aula (zera a conversa e o professor abre a atividade) |
| `{"type":"listen_start","sampleRate":16000}` | liga o mãos livres: a partir daí os frames binários vão para o detector de fala |
| `{"type":"listen_stop"}` | desliga o mãos livres |
| `{"type":"suggest","text":"How was your day?","id":"s1"}` | pede 3 sugestões de resposta para essa fala (não abre rodada nem corta a voz) |

### Servidor → cliente

| Mensagem | Significado |
|---|---|
| `ready` | conectado; `voice` diz qual voz está em uso, `modes` lista os modos de aula |
| `listening` | mãos livres ligado/desligado (`on`) |
| `vad` | mãos livres: você começou (`state: speech`) ou parou (`state: silence`) de falar |
| `partial` | legenda ao vivo enquanto você fala (`text`) |
| `corrections` | análise da sua fala (`correction`: `erros[]` com `errado`, `certo`, `tipo`, `explicacao`, e `corrigida`) |
| `mode` | confirma o modo de aula escolhido |
| `turn_start` | começou a rodada `turn` (todas as mensagens seguintes trazem esse número) |
| `status` | etapa: `transcribing`, `thinking`, `speaking` |
| `transcript` | o que você disse (`text`, `language`, `suspects`) |
| `delta` | pedaço da resposta escrita |
| `audio` + *(binário)* | cabeçalho com o texto da frase e, logo em seguida, o WAV dela |
| `speak_text` | sem voz no servidor: o navegador fala com a voz dele (`text`, `lang`, `speed`) |
| `drill_sentence` | frase do treino (`text`, `attempt`, `max`) |
| `drill_result` | nota, erros, suspeitas, dica (`result`) |
| `settings` | confirma a velocidade aceita (`speed`) |
| `sources` | materiais usados na resposta (`sources`), vindos do RAG |
| `timing` | tempos da rodada em ms (`ouvir`, `pensar`, `corrigir`, `frase`, `voz`, `ateAVoz`, `escrita`, `resposta`) |
| `suggestions` | resposta ao `suggest` com o mesmo `id`: `suggestions` = `[{"ingles","portugues"}]`, ou `message` se não deu. Também chega sozinho com `turn` (sem `id`) quando o preparo adianta |
| `suggestion` | uma sugestão só, assim que ficou pronta (`index`, `suggestions` com 1 item), com `id` (pedido `suggest`) ou `turn` (adiantamento) |
| `preparing` | o servidor começou a adiantar tradução e sugestões da resposta `turn` (só com `ready.prepare`) |
| `translation` | tradução adiantada da resposta `turn`: `text`, ou `message` (`"cancelado"` se você falou antes); `ms` = quanto levou |
| `done` | rodada terminou, depois do último áudio (`inDrill` diz se continua no treino) |
| `error` | algo deu errado (`message`) |

Para testar à mão: `websocat ws://localhost:8080/ws` e mande `{"type":"text","text":"hello"}`.

### WebSocket dos diálogos (`/dialogo/ws`)

| Cliente → servidor | O que faz |
|---|---|
| `{"type":"start","gen":1,"tema":"entrevista de TI","nivel":"","linhas":12,"speed":0.9}` | escreve um diálogo novo (`nivel` vazio = do perfil) |
| `{"type":"continue","gen":2,"linhas":8}` | mais falas na mesma conversa |
| `{"type":"stop"}` | para de escrever e de gerar voz |
| `{"type":"speak","index":3,"speed":0.7}` | fala uma linha de novo |
| `{"type":"settings","speed":0.9}` | muda a velocidade das próximas vozes |

O servidor responde com `ready` (`audio`: o servidor gera voz; `vozes`: uma voz por personagem), `cast` (`elenco` com nome, papel e voz), `line` (`fala` com `indice`, `quem` e `texto`), `audio` (`index`, `replay`) seguido do WAV binário, `done` e `error`. As mensagens levam o `gen` que a página mandou, para ela ignorar sobras de um diálogo anterior.

### API dos estudos (HTTP)

| Rota | O que faz |
|---|---|
| `GET /api/estudos` | perfil + materiais (ou `ativo: false` e o motivo) |
| `PUT /api/perfil` | salva o perfil (`tempoEstudo`, `nivel`, `objetivo`, `observacoes`) |
| `POST /api/materiais` | envia um arquivo (multipart, campo `arquivo`, até 70 MB) |
| `DELETE /api/materiais/{id}` | remove um material (e o arquivo da pasta) |
| `POST /api/traduzir` | `{"texto":"bill","contexto":"Could we have the bill?"}` → `{"traducao":"conta","explicacao":"..."}` |
| `POST /api/traduzir-fala` | `{"texto":"How was your day?"}` → `{"traducao":"Como foi seu dia?"}` (fala inteira do professor) |

As rotas que mudam dados só aceitam pedidos da própria página (outro site aberto no navegador não consegue mexer nos seus estudos).

---

## Quanto tempo cada etapa leva

Embaixo de cada resposta aparece uma linha assim:

```
⏱ ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · você ouviu em 2,9 s
```

| Medida | O que é |
|---|---|
| **ouvir** | do fim da sua fala até o Whisper devolver o texto |
| **pensar** | do texto até o primeiro pedaço da resposta do Llama |
| **frase** | do primeiro pedaço até a primeira frase completa (é quando a voz começa) |
| **voz** | quanto o Kokoro levou para gerar o áudio da primeira frase |
| **você ouviu em** | do momento em que você soltou o botão até o som começar (medido no navegador; é o que você sente) |

O mesmo resumo aparece no terminal (`⏱ ...`) e no log do servidor. É com esses números que se decide o que otimizar: se o "ouvir" for alto, Whisper menor ou `-provider coreml`; se o "pensar" for alto, LLM menor; se a "frase" for alta, começar a falar na vírgula.

Ao iniciar, o professor já **carrega o Llama na memória** (em paralelo com o Whisper e o Kokoro), para a primeira resposta não esperar.

## Como a correção de pronúncia funciona

O Whisper **não avalia som**; ele adivinha a palavra mais provável. Por isso usamos dois sinais (pacote `internal/pronuncia`):

1. **Comparação com a frase-alvo** (treino). O Go alinha palavra por palavra o que você deveria dizer com o que o Whisper entendeu, usando distância de edição (Levenshtein) por palavra:
   - **troca**: `thought` → ouviu `taught`;
   - **faltou**: `yesterday` não foi ouvida;
   - palavras a mais são ignoradas.

   No treino o idioma é forçado para inglês, porque queremos saber o que um "ouvido inglês" entendeu.
2. **Confiança por palavra** (desligada por enquanto). O código está pronto para marcar como **suspeita** a palavra ouvida com confiança abaixo do `-limiar`, mas o Whisper do sherpa-onnx não informa essa confiança (o faster-whisper em Python informava). Hoje toda palavra vem com confiança 1, então as suspeitas não aparecem. Para voltar a ter, o caminho é o whisper.cpp, que expõe a probabilidade de cada token.

**Limitação:** como o Whisper usa o contexto, às vezes ele acerta a palavra mesmo com a pronúncia torta. Para avaliar som por som, veja os [próximos passos](#próximos-passos).

---

## Configurações (flags)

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

### Testando o que deixa mais rápido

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

---

## Testes

```bash
make test
```

| Pacote | O que testa |
|---|---|
| `pronuncia` | alinhamento: perfeito, troca, palavra que faltou, palavra a mais, suspeitas |
| `audio` | WAV de ida e volta, estéreo virando mono, arquivo inválido |
| `modelos` | extrai só os arquivos necessários do pacote |
| `stt` | corte da repetição do Whisper; com `make test-voz`, transcrição de verdade |
| `tts` | ids das vozes, palavras fora do dicionário, vozes do macOS, reserva; com `make test-voz`, o Kokoro falando inglês, números, palavra devagar e português |
| `tutor` | conversa falando frase por frase, nota escondida de pronúncia, treino errando e depois acertando, interrupção no meio, perfil e trechos no prompt (sem sujar o histórico), treino com vocabulário estudado, repetir |
| `conhecimento` | adicionar/buscar/remover (para a lixeira), não duplicar, perfil, salvar e reabrir, sincronizar a pasta, dividir em trechos, ler PDF; os mesmos testes no **JSON e no Postgres de verdade** (perfil, ajustes, materiais, vetores, remoção em cascata, troca de modelo); importar do JSON para o Postgres; montar a consulta com a fala do professor; corte por limiar, margem e vizinhos; calibração escolhendo o limiar e gerando exemplos |
| `tutor` (novos) | correção falada antes da resposta mesmo quando a análise chega depois; sem erro não fala correção; correções inventadas são filtradas; guardrail barra receita sem vazar texto; conversa normal passa; jailbreak barrado sem LLM; modos de aula; tradução com cache; primeira voz na vírgula; análise em outro modelo |
| `server` | WebSocket de ponta a ponta: conversa por voz, áudio sempre logo depois do cabeçalho, tempos da rodada, falar por cima interrompe, treino, áudio curto, recusa de outra origem, página embutida, velocidade, repetir, falar de novo, rotas dos estudos |
| `vad` | junção dos trechos; com modelos: ruído recusado, fala cortada sem o silêncio, fim de fala ao vivo (duas falas seguidas viram 4 eventos) |
| `tempo` | cálculo das etapas e texto da linha ⏱ |
| `llm` | todas as chamadas mandam o mesmo `num_ctx` e o `keep_alive` |

O `make test` não precisa de nenhum modelo nem do Ollama: usa dublês. Os testes do Postgres rodam quando existe a variável `PROFESSOR_TEST_PG`. O `make test-banco` sobe o Postgres do Docker e roda esses testes; cada teste cria e apaga o seu próprio banco. O `make test-voz` usa os modelos de verdade (o Kokoro gera um áudio e o Whisper transcreve esse mesmo áudio).

---

## Problemas que já resolvemos

| Sintoma | Causa | Solução |
|---|---|---|
| `pkg-config is required for building PyAV` | o Python do sistema era novo demais | (era da versão em Python) `.venv` com Python 3.12; hoje não há Python |
| `open() got an unexpected keyword argument 'metadata_errors'` | faster-whisper incompatível com o PyAV 15+ | (era da versão em Python) ler o WAV direto; hoje o Go lê |
| professor "não respondia" (sem voz) | a voz `Samantha` podia não estar instalada | o Go escolhe uma voz instalada e mostra os erros |
| voz robótica | vozes padrão do macOS | voz neural **Kokoro** local, com o `say` de reserva |
| Kokoro pulava palavras ("OOV word skipped") | o sherpa-onnx 2.x não usa mais espeak por padrão: só fala o que está no dicionário | o Go detecta palavras fora do dicionário e manda os fonemas do espeak-ng |
| Whisper repetindo a frase | alucinação conhecida, mais comum no `tiny` | `small` como padrão + corte de repetição em `stt` |
**Para liberar a memória do Ollama:** `ollama stop llama3.1:8b`.

---

## O caminho até aqui

1. **Google Colab:** notebooks na nuvem, com GPU grátis (T4). Dá para rodar LLMs de até ~8B quantizados.
2. **Ollama no Mac:** LLMs locais (`ollama run llama3.1:8b`, ou a janela de chat do app).
3. **System prompt e persona:** um Modelfile com `SYSTEM` (`ollama create professor-ingles -f Modelfile`).
4. **Guardrails:** a regra "só inglês" no system prompt. Funciona para uso pessoal, mas não é um bloqueio de verdade.
5. **Arquitetura de IA:** guardrail → contexto → orquestrador → LLM → ferramentas → guardrail → evals.
6. **Protótipo em Python:** Whisper + Ollama + `say`.
7. **Orquestrador em Go:** treino de pronúncia por alinhamento de palavras.
8. **Voz neural:** Kokoro no lugar do `say`.
9. **Reestruturação:** um `main`, pacotes em `internal/`, o `tutor` desacoplado da interface, WebSocket com interrupção e a página web.
10. **Tudo em Go:** o serviço Python saiu. Whisper e Kokoro rodam dentro do programa pelo sherpa-onnx, o espeak-ng gera os fonemas do português, e os modelos são baixados pelo próprio Go.
11. **RAG:** perfil + materiais estudados, com embeddings do Ollama e busca em Go; botões para ouvir de novo e controle de velocidade.

**Decisão:** é um produto separado do Aulora.

**Custo para colocar online (estimativa de dez/2026):** com APIs na nuvem, sai por uns 2 a 3 centavos de dólar por minuto de conversa, ou ~$9 a $14 por mês para um aluno que usa 15 min por dia. Com GPU própria, é um custo fixo de ~$250 a $400 por mês, que só compensa a partir de umas 30 a 50 pessoas usando bastante.

---

## Glossário

| Termo | Significado |
|---|---|
| **LLM** | *Large Language Model*, o modelo de linguagem |
| **STT / ASR** | fala para texto (Whisper) |
| **TTS** | texto para fala (Kokoro, `say`) |
| **WebSocket** | canal aberto nos dois sentidos entre navegador e servidor, por onde vão texto e binário ao mesmo tempo |
| **Streaming** | receber a resposta em pedaços, enquanto ela é gerada |
| **Barge-in** | interromper a IA enquanto ela fala |
| **Rodada (turn)** | uma pergunta e a resposta dela; cada uma tem número e pode ser cancelada |
| **Context (Go)** | o mecanismo do Go para cancelar trabalho em andamento (LLM, voz, fila) |
| **PCM** | áudio "cru", amostra por amostra (aqui, 16 bits a 16 kHz) |
| **AudioWorklet** | código que roda junto do áudio no navegador; é dele que vêm os pedaços do microfone |
| **System prompt** | instrução fixa de comportamento do modelo |
| **Guardrail** | trava de escopo ou segurança |
| **Quantização** | comprimir o modelo para caber em menos memória |
| **RAG** | buscar documentos e colocá-los no prompt |
| **Tool use / Agente** | o modelo chama funções; agente = LLM em loop com ferramentas |
| **VAD** | detectar sozinho quando alguém começa e para de falar |
| **Fonema / GOP** | menor unidade de som / nota de pronúncia por fonema |
| **Latência / TTFT** | tempo de resposta / tempo até o primeiro token |
| **Evals** | testes automáticos de qualidade das respostas |

---

## Próximos passos

### 1. Conversa "falou, respondeu"

Já feito: WebSocket, áudio em pedaços, resposta e voz em streaming, fila de fala em paralelo, interrupção ao falar por cima.

- [x] **VAD:** filtro de silêncio e fim de fala automático (mãos livres).
- [x] **Transcrição em streaming:** legendas ao vivo e opção de usar o texto ao vivo como final.
- [x] **Medir a latência de cada etapa.**
- [ ] **Whisper mais rápido no Mac:** testar `-provider coreml`, ou trocar o `stt` pelo whisper.cpp com Metal (que também traz de volta a confiança por palavra).
- [ ] Avaliar modelos voz-para-voz (OpenAI Realtime, Gemini Live) como alternativa na nuvem.

### 2. Pronúncia de verdade

- [ ] Avaliação por fonema (wav2vec2 phoneme) ou Azure Pronunciation Assessment.
- [ ] Mostrar a transcrição fonética (IPA) da palavra errada.

### 3. O professor como produto

- [ ] **Memória do aluno:** erros recorrentes salvos (SQLite) e retomados na próxima aula.
- [ ] **Níveis e trilhas:** iniciante, intermediário, trabalho, viagem.
- [x] **Guardrail** em paralelo com a resposta.
- [x] **Correções estruturadas**, **modos de aula** e **tradução sob demanda**.
- [ ] **Evals:** frases com erros conhecidos para medir se ele corrige certo.
- [ ] **Relatório da aula** ao sair.
- [ ] **App de celular** como outro cliente do mesmo WebSocket.
