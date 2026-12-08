# Protocol

The page talks to the server over two WebSockets and a small JSON API. Control
messages are **JSON text frames**; audio travels in **binary frames**. Only the
teacher's own page is accepted: the `Origin` header must match the `Host`.

The TypeScript side of these shapes is in `web/src/protocol.ts`.

## Lesson socket: `ws://localhost:8080/ws`

### Page → server

| Message | When |
|---|---|
| `{"type":"audio_start","sampleRate":16000}` | the student started speaking (interrupts the current turn) |
| *(binary)* PCM 16-bit, mono, little-endian | microphone chunks while speaking |
| `{"type":"audio_end"}` | finished speaking (the server transcribes and answers) |
| `{"type":"text","text":"..."}` | a typed message |
| `{"type":"drill"}` / `{"type":"drill_stop"}` | enter / leave the pronunciation drill |
| `{"type":"cancel"}` | stop the current answer |
| `{"type":"settings","speed":0.85,"corrections":false,"aiFilter":false,"prefetch":false,"level":"beginner"}` | voice speed from 0.5 to 1.5 (also accepted at connection time: `/ws?speed=0.85`), the per-turn toggles and the level (`""`, `beginner`, `intermediate`, `advanced`). A missing field is left as it is. The server answers with `settings` |
| `{"type":"repeat","speed":0.7}` | say the teacher's last answer again, slower |
| `{"type":"speak","text":"...","speed":1}` | say a text again (a sentence, a correction, a suggestion) |
| `{"type":"mode","mode":"restaurante"}` | change the lesson mode (the conversation restarts and the teacher opens the activity; the lesson so far is stored) |
| `{"type":"listen_start","sampleRate":16000}` / `{"type":"listen_stop"}` | hands-free on / off: binary frames go to the speech detector |
| `{"type":"suggest","text":"How was your day?","id":"s1"}` | ask for three ways to answer (does not open a turn or cut the voice) |
| `{"type":"end_lesson"}` | end the lesson: it is stored and a `lesson_report` comes back |

### Server → page

| Message | Meaning |
|---|---|
| `ready` | connected. `voice`, `modes` (`id`, `name`, `description`), `mode`, `prefetch` (the server prepares translation and suggestions ahead), `options` (`corrections`, `aiFilter`, `prefetch`), `memory` (lessons are remembered) |
| `turn_start` | turn `turn` began; every later message of the turn carries the number |
| `status` | `stage`: `transcribing`, `thinking`, `speaking` |
| `transcript` | what the student said (`text`, `language`, `suspects`) |
| `corrections` | analysis of the student's speech: `correction` with `corrected` and `mistakes[]` (`wrong`, `right`, `kind`, `explanation`) |
| `sources` | study materials used for the answer (`sources`) |
| `delta` | a piece of the written answer (`text`) |
| `audio` + *(binary)* | header with the sentence, immediately followed by its WAV |
| `speak_text` | no voice on the server: the browser speaks (`text`, `lang`, `speed`) |
| `timing` | times of the turn in ms: `listen`, `think`, `correct`, `sentence`, `voice`, `toVoice`, `writing`, `reply` |
| `done` | the turn ended, after the last audio (`inDrill` says whether the drill continues) |
| `listening` | hands-free on or off (`on`) |
| `vad` | hands-free: the student started (`state: speech`) or stopped (`state: silence`) speaking |
| `partial` | live caption while the student speaks (`text`) |
| `drill_sentence` | sentence to repeat (`text`, `attempt`, `max`) |
| `drill_result` | score, errors, suspects, tip (`result`) |
| `mode` | confirms the lesson mode |
| `settings` | confirms the accepted `speed` and `options` |
| `preparing` | the server started preparing the translation and suggestions of answer `turn` |
| `translation` | prepared translation of answer `turn`: `text`, or `message` (`"cancelado"` when the student spoke first); `ms` is how long it took |
| `suggestion` | one suggestion as soon as it is ready (`index`, `suggestions` with one item: `english`, `portuguese`), with `id` (a `suggest` request) or `turn` (prepared ahead) |
| `suggestions` | end of the suggestions for that `id` or `turn`; `message` when none could be made |
| `lesson_report` | answer to `end_lesson`: `report` with `minutes`, `turns`, `summary`, `mistakes`, `words`, `review`, `saved` |
| `error` | something went wrong (`message`) |

To try it by hand: `websocat ws://localhost:8080/ws`, then send `{"type":"text","text":"hello"}`.

## Dialogue socket: `/dialogue/ws`

| Page → server | What it does |
|---|---|
| `{"type":"start","gen":1,"topic":"entrevista de TI","level":"","lines":12,"speed":0.9}` | writes a new dialogue (`level` empty = from the profile) |
| `{"type":"continue","gen":2,"lines":8}` | more lines in the same conversation |
| `{"type":"stop"}` | stops writing and generating voice |
| `{"type":"speak","index":3,"speed":0.7}` | says one line again |
| `{"type":"settings","speed":0.9}` | changes the speed of the next voices |

The server answers with `ready` (`audio`: the server generates the voice;
`voices`: one voice per character), `cast` (`topic` and `cast` with `name`,
`role`, `voice`), `line` (`line` with `index`, `who`, `text`), `audio`
(`index`, `replay`) followed by the binary WAV, `done` and `error`. Messages
carry the `gen` number the page chose, so answers to an older request can be
ignored.

## HTTP API

Errors are `{"error":"message"}` with the matching status. Routes that change
data only accept requests from the teacher's own page.

### Study materials

| Route | What it does |
|---|---|
| `GET /api/studies` | `enabled`, `profile` and `materials` (or `enabled: false` and the `reason`) |
| `PUT /api/profile` | saves the profile (`studyTime`, `level`, `goal`, `notes`) |
| `POST /api/materials` | uploads a file (multipart, field `file`, up to 70 MB). With `Accept: application/x-ndjson` the answer is one JSON line per step: `{"step","seconds"}`, then `{"done": material}` or `{"error"}` |
| `DELETE /api/materials/{id}` | removes a material (the file goes to `materiais/.lixeira/`) |
| `POST /api/translate` | `{"text":"bill","context":"Could we have the bill?"}` → `{"text","translation","explanation"}` |
| `POST /api/translate-speech` | `{"text":"How was your day?"}` → `{"translation":"Como foi seu dia?"}` |
| `POST /api/how-to-say` | `{"text":"eu nadei no mar","context":"What did you do?"}` → `{"english":"I swam in the sea."}` |

A material is `id`, `name`, `summary`, `words`, `chunks`, `createdAt`.

### Memory between lessons

| Route | What it does |
|---|---|
| `GET /api/memory` | `enabled`, `facts`, `lessons` (last ten), `mistakes` (most repeated in 30 days), `reviews` (items scheduled) |
| `DELETE /api/memory/facts/{id}` | forgets one fact |
| `DELETE /api/memory` | erases everything that is remembered |
| `GET /api/memory/reviews` | `due` (items to review now, at most 20) and `total`; `?early=1` includes items not due yet |
| `POST /api/memory/reviews/{id}` | `{"remembered":true}` grades an item and returns it with the next `dueAt` |
| `GET /api/memory/progress` | totals, day `streak`, the last eight `weeks`, mistakes by `kinds` and the review deck |

### Model

| Route | What it does |
|---|---|
| `GET /api/models` | `current`, `provider`, `remote` (the text leaves this machine) and `models` |
| `PUT /api/model` | `{"model":"name"}` switches the conversation model |
