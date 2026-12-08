# Glossary

| Term | Meaning |
|---|---|
| **LLM** | *Large Language Model* |
| **STT / ASR** | speech to text (Whisper) |
| **TTS** | text to speech (Kokoro, `say`) |
| **WebSocket** | a channel open both ways between browser and server, carrying text and binary at the same time |
| **Streaming** | receiving the answer in chunks, while it is being generated |
| **Barge-in** | interrupting the AI while it speaks |
| **Turn** | one question and its answer; each has a number and can be cancelled |
| **Context (Go)** | Go's mechanism for cancelling work in progress (LLM, voice, queue) |
| **PCM** | "raw" audio, sample by sample (here, 16 bits at 16 kHz) |
| **AudioWorklet** | code that runs alongside the audio in the browser; the microphone chunks come from it |
| **System prompt** | the fixed instruction for how the model behaves |
| **Guardrail** | a scope or safety lock |
| **Quantization** | compressing the model so it fits in less memory |
| **RAG** | searching documents and putting them into the prompt |
| **Tool use / Agent** | the model calls functions; agent = an LLM in a loop with tools |
| **VAD** | detecting on its own when someone starts and stops speaking |
| **Phoneme / GOP** | smallest unit of sound / pronunciation score per phoneme |
| **Latency / TTFT** | response time / time to first token |
| **Spaced repetition** | reviewing an item at growing intervals, right before you would forget it |
| **Evals** | automated tests of answer quality |
