# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [0.1.0] - unreleased

First public release.

### Added

- Voice conversation with a local English teacher: Whisper (speech to text), an
  LLM through Ollama and Kokoro (neural voice), all on your machine.
- Web page (React + TypeScript) over WebSocket, embedded in the binary, and a
  terminal mode.
- Interruption by talking over the teacher, hands-free mode with live captions.
- Structured corrections spoken before the answer, topic guardrail, lesson
  modes and role-plays, pronunciation drill.
- Translation of a word or of a whole answer, and suggestions for how to reply.
- "Write it in Portuguese, get it in English", and playback of your own
  recording of each utterance.
- Study materials (RAG) with Postgres + pgvector or a JSON file, and search
  calibration.
- Dialogues to listen to, with one voice per character.
- Memory between lessons: mistakes, vocabulary, a summary of each lesson and
  personal facts; lesson report when a lesson ends.
- Spaced repetition of mistakes and words, and a progress screen.
- Levels (beginner, intermediate, advanced).
- Model choice on the page (Ollama models) and support for any
  OpenAI-compatible API.
- Configuration file (`echo-teacher.conf`).
- macOS and Linux support.

### Notes

- The page and the teacher's tips are in Brazilian Portuguese.
- Compared with the code before the open-source clean-up, flags, routes, the
  WebSocket protocol and the test environment variables (`ECHO_*`) were renamed
  to English. Stored data (Postgres tables, JSON files) keeps its format.
