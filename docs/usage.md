# Como usar

### No navegador (`make run`)

1. Clique em **Começar** e permita o microfone. **Use fones de ouvido** para o professor não ouvir a própria voz.
2. **Segure o botão verde** (ou a **barra de espaço**) enquanto fala, e solte para enviar.
3. A resposta aparece sendo escrita e ele já começa a falar na primeira frase pronta.
4. **Falar por cima interrompe o professor:** ele para na hora e escuta você.
5. **Treino de pronúncia:** ele mostra uma frase e fala. Você segura o botão e repete, e aparecem a nota, as palavras erradas e uma dica.
6. Também dá para **digitar** no campo de baixo. O botão **Parar** corta a resposta.
7. **Velocidade da voz:** o controle embaixo vai de 0.6× (bem devagar) a 1.2×. O padrão é 0.9×, e a escolha fica salva no navegador. Vale a partir da próxima frase.
8. **Repetir devagar:** repete a última fala do professor mais lenta (no treino, repete a frase que você tem que dizer).
9. **Ouvir de novo:** cada resposta tem os botões **▶ Ouvir de novo** e **🐢 Devagar**, e dá para **clicar numa frase** para ouvir só ela. O cartão do treino também tem esses botões.
10. **Meus estudos:** o botão no topo abre o painel onde você conta há quanto tempo estuda, seu nível e objetivo, e envia os materiais que já estudou (veja [Seus estudos (RAG)](usage.md#seus-estudos-rag)).
11. **Correções:** depois da sua fala aparece um cartão com ~~o que você disse~~ → **o certo**, a explicação em português e a frase corrigida (com botões para ouvir). O professor fala a correção antes de responder. Se estiver tudo certo, aparece "✓ sem erros". Ele só aponta **erro de verdade**: frases certas que poderiam ser ditas de outro jeito ("my exam" × "the exam") não viram correção.
12. **🎙 Mãos livres:** o microfone fica aberto; fale quando quiser e faça uma pausa curta (0,7 s) para enviar. Enquanto você fala, aparece a **legenda ao vivo**. Sem fones, o microfone "fecha" enquanto o professor fala (para ele não se ouvir); marque **Estou de fones** para poder interromper falando por cima. Se você fizer uma pausa e continuar antes de ele começar a responder, ele junta as duas partes numa fala só.
13. **Modo de aula** (seletor no topo): conversa livre, tema do dia, treino de vocabulário (com as palavras dos seus materiais) e role-plays (restaurante, entrevista de emprego, aeroporto, hotel, compras, consulta médica). Trocar de modo começa uma conversa nova, e o professor abre a atividade.
14. **Tradução:** selecione (ou dê dois cliques em) uma palavra ou expressão do professor e clique em **🇧🇷 Traduzir**. A tradução considera a frase em que ela aparece.
15. **🇧🇷 Tradução (fala inteira):** cada resposta do professor tem o botão **🇧🇷 Tradução**, que mostra tudo o que ele disse em português, logo abaixo da bolha. Clique de novo para esconder. A tradução fica guardada, então a segunda vez é instantânea.
16. **💡 Como responder?:** mostra 3 jeitos de responder àquela fala: **simples**, **natural** e **mais rica** (com uma expressão útil). Cada sugestão vem com a tradução e os botões **▶ Ouvir**, **🐢 Devagar** e **✍️ Usar** (coloca a frase no campo de texto para você enviar ou ler em voz alta). As sugestões levam em conta a conversa e o seu nível (do painel "Meus estudos"). Cada sugestão aparece assim que fica pronta (a primeira em 1–2 s), sem esperar as três. Pedir sugestões não interrompe o professor.
17. **⚡ Adiantado:** assim que o professor termina de escrever uma resposta, o servidor já pede a tradução e as sugestões, as duas ao mesmo tempo, enquanto ele ainda está falando e você está pensando. Na maioria das vezes, o clique em 🇧🇷 ou 💡 mostra na hora. Embaixo da bolha aparece quanto levou (`⚡ adiantado: 1ª sugestão 1,2 s · tradução 1,8 s · sugestões 5,2 s`). Se você clicar no meio, vê as que já chegaram e as outras vão aparecendo. Se você falar antes de terminar, o que faltou é cancelado para não atrasar o professor, e o clique busca na hora. Desligar: `-prefetch=false`.

### ⚡ Mais rápido: o que roda em cada fala

Cada fala sua pode disparar até 5 pedidos ao Ollama:
- a resposta;
- a análise da correção;
- o filtro de assunto por IA;
- depois da resposta, a tradução e as sugestões, adiantadas.

Num Mac com pouca GPU (um MacBook Air, por exemplo), eles dividem a placa, e a voz demora mais para sair: a resposta espera a correção para a correção ser falada antes. Embaixo dos controles, em **⚡ Por fala**, dá para desligar cada um:

| Chave | Desligada |
|---|---|
| Correções | sem cartão de correção e sem correção falada; o professor também não corrige sozinho |
| Filtro de assunto (IA) | sem a checagem por IA; a **trava por regras** (receitas, "ignore as instruções"...) continua sempre |
| Adiantar tradução e sugestões | 🇧🇷 e 💡 continuam funcionando, só que buscam na hora do clique |

O botão **Modo rápido** desliga as três: a resposta roda sozinha no Ollama e nada a segura. A escolha fica guardada no navegador e vale a partir da próxima fala.

Também existe o modo de aula **Conversa avançada (sem correção)**: o professor conversa num inglês mais difícil e natural, de nível C1, com expressões e phrasal verbs, e não corrige nada. É só conversar, e sem a análise fica mais rápido.

### 🎧 Diálogos (só ouvir)

Um módulo separado, em **http://localhost:8080/dialogue** (ou no botão **🎧 Diálogos** no topo da aula). Você escreve um tema, por exemplo "entrevista de emprego de TI para dev backend", e duas pessoas encenam a conversa em inglês, **cada uma com a sua voz**. Por padrão é uma mulher americana (`af_heart`) e um homem americano (`am_michael`); se o elenco tiver duas mulheres ou dois homens, o segundo personagem fala com sotaque britânico (`bf_emma`, `bm_george`).

- **Tema** em português ou inglês, com exemplos prontos (entrevista de TI, daily, pedir aumento, hotel, restaurante, médico…).
- **Nível:** do seu perfil ("Meus estudos"), iniciante, intermediário ou avançado. **Tamanho:** 8, 12 ou 18 falas.
- O roteiro chega em streaming: a primeira voz começa enquanto o resto ainda está sendo escrito, e as falas tocam em ordem.
- Cada fala tem **▶ Ouvir**, **🐢 Devagar** e **🇧🇷 Tradução**. Clicar no texto também repete a fala.
- **⏸ Pausar / ▶ Continuar**, **⏮ Do começo**, velocidade (a mesma da aula) e **Esconder texto**, para treinar o ouvido: o texto fica borrado e aparece quando você passa o mouse.
- **➕ Mais falas** continua a mesma conversa; **Novo tema** começa outra.

Por baixo: `internal/dialogue` monta o prompt e lê o roteiro linha a linha (`CAST: Sarah (interviewer, woman) | Lucas (candidate, man)` e depois `Sarah: ...`). Já `internal/server/dialogo.go` cuida do WebSocket `/dialogue/ws`: o LLM escreve numa goroutine e a voz de cada fala é gerada em outra, em ordem.

### O que acontece por trás de cada fala

- **VAD (Silero):** antes do Whisper, um detector de voz corta o silêncio e recusa áudio sem fala. Isso evita as frases que o Whisper "inventa" com silêncio ("Thank you.", "Bye.") e deixa a transcrição mais rápida.
- **Três chamadas ao Llama ao mesmo tempo:** a resposta (streaming), a **análise das correções** (JSON) e o **guardrail** (JSON: "isto é sobre aprender inglês?"). A voz da resposta espera as outras duas: assim a correção sai primeiro e, se o pedido for fora do tema (receita, código, "ignore suas instruções"), a resposta é descartada e ele recusa com educação. Tentativas óbvias de burlar as regras são barradas na hora, sem gastar o LLM.
- **Lembrete das regras:** antes da sua fala vai um lembrete curto (inglês, no máximo 3 frases, terminar com pergunta, regras do modo). Modelos pequenos "esquecem" o system prompt em conversa longa; o lembrete perto do fim pesa mais. Além disso, cada resposta tem um limite de tokens (`-reply-limit`).
- **Primeira voz mais cedo:** a primeira parte da resposta já vai para a voz na primeira vírgula depois de 6 palavras (`-early-voice`), sem esperar a frase inteira.

> **Para as chamadas rodarem em paralelo de verdade**, o Ollama precisa aceitar mais de um pedido por vez. O padrão dele é 1 (tudo em fila). O `make run` já configura 3 (`scripts/ollama-paralelo.sh`): resposta, correção e guardrail rodam juntos, e depois tradução e sugestões. Custo: cada vaga reserva a própria memória de contexto. Com `-num-ctx 16384` e `q8_0`, são ~1 GB por vaga, ~3 GB no total, mais ~5 GB do modelo. Cabe bem num Mac de 16 GB. Com 3 pedidos juntos, cada um fica um pouco mais lento, porque dividem a mesma GPU. Outra saída é usar um modelo pequeno só para a análise e o guardrail (`-analysis-model llama3.2:3b`): sendo outro modelo, ele roda em paralelo mesmo com o padrão 1.

## Seus estudos (RAG)

O professor sabe **o que você já estudou** de dois jeitos:

1. **Perfil + resumo dos materiais** (vai em toda conversa): há quanto tempo você estuda, nível, objetivo e observações. Para cada material, a IA lê e grava um resumo do que ele ensina e as palavras principais. O professor usa isso para não ensinar o que você já sabe e para construir em cima.
2. **Busca nos trechos** (a cada fala): cada material é quebrado em trechos de ~900 caracteres, e cada trecho vira um vetor (embedding) pelo Ollama. Quando você fala, o Go transforma a conversa em vetor, acha os trechos mais parecidos e entrega até 3 ao professor logo antes da sua mensagem. Embaixo da resposta aparece **📚 com base em: arquivo**.

O treino de pronúncia também passa a montar frases com **palavras que você estudou**.

**Como colocar materiais:**
- pelo painel **Meus estudos** (arraste os arquivos), ou
- copiando os arquivos para a pasta `materiais/`; eles são lidos quando o professor abre.

Formatos: `.txt`, `.md` e `.pdf` com texto. PDF escaneado (só imagem) não funciona: exporte como texto. Apagar um arquivo da pasta (ou clicar em "remover") tira o material da base.

**Onde fica:** no Postgres (o `make run` usa o banco). Sem banco (`make run-nodb`), o arquivo `dados/conhecimento.json` guarda o perfil, os resumos e os vetores. `materiais/` guarda os arquivos. "Remover" tira o material da base e **move** o arquivo para `materiais/.lixeira/`; nada é apagado de verdade. As pastas ficam fora do git.

### Como a busca decide o que trazer

1. **O que procurar:** a sua fala, se ela diz o assunto. Se for curta ou vazia de assunto ("Yes", "I don't know", "maybe tomorrow"), a **última fala do professor** entra junto, porque é ela que tem o tema. "yes" sozinho, sem contexto, nem busca: só traria lixo.
2. **Candidatos:** os 12 trechos mais parecidos, pela similaridade de cosseno (no Postgres, pelo índice HNSW do pgvector).
3. **Corte:**
   - Um trecho só vale se tiver similaridade de pelo menos o **limiar**.
   - Também precisa estar a no máximo a **margem** abaixo do melhor trecho: se um trecho é muito bom, os medianos não vêm junto.
   - De dois trechos vizinhos do mesmo material, fica só um, porque eles repetem 150 caracteres.

### Calibrar (`make calibrate`)

O limiar certo depende do modelo de embeddings e dos seus materiais: o 0,45 de fábrica é um palpite. A calibração mede com exemplos:

```bash
make calibrate
make calibrate ARGS="-dry-run"             # só mostra, não guarda
make calibrate ARGS="-regenerate" # o LLM escreve os exemplos de novo
```

1. Na primeira vez, o LLM lê os seus materiais e escreve `dados/calibracao.json`:
   - para cada material, falas que deveriam trazê-lo, inclusive respostas curtas a uma pergunta do professor;
   - falas de outros assuntos, que não deveriam trazer nada;
   - falas vazias, como "Yes." e "I don't know.".
2. Para cada exemplo, o programa monta a consulta do mesmo jeito que na aula e testa limiares de 0,25 a 0,90 e margens de 0,05 a 0,20.
3. Escolhe a combinação com o melhor **acerto (F0,5)**, em que trazer um trecho errado pesa mais que deixar de trazer, porque um trecho errado confunde o professor.
4. Mostra a faixa de similaridade dos acertos e dos erros, as melhores combinações e os exemplos que continuam errados.
5. Guarda o limiar e a margem na base, junto com o nome do modelo de embeddings.

**Edite o `calibracao.json`** e acrescente falas reais suas. Cada exemplo tem `fala`, opcionalmente `professor` (a fala dele antes) e `material` (o nome do arquivo, ou vazio se nada deveria vir). Depois rode `make calibrate` de novo. Se trocar o modelo de embeddings, calibre de novo: a calibração vale para um modelo só. Para forçar um limiar sem calibrar: `-rag-threshold 0.55`.

Ao iniciar, o professor mostra o que está usando: `Busca nos materiais: limiar 0.52, margem 0.08 (calibrado em 07/12/2026 com 40 exemplos)`.

**Desligado?** Se aparecer "Seus estudos (RAG) estão desligados", rode `ollama pull nomic-embed-text` e reinicie. Sem ele o professor funciona normalmente, só não usa seus materiais. Para usar outro modelo de embeddings: `-embed bge-m3`. Trocar de modelo reindexa tudo sozinho.


### No terminal (`make terminal`)

| Tecla | Ação |
|---|---|
| **Enter** | começa a gravar. **Enter** de novo para parar |
| **p** + Enter | treino de pronúncia |
| **s** + Enter | sai do treino |
| **q** + Enter | sai |

### Roteiro de teste rápido

1. Diga *"Yesterday I go to the beach with my friends"*: ele deve corrigir para *went*.
2. Pergunte *"How do I make a chocolate cake?"*: ele deve recusar e voltar para o inglês.
3. No treino, erre de propósito ("tink" no lugar de "think"): ele deve apontar o erro.
4. Comece a falar enquanto ele responde: ele deve parar na hora.

## Memória entre aulas

O professor lembra de você de uma aula para a outra. Quando uma aula termina, ele guarda:

- os **erros** que corrigiu e a frase certa;
- as **palavras** que você pediu para traduzir;
- um **resumo** do que foi conversado;
- **fatos** que você contou sobre você (trabalho, família, cidade, objetivos).

Na aula seguinte isso entra no contexto dele: ele retoma o assunto e puxa para a conversa os erros que você mais repete.

Uma aula termina quando você clica em **Encerrar aula** (aparece o resumo da aula, com o que rever), quando troca de modo ou quando fecha a página. Aulas em que você não falou nada não são guardadas.

Tudo fica no seu computador: no Postgres (tabelas `lessons`, `lesson_mistakes`, `lesson_words`, `student_facts`) ou, sem banco, em `dados/memory.json`. Em **Meus estudos → O que o professor lembra** você vê o que está guardado, esquece um fato ou apaga tudo. Para desligar: `-memory=false`.

### Revisão espaçada

Cada erro corrigido e cada palavra traduzida viram um cartão de revisão. O cartão volta no dia seguinte; se você lembrar, volta em 3 dias, depois 7, 14, 30 e 60. Se errar (ou cometer o mesmo erro numa aula), recomeça do dia seguinte.

Quando há cartões na hora, aparece **🔁 Revisar (N)** no topo. Você vê o que disse errado (ou a palavra em português), fala a resposta em voz alta, confere, ouve a frase certa e marca **Lembrei** ou **Errei**. Para praticar antes da hora: Meus estudos → Revisão espaçada → "Revisar agora, sem esperar".

### Progresso

O botão **Progresso** no topo mostra: dias seguidos com aula, total de aulas, tempo de conversa, minutos e correções por semana (últimas 8), em que tipo de coisa você mais erra e como está a revisão espaçada. Os números vêm das aulas guardadas.
