# How long each stage takes

Under each answer there is a line like this (the page is in Portuguese):

```
⏱ ouvir 0,8 s · pensar 1,2 s · frase 0,3 s · voz 0,4 s · você ouviu em 2,9 s
```

| Measure | What it is |
|---|---|
| **ouvir** (listen) | from the end of your speech until Whisper returns the text |
| **pensar** (think) | from the text until the first chunk of the LLM's answer |
| **frase** (sentence) | from the first chunk until the first complete sentence (that is when the voice starts) |
| **voz** (voice) | how long Kokoro took to generate the audio of the first sentence |
| **você ouviu em** (you heard it in) | from the moment you released the button until the sound started (measured in the browser; it is what you feel) |

The same summary shows up in the terminal (`⏱ ...`) and in the server log. These numbers decide what to optimise: if "ouvir" is high, a smaller Whisper or `-provider coreml`; if "pensar" is high, a smaller LLM; if "frase" is high, start speaking at the comma (`-early-voice`).

On start, the teacher already **loads the LLM into memory** (in parallel with Whisper and Kokoro), so the first answer does not wait.
