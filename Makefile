# Professor de inglês por voz — tudo em Go
#   make instalar      instala tudo (uma vez)
#   make iniciar       sobe o banco (Docker) e abre o professor no navegador
#   make terminal      mesmo professor, no terminal
#   make calibrar      calibra a busca nos seus materiais (RAG)
#   make modelos       só baixa os modelos de fala
#   make test          testes rápidos (sem modelos)
#   make test-banco    testes do conhecimento no Postgres de verdade
#   make test-voz      testa voz, Whisper, VAD e transcrição ao vivo com os modelos de verdade
#   make lint          golangci-lint (o mesmo do CI)
#   make build         gera o binário em bin/professor
#   make ollama        só configura o Ollama (3 pedidos ao mesmo tempo)
#   make banco         só sobe o banco (Postgres + pgvector no Docker)
#   make banco-parar   para o banco (os dados ficam no volume)
#   make sem-banco     professor sem Postgres (usa o arquivo dados/conhecimento.json)
#
# Onde roda o quê: o professor e o Ollama direto no Mac; só o Postgres no Docker.
# Pedidos ao mesmo tempo no Ollama: make iniciar OLLAMA_PARALELO=1 (fila) ou 3 (padrão)
# Flags: make iniciar ARGS="-voz-neural bf_emma -whisper base"

.PHONY: lint instalar iniciar terminal modelos test test-voz build fmt ollama calibrar banco banco-parar sem-banco test-banco

OLLAMA_PARALELO ?= 3
POSTGRES_PASSWORD ?= professor
BANCO_LOCAL = postgres://professor:$(POSTGRES_PASSWORD)@localhost:5433/professor

instalar:
	bash scripts/instalar.sh

ollama:
	@OLLAMA_PARALELO=$(OLLAMA_PARALELO) bash scripts/ollama-paralelo.sh

iniciar: banco ollama
	go run ./cmd/professor -banco $(BANCO_LOCAL) $(ARGS)

terminal: banco ollama
	go run ./cmd/professor -banco $(BANCO_LOCAL) -modo terminal $(ARGS)

sem-banco: ollama
	go run ./cmd/professor $(ARGS)

modelos:
	go run ./cmd/professor modelos $(ARGS)

calibrar: banco ollama
	go run ./cmd/professor calibrar -banco $(BANCO_LOCAL) $(ARGS)

banco:
	@docker compose up -d --wait --remove-orphans db

banco-parar:
	docker compose down

test-banco: banco
	PROFESSOR_TEST_PG=$(BANCO_LOCAL) go test -count=1 -v -run 'Armazen|BaseEmCada|Importar' ./internal/conhecimento/

test:
	go vet ./...
	go test ./...

test-voz:
	SALVAR_AUDIO=1 PROFESSOR_MODELOS=$(CURDIR)/modelos go test -count=1 -v -run Kokoro ./internal/tts/
	PROFESSOR_MODELOS=$(CURDIR)/modelos PROFESSOR_STREAMING=$(CURDIR)/modelos/streaming-en PROFESSOR_WAV_EN="$$(ls $${TMPDIR:-/tmp}/kokoro-en-I*.wav)" go test -count=1 -v ./internal/stt/ ./internal/vad/

lint:
	golangci-lint run

build:
	go build -o bin/professor ./cmd/professor

fmt:
	gofmt -w .
