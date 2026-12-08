package knowledge

import (
	"sort"
	"strings"
	"unicode"
)

// Search numbers before any calibration (see Calibrate).
const (
	DefaultThreshold = 0.45 // minimum similarity of a chunk
	DefaultMargin    = 0.10 // a chunk only counts if it is at most this far below the best one
	minCandidates    = 12   // how many chunks to ask the store for before the cut
	enoughWords      = 5    // with this many useful words, the utterance alone gives the subject
)

// BuildQuery decides what to look for in the materials. What the student says
// often does not give the subject ("yes", "I don't know", "maybe tomorrow"):
// in those cases the teacher's last line goes in too, because it is the one that has the
// topic. It returns "" when there is nothing worth searching for.
func BuildQuery(teacher, utterance string) string {
	utterance = strings.TrimSpace(utterance)
	teacher = strings.TrimSpace(teacher)
	useful := UsefulWords(utterance)
	if useful >= enoughWords {
		return utterance
	}
	if teacher == "" {
		if useful == 0 {
			return "" // "yes", "ok", "I don't know"... without context it would only bring junk
		}
		return utterance
	}
	if r := []rune(teacher); len(r) > 400 {
		teacher = string(r[len(r)-400:]) // the end of the teacher's line is usually the question
	}
	if utterance == "" {
		return teacher
	}
	return teacher + "\n" + utterance
}

// UsefulWords counts the words that say something about the subject (without
// "yes", "the", "I", "don't"...).
func UsefulWords(s string) int {
	n := 0
	for _, p := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\''
	}) {
		p = strings.Trim(p, "'")
		if len([]rune(p)) > 2 && !empty[p] {
			n++
		}
	}
	return n
}

var empty = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`yes yeah yep yup nope okay sure thanks thank please sorry hello bye
		the and but for you your yours are was were not don't doesn't didn't isn't aren't can't won't i'm it's that's
		this that these those there here what when where who why how which with from about into have has had
		just really very well maybe know think guess mean like also too much many more some any all
		our ours his her hers its they them their him she will would could should can did does done
		been being get got let's lets right good great fine cool nice hmm uhm umm hey wow
		sim não nao obrigado obrigada`) {
		empty[p] = true
	}
}

// selectChunks applies the cut: minimum similarity, distance to the best
// chunk and only one chunk of each neighbouring pair of the same material (neighbours
// repeat 150 characters and would say almost the same thing).
func selectChunks(cands []Candidate, k int, threshold, margin float64) []Candidate {
	if len(cands) == 0 || k <= 0 {
		return nil
	}
	sorted := append([]Candidate(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Score > sorted[j].Score })
	best := sorted[0].Score
	if best < threshold {
		return nil
	}
	var out []Candidate
	for _, c := range sorted {
		if c.Score < threshold || c.Score < best-margin {
			break
		}
		neighbor := false
		for _, o := range out {
			if o.Material == c.Material && abs(o.Order-c.Order) == 1 {
				neighbor = true
				break
			}
		}
		if neighbor {
			continue
		}
		out = append(out, c)
		if len(out) == k {
			break
		}
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
