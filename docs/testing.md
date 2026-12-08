# Tests

```bash
make test
```

| Package | What it tests |
|---|---|
| `pronunciation` | alignment: perfect, swap, missing word, extra word, suspicious words |
| `audio` | WAV round trip, stereo to mono, invalid file, which player is picked |
| `config` | flags, validation, config file |
| `models` | extracts only the needed files from the archive |
| `stt` | cutting Whisper's repetition; with `make test-voice`, real transcription |
| `tts` | voice ids, words outside the lexicon, text clean-up, macOS voices, fallback; with `make test-voice`, Kokoro speaking English, numbers, a slow word and Portuguese |
| `tutor` | conversation spoken sentence by sentence, pronunciation drill, interruption, profile and passages in the prompt (without polluting the history), correction spoken before the answer, invented corrections filtered out, guardrail, lesson modes, levels, translation with cache, suggestions, first voice at the comma, lesson handed to the memory |
| `knowledge` | add/search/remove (to the trash), no duplicates, profile, save and reopen, sync the folder, split into passages, read PDF; the same tests on **JSON and on a real Postgres**; import from JSON into Postgres; query building; cut by threshold, margin and neighbours; calibration |
| `memory` | lesson stored and summarised, context for the next lesson, facts, spaced repetition intervals, progress; `memory/postgres` runs the same store on a real Postgres |
| `llm` | every call sends the same `num_ctx` and `keep_alive`; the OpenAI-compatible dialect |
| `dialogue` | script parsing, cast and voices |
| `server` | WebSocket end to end: voice conversation, audio always right after its header, turn timings, talking over interrupts, drill, short audio, other origins refused, embedded page, speed, repeat, study routes, memory routes, model switch |
| `vad` | joining the stretches; with models: noise refused, speech trimmed of silence, live end of speech |
| `timing` | stage maths and the text of the ⏱ line |
| `ws` | text and binary messages, large messages, origin check, close |

`make test` needs no model and no Ollama: it uses doubles. The Postgres tests run when the `ECHO_TEST_PG` variable is set; `make test-db` starts the Docker Postgres and runs them (each test creates and drops its own database). `make test-voice` uses the real models (Kokoro generates an audio clip and Whisper transcribes that same clip); it reads `ECHO_MODELS`, `ECHO_STREAMING`, `ECHO_WHISPER` and `ECHO_WAV_EN`.

The page has its own check: `cd web && npm run build && npm run e2e` opens it in a headless Chrome against a fake server with a fixed script.
