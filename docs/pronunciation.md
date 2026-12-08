# How pronunciation correction works

Whisper **does not grade sound**; it guesses the most likely word. So we use two signals (package `internal/pronunciation`):

1. **Comparison with the target sentence** (drill). Go aligns, word by word, what you should have said with what Whisper understood, using edit distance (Levenshtein) per word:
   - **swap**: `thought` → heard `taught`;
   - **missing**: `yesterday` was not heard;
   - extra words are ignored.

   In the drill the language is forced to English, because we want to know what an "English ear" understood.
2. **Per-word confidence** (off for now). The code is ready to flag as **suspicious** a word heard with confidence below `-threshold`, but the sherpa-onnx Whisper does not report that confidence. Today every word comes with confidence 1, so no suspicious words show up. The way to get it back is whisper.cpp, which exposes the probability of each token.

**Limitation:** because Whisper uses context, it sometimes gets the word right even when the pronunciation is off. For sound-by-sound grading, see the [roadmap](roadmap.md).
