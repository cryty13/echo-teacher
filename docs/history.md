# O caminho até aqui

1. **Google Colab:** notebooks na nuvem, com GPU grátis (T4). Dá para rodar LLMs de até ~8B quantizados.
2. **Ollama no Mac:** LLMs locais (`ollama run llama3.1:8b`, ou a janela de chat do app).
3. **System prompt e persona:** um Modelfile com `SYSTEM` (`ollama create professor-ingles -f Modelfile`).
4. **Guardrails:** a regra "só inglês" no system prompt. Funciona para uso pessoal, mas não é um bloqueio de verdade.
5. **Arquitetura de IA:** guardrail → contexto → orquestrador → LLM → ferramentas → guardrail → evals.
6. **Protótipo em Python:** Whisper + Ollama + `say`.
7. **Orquestrador em Go:** treino de pronúncia por alinhamento de palavras.
8. **Voz neural:** Kokoro no lugar do `say`.
9. **Reestruturação:** um `main`, pacotes em `internal/`, o `tutor` desacoplado da interface, WebSocket com interrupção e a página web.
10. **Tudo em Go:** o serviço Python saiu. Whisper e Kokoro rodam dentro do programa pelo sherpa-onnx, o espeak-ng gera os fonemas do português, e os modelos são baixados pelo próprio Go.
11. **RAG:** perfil + materiais estudados, com embeddings do Ollama e busca em Go; botões para ouvir de novo e controle de velocidade.


**Custo para colocar online (estimativa de dez/2026):** com APIs na nuvem, sai por uns 2 a 3 centavos de dólar por minuto de conversa, ou ~$9 a $14 por mês para um aluno que usa 15 min por dia. Com GPU própria, é um custo fixo de ~$250 a $400 por mês, que só compensa a partir de umas 30 a 50 pessoas usando bastante.
