// Package pronunciation compares what the student should say with what Whisper
// heard and points out the words with a pronunciation problem.
package pronunciation

import (
	"strings"
	"unicode"

	"github.com/cryty13/echo-teacher/internal/stt"
)

// Diff is a word of the target sentence that did not come out right.
// Heard == "" means the word was not heard.
type Diff struct {
	Expected string `json:"expected"`
	Heard    string `json:"heard"`
}

// Assessment is the result of one attempt.
type Assessment struct {
	Mistakes []Diff   `json:"errors"`   // swapped or missing
	Suspects []string `json:"suspects"` // right, but with low confidence
	Score    float64  `json:"score"`    // 0 to 1
}

// Normalize lowercases the word and removes punctuation (keeps the apostrophe).
func Normalize(p string) string {
	p = strings.ToLower(strings.ReplaceAll(p, "’", "'"))
	return strings.TrimFunc(p, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}

func tokens(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if n := Normalize(f); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// Compare aligns the target sentence with what was heard (edit distance by
// word) and points out swaps, missing words and unsure words.
func Compare(target string, heard []stt.Word, threshold float64) Assessment {
	expected := tokens(target)

	var ouv []string
	var conf []float64
	for _, w := range heard {
		for _, t := range tokens(w.Text) {
			ouv = append(ouv, t)
			conf = append(conf, w.Confidence)
		}
	}

	n, m := len(expected), len(ouv)
	if n == 0 {
		return Assessment{Score: 1}
	}

	d := make([][]int, n+1)
	for i := range d {
		d[i] = make([]int, m+1)
		d[i][0] = i
	}
	for j := 0; j <= m; j++ {
		d[0][j] = j
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			cost := 1
			if expected[i-1] == ouv[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j-1]+cost, d[i-1][j]+1, d[i][j-1]+1)
		}
	}

	var av Assessment
	hits := 0
	for i, j := n, m; i > 0 || j > 0; {
		switch {
		case i > 0 && j > 0 && expected[i-1] == ouv[j-1] && d[i][j] == d[i-1][j-1]:
			hits++
			if conf[j-1] < threshold && len(expected[i-1]) >= 3 {
				av.Suspects = append(av.Suspects, expected[i-1])
			}
			i, j = i-1, j-1
		case i > 0 && j > 0 && d[i][j] == d[i-1][j-1]+1:
			av.Mistakes = append(av.Mistakes, Diff{Expected: expected[i-1], Heard: ouv[j-1]})
			i, j = i-1, j-1
		case i > 0 && d[i][j] == d[i-1][j]+1:
			av.Mistakes = append(av.Mistakes, Diff{Expected: expected[i-1]})
			i--
		default: // an extra word: ignore
			j--
		}
	}

	reverse(av.Mistakes)
	reverse(av.Suspects)
	av.Score = float64(hits) / float64(n)
	return av
}

// Suspects returns the words said with low confidence (free talk).
func Suspects(words []stt.Word, threshold float64) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range words {
		p := Normalize(w.Text)
		if w.Confidence < threshold && len(p) >= 3 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func reverse[T any](s []T) {
	for a, b := 0, len(s)-1; a < b; a, b = a+1, b-1 {
		s[a], s[b] = s[b], s[a]
	}
}
