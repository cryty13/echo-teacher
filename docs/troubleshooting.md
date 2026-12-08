# Problems we have already solved

| Symptom | Cause | Fix |
|---|---|---|
| the teacher "did not answer" (no voice) | the `Samantha` voice might not be installed | Go picks an installed voice and shows the errors |
| robotic voice | default macOS voices | local neural voice **Kokoro**, with `say` as a fallback |
| Kokoro skipped words ("OOV word skipped") | sherpa-onnx 2.x no longer uses espeak by default: it only speaks what is in the lexicon | Go detects words outside the lexicon and sends the espeak-ng phonemes; quotation marks are stripped before speaking |
| Whisper repeating the sentence | a known hallucination, more common with `tiny` | `small` as the default + repetition cut in `stt` |
| Whisper "hearing" "Thank you." in silence | hallucination on audio with no speech | the VAD drops audio without speech before Whisper |
| the voice takes long to start | Ollama serves one request at a time by default, so the answer queues behind the correction and the guardrail | `make run` sets 3 parallel requests (`scripts/ollama-parallel.sh`); or turn off toggles in "⚡ Por fala" |
| "Seus estudos (RAG) estão desligados" | the embeddings model is missing | `ollama pull nomic-embed-text` and restart |

**To free Ollama's memory:** `ollama stop llama3.1:8b`.
