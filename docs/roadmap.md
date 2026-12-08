# Próximos passos

## 1. Conversa "falou, respondeu"

Já feito: WebSocket, áudio em pedaços, resposta e voz em streaming, fila de fala em paralelo, interrupção ao falar por cima.

- [x] **VAD:** filtro de silêncio e fim de fala automático (mãos livres).
- [x] **Transcrição em streaming:** legendas ao vivo e opção de usar o texto ao vivo como final.
- [x] **Medir a latência de cada etapa.**
- [ ] **Whisper mais rápido no Mac:** testar `-provider coreml`, ou trocar o `stt` pelo whisper.cpp com Metal (que também traz de volta a confiança por palavra).
- [ ] Avaliar modelos voz-para-voz (OpenAI Realtime, Gemini Live) como alternativa na nuvem.

## 2. Pronúncia de verdade

- [ ] Avaliação por fonema (wav2vec2 phoneme) ou Azure Pronunciation Assessment.
- [ ] Mostrar a transcrição fonética (IPA) da palavra errada.

## 3. O professor como produto

- [ ] **Memória do aluno:** erros recorrentes salvos (SQLite) e retomados na próxima aula.
- [ ] **Níveis e trilhas:** iniciante, intermediário, trabalho, viagem.
- [x] **Guardrail** em paralelo com a resposta.
- [x] **Correções estruturadas**, **modos de aula** e **tradução sob demanda**.
- [ ] **Evals:** frases com erros conhecidos para medir se ele corrige certo.
- [ ] **Relatório da aula** ao sair.
- [ ] **App de celular** como outro cliente do mesmo WebSocket.
