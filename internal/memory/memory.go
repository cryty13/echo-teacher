// Package memory is what the teacher remembers between lessons: the mistakes
// the student made, the words they looked up, a summary of each lesson and
// personal facts the student mentioned. Everything stays in the local store
// (Postgres or a JSON file); nothing leaves the machine.
package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
)

// Mistake is one correction the teacher made.
type Mistake struct {
	Wrong       string    `json:"wrong"`
	Right       string    `json:"right"`
	Kind        string    `json:"kind,omitempty"` // gramatica, vocabulario, expressao
	Explanation string    `json:"explanation,omitempty"`
	Sentence    string    `json:"sentence,omitempty"` // the corrected sentence
	At          time.Time `json:"at"`
	Count       int       `json:"count,omitempty"` // filled when mistakes are grouped
}

// Word is something the student asked to have translated.
type Word struct {
	Text        string    `json:"text"`
	Translation string    `json:"translation"`
	At          time.Time `json:"at"`
}

// Fact is something durable the student said about themselves.
type Fact struct {
	ID   int64     `json:"id"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Lesson is one finished lesson.
type Lesson struct {
	ID        int64     `json:"id"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Mode      string    `json:"mode,omitempty"`
	Turns     int       `json:"turns"` // how many times the student spoke
	Summary   string    `json:"summary"`
	Mistakes  []Mistake `json:"mistakes,omitempty"`
	Words     []Word    `json:"words,omitempty"`
}

// Store persists the memory. Implementations: JSONStore and postgres.Store.
type Store interface {
	// SaveLesson stores a lesson with its mistakes and words and returns its id.
	SaveLesson(ctx context.Context, l Lesson) (int64, error)
	// Lessons returns the n most recent lessons, newest first, without their
	// mistakes and words.
	Lessons(ctx context.Context, n int) ([]Lesson, error)
	// Mistakes returns every mistake made since the given time, oldest first.
	Mistakes(ctx context.Context, since time.Time) ([]Mistake, error)
	Facts(ctx context.Context) ([]Fact, error)
	AddFacts(ctx context.Context, facts []string) error
	DeleteFact(ctx context.Context, id int64) error
	// Reviews returns every review item.
	Reviews(ctx context.Context) ([]ReviewItem, error)
	// AddReviews stores new review items (IDs are assigned by the store).
	AddReviews(ctx context.Context, items []ReviewItem) error
	// UpdateReview saves the schedule of one item (matched by ID).
	UpdateReview(ctx context.Context, item ReviewItem) error
	// Clear erases everything.
	Clear(ctx context.Context) error
	Close() error
}

// Summarizer is the language model used to write the lesson summary.
type Summarizer interface {
	ChatJSON(ctx context.Context, msgs []llm.Message) (string, error)
}

// Record is a lesson as it happened, handed over when it ends.
type Record struct {
	StartedAt time.Time
	Mode      string
	// Messages are the conversation without the system prompt.
	Messages []llm.Message
	Mistakes []Mistake
}

// Report is what the student sees when a lesson ends.
type Report struct {
	Minutes  int       `json:"minutes"`
	Turns    int       `json:"turns"`
	Summary  string    `json:"summary"`
	Mistakes []Mistake `json:"mistakes"`
	Words    []Word    `json:"words"`
	// Review are up to three corrected sentences worth saying again.
	Review []string `json:"review"`
	// Saved is false when the lesson was too short to keep.
	Saved bool `json:"saved"`
}

// Overview is what the "memory" panel shows.
type Overview struct {
	Facts    []Fact    `json:"facts"`
	Lessons  []Lesson  `json:"lessons"`
	Mistakes []Mistake `json:"mistakes"` // most repeated, grouped
	Reviews  int       `json:"reviews"`  // items scheduled for spaced repetition
}

const (
	maxFacts        = 40
	recurringWindow = 30 * 24 * time.Hour
	minTurnsToSave  = 1
)

// Memory ties the store to the language model and keeps the text that goes
// into the teacher's prompt ready, so a turn never waits for the database.
type Memory struct {
	store Store
	llm   Summarizer
	now   func() time.Time

	mu      sync.Mutex
	context string
	words   []Word // looked up during the current lesson
}

