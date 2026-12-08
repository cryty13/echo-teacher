# syntax=docker/dockerfile:1
#
# Professor de inglês por voz: o programa Go inteiro numa imagem.
#
# GUARDADO PARA DEPOIS (servidor Linux). No Mac o professor roda direto no
# sistema (make run): dentro do Docker a voz e o Whisper ficaram bem mais
# lentos. Hoje o docker-compose.yml sobe só o banco. Para testar esta imagem:
#
#   docker build -t professor-ingles .
#   docker run --rm -p 127.0.0.1:8080:8080 -v modelos:/app/modelos \
#     -e DATABASE_URL=postgres://professor:professor@host.docker.internal:5433/professor \
#     -e OLLAMA_URL=http://host.docker.internal:11434 professor-ingles
#
# O Ollama NÃO vai aqui dentro: no Mac o Docker não enxerga a GPU (Metal), e o
# Llama ficaria várias vezes mais lento. Ele roda nativo no host e o professor
# fala com ele por http://host.docker.internal:11434.
#
# Os modelos de fala (~1 GB: Whisper, Kokoro, VAD) também não entram na imagem:
# são baixados na primeira vez para o volume /app/modelos.

# ---------------------------------------------------------------- build
# Mesma base Debian (bookworm) no build e na imagem final: o binário é ligado
# à glibc do build e precisa achar a mesma (ou mais nova) ao rodar.
FROM golang:1.25-bookworm AS build
WORKDIR /src
# Se o go.mod pedir um Go mais novo que o da imagem, o Go baixa sozinho.
ENV GOTOOLCHAIN=auto

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/professor ./cmd/echo-teacher

# O sherpa-onnx (Whisper, Kokoro, VAD) e o piper-phonemize (espeak-ng) vêm
# como bibliotecas .so dentro dos módulos Go: copia as da arquitetura certa.
COPY scripts/bibliotecas-nativas.sh /usr/local/bin/
RUN --mount=type=cache,target=/go/pkg/mod sh /usr/local/bin/bibliotecas-nativas.sh /out/lib

# ---------------------------------------------------------------- imagem final
FROM debian:bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates libstdc++6 \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 1000 --create-home --home-dir /app professor

COPY --from=build /out/lib/ /opt/professor/lib/
COPY --from=build /out/professor /usr/local/bin/echo-teacher
ENV LD_LIBRARY_PATH=/opt/professor/lib

WORKDIR /app
USER professor
RUN mkdir -p /app/modelos /app/dados /app/materiais
VOLUME ["/app/modelos", "/app/dados", "/app/materiais"]

EXPOSE 8080
ENTRYPOINT ["professor"]
# Ouve em todas as interfaces DENTRO do contêiner; quem decide quem enxerga
# a porta é o docker-compose (por padrão, só o próprio computador).
CMD ["-addr", "0.0.0.0:8080", "-open=false"]
