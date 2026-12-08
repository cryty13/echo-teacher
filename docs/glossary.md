# Glossário

| Termo | Significado |
|---|---|
| **LLM** | *Large Language Model*, o modelo de linguagem |
| **STT / ASR** | fala para texto (Whisper) |
| **TTS** | texto para fala (Kokoro, `say`) |
| **WebSocket** | canal aberto nos dois sentidos entre navegador e servidor, por onde vão texto e binário ao mesmo tempo |
| **Streaming** | receber a resposta em pedaços, enquanto ela é gerada |
| **Barge-in** | interromper a IA enquanto ela fala |
| **Rodada (turn)** | uma pergunta e a resposta dela; cada uma tem número e pode ser cancelada |
| **Context (Go)** | o mecanismo do Go para cancelar trabalho em andamento (LLM, voz, fila) |
| **PCM** | áudio "cru", amostra por amostra (aqui, 16 bits a 16 kHz) |
| **AudioWorklet** | código que roda junto do áudio no navegador; é dele que vêm os pedaços do microfone |
| **System prompt** | instrução fixa de comportamento do modelo |
| **Guardrail** | trava de escopo ou segurança |
| **Quantização** | comprimir o modelo para caber em menos memória |
| **RAG** | buscar documentos e colocá-los no prompt |
| **Tool use / Agente** | o modelo chama funções; agente = LLM em loop com ferramentas |
| **VAD** | detectar sozinho quando alguém começa e para de falar |
| **Fonema / GOP** | menor unidade de som / nota de pronúncia por fonema |
| **Latência / TTFT** | tempo de resposta / tempo até o primeiro token |
| **Evals** | testes automáticos de qualidade das respostas |
