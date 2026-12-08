# Como a correção de pronúncia funciona

O Whisper **não avalia som**; ele adivinha a palavra mais provável. Por isso usamos dois sinais (pacote `internal/pronunciation`):

1. **Comparação com a frase-alvo** (treino). O Go alinha palavra por palavra o que você deveria dizer com o que o Whisper entendeu, usando distância de edição (Levenshtein) por palavra:
   - **troca**: `thought` → ouviu `taught`;
   - **faltou**: `yesterday` não foi ouvida;
   - palavras a mais são ignoradas.

   No treino o idioma é forçado para inglês, porque queremos saber o que um "ouvido inglês" entendeu.
2. **Confiança por palavra** (desligada por enquanto). O código está pronto para marcar como **suspeita** a palavra ouvida com confiança abaixo do `-threshold`, mas o Whisper do sherpa-onnx não informa essa confiança (o faster-whisper em Python informava). Hoje toda palavra vem com confiança 1, então as suspeitas não aparecem. Para voltar a ter, o caminho é o whisper.cpp, que expõe a probabilidade de cada token.

**Limitação:** como o Whisper usa o contexto, às vezes ele acerta a palavra mesmo com a pronúncia torta. Para avaliar som por som, veja os [próximos passos](roadmap.md).
