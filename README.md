# echo-teacher

[![CI](https://github.com/cryty13/echo-teacher/actions/workflows/ci.yml/badge.svg)](https://github.com/cryty13/echo-teacher/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

**English** · [Português](README.pt-BR.md)

A voice English teacher that runs **entirely on your own computer**. You speak,
it listens, answers out loud, and corrects your grammar and pronunciation. No
cloud, no account, no audio leaving your machine.

It is built for Portuguese speakers learning English: explanations,
translations and the interface are in Portuguese.

## What it does

- **Talks back fast.** The answer is spoken sentence by sentence while it is
  still being written, and speaking over the teacher interrupts it.
- **Corrects you.** Grammar corrections with an explanation, and a
  pronunciation drill that scores each sentence.
- **Hands-free mode** with live captions while you speak.
- **Lesson modes:** free talk, topic of the day, vocabulary, and role-plays
  (restaurant, job interview, airport, hotel, shopping, doctor).
- **Knows what you studied.** Drop your PDFs and notes in; it retrieves the
  relevant parts during the lesson (RAG).
- **Helps when you are stuck:** translation of any word or whole answer, and
  three suggested ways to reply.
- **Listening practice:** generated two-voice dialogues.

## How it is built

One Go program. Speech models run inside the process; the language model runs
in Ollama.

| Part | What |
|---|---|
| Speech to text | Whisper via [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx), Silero VAD |
| Language model | Llama 3.1 8B on [Ollama](https://ollama.com) |
| Text to speech | Kokoro (neural), with the macOS `say` voice as fallback |
| Knowledge (RAG) | `nomic-embed-text` embeddings in Postgres + pgvector, or a JSON file |
| Interface | Web page over WebSocket, or the terminal |

## Quick start

Requirements: macOS on Apple Silicon (16 GB RAM recommended),
[Homebrew](https://brew.sh), [Ollama](https://ollama.com/download) running,
and Docker for the database. It also runs on Linux; see
[Getting started](docs/getting-started.md) for the manual setup.

```sh
git clone https://github.com/cryty13/echo-teacher.git
cd echo-teacher
make install
make run
```

`make install` downloads about 6 GB the first time (the language model and
the speech models). `make run` opens <http://localhost:8080>. Use
headphones so the teacher does not hear itself.

No Docker? `make run-nodb` runs with a JSON file instead of Postgres.

## Documentation

The guides are in Portuguese for now; translations are welcome.

| Guide | |
|---|---|
| [Getting started](docs/getting-started.md) | install, run, the database |
| [Usage](docs/usage.md) | everything on the page, your study materials, calibration |
| [Configuration](docs/configuration.md) | all flags |
| [Architecture](docs/architecture.md) | packages and how a turn flows |
| [WebSocket protocol](docs/protocol.md) | messages between page and server |
| [Pronunciation](docs/pronunciation.md) · [Performance](docs/performance.md) | how scoring and timing work |
| [Testing](docs/testing.md) · [Troubleshooting](docs/troubleshooting.md) | |
| [Roadmap](docs/roadmap.md) · [History](docs/history.md) · [Glossary](docs/glossary.md) | |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). `main` only receives pull requests.

## License

[Apache-2.0](LICENSE). Compiled binaries link espeak-ng (GPL-3.0-or-later);
see [NOTICE](NOTICE) before redistributing them.
