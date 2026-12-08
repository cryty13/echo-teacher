# syntax=docker/dockerfile:1
#
# Voice English teacher: the whole Go program in one image.
#
# KEPT FOR LATER (Linux server). On a Mac the teacher runs directly on the
# system (make run): inside Docker the voice and Whisper were much slower.
# Today docker-compose.yml only starts the database. To try this image:
#
#   docker build -t echo-teacher .
#   docker run --rm -p 127.0.0.1:8080:8080 -v modelos:/app/modelos \
#     -e DATABASE_URL=postgres://professor:professor@host.docker.internal:5433/professor \
#     -e OLLAMA_URL=http://host.docker.internal:11434 echo-teacher
#
# Ollama does NOT go in here: on a Mac, Docker cannot see the GPU (Metal), and
# Llama would be several times slower. It runs natively on the host and the
# teacher talks to it at http://host.docker.internal:11434.
#
# The speech models (~1 GB: Whisper, Kokoro, VAD) are not in the image either:
# they are downloaded the first time into the /app/modelos volume.

# ---------------------------------------------------------------- build
# Same Debian base (bookworm) for the build and the final image: the binary is
# linked against the build's glibc and must find the same (or newer) at run time.
FROM golang:1.25-bookworm AS build
WORKDIR /src
# If go.mod asks for a newer Go than the image has, Go downloads it.
ENV GOTOOLCHAIN=auto

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/echo-teacher ./cmd/echo-teacher

# sherpa-onnx (Whisper, Kokoro, VAD) and piper-phonemize (espeak-ng) come
# as .so libraries inside the Go modules: copy the ones for the right architecture.
COPY scripts/native-libs.sh /usr/local/bin/
RUN --mount=type=cache,target=/go/pkg/mod sh /usr/local/bin/native-libs.sh /out/lib

# ---------------------------------------------------------------- final image
FROM debian:bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates libstdc++6 \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 1000 --create-home --home-dir /app professor

COPY --from=build /out/lib/ /opt/professor/lib/
COPY --from=build /out/echo-teacher /usr/local/bin/echo-teacher
ENV LD_LIBRARY_PATH=/opt/professor/lib

WORKDIR /app
USER professor
RUN mkdir -p /app/modelos /app/dados /app/materiais
VOLUME ["/app/modelos", "/app/dados", "/app/materiais"]

EXPOSE 8080
ENTRYPOINT ["echo-teacher"]
# Listens on every interface INSIDE the container; whoever publishes the port
# decides who can reach it (by default, only this computer).
CMD ["-addr", "0.0.0.0:8080", "-open=false"]
