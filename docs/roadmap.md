# Roadmap

## 1. "You speak, it answers" conversation

- [x] WebSocket, audio in chunks, streaming answer and voice, parallel speech queue, interruption by talking over.
- [x] **VAD:** silence filter and automatic end of speech (hands-free).
- [x] **Streaming transcription:** live captions and the option to use the live text as the final one.
- [x] **Measure the latency of each stage.**
- [ ] **Faster Whisper on a Mac:** try `-provider coreml`, or swap `stt` for whisper.cpp with Metal (which also brings back per-word confidence).
- [ ] Evaluate voice-to-voice models as a cloud alternative.

## 2. Real pronunciation grading

- [ ] Per-phoneme grading (wav2vec2 phoneme) or a pronunciation assessment API.
- [ ] Show the phonetic transcription (IPA) of the wrong word.

## 3. The teacher as a product

- [x] **Guardrail** in parallel with the answer.
- [x] **Structured corrections**, **lesson modes** and **translation on demand**.
- [x] **Memory between lessons:** mistakes, vocabulary, summaries and personal facts.
- [x] **Lesson report** when the lesson ends.
- [x] **Spaced repetition** of mistakes and words.
- [x] **Progress screen.**
- [x] **Levels:** beginner, intermediate, advanced.
- [x] **Model choice:** Ollama models on the page, or an OpenAI-compatible API.
- [ ] **Evals:** sentences with known mistakes to measure whether it corrects them right.
- [ ] **Mobile app** as another client of the same WebSocket.
- [ ] **Other interface languages** (the page and the teacher's tips are in Brazilian Portuguese today).
