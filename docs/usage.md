# Usage

The page and everything the teacher says outside English are in Brazilian Portuguese, so the labels below are quoted as they appear on screen.

### In the browser (`make run`)

1. Click **Começar** and allow the microphone. **Use headphones** so the teacher does not hear its own voice.
2. **Hold the green button** (or the **space bar**) while you speak, and release to send.
3. The answer shows up as it is written, and the teacher starts speaking at the first finished sentence.
4. **Talking over the teacher interrupts it:** it stops at once and listens to you.
5. **Pronunciation drill:** it shows a sentence and says it. You hold the button and repeat, and you get the score, the wrong words and a tip.
6. You can also **type** in the field at the bottom. The **Parar** button cuts the answer.
7. **Voice speed:** the control at the bottom goes from 0.6× (very slow) to 1.2×. The default is 0.9×, and the choice is saved in the browser. It applies from the next sentence.
8. **Repetir devagar:** repeats the teacher's last line more slowly (in the drill, the sentence you have to say).
9. **Listen again:** each answer has **▶ Ouvir de novo** and **🐢 Devagar**, and you can **click a sentence** to hear only that one. The drill card has the same buttons.
10. **Meus estudos:** the button at the top opens the panel where you say how long you have studied, your level and goal, and upload the materials you have studied (see [Your studies (RAG)](#your-studies-rag)).
11. **Corrections:** after your utterance a card shows ~~what you said~~ → **the right form**, the explanation in Portuguese and the corrected sentence (with buttons to listen). The teacher speaks the correction before answering. If everything is right, it shows "✓ sem erros". It only points out **real mistakes**: correct sentences that could be said another way ("my exam" × "the exam") do not become corrections.
11b. **▶ Minha voz:** each thing you say out loud keeps your own recording, so you can listen to yourself and compare with the teacher. The recording stays in the browser and is gone when you close the page.
12. **🎙 Mãos livres (hands-free):** the microphone stays open; speak whenever you want and pause briefly (0.7 s) to send. While you speak, the **live caption** shows. Without headphones, the microphone "closes" while the teacher speaks (so it does not hear itself); tick **Estou de fones** to be able to interrupt by talking over. If you pause and go on before it starts answering, the two parts are joined into one utterance.
13. **Lesson mode** (selector at the top): free talk, topic of the day, vocabulary practice (with the words from your materials) and role-plays (restaurant, job interview, airport, hotel, shopping, doctor's appointment). Switching modes starts a new conversation, and the teacher opens the activity.
14. **Translation:** select (or double-click) a word or expression from the teacher and click **🇧🇷 Traduzir**. The translation takes the sentence it appears in into account.
15. **🇧🇷 Tradução (whole line):** each answer from the teacher has a **🇧🇷 Tradução** button, which shows everything it said in Portuguese, right under the bubble. Click again to hide it. The translation is cached, so the second time is instant.
16. **💡 Como responder?:** shows one way of answering that line; **➕ Mais uma sugestão** shows the next, up to three: **simples**, **natural** and **mais rica** (with a useful expression). Each suggestion comes with its translation and the buttons **▶ Ouvir**, **🐢 Devagar** and **✍️ Usar** (puts the sentence in the text field for you to send or read aloud). The suggestions take the conversation and your level into account. Each one shows up as soon as it is ready (the first in 1–2 s). Asking for suggestions does not interrupt the teacher. At the bottom of the card there is **Quer dizer outra coisa?**: write what you want to say in Portuguese and you get it in English, with the same buttons to listen and use.
17. **⚡ Prefetch:** as soon as the teacher finishes writing an answer, the server already asks for the translation and the suggestions, both at once, while it is still speaking and you are thinking. Most of the time, the click on 🇧🇷 or 💡 shows the result at once. If you speak before it finishes, what is missing is cancelled so the teacher is not delayed, and the click fetches it on demand. To turn it off: `-prefetch=false`.

### ⚡ Faster: what runs on each utterance

Each utterance of yours can trigger up to 5 requests to the LLM:
- the answer;
- the correction analysis;
- the AI topic filter;
- after the answer, the translation and the suggestions, prefetched.

On a Mac with a small GPU (a MacBook Air, for example), they share it, and the voice takes longer to start: the answer waits for the correction so the correction is spoken first. Under the controls, in **⚡ Por fala**, you can turn each one off:

| Toggle | When off |
|---|---|
| Correções | no correction card and no spoken correction; the teacher does not correct on its own either |
| Filtro de assunto (IA) | no AI check; the **rule-based lock** (recipes, "ignore your instructions"...) always stays |
| Adiantar tradução e sugestões | 🇧🇷 and 💡 still work, they just fetch when you click |

The **Modo rápido** button turns all three off: the answer runs alone on the LLM and nothing holds it back. The choice is saved in the browser and applies from the next utterance.

There is also the lesson mode **Conversa avançada (sem correção)**: the teacher talks in harder, more natural English, at C1 level, with idioms and phrasal verbs, and corrects nothing.

### 🎧 Dialogues (listening only)

A separate module, at **http://localhost:8080/dialogue** (or the **🎧 Diálogos** button at the top of the lesson). You write a topic, for example "IT job interview for a backend dev", and two people act out the conversation in English, **each with their own voice**. By default it is an American woman (`af_heart`) and an American man (`am_michael`); if the cast has two women or two men, the second character speaks with a British accent (`bf_emma`, `bm_george`).

- **Topic** in Portuguese or English, with ready-made examples (IT interview, daily meeting, asking for a raise, hotel, restaurant, doctor…).
- **Level:** from your profile, beginner, intermediate or advanced. **Length:** 8, 12 or 18 lines.
- The script arrives as a stream: the first voice starts while the rest is still being written, and the lines play in order.
- Each line has **▶ Ouvir**, **🐢 Devagar** and **🇧🇷 Tradução**. Clicking the text also repeats the line.
- **⏸ Pausar / ▶ Continuar**, **⏮ Do começo**, speed (the same as the lesson) and **Esconder texto**, to train your ear: the text is blurred and shows when you hover over it.
- **➕ Mais falas** continues the same conversation; **Novo tema** starts another.

Under the hood: `internal/dialogue` builds the prompt and reads the script line by line (`CAST: Sarah (interviewer, woman) | Lucas (candidate, man)` and then `Sarah: ...`). `internal/server/dialogue.go` handles the `/dialogue/ws` WebSocket: the LLM writes in one goroutine and the voice of each line is generated in another, in order.

### What happens behind each utterance

- **VAD (Silero):** before Whisper, a voice detector trims the silence and refuses audio with no speech. That avoids the sentences Whisper "makes up" from silence ("Thank you.", "Bye.") and makes transcription faster.
- **Three LLM calls at the same time:** the answer (streaming), the **correction analysis** (JSON) and the **guardrail** (JSON: "is this about learning English?"). The voice of the answer waits for the other two: that way the correction comes out first and, if the request is off topic (a recipe, code, "ignore your instructions"), the answer is discarded and the teacher declines politely. Obvious attempts to get around the rules are blocked at once, without spending the LLM.
- **Reminder of the rules:** a short reminder goes right before your utterance (English, at most 3 sentences, end with a question, rules of the mode). Small models "forget" the system prompt in a long conversation; a reminder near the end weighs more. Each answer also has a token limit (`-reply-limit`).
- **Earlier first voice:** the first part of the answer goes to the voice at the first comma after 6 words (`-early-voice`), without waiting for the whole sentence.

> **For the calls to truly run in parallel**, Ollama must accept more than one request at a time. Its default is 1 (everything queued). `make run` already sets 3 (`scripts/ollama-parallel.sh`): answer, correction and guardrail run together, and then translation and suggestions. Cost: each slot reserves its own context memory. With `-num-ctx 16384` and `q8_0`, that is ~1 GB per slot, ~3 GB in total, plus ~5 GB for the model. It fits well in a 16 GB Mac. With 3 requests together, each one gets a little slower, because they share the same GPU. Another way out is a small model only for the analysis and the guardrail (`-analysis-model llama3.2:3b`): being another model, it runs in parallel even with the default of 1.

## Your studies (RAG)

The teacher knows **what you have already studied** in two ways:

1. **Profile + summary of the materials** (goes into every conversation): how long you have studied, level, goal and notes. For each material, the AI reads it and stores a summary of what it teaches and its main words. The teacher uses that to avoid teaching what you already know and to build on it.
2. **Search in the passages** (on every utterance): each material is split into passages of ~900 characters, and each passage becomes a vector (embedding) through Ollama. When you speak, Go turns the conversation into a vector, finds the closest passages and hands up to 3 to the teacher right before your message. Under the answer you see **📚 com base em: file**.

The pronunciation drill also starts building sentences with **words you have studied**.

**How to add materials:**
- through the **Meus estudos** panel (drag the files in), or
- by copying the files into the `materiais/` folder; they are read when the teacher starts.

Formats: `.txt`, `.md` and `.pdf` with text. A scanned PDF (image only) does not work: export it as text. Deleting a file from the folder (or clicking "remover") takes the material out of the base.

**Where it lives:** in Postgres (`make run` uses the database). Without a database (`make run-nodb`), the file `dados/conhecimento.json` holds the profile, the summaries and the vectors. `materiais/` holds the files. "Remover" takes the material out of the base and **moves** the file to `materiais/.lixeira/`; nothing is really deleted. These folders are not in git.

### How the search decides what to bring

1. **What to search for:** your utterance, if it names the topic. If it is short or has no topic ("Yes", "I don't know", "maybe tomorrow"), the **teacher's last line** goes along, because that is where the topic is. A lone "yes" with no context is not even searched: it would only bring noise.
2. **Candidates:** the 12 closest passages, by cosine similarity (in Postgres, through pgvector's HNSW index).
3. **Cut:**
   - A passage only counts if its similarity is at least the **threshold**.
   - It must also be at most the **margin** below the best passage: if one passage is very good, the mediocre ones do not come along.
   - Of two neighbouring passages of the same material, only one stays, because they repeat 150 characters.

### Calibrating (`make calibrate`)

The right threshold depends on the embeddings model and on your materials: the factory 0.45 is a guess. Calibration measures it with examples:

```bash
make calibrate
make calibrate ARGS="-dry-run"
make calibrate ARGS="-regenerate"
```

`-dry-run` only shows the result without storing it; `-regenerate` makes the LLM write the examples again.

1. The first time, the LLM reads your materials and writes `dados/calibracao.json`:
   - for each material, utterances that should bring it, including short answers to a question from the teacher;
   - utterances on other topics, which should bring nothing;
   - empty utterances, such as "Yes." and "I don't know.".
2. For each example, the program builds the query the same way as in a lesson and tries thresholds from 0.25 to 0.90 and margins from 0.05 to 0.20.
3. It picks the combination with the best **score (F0.5)**, where bringing a wrong passage weighs more than missing one, because a wrong passage confuses the teacher.
4. It shows the similarity range of the hits and misses, the best combinations and the examples that are still wrong.
5. It stores the threshold and the margin in the base, together with the name of the embeddings model.

**Edit `calibracao.json`** and add real utterances of yours. Each example has `fala` (the utterance), optionally `professor` (the teacher's line before it) and `material` (the file name, or empty if nothing should come). Then run `make calibrate` again. If you change the embeddings model, calibrate again: a calibration is valid for one model only. To force a threshold without calibrating: `-rag-threshold 0.55`.

On start, the teacher shows what it is using: `Busca nos materiais: limiar 0.52, margem 0.08 (calibrado em 07/12/2026 com 40 exemplos)`.

**Off?** If you see "Seus estudos (RAG) estão desligados", run `ollama pull nomic-embed-text` and restart. Without it the teacher works normally, it just does not use your materials. To use another embeddings model: `-embed bge-m3`. Changing the model reindexes everything by itself.

### In the terminal (`make terminal`)

| Key | Action |
|---|---|
| **Enter** | starts recording. **Enter** again to stop |
| **p** + Enter | pronunciation drill |
| **s** + Enter | leaves the drill |
| **q** + Enter | quits |

### Quick test script

1. Say *"Yesterday I go to the beach with my friends"*: it should correct it to *went*.
2. Ask *"How do I make a chocolate cake?"*: it should decline and go back to English.
3. In the drill, get it wrong on purpose ("tink" instead of "think"): it should point out the mistake.
4. Start speaking while it answers: it should stop at once.

## Memory between lessons

The teacher remembers you from one lesson to the next. When a lesson ends, it stores:

- the **mistakes** it corrected and the right sentence;
- the **words** you asked it to translate;
- a **summary** of what was talked about;
- **facts** you told it about yourself (work, family, city, goals).

On the next lesson that goes into its context: it picks the topic up again and brings the mistakes you repeat most into the conversation.

A lesson ends when you click **Encerrar aula** (the lesson report shows up, with what to review), when you switch modes or when you close the page. Lessons in which you said nothing are not stored.

Everything stays on your computer: in Postgres (tables `lessons`, `lesson_mistakes`, `lesson_words`, `student_facts`, `review_items`) or, without a database, in `dados/memory.json`. In **Meus estudos → O que o professor lembra** you see what is stored, forget a fact or erase everything. To turn it off: `-memory=false`.

### Spaced repetition

Each corrected mistake and each translated word becomes a review card. The card comes back the next day; if you remember it, it comes back in 3 days, then 7, 14, 30 and 60. If you get it wrong (or make the same mistake in a lesson), it starts again from the next day.

When cards are due, **🔁 Revisar (N)** shows at the top. You see what you said wrong (or the word in Portuguese), say the answer aloud, check it, listen to the right sentence and mark **Lembrei** or **Errei**. To practise before they are due: Meus estudos → Revisão espaçada → "Revisar agora, sem esperar".

### Progress

The **Progresso** button at the top shows: days in a row with a lesson, total lessons, conversation time, minutes and corrections per week (last 8), what kind of thing you get wrong most and how the spaced repetition is going. The numbers come from the stored lessons.
