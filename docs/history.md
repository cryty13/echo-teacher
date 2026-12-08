# How we got here

1. **Google Colab:** notebooks in the cloud, with a free GPU (T4). Enough to run quantized LLMs up to ~8B.
2. **Ollama on a Mac:** local LLMs (`ollama run llama3.1:8b`, or the app's chat window).
3. **System prompt and persona:** a Modelfile with `SYSTEM`.
4. **Guardrails:** the "English only" rule in the system prompt. Fine for personal use, but not a real lock.
5. **AI architecture:** guardrail → context → orchestrator → LLM → tools → guardrail → evals.
6. **Python prototype:** Whisper + Ollama + `say`.
7. **Orchestrator in Go:** pronunciation drill by word alignment.
8. **Neural voice:** Kokoro in place of `say`.
9. **Restructuring:** one `main`, packages under `internal/`, `tutor` decoupled from the interface, WebSocket with interruption, and the web page.
10. **All in Go:** the Python service is gone. Whisper and Kokoro run inside the program through sherpa-onnx, espeak-ng generates the Portuguese phonemes, and the models are downloaded by Go itself.
11. **RAG:** profile + studied materials, with Ollama embeddings and the search in Go (JSON file or Postgres with pgvector).
12. **Open source:** English code and protocol, Apache-2.0, CI, Linux audio, React page.
13. **Memory:** lessons remembered, lesson report, spaced repetition, progress, levels, model choice.

**Cost of putting it online (estimate from Dec 2026):** with cloud APIs, about 2 to 3 US cents per minute of conversation, or ~$9 to $14 per month for a student using it 15 minutes a day. With your own GPU, it is a fixed cost of ~$250 to $400 per month, which only pays off from around 30 to 50 heavy users.
