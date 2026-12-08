# Configuration (flags)

`make run ARGS="-threshold 0.6 -voice bf_emma"`, or `go run ./cmd/echo-teacher -h` to see them all (the help text is in Portuguese).

| Flag | Default | What it does |
|---|---|---|
| `-mode` | `web` | `web` (browser) or `terminal` |
| `-addr` | `localhost:8080` | address of the web server |
| `-open` | `true` | opens the browser on start |
| `-model` | `llama3.1:8b` | conversation model |
| `-num-ctx` | `16384` | Ollama context window in tokens (`num_ctx`). Ollama's default is small and **silently cuts what does not fit**. Each extra 8k tokens uses ~1 GB of RAM |
| `-keep-alive` | `60m` | how long Ollama keeps the model in memory after the last use (`30m`, `2h`, `-1` = forever) |
| `-unload` | `true` | unloads the model from memory when you close the teacher |
| `-voice` | `af_heart` | English voice: `af_heart`, `af_bella`, `am_michael`, `bf_emma`, `bm_george`… |
| `-voice-pt` | `pf_dora` | voice of the tips: `pf_dora`, `pm_alex`, `pm_santa` |
| `-voice-speed` | `1.0` | base speed of the neural voice (in the browser, the speed control multiplies this value; in the terminal, use this flag: `make terminal ARGS="-voice-speed 0.85"`) |
| `-models` | `modelos` | folder of the speech models |
| `-whisper` | `small` | `tiny`, `base`, `small`, `medium` or `turbo` (larger = more accurate and slower) |
| `-threads` | `4` | threads for Whisper and Kokoro |
| `-provider` | `cpu` | `cpu` or `coreml` (tries to use the Mac's accelerator) |
| `-no-neural` | `false` | do not use the neural voice |
| `-mac-voice` / `-mac-voice-pt` | `Samantha` / `Luciana` | macOS voices (fallback) |
| `-mac-rate` | `170` | words per minute of the macOS voice |
| `-threshold` | `0.5` | confidence below this = suspicious pronunciation |
| `-attempts` | `3` | attempts per sentence in the drill |
| `-history` | `40` | messages of the current conversation it remembers |
| `-timeout` | `3m` | maximum time for one answer |
| `-ollama` | `localhost:11434` | Ollama address (or the `OLLAMA_URL` variable) |
| `-embed` | `nomic-embed-text` | embeddings model for the RAG (`""` turns it off) |
| `-config` | `echo-teacher.conf` (if it exists) | configuration file |
| `-api-url` | empty | OpenAI-compatible server for the conversation (empty = local Ollama); also `ECHO_API_URL` |
| `-api-key` | `$ECHO_API_KEY` | API key |
| `-memory` | `true` | remember between lessons: mistakes, vocabulary, summaries and facts you told it |
| `-materials` / `-data` | `materiais` / `dados` | folders of the materials and of the knowledge base |
| `-db` | `$DATABASE_URL` | Postgres with pgvector (e.g. `postgres://professor:professor@localhost:5433/professor`); empty = the file `dados/conhecimento.json` |
| `-rag-threshold` | `0` | minimum similarity for the search in the materials; `0` = the calibrated one (or 0.45) |
| `-vad` | `true` | filter silence and noise before Whisper (must be on for hands-free) |
| `-vad-threshold` | `0.5` | sensitivity of the voice detector (higher = demands clearer speech) |
| `-pause` | `0.7` | hands-free: seconds of silence that end your utterance |
| `-live` | `true` | live captions while you speak (a ~75 MB model, English only) |
| `-speech-language` | `en` | language you speak in the lesson: `en` (always English) or `auto` (detect; sometimes hears English as Portuguese) |
| `-transcription` | `whisper` | final transcript in hands-free: `whisper` (more accurate) or `live` (much faster, English only, a little less accurate) |
| `-corrections` | `true` | correction analysis in parallel (card + spoken correction) |
| `-guardrail` | `true` | check in parallel whether the request is about learning English |
| `-analysis-model` | *(empty)* | model only for corrections, guardrail and translation (e.g. `llama3.2:3b`); empty = the same as the conversation |
| `-reply-limit` | `150` | maximum tokens per answer |
| `-prefetch` | `true` | prefetches the translation and suggestions of each answer, so the click is instant |
| `-early-voice` | `6` | starts speaking at the first comma after N words (`0` = whole sentences only) |
| `-kokoro-light` | `false` | Kokoro int8 (~130 MB instead of ~330 MB) |

## Trying what makes it faster

Use the ⏱ line of each answer to compare. The recipes:

| To try | Command | What to watch |
|---|---|---|
| Smaller LLM for the conversation | `ollama pull llama3.2:3b` and `make run ARGS="-model llama3.2:3b"` | "pensar" should drop a lot; check the conversation is still good |
| Smaller LLM only for the analysis | `make run ARGS="-analysis-model llama3.2:3b"` | "corrigir" drops and truly runs in parallel |
| Live transcription as the final one | `make run ARGS="-transcription live"` (with hands-free) | "ouvir" almost disappears |
| Light Kokoro | `make run ARGS="-kokoro-light"` | "voz" (on an Intel test machine int8 was *slower*; on Apple Silicon it may differ: measure) |
| Mac accelerator | `make run ARGS="-provider coreml"` | "ouvir" and "voz" |
| No early voice | `make run ARGS="-early-voice 0"` | "frase" goes up; compare how natural it sounds |

Faster (and less accurate) Whisper: `make run ARGS="-whisper base"`. `tiny` sometimes repeats the sentence ("I go. I go. I go."); the program cuts that repetition, but `small` hardly ever gets it wrong.

## Configuration file

Instead of repeating flags, create an `echo-teacher.conf` in the folder you start the teacher from (or point to another with `-config`). One `flag = value` line per option, with the same names as the flags; `#` starts a comment. The command line wins over the file. There is a template in `echo-teacher.conf.example`.

```
model = llama3.1:8b
whisper = base
voice-speed = 0.9
```

## Another model for the conversation

**On the page:** Ajustes → "Modelo da conversa" lists the models installed in Ollama; a switch applies from the next utterance (the first use loads the model and takes a moment). To download another: `ollama pull model-name`.

**OpenAI-compatible API** (OpenAI, Groq, OpenRouter, LM Studio, vLLM...):

```
api-url = https://api.openai.com/v1
api-key = sk-...
model = gpt-4o-mini
```

With `-api-url`, `-model` is required. The key can also come from the `ECHO_API_KEY` variable. In this mode **the text of what you say leaves your machine** and goes to that server (conversation, corrections, translations and the lesson summary); the audio stays local, and the teacher warns you on start and in Ajustes. Study materials keep using the local Ollama for embeddings.

## Level

Ajustes → "Nível do inglês do professor": beginner (short sentences, common words, tips in Portuguese), intermediate (natural conversation) or advanced (idioms, no Portuguese). When you switch, the voice speed follows (0.80×, 0.90× and 1.00×) and you can adjust it afterwards. "Do meu perfil" uses the level from Meus estudos.
