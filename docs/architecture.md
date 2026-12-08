# Project structure

Standard Go layout: **a single `main`** in `cmd/`, and everything else in packages under `internal/`, each with one responsibility. The page is a React + TypeScript app in `web/` (Vite); its build lives in `internal/server/web/` and is embedded in the binary (`make web` rebuilds it).

```
echo-teacher/
├── cmd/
│   └── echo-teacher/
│       ├── main.go          ← the only main: reads the config, wires the parts, picks the mode
│       └── calibrate.go     ← the `calibrate` subcommand (RAG search)
├── internal/
│   ├── config/              ← command-line flags and the config file
│   ├── models/              ← downloads and unpacks the speech models (http + bzip2 + tar)
│   ├── llm/                 ← Ollama client and OpenAI-compatible client (streaming)
│   ├── stt/                 ← Whisper (sherpa-onnx) + live transcription (zipformer)
│   ├── vad/                 ← voice detector (Silero): filters silence and finds the end of speech
│   ├── timing/              ← measures how long each stage takes
│   ├── tts/                 ← Kokoro inside the program, macOS `say`, and the fallback chain
│   ├── audio/               ← WAV (read and write), recording (sox) and playback
│   ├── pronunciation/       ← compares the target sentence with what was heard
│   ├── tutor/               ← the BRAIN: conversation, corrections, guardrail, modes, drill, translation
│   ├── knowledge/           ← RAG: profile, materials, embeddings, search, calibration;
│   │                          stored in JSON or in Postgres with pgvector
│   ├── memory/              ← memory between lessons, spaced repetition, progress
│   │   └── postgres/        ← the same store on Postgres
│   ├── dialogue/            ← 🎧 dialogues: script by topic, cast and one voice per character
│   ├── ws/                  ← thin layer over github.com/coder/websocket
│   ├── server/              ← HTTP + WebSocket + hands-free (listener.go) + the embedded page
│   │   └── web/             ← build output of web/ (go:embed)
│   └── terminal/            ← terminal mode
├── web/                     ← the page: React 19 + TypeScript + Vite (src/, e2e/)
├── scripts/
│   ├── install.sh           ← one-time setup on macOS
│   ├── ollama-parallel.sh   ← Ollama with 3 requests at the same time
│   └── native-libs.sh       ← copies the sherpa-onnx .so files into the Docker image
├── docker-compose.yml       ← only the database: Postgres with pgvector
├── Dockerfile               ← the teacher in one image: kept for a Linux server (not used today)
├── modelos/                 ← Whisper and Kokoro (downloaded by the program; not in git)
├── materiais/               ← your study materials (not in git)
├── dados/                   ← profile, knowledge base and memory when there is no database (not in git)
├── Makefile
└── go.mod
```

### Who depends on whom

```
cmd/echo-teacher ──► config, models, llm, stt, tts, knowledge, memory, tutor, server, terminal

server ───┐
          ├──► tutor ──► pronunciation, llm, stt, tts (types only)
terminal ─┘
server ──► ws, audio, memory, dialogue
terminal ──► audio
stt, tts ──► sherpa-onnx (cgo) + audio;  tts ──► espeak-ng (cgo)
```

**The central idea:** `tutor` does not know whether it is talking to a browser or a terminal. It only reports what happened, through the `tutor.Events` interface ("I transcribed this", "I wrote this chunk", "say this sentence", "drill result"). `server` turns those events into WebSocket messages, and `terminal` turns them into text on screen and sound on the speaker. A mobile app, for example, would just be another client of the same WebSocket, without touching the brain.

`tutor` also depends on **interfaces** (`Chatter`, `Transcriber`, `KnowledgeSource`, `MemorySource`), not on Ollama or Whisper. That is why the tests use doubles and run with no service up, and why swapping Llama for another LLM is only a matter of writing another client.

### Dependencies

| Package | What for |
|---|---|
| `github.com/k2-fsa/sherpa-onnx-go/v2` | runs Whisper, Kokoro and the VAD (ONNX) inside Go; ships prebuilt libraries for macOS and Linux |
| `github.com/csukuangfj/piper-phonemize-go` | espeak-ng: turns text into phonemes so Kokoro can speak Portuguese and words outside the English lexicon; ships its data embedded |
| `github.com/coder/websocket` | the WebSocket connection |
| `github.com/jackc/pgx/v5` + `pgvector` | Postgres and vector search |
| `github.com/ledongthuc/pdf` | reads the text of PDF materials (pure Go) |

The first two use **cgo** (they call C/C++ code), so you need a C compiler (on macOS, Apple's command line tools).

### How the voice picks its path

- **English:** uses Kokoro's pronunciation lexicon (best quality). If the sentence has a word outside it (a proper name, a number like "2"), the whole sentence goes through espeak-ng, so no word is skipped.
- **Portuguese** (the drill tips): always through espeak-ng, with the `pf_dora` voice.

## Architecture

```
 browser (microphone)                          Go — cmd/echo-teacher
 ─────────────────────                         ─────────────────────────────────────────
 holds the button ─ audio_start ─────────────► server/session (1 per student)
 16 kHz PCM in chunks (binary) ──────────────►   gathers the audio, makes a WAV
 releases the button ─ audio_end ────────────►   tutor.HandleAudio
                                                    │
                                                    ├─► stt (Whisper, in-process)
                                                    └─► llm ──► Ollama /api/chat (streaming)
                                                           │  each complete sentence ↓
 ◄── transcript, delta (text being written) ───────────────┘
                                                 speech queue ("speaker" goroutine)
                                                    └─► tts (Kokoro, in-process)
                                                         └─ fallback: macOS say
 ◄── audio + WAV (binary), sentence by sentence ─┘
 plays in sequence, with no gaps
```

**Why it is fast:**

- **LLM streaming:** the first sentence goes to the voice as soon as it ends, without waiting for the whole answer.
- **Speech queue in parallel:** while the browser plays sentence 1, Go is already generating the audio of sentence 2, and the LLM is already writing sentence 3.
- **Audio in chunks:** the microphone uploads while you speak, so when you release the button almost all the audio is already on the server.

**Interruption (barge-in):** each answer is a **turn** with its own number. When you start speaking (`audio_start`), the server cancels the context of the current turn. That cuts the LLM, the voice and the speech queue. The browser stops the audio at once and ignores any message from old turns.

**Memory between lessons:** when a lesson ends, `tutor.Session.TakeLesson` hands the conversation and its corrections to `memory.Memory.End`, which asks the LLM for a summary and personal facts and stores everything. On the next lesson, `Memory.Context()` goes into the system prompt.
