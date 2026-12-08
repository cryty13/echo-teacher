# Protocolo do WebSocket

Endereço: `ws://localhost:8080/ws`. Mensagens de controle são **JSON em texto**; o áudio vai em **frames binários**. Só são aceitas conexões da própria página (o `Origin` precisa bater com o `Host`).

## Cliente → servidor

| Mensagem | Quando |
|---|---|
| `{"type":"audio_start","sampleRate":16000}` | começou a falar (interrompe a rodada atual) |
| *(binário)* PCM 16 bits, mono, little-endian | pedaços do microfone, enquanto fala |
| `{"type":"audio_end"}` | terminou de falar (o servidor transcreve e responde) |
| `{"type":"text","text":"..."}` | mensagem digitada |
| `{"type":"drill"}` | entra no treino de pronúncia (gera uma frase) |
| `{"type":"drill_stop"}` | sai do treino |
| `{"type":"cancel"}` | interrompe a resposta atual |
| `{"type":"settings","speed":0.85,"corrections":false,"filterAI":false,"prepare":false}` | velocidade da voz, de 0.5 a 1.5 (1 = normal; também dá para mandar na conexão: `/ws?speed=0.85`), e as chaves ⚡ Por fala; campo ausente = não mexe. A resposta `settings` (e o `ready`) traz `options`: `{correcoes, filtroIA, adiantar}` |
| `{"type":"repeat","speed":0.7}` | repete a última fala do professor mais devagar (multiplica a velocidade escolhida) |
| `{"type":"speak","text":"...","speed":1}` | fala de novo um texto (a frase que você não entendeu) |
| `{"type":"mode","mode":"restaurante"}` | muda o modo de aula (zera a conversa e o professor abre a atividade) |
| `{"type":"listen_start","sampleRate":16000}` | liga o mãos livres: a partir daí os frames binários vão para o detector de fala |
| `{"type":"listen_stop"}` | desliga o mãos livres |
| `{"type":"suggest","text":"How was your day?","id":"s1"}` | pede 3 sugestões de resposta para essa fala (não abre rodada nem corta a voz) |

## Servidor → cliente

| Mensagem | Significado |
|---|---|
| `ready` | conectado; `voice` diz qual voz está em uso, `modes` lista os modos de aula |
| `listening` | mãos livres ligado/desligado (`on`) |
| `vad` | mãos livres: você começou (`state: speech`) ou parou (`state: silence`) de falar |
| `partial` | legenda ao vivo enquanto você fala (`text`) |
| `corrections` | análise da sua fala (`correction`: `erros[]` com `errado`, `certo`, `tipo`, `explicacao`, e `corrigida`) |
| `mode` | confirma o modo de aula escolhido |
| `turn_start` | começou a rodada `turn` (todas as mensagens seguintes trazem esse número) |
| `status` | etapa: `transcribing`, `thinking`, `speaking` |
| `transcript` | o que você disse (`text`, `language`, `suspects`) |
| `delta` | pedaço da resposta escrita |
| `audio` + *(binário)* | cabeçalho com o texto da frase e, logo em seguida, o WAV dela |
| `speak_text` | sem voz no servidor: o navegador fala com a voz dele (`text`, `lang`, `speed`) |
| `drill_sentence` | frase do treino (`text`, `attempt`, `max`) |
| `drill_result` | nota, erros, suspeitas, dica (`result`) |
| `settings` | confirma a velocidade aceita (`speed`) |
| `sources` | materiais usados na resposta (`sources`), vindos do RAG |
| `timing` | tempos da rodada em ms (`ouvir`, `pensar`, `corrigir`, `frase`, `voz`, `ateAVoz`, `escrita`, `resposta`) |
| `suggestions` | resposta ao `suggest` com o mesmo `id`: `suggestions` = `[{"ingles","portugues"}]`, ou `message` se não deu. Também chega sozinho com `turn` (sem `id`) quando o preparo adianta |
| `suggestion` | uma sugestão só, assim que ficou pronta (`index`, `suggestions` com 1 item), com `id` (pedido `suggest`) ou `turn` (adiantamento) |
| `preparing` | o servidor começou a adiantar tradução e sugestões da resposta `turn` (só com `ready.prepare`) |
| `translation` | tradução adiantada da resposta `turn`: `text`, ou `message` (`"cancelado"` se você falou antes); `ms` = quanto levou |
| `done` | rodada terminou, depois do último áudio (`inDrill` diz se continua no treino) |
| `error` | algo deu errado (`message`) |

Para testar à mão: `websocat ws://localhost:8080/ws` e mande `{"type":"text","text":"hello"}`.

## WebSocket dos diálogos (`/dialogo/ws`)

| Cliente → servidor | O que faz |
|---|---|
| `{"type":"start","gen":1,"tema":"entrevista de TI","nivel":"","linhas":12,"speed":0.9}` | escreve um diálogo novo (`nivel` vazio = do perfil) |
| `{"type":"continue","gen":2,"linhas":8}` | mais falas na mesma conversa |
| `{"type":"stop"}` | para de escrever e de gerar voz |
| `{"type":"speak","index":3,"speed":0.7}` | fala uma linha de novo |
| `{"type":"settings","speed":0.9}` | muda a velocidade das próximas vozes |

O servidor responde com `ready` (`audio`: o servidor gera voz; `vozes`: uma voz por personagem), `cast` (`elenco` com nome, papel e voz), `line` (`fala` com `indice`, `quem` e `texto`), `audio` (`index`, `replay`) seguido do WAV binário, `done` e `error`. As mensagens levam o `gen` que a página mandou, para ela ignorar sobras de um diálogo anterior.

## API dos estudos (HTTP)

| Rota | O que faz |
|---|---|
| `GET /api/estudos` | perfil + materiais (ou `ativo: false` e o motivo) |
| `PUT /api/perfil` | salva o perfil (`tempoEstudo`, `nivel`, `objetivo`, `observacoes`) |
| `POST /api/materiais` | envia um arquivo (multipart, campo `arquivo`, até 70 MB) |
| `DELETE /api/materiais/{id}` | remove um material (e o arquivo da pasta) |
| `POST /api/traduzir` | `{"texto":"bill","contexto":"Could we have the bill?"}` → `{"traducao":"conta","explicacao":"..."}` |
| `POST /api/traduzir-fala` | `{"texto":"How was your day?"}` → `{"traducao":"Como foi seu dia?"}` (fala inteira do professor) |

As rotas que mudam dados só aceitam pedidos da própria página (outro site aberto no navegador não consegue mexer nos seus estudos).
