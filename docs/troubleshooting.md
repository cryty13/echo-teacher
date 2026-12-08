# Problemas que já resolvemos

| Sintoma | Causa | Solução |
|---|---|---|
| `pkg-config is required for building PyAV` | o Python do sistema era novo demais | (era da versão em Python) `.venv` com Python 3.12; hoje não há Python |
| `open() got an unexpected keyword argument 'metadata_errors'` | faster-whisper incompatível com o PyAV 15+ | (era da versão em Python) ler o WAV direto; hoje o Go lê |
| professor "não respondia" (sem voz) | a voz `Samantha` podia não estar instalada | o Go escolhe uma voz instalada e mostra os erros |
| voz robótica | vozes padrão do macOS | voz neural **Kokoro** local, com o `say` de reserva |
| Kokoro pulava palavras ("OOV word skipped") | o sherpa-onnx 2.x não usa mais espeak por padrão: só fala o que está no dicionário | o Go detecta palavras fora do dicionário e manda os fonemas do espeak-ng |
| Whisper repetindo a frase | alucinação conhecida, mais comum no `tiny` | `small` como padrão + corte de repetição em `stt` |
**Para liberar a memória do Ollama:** `ollama stop llama3.1:8b`.
