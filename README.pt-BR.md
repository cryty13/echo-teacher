# echo-teacher

[English](README.md) · **Português**

Um professor de inglês por voz que roda **inteiro no seu computador**. Você
fala, ele ouve, responde em voz alta e corrige sua gramática e sua pronúncia.
Sem nuvem, sem conta, e o seu áudio não sai da máquina.

> Versão inicial (0.1). Funciona no Mac do autor e tem testes automáticos, mas
> modelos locais erram: espere arestas e, por favor, relate o que encontrar.

Feito para quem fala português e está aprendendo inglês: as explicações, as
traduções e a interface são em português.

![Uma frase digitada é corrigida, o professor continua a conversa e o aluno pergunta como dizer algo](docs/demo.gif)

*Demonstração da página com respostas roteirizadas (aqui digitando; de verdade é por voz).*

## O que ele faz

- **Responde rápido.** A resposta é falada frase por frase enquanto ainda está
  sendo escrita, e falar por cima interrompe o professor.
- **Corrige você.** Correções de gramática com explicação e um treino de
  pronúncia que dá nota para cada frase.
- **Mãos livres**, com legenda ao vivo enquanto você fala.
- **Modos de aula:** conversa livre, tema do dia, vocabulário e role-plays
  (restaurante, entrevista de emprego, aeroporto, hotel, compras, médico).
- **Sabe o que você estudou.** Envie seus PDFs e anotações; ele busca os
  trechos certos durante a aula (RAG).
- **Ajuda quando você trava:** tradução de uma palavra ou da resposta inteira,
  sugestões de como responder e "escreva em português, receba em inglês".
- **Lembra de você.** Erros, vocabulário, um resumo de cada aula e o que você
  contou sobre você vão para a aula seguinte, tudo guardado no seu computador.
- **Revisão espaçada e progresso.** Seus erros e palavras novas voltam para
  revisão depois de 1, 3, 7... dias, e uma tela mostra como você está indo.
- **Níveis e modelos.** Iniciante, intermediário ou avançado; qualquer modelo
  que você tenha no Ollama, ou uma API compatível com a OpenAI.
- **Ouça a sua voz.** Cada fala guarda a sua gravação, para comparar com o
  professor.
- **Treino de escuta:** diálogos gerados com duas vozes.

## Como é feito

Um programa só, em Go. Os modelos de fala rodam dentro do processo; o modelo
de linguagem roda no Ollama.

| Parte | O quê |
|---|---|
| Fala para texto | Whisper pelo [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx), Silero VAD |
| Modelo de linguagem | Llama 3.1 8B no [Ollama](https://ollama.com) por padrão; qualquer modelo do Ollama ou uma API compatível com a OpenAI |
| Texto para fala | Kokoro (neural), com a voz `say` do macOS de reserva |
| Conhecimento (RAG) | embeddings `nomic-embed-text` no Postgres + pgvector, ou um arquivo JSON |
| Interface | página web por WebSocket, ou o terminal |

## Começando

Requisitos: macOS com Apple Silicon (16 GB de RAM recomendados),
[Homebrew](https://brew.sh), [Ollama](https://ollama.com/download) aberto e
Docker para o banco. No Linux ele compila e passa nos testes do CI, mas ainda
não foi usado de verdade por lá; veja [Como rodar](docs/getting-started.md).

```sh
git clone https://github.com/cryty13/echo-teacher.git
cd echo-teacher
make install
make run
```

O `make install` baixa uns 6 GB na primeira vez (o modelo de linguagem e os
modelos de fala). O `make run` abre <http://localhost:8080>. Use fones de
ouvido para o professor não ouvir a própria voz.

Sem Docker? O `make run-nodb` usa um arquivo JSON no lugar do Postgres.

Por padrão tudo fica no seu computador. Se você apontar para uma API compatível
com a OpenAI (`-api-url`), o texto da conversa vai para esse servidor; o áudio
nunca vai.

## Documentação

Os guias estão em inglês.

| Guia | |
|---|---|
| [Como rodar](docs/getting-started.md) | instalar, iniciar, o banco |
| [Como usar](docs/usage.md) | tudo da página, seus materiais, calibração |
| [Configurações](docs/configuration.md) | todas as flags |
| [Arquitetura](docs/architecture.md) | pacotes e o caminho de uma fala |
| [Protocolo do WebSocket](docs/protocol.md) | mensagens entre a página e o servidor |
| [Pronúncia](docs/pronunciation.md) · [Desempenho](docs/performance.md) | como a nota e os tempos funcionam |
| [Testes](docs/testing.md) · [Problemas conhecidos](docs/troubleshooting.md) | |
| [Próximos passos](docs/roadmap.md) · [História](docs/history.md) · [Glossário](docs/glossary.md) | |

## Contribuindo

Veja o [CONTRIBUTING.md](CONTRIBUTING.md). A `main` só recebe pull requests.

## Licença

[Apache-2.0](LICENSE). Os binários compilados ligam o espeak-ng
(GPL-3.0-or-later); leia o [NOTICE](NOTICE) antes de redistribuí-los.
