# Professor de inglês por voz — tudo em Go
#   make install      instala tudo (uma vez)
#   make run       sobe o banco (Docker) e abre o professor no navegador
#   make terminal      mesmo professor, no terminal
#   make calibrate      calibra a busca nos seus materiais (RAG)
#   make models       só baixa os modelos de fala
#   make test          testes rápidos (sem modelos)
#   make test-db    testes do conhecimento no Postgres de verdade
#   make test-voice      testa voz, Whisper, VAD e transcrição ao vivo com os modelos de verdade
#   make lint          golangci-lint (o mesmo do CI)
#   make web           recompila a página (web/ -> internal/server/web; precisa do Node)
#   make build         gera o binário em bin/echo-teacher
#   make ollama        só configura o Ollama (3 pedidos ao mesmo tempo)
#   make db         só sobe o banco (Postgres + pgvector no Docker)
#   make db-stop   para o banco (os dados ficam no volume)
#   make run-nodb     professor sem Postgres (usa o arquivo dados/conhecimento.json)
#
# Onde roda o quê: o professor e o Ollama direto no Mac; só o Postgres no Docker.
# Pedidos ao mesmo tempo no Ollama: make run OLLAMA_PARALELO=1 (fila) ou 3 (padrão)
# Flags: make run ARGS="-voice bf_emma -whisper base"

.PHONY: web lint install run terminal models test test-voice build fmt ollama calibrate db db-stop run-nodb test-db

OLLAMA_PARALELO ?= 3
POSTGRES_PASSWORD ?= professor
DB_URL = postgres://professor:$(POSTGRES_PASSWORD)@localhost:5433/professor

install:
	bash scripts/instalar.sh

ollama:
	@OLLAMA_PARALELO=$(OLLAMA_PARALELO) bash scripts/ollama-paralelo.sh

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
	PROFESSOR_TEST_PG=$(DB_URL) go test -count=1 -v -run 'Stores|BaseOnEachStore|ImportFromJSON' ./internal/knowledge/
	PROFESSOR_TEST_PG=$(DB_URL) go test -count=1 -v ./internal/memory/postgres/

test:
	go vet ./...
	go test ./...

test-voice:
	SALVAR_AUDIO=1 PROFESSOR_MODELOS=$(CURDIR)/modelos go test -count=1 -v -run Kokoro ./internal/tts/
	PROFESSOR_MODELOS=$(CURDIR)/modelos PROFESSOR_STREAMING=$(CURDIR)/modelos/streaming-en PROFESSOR_WAV_EN="$$(ls $${TMPDIR:-/tmp}/kokoro-en-I*.wav)" go test -count=1 -v ./internal/stt/ ./internal/vad/

lint:
	golangci-lint run

web:
	cd web && npm ci && npm run build

build:
	go build -o bin/echo-teacher ./cmd/echo-teacher

fmt:
	gofmt -w .
