# Como rodar

## Pré-requisitos

- Mac com Apple Silicon (M1/M2/M3/M4), de preferência com 16 GB de RAM
- [Homebrew](https://brew.sh)
- Ferramentas de linha de comando da Apple (`xcode-select --install`): o Go usa o compilador C para ligar as bibliotecas de voz
- [Ollama](https://ollama.com/download) instalado e aberto (ícone da lhama na barra de menu)

## Instalar (uma vez)

```bash
cd echo-teacher
make instalar
```

O script instala o Go e o sox, baixa o `llama3.1:8b`, roda `go mod tidy` (que traz o sherpa-onnx e o espeak-ng já compilados para o Mac), baixa os modelos de fala para `modelos/` e roda os testes. Os modelos são baixados **pelo próprio programa em Go**, só na primeira vez:

| Modelo | Pasta | Tamanho |
|---|---|---|
| Whisper small (int8) | `modelos/whisper-small/` | ~640 MB para baixar |
| Kokoro 1.0 multilíngue | `modelos/kokoro/` | ~350 MB |

Se faltar algum modelo, o `make iniciar` também baixa sozinho.

## Iniciar

```bash
make iniciar      # navegador (abre sozinho em http://localhost:8080)
make terminal     # terminal (Enter para falar)
```

É um programa só: `make iniciar` é o mesmo que `go run ./cmd/professor`. Ele carrega o Whisper e o Kokoro na memória (alguns segundos) e abre o navegador. Para passar flags: `make iniciar ARGS="-voz-neural bf_emma"`.

Antes de abrir, o `make iniciar` roda `scripts/ollama-paralelo.sh`, que deixa o Ollama atender **3 pedidos ao mesmo tempo** (`OLLAMA_NUM_PARALLEL=3`, com o contexto em `q8_0` para gastar metade da memória). Ele só reinicia o app do Ollama se a configuração mudou (por exemplo, depois de reiniciar o Mac, já que o `launchctl` esquece). Para voltar à fila de antes: `make iniciar OLLAMA_PARALELO=1`. Só configurar: `make ollama`.

## O banco (Postgres + pgvector no Docker)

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
