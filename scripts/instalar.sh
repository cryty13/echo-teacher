#!/bin/bash
# Instala tudo que o professor precisa (rodar uma vez). Tudo em Go: sem Python.
set -e
cd "$(dirname "$0")/.."  # raiz do projeto

if ! command -v brew >/dev/null; then
  echo "✗ Homebrew não encontrado. Instale em https://brew.sh e rode de novo."; exit 1
fi

if ! xcode-select -p >/dev/null 2>&1; then
  echo "→ Ferramentas de linha de comando da Apple (o Go precisa do compilador C para as bibliotecas de voz)"
  xcode-select --install || true
  echo "  Termine a instalação na janela que abriu e rode este script de novo."; exit 1
fi

echo "→ Go e sox (o sox só é usado no modo terminal)"
command -v go >/dev/null || brew install go
brew list sox >/dev/null 2>&1 || brew install sox

echo "→ Dependências do Go (sherpa-onnx, espeak-ng e leitor de PDF)"
go mod tidy

echo "→ Ollama"
if ! command -v ollama >/dev/null; then
  echo "✗ Ollama não encontrado. Baixe em https://ollama.com/download, abra o app e rode de novo."; exit 1
fi
if ! ollama list >/dev/null 2>&1; then
  echo "  O Ollama está fechado: abrindo..."
  open -a Ollama 2>/dev/null || (ollama serve >/dev/null 2>&1 &)
  for i in $(seq 1 30); do ollama list >/dev/null 2>&1 && break; sleep 1; done
  ollama list >/dev/null 2>&1 || { echo "✗ O Ollama não abriu. Abra o app do Ollama e rode de novo."; exit 1; }
fi
ollama pull llama3.1:8b
ollama pull nomic-embed-text   # embeddings para o RAG (seus materiais)

echo "→ Modelos de fala: Whisper small (~640 MB) e Kokoro (~350 MB), só na primeira vez"
go run ./cmd/echo-teacher models

echo "→ Testes"
go vet ./...
go test ./...

echo "✓ Pronto! Agora rode: go run ./cmd/echo-teacher"
