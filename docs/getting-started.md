# Getting started

## Requirements

**macOS**

- Mac with Apple Silicon (M1 or newer), ideally with 16 GB of RAM
- [Homebrew](https://brew.sh)
- Apple command line tools (`xcode-select --install`): Go uses the C compiler to link the voice libraries
- [Ollama](https://ollama.com/download) installed and open (llama icon in the menu bar)

**Linux**

- Go 1.25+, a C compiler (`build-essential`), [Ollama](https://ollama.com/download)
- for terminal mode: `sox` and one of `paplay`, `aplay` or `play`
- `make install` is macOS only. On Linux run `ollama pull llama3.1:8b`, `ollama pull nomic-embed-text` and `make models`, and set `OLLAMA_NUM_PARALLEL=3` on the Ollama service.

## Install (once, macOS)

```bash
cd echo-teacher
make install
```

The script installs Go and sox, pulls `llama3.1:8b` and `nomic-embed-text`, downloads the Go dependencies (which bring sherpa-onnx and espeak-ng prebuilt), downloads the speech models into `modelos/` and runs the tests. The models are downloaded **by the Go program itself**, only the first time:

| Model | Folder | Size |
|---|---|---|
| Whisper small (int8) | `modelos/whisper-small/` | ~640 MB to download |
| Kokoro 1.0 multilingual | `modelos/kokoro/` | ~350 MB |

If a model is missing, `make run` downloads it too.

## Run

```bash
make run
make terminal
```

`make run` opens the browser at http://localhost:8080; `make terminal` is the same teacher in the terminal (Enter to speak). It is a single program: it loads Whisper and Kokoro into memory (a few seconds) and opens the browser. To pass flags: `make run ARGS="-voice bf_emma"`.

Before starting, `make run` runs `scripts/ollama-parallel.sh`, which lets Ollama serve **3 requests at the same time** (`OLLAMA_NUM_PARALLEL=3`, with the context in `q8_0` to use half the memory). It only restarts the Ollama app if the setting changed (for example, after a reboot, since `launchctl` forgets). To go back to the queue: `make run OLLAMA_PARALLEL=1`. To only configure: `make ollama`.

## The database (Postgres + pgvector in Docker)

Your studies live in a **Postgres with the pgvector extension**: profile, materials, passages, vectors, the search calibration and the memory between lessons. The similarity search runs inside the database, with an HNSW index. **Only the database runs in Docker**; the teacher and Ollama run directly on your machine.

It needs [Docker Desktop](https://www.docker.com/products/docker-desktop/) open. `make run` starts the database before opening the teacher.

| Part | Where | Why |
|---|---|---|
| Teacher (Go: Whisper, Kokoro, VAD, server) | **directly on your machine** | inside Docker on a Mac it was much slower: Docker's virtual machine has less CPU and does not use the fast instructions of the M chips |
| Ollama | **directly on your machine** | Docker on a Mac cannot see the GPU (Metal) |
| Postgres 17 + pgvector | `db` container (image `pgvector/pgvector`) | profile, materials, passages, vectors and lessons |

Details:

- **Commands:** `make db` only starts the database and `make db-stop` stops it. The data stays in the `banco` volume and is not lost when it stops.
- **Address:** `localhost:5433` (user, password and database: `professor`), to open in psql or DBeaver. Only your own machine can reach it. The port is 5433 so it does not clash with a Postgres you already have on 5432.
- **Password:** to change it, create a `.env` with `POSTGRES_PASSWORD=...` before the first start and run with `make run POSTGRES_PASSWORD=...`.
- **First time with a database:** if `dados/conhecimento.json` exists, it is **imported** into Postgres (profile, materials, vectors and calibration) and renamed to `conhecimento.json.importado`.
- **No database:** `make run-nodb` runs the teacher with the files `dados/conhecimento.json` and `dados/memory.json`, with no Docker at all. The `-db` flag (or the `DATABASE_URL` variable) is what turns Postgres on.
- **The `Dockerfile`** (the whole teacher in one image) is kept for when the teacher goes to a **Linux server**, where that slowdown does not exist. It is not used today.
