# Testes

```bash
make test
```

| Pacote | O que testa |
|---|---|
| `pronuncia` | alinhamento: perfeito, troca, palavra que faltou, palavra a mais, suspeitas |
| `audio` | WAV de ida e volta, estéreo virando mono, arquivo inválido |
| `modelos` | extrai só os arquivos necessários do pacote |
| `stt` | corte da repetição do Whisper; com `make test-voice`, transcrição de verdade |
| `tts` | ids das vozes, palavras fora do dicionário, vozes do macOS, reserva; com `make test-voice`, o Kokoro falando inglês, números, palavra devagar e português |
| `tutor` | conversa falando frase por frase, nota escondida de pronúncia, treino errando e depois acertando, interrupção no meio, perfil e trechos no prompt (sem sujar o histórico), treino com vocabulário estudado, repetir |
| `conhecimento` | adicionar/buscar/remover (para a lixeira), não duplicar, perfil, salvar e reabrir, sincronizar a pasta, dividir em trechos, ler PDF; os mesmos testes no **JSON e no Postgres de verdade** (perfil, ajustes, materiais, vetores, remoção em cascata, troca de modelo); importar do JSON para o Postgres; montar a consulta com a fala do professor; corte por limiar, margem e vizinhos; calibração escolhendo o limiar e gerando exemplos |
| `tutor` (novos) | correção falada antes da resposta mesmo quando a análise chega depois; sem erro não fala correção; correções inventadas são filtradas; guardrail barra receita sem vazar texto; conversa normal passa; jailbreak barrado sem LLM; modos de aula; tradução com cache; primeira voz na vírgula; análise em outro modelo |
| `server` | WebSocket de ponta a ponta: conversa por voz, áudio sempre logo depois do cabeçalho, tempos da rodada, falar por cima interrompe, treino, áudio curto, recusa de outra origem, página embutida, velocidade, repetir, falar de novo, rotas dos estudos |
| `vad` | junção dos trechos; com modelos: ruído recusado, fala cortada sem o silêncio, fim de fala ao vivo (duas falas seguidas viram 4 eventos) |
| `tempo` | cálculo das etapas e texto da linha ⏱ |
| `llm` | todas as chamadas mandam o mesmo `num_ctx` e o `keep_alive` |

O `make test` não precisa de nenhum modelo nem do Ollama: usa dublês. Os testes do Postgres rodam quando existe a variável `PROFESSOR_TEST_PG`. O `make test-db` sobe o Postgres do Docker e roda esses testes; cada teste cria e apaga o seu próprio banco. O `make test-voice` usa os modelos de verdade (o Kokoro gera um áudio e o Whisper transcreve esse mesmo áudio).
