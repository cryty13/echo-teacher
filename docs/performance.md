# Quanto tempo cada etapa leva

Embaixo de cada resposta aparece uma linha assim:

```
⏱ ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · você ouviu em 2,9 s
```

| Medida | O que é |
|---|---|
| **ouvir** | do fim da sua fala até o Whisper devolver o texto |
| **pensar** | do texto até o primeiro pedaço da resposta do Llama |
| **frase** | do primeiro pedaço até a primeira frase completa (é quando a voz começa) |
| **voz** | quanto o Kokoro levou para gerar o áudio da primeira frase |
| **você ouviu em** | do momento em que você soltou o botão até o som começar (medido no navegador; é o que você sente) |

O mesmo resumo aparece no terminal (`⏱ ...`) e no log do servidor. É com esses números que se decide o que otimizar: se o "ouvir" for alto, Whisper menor ou `-provider coreml`; se o "pensar" for alto, LLM menor; se a "frase" for alta, começar a falar na vírgula.

Ao iniciar, o professor já **carrega o Llama na memória** (em paralelo com o Whisper e o Kokoro), para a primeira resposta não esperar.