// New opens the memory over a store and prepares the prompt text.
func New(ctx context.Context, store Store, summarizer Summarizer) (*Memory, error) {
	m := &Memory{store: store, llm: summarizer, now: time.Now}
	if err := m.refresh(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

// Close closes the store.
func (m *Memory) Close() error { return m.store.Close() }

// Context is the block added to the teacher's system prompt ("" when there is
// nothing to remember yet).
func (m *Memory) Context() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.context
}

// NoteWord records a word the student asked to translate in this lesson.
func (m *Memory) NoteWord(text, translation string) {
	text, translation = strings.TrimSpace(text), strings.TrimSpace(translation)
	if text == "" || translation == "" || len(text) > 80 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.words {
		if strings.EqualFold(w.Text, text) {
			return
		}
	}
	m.words = append(m.words, Word{Text: text, Translation: translation, At: m.now()})
}

func (m *Memory) takeWords() []Word {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.words
	m.words = nil
	return w
}

// End closes a lesson: writes the summary, pulls out personal facts, stores
// everything and returns the report. Lessons where the student did not speak
// are not kept.
func (m *Memory) End(ctx context.Context, rec Record) (Report, error) {
	now := m.now()
	words := m.takeWords()
	turns := 0
	for _, msg := range rec.Messages {
		if msg.Role == "user" {
			turns++
		}
	}
	rep := Report{
		Minutes:  int(now.Sub(rec.StartedAt).Round(time.Minute) / time.Minute),
		Turns:    turns,
		Mistakes: orEmpty(rec.Mistakes),
		Words:    orEmptyWords(words),
		Review:   reviewSentences(rec.Mistakes, 3),
	}
	if turns < minTurnsToSave {
		return rep, nil
	}

	summary, facts, err := m.summarize(ctx, rec.Messages)
	if err != nil {
		// The lesson is still worth keeping without the summary.
		summary, facts = "", nil
	}
	rep.Summary = summary

	if _, serr := m.store.SaveLesson(ctx, Lesson{
		StartedAt: rec.StartedAt, EndedAt: now, Mode: rec.Mode, Turns: turns,
		Summary: summary, Mistakes: rec.Mistakes, Words: words,
	}); serr != nil {
		return rep, fmt.Errorf("guardando a aula: %w", serr)
	}
	rep.Saved = true
	if verr := m.scheduleReviews(ctx, rec.Mistakes, words); verr != nil && err == nil {
		err = verr
	}
	if ferr := m.addFacts(ctx, facts); ferr != nil && err == nil {
		err = ferr
	}
	if rerr := m.refresh(ctx); rerr != nil && err == nil {
		err = rerr
	}
	return rep, err
}

// Overview returns what the teacher remembers, for the student to inspect.
func (m *Memory) Overview(ctx context.Context) (Overview, error) {
	var o Overview
	var err error
	if o.Facts, err = m.store.Facts(ctx); err != nil {
		return o, err
	}
	if o.Lessons, err = m.store.Lessons(ctx, 10); err != nil {
		return o, err
	}
	raw, err := m.store.Mistakes(ctx, m.now().Add(-recurringWindow))
	if err != nil {
		return o, err
	}
	o.Mistakes = group(raw, 10)
	reviews, err := m.store.Reviews(ctx)
	if err != nil {
		return o, err
	}
	o.Reviews = len(reviews)
	if o.Facts == nil {
		o.Facts = []Fact{}
	}
	if o.Lessons == nil {
		o.Lessons = []Lesson{}
	}
	return o, nil
}

// DeleteFact forgets one personal fact.
func (m *Memory) DeleteFact(ctx context.Context, id int64) error {
	if err := m.store.DeleteFact(ctx, id); err != nil {
		return err
	}
	return m.refresh(ctx)
}

// Clear forgets everything.
func (m *Memory) Clear(ctx context.Context) error {
	if err := m.store.Clear(ctx); err != nil {
		return err
	}
	m.takeWords()
	return m.refresh(ctx)
}

// addFacts stores the new facts, skipping the ones already known and keeping
// at most maxFacts (the oldest go first).
func (m *Memory) addFacts(ctx context.Context, facts []string) error {
	if len(facts) == 0 {
		return nil
	}
	known, err := m.store.Facts(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, f := range known {
		seen[normalize(f.Text)] = true
	}
	var fresh []string
	for _, f := range facts {
		f = strings.TrimSpace(f)
		if n := normalize(f); f != "" && len(f) <= 200 && !seen[n] {
			seen[n] = true
			fresh = append(fresh, f)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	if err := m.store.AddFacts(ctx, fresh); err != nil {
		return err
	}
	if extra := len(known) + len(fresh) - maxFacts; extra > 0 {
		sort.Slice(known, func(i, j int) bool { return known[i].At.Before(known[j].At) })
		for i := 0; i < extra && i < len(known); i++ {
			if err := m.store.DeleteFact(ctx, known[i].ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// refresh rebuilds the prompt text from the store.
func (m *Memory) refresh(ctx context.Context) error {
	facts, err := m.store.Facts(ctx)
	if err != nil {
		return err
	}
	lessons, err := m.store.Lessons(ctx, recentLessons)
	if err != nil {
		return err
	}
	raw, err := m.store.Mistakes(ctx, m.now().Add(-recurringWindow))
	if err != nil {
		return err
	}
	text := buildContext(facts, lessons, group(raw, 5), m.now())
	m.mu.Lock()
	m.context = text
	m.mu.Unlock()
	return nil
}

func buildContext(facts []Fact, lessons []Lesson, mistakes []Mistake, now time.Time) string {
	if len(facts) == 0 && len(lessons) == 0 && len(mistakes) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("What you remember about this student from earlier lessons. This is background: use it rarely and naturally, the way a teacher who knows the student would; never recite it as a list, and do not bring up the same fact lesson after lesson.\n")
	if len(facts) > 0 {
		sb.WriteString("About the student:\n")
		for _, f := range facts {
			fmt.Fprintf(&sb, "- %s\n", f.Text)
		}
	}
	var covered []string
	for _, l := range lessons {
		if l.Summary != "" {
			covered = append(covered, fmt.Sprintf("- %s: %s", ago(now.Sub(l.EndedAt)), l.Summary))
		}
	}
	if len(covered) > 0 {
		sb.WriteString("Recent lessons, newest first (notes in Portuguese). These topics were ALREADY covered: do not open the conversation with them or steer back to them. Pick a different, fresh topic each lesson, unless the student brings one of them up.\n")
		sb.WriteString(strings.Join(covered, "\n") + "\n")
	}
	if len(mistakes) > 0 {
		sb.WriteString("Mistakes the student has been making (wrong → right):\n")
		for _, e := range mistakes {
			fmt.Fprintf(&sb, "- %q → %q", e.Wrong, e.Right)
			if e.Count > 1 {
				fmt.Fprintf(&sb, " (%d times)", e.Count)
			}
			sb.WriteString("\n")
		}
		sb.WriteString("When it fits the conversation, lead the student to use one of these correctly. Do not quiz them on all of it.\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

func ago(d time.Duration) string {
	switch days := int(d.Hours() / 24); {
	case d < time.Hour:
		return "a moment ago"
	case days == 0:
		return "earlier today"
	case days == 1:
		return "yesterday"
	default:
		return fmt.Sprintf("%d days ago", days)
	}
}

// group merges repeated mistakes (same wrong → right) and returns the n most
// frequent, ties broken by the most recent.
func group(raw []Mistake, n int) []Mistake {
	byKey := map[string]*Mistake{}
	var order []string
	for _, e := range raw {
		k := normalize(e.Wrong) + "→" + normalize(e.Right)
		if g, ok := byKey[k]; ok {
			g.Count++
			if e.At.After(g.At) {
				g.At, g.Sentence, g.Explanation = e.At, e.Sentence, e.Explanation
			}
			continue
		}
		c := e
		c.Count = 1
		byKey[k] = &c
		order = append(order, k)
	}
	out := make([]Mistake, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].At.After(out[j].At)
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func reviewSentences(mistakes []Mistake, n int) []string {
	out := []string{}
	seen := map[string]bool{}
	for i := len(mistakes) - 1; i >= 0 && len(out) < n; i-- {
		s := strings.TrimSpace(mistakes[i].Sentence)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.Trim(s, " .!?\"'"))), " ")
}

func orEmpty(m []Mistake) []Mistake {
	if m == nil {
		return []Mistake{}
	}
	return m
}

func orEmptyWords(w []Word) []Word {
	if w == nil {
		return []Word{}
	}
	return w
}

// recentLessons is how many past lessons go into the prompt, so the teacher
// does not keep going back to the same topic.
const recentLessons = 5

const promptSummary = `You keep an English teacher's private notes about ONE student. Read the lesson transcript and answer with JSON only:

{"resumo": "...", "fatos": ["..."]}

"resumo": two or three sentences in Brazilian Portuguese, written to the student ("você"), saying what you talked about and how they did. Be concrete and kind. Do not list grammar mistakes here.

"fatos": lasting personal facts the STUDENT stated about themselves in this lesson (job, family, city, hobbies, plans, why they study English). Write each one in English as a short sentence starting with "The student". At most 5. Use [] when there are none.

Rules for "fatos": only what the student said, never what the teacher said or suggested; never guess; skip passing things (mood today, what they ate); skip anything said as part of a role-play.`

// summarize asks the model for the lesson summary and the personal facts.
func (m *Memory) summarize(ctx context.Context, msgs []llm.Message) (string, []string, error) {
	var sb strings.Builder
	for _, msg := range msgs {
		switch msg.Role {
		case "user":
			fmt.Fprintf(&sb, "Student: %s\n", msg.Content)
		case "assistant":
			fmt.Fprintf(&sb, "Teacher: %s\n", msg.Content)
		}
	}
	transcript := sb.String()
	if len(transcript) > 12000 { // keep the end: it is what the student remembers
		transcript = transcript[len(transcript)-12000:]
	}
	resp, err := m.llm.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptSummary},
		{Role: "user", Content: transcript},
	})
	if err != nil {
		return "", nil, err
	}
	var out struct {
		Summary string   `json:"resumo"`
		Facts   []string `json:"fatos"`
	}
	if err := json.Unmarshal([]byte(resp), &out); err != nil {
		return "", nil, fmt.Errorf("resumo da aula ilegível: %w", err)
	}
	if len(out.Facts) > 5 {
		out.Facts = out.Facts[:5]
	}
	return strings.TrimSpace(out.Summary), out.Facts, nil
}
