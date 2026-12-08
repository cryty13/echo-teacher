#!/bin/bash
# Installs everything the teacher needs on macOS (run once). All in Go: no Python.
# On Linux, see docs/getting-started.md.
set -e
cd "$(dirname "$0")/.."  # project root

if ! command -v brew >/dev/null; then
  echo "✗ Homebrew not found. Install it from https://brew.sh and run this again."; exit 1
fi

if ! xcode-select -p >/dev/null 2>&1; then
  echo "→ Apple command line tools (Go needs the C compiler for the voice libraries)"
  xcode-select --install || true
  echo "  Finish the installation in the window that opened and run this script again."; exit 1
fi

echo "→ Go and sox (sox is only used in terminal mode)"
command -v go >/dev/null || brew install go
brew list sox >/dev/null 2>&1 || brew install sox

echo "→ Go dependencies (sherpa-onnx, espeak-ng and the PDF reader)"
go mod download

echo "→ Ollama"
if ! command -v ollama >/dev/null; then
  echo "✗ Ollama not found. Download it from https://ollama.com/download, open the app and run this again."; exit 1
fi
if ! ollama list >/dev/null 2>&1; then
  echo "  Ollama is closed: opening it..."
  open -a Ollama 2>/dev/null || (ollama serve >/dev/null 2>&1 &)
  for i in $(seq 1 30); do ollama list >/dev/null 2>&1 && break; sleep 1; done
  ollama list >/dev/null 2>&1 || { echo "✗ Ollama did not open. Open the Ollama app and run this again."; exit 1; }
fi
ollama pull llama3.1:8b
ollama pull nomic-embed-text   # embeddings for the RAG (your materials)

echo "→ Speech models: Whisper small (~640 MB) and Kokoro (~350 MB), first time only"
go run ./cmd/echo-teacher models

echo "→ Tests"
go vet ./...
go test ./...

echo "✓ Done! Now run: make run"
