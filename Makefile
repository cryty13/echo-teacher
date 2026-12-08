# Voice English teacher, all in Go
#   make install      installs everything (once, macOS)
#   make run          starts the database (Docker) and opens the teacher in the browser
#   make terminal     same teacher, in the terminal
#   make calibrate    calibrates the search over your materials (RAG)
#   make models       only downloads the speech models
#   make test         quick tests (no models)
#   make test-db      knowledge and memory tests against a real Postgres
#   make test-voice   tests voice, Whisper, VAD and live transcription with the real models
#   make lint         golangci-lint (the same as CI)
#   make web          rebuilds the page (web/ -> internal/server/web; needs Node)
#   make build        builds the binary at bin/echo-teacher
#   make ollama       only configures Ollama (3 requests at the same time)
#   make db           only starts the database (Postgres + pgvector in Docker)
#   make db-stop      stops the database (the data stays in the volume)
#   make run-nodb     teacher without Postgres (uses the file dados/conhecimento.json)
#
# What runs where: the teacher and Ollama directly on your machine; only Postgres in Docker.
# Requests at the same time on Ollama: make run OLLAMA_PARALLEL=1 (queue) or 3 (default)
# Flags: make run ARGS="-voice bf_emma -whisper base"

.PHONY: web lint install run terminal models test test-voice build fmt ollama calibrate db db-stop run-nodb test-db

OLLAMA_PARALLEL ?= 3
POSTGRES_PASSWORD ?= professor
DB_URL = postgres://professor:$(POSTGRES_PASSWORD)@localhost:5433/professor

install:
	bash scripts/install.sh

ollama:
	@OLLAMA_PARALLEL=$(OLLAMA_PARALLEL) bash scripts/ollama-parallel.sh

run: db ollama
	go run ./cmd/echo-teacher -db $(DB_URL) $(ARGS)

terminal: db ollama
	go run ./cmd/echo-teacher -db $(DB_URL) -mode terminal $(ARGS)

run-nodb: ollama
	go run ./cmd/echo-teacher $(ARGS)

models:
	go run ./cmd/echo-teacher models $(ARGS)

calibrate: db ollama
	go run ./cmd/echo-teacher calibrate -db $(DB_URL) $(ARGS)

db:
	@docker compose up -d --wait --remove-orphans db

db-stop:
	docker compose down

test-db: db
	ECHO_TEST_PG=$(DB_URL) go test -count=1 -v -run 'Stores|BaseOnEachStore|ImportFromJSON' ./internal/knowledge/
	ECHO_TEST_PG=$(DB_URL) go test -count=1 -v ./internal/memory/postgres/

test:
	go vet ./...
	go test ./...

test-voice:
	SAVE_AUDIO=1 ECHO_MODELS=$(CURDIR)/modelos go test -count=1 -v -run Kokoro ./internal/tts/
	ECHO_MODELS=$(CURDIR)/modelos ECHO_STREAMING=$(CURDIR)/modelos/streaming-en ECHO_WAV_EN="$$(ls $${TMPDIR:-/tmp}/kokoro-en-I*.wav)" go test -count=1 -v ./internal/stt/ ./internal/vad/

lint:
	golangci-lint run

web:
	cd web && npm ci && npm run build

build:
	go build -o bin/echo-teacher ./cmd/echo-teacher

fmt:
	gofmt -w .
