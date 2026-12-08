// Package knowledge is the teacher's RAG: it keeps the student's profile and the
// materials they have studied, split into chunks with embeddings, and returns
// the chunks closest to what is being talked about.
//
// Where everything is kept is a Store: a JSON file (the default) or
// Postgres with pgvector. The numbers of the search (threshold and
// margin) are calibrated with examples by the "echo-teacher calibrate" command.
package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cryty13/echo-teacher/internal/llm"
)

// Embedder produces meaning vectors.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Model() string
}

// Summarizer reads a material and says what it teaches (answer in JSON).
type Summarizer interface {
	ChatJSON(ctx context.Context, msgs []llm.Message) (string, error)
}

// Profile is what the student says about themselves.
type Profile struct {
	StudyTime string `json:"tempoEstudo"` // e.g. "2 anos"
	Level     string `json:"nivel"`       // A1..C2 or empty
	Goal      string `json:"objetivo"`
	Notes     string `json:"observacoes"`
}

// Material is a studied file.
type Material struct {
	ID        string    `json:"id"`
	Name      string    `json:"nome"`
	File      string    `json:"arquivo"` // name inside the materials folder
	Hash      string    `json:"hash"`
	Summary   string    `json:"resumo"`
	Words     []string  `json:"palavras"`
	Chunks    int       `json:"trechos"`
	CreatedAt time.Time `json:"criado"`
}

// Result is a chunk found by the search.
type Result struct {
	Material string  `json:"material"`
	Text     string  `json:"texto"`
	Score    float64 `json:"score"`
}

// Splitting options.
const (
	ChunkSize = 900
	Overlap   = 150
	batch     = 16
)

// Base is the student's knowledge. Profile, tuning and the list of materials
// stay in memory (they are small); the chunks stay in the store.
type Base struct {
	arm       Store
	materials string // folder where the material files are kept
	emb       Embedder
	llm       Summarizer

	mu        sync.RWMutex
	profile   Profile
	tuning    Tuning
	list      []Material
	threshold float64 // > 0: chosen by hand (flag), wins over the calibration
}

// Open uses the file dados/conhecimento.json (no database).
func Open(data, materials string, emb Embedder, summarizer Summarizer) (*Base, error) {
	arm, err := OpenJSONStore(data)
	if err != nil {
		return nil, err
	}
	return OpenWith(context.Background(), arm, materials, emb, summarizer)
}

// OpenWith uses any store (for example, Postgres).
func OpenWith(ctx context.Context, arm Store, materials string, emb Embedder, summarizer Summarizer) (*Base, error) {
	if err := os.MkdirAll(materials, 0o755); err != nil {
		return nil, err
	}
	e, err := arm.Load(ctx)
	if err != nil {
		return nil, err
	}
	if e.Model != emb.Model() {
		// Vectors of different models cannot be compared: start from zero and the
		// sync reindexes the materials folder.
		if err := arm.SwitchModel(ctx, emb.Model()); err != nil {
			return nil, err
		}
		e.Materials = nil
	}
	return &Base{arm: arm, materials: materials, emb: emb, llm: summarizer,
		profile: e.Profile, tuning: e.Tuning, list: e.Materials}, nil
}

// Close closes the store.
func (b *Base) Close() error { return b.arm.Close() }

// Store returns where the base keeps its data.
func (b *Base) Store() Store { return b.arm }

// Model is the embeddings model.
func (b *Base) Model() string { return b.emb.Model() }

// MaterialsDir returns the folder of the studied files.
func (b *Base) MaterialsDir() string { return b.materials }

// WithThreshold fixes the threshold by hand (0 = use the calibrated one).
func (b *Base) WithThreshold(v float64) *Base {
	b.mu.Lock()
	b.threshold = v
	b.mu.Unlock()
	return b
}

// Tuning returns the search numbers in use and whether they came from a calibration.
func (b *Base) Tuning() (Tuning, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	a := b.tuning
	calibrated := a.Model == b.emb.Model() && a.Threshold > 0
	if !calibrated {
		a = Tuning{Model: b.emb.Model(), Threshold: DefaultThreshold, Margin: DefaultMargin}
	}
	if b.threshold > 0 {
		a.Threshold = b.threshold
	}
	if a.Margin <= 0 {
		a.Margin = DefaultMargin
	}
	return a, calibrated
}

// SaveTuning stores the result of a calibration.
func (b *Base) SaveTuning(ctx context.Context, a Tuning) error {
	a.Model = b.emb.Model()
	if err := b.arm.SaveTuning(ctx, a); err != nil {
		return err
	}
	b.mu.Lock()
	b.tuning = a
	b.mu.Unlock()
	return nil
}

// Profile returns the student's profile.
func (b *Base) Profile() Profile {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.profile
}

// SaveProfile replaces the student's profile.
func (b *Base) SaveProfile(p Profile) error {
	p.StudyTime = truncate(strings.TrimSpace(p.StudyTime), 100)
	p.Level = truncate(strings.TrimSpace(p.Level), 20)
	p.Goal = truncate(strings.TrimSpace(p.Goal), 300)
	p.Notes = truncate(strings.TrimSpace(p.Notes), 1000)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.arm.SaveProfile(ctx, p); err != nil {
		return err
	}
	b.mu.Lock()
	b.profile = p
	b.mu.Unlock()
	return nil
}

// Materials lists the materials, newest first.
func (b *Base) Materials() []Material {
	b.mu.RLock()
	out := append([]Material(nil), b.list...)
	b.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// Add reads a material, builds the chunks with embeddings and the summary, and writes
// the file to the materials folder. If the same file already exists, it is not repeated.
func (b *Base) Add(ctx context.Context, name string, data []byte) (Material, error) {
	return b.AddWith(ctx, name, data, nil)
}

// Progress tells which step the reading of a material is at (so the page
// and the terminal can show it is moving).
type Progress func(step string)

// AddWith is Add reporting each step: read the text, split it,
// build the vectors (with the count), summarise and store.
func (b *Base) AddWith(ctx context.Context, name string, data []byte, prog Progress) (Material, error) {
	notify := func(format string, args ...any) {
		if prog != nil {
			prog(fmt.Sprintf(format, args...))
		}
	}
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return Material{}, errors.New("nome de arquivo inválido")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if m, ok := b.byHash(hash); ok {
		notify("este arquivo já estava nos seus estudos")
		return m, nil
	}

	notify("lendo o texto do arquivo")
	text, err := ExtractText(name, data)
	if err != nil {
		return Material{}, err
	}
	pieces := SplitText(text, ChunkSize, Overlap)
	if len(pieces) == 0 {
		return Material{}, errors.New("não achei texto no arquivo (PDF escaneado, só com imagens? exporte como texto)")
	}
	notify("texto lido: %d trechos para indexar", len(pieces))

	vectors, err := b.vectorsWith(ctx, pieces, "search_document: ", func(done, total int) {
		notify("gerando os vetores da busca: %d de %d trechos", done, total)
	})
	if err != nil {
		return Material{}, err
	}
	notify("a IA está resumindo o que o material ensina")
	summary, wordList := b.summarize(ctx, name, text)
	if m, ok := b.byHash(hash); ok { // sent twice at the same time: the first one stays
		notify("este arquivo já estava nos seus estudos")
		return m, nil
	}
	notify("guardando")

	file, err := b.writeFile(name, hash, data)
	if err != nil {
		return Material{}, err
	}
	m := Material{
		ID: hash[:12], Name: name, File: file, Hash: hash,
		Summary: summary, Words: wordList, Chunks: len(pieces), CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	chunks := make([]Chunk, len(pieces))
	for i, p := range pieces {
		chunks[i] = Chunk{Material: m.ID, Order: i, Text: p, Vector: vectors[i]}
	}
	if err := b.arm.AddMaterial(ctx, m, chunks); err != nil {
		return Material{}, err
	}
	b.mu.Lock()
	b.list = append(b.list, m)
	b.mu.Unlock()
	return m, nil
}

func (b *Base) byHash(hash string) (Material, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, m := range b.list {
		if m.Hash == hash {
			return m, true
		}
	}
	return Material{}, false
}

// writeFile keeps the material in the folder (if it is not there yet).
func (b *Base) writeFile(name, hash string, data []byte) (string, error) {
	dest := filepath.Join(b.materials, name)
	if current, err := os.ReadFile(dest); err == nil {
		s := sha256.Sum256(current)
		if hex.EncodeToString(s[:]) == hash {
			return name, nil // it is the folder's own file
		}
		ext := filepath.Ext(name)
		name = strings.TrimSuffix(name, ext) + "-" + hash[:6] + ext
		dest = filepath.Join(b.materials, name)
	}
	return name, os.WriteFile(dest, data, 0o644)
}

// Remove takes the material out of the base and moves the file to materiais/.lixeira
// (nothing is really deleted: it can be recovered).
func (b *Base) Remove(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b.mu.RLock()
	var m Material
	found := false
	for _, x := range b.list {
		if x.ID == id {
			m, found = x, true
		}
	}
	b.mu.RUnlock()
	if !found {
		return os.ErrNotExist
	}
	if err := b.arm.RemoveMaterial(ctx, id); err != nil {
		return err
	}
	b.mu.Lock()
	remaining := b.list[:0]
	for _, x := range b.list {
		if x.ID != id {
			remaining = append(remaining, x)
		}
	}
	b.list = remaining
	b.mu.Unlock()
	if m.File != "" {
		source := filepath.Join(b.materials, m.File)
		if _, err := os.Stat(source); err == nil {
			trash := filepath.Join(b.materials, ".lixeira")
			if err := os.MkdirAll(trash, 0o755); err == nil {
				dest := filepath.Join(trash, time.Now().Format("20060102-150405-")+m.File)
				_ = os.Rename(source, dest)
			}
		}
	}
	return nil
}

// Sync indexes the new files in the materials folder and removes from the base
// the ones deleted from it.
func (b *Base) Sync(ctx context.Context, out io.Writer) error {
	entries, err := os.ReadDir(b.materials)
	if err != nil {
		return err
	}
	inFolder := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !Accepts(e.Name()) {
			continue
		}
		inFolder[e.Name()] = true
		data, err := os.ReadFile(filepath.Join(b.materials, e.Name()))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		if _, ok := b.byHash(hex.EncodeToString(sum[:])); ok {
			continue
		}
		fmt.Fprintf(out, "→ Lendo material novo: %s\n", e.Name())
		if _, err := b.Add(ctx, e.Name(), data); err != nil {
			fmt.Fprintf(out, "  ✗ %s: %v\n", e.Name(), err)
		}
	}

	for _, m := range b.Materials() {
		if m.File != "" && !inFolder[m.File] {
			fmt.Fprintf(out, "→ Material apagado da pasta: %s\n", m.Name)
			_ = b.Remove(m.ID)
		}
	}
	return nil
}

// Search returns up to k chunks that are worth using for the query, already
// cut by the calibration. Build the query with BuildQuery.
func (b *Base) Search(ctx context.Context, query string, k int) ([]Result, error) {
	cands, err := b.Candidates(ctx, query, max(k*4, minCandidates))
	if err != nil || len(cands) == 0 {
		return nil, err
	}
	a, _ := b.Tuning()
	picked := selectChunks(cands, k, a.Threshold, a.Margin)
	names := b.names()
	out := make([]Result, 0, len(picked))
	for _, c := range picked {
		out = append(out, Result{Material: names[c.Material], Text: c.Text, Score: c.Score})
	}
	return out, nil
}

// Candidates returns the n closest chunks, with no cut (for calibration).
func (b *Base) Candidates(ctx context.Context, query string, n int) ([]Candidate, error) {
	query = strings.TrimSpace(query)
	b.mu.RLock()
	empty := len(b.list) == 0
	b.mu.RUnlock()
	if query == "" || empty {
		return nil, nil
	}
	v, err := b.vectors(ctx, []string{query}, "search_query: ")
	if err != nil {
		return nil, err
	}
	return b.arm.Candidates(ctx, v[0], n)
}

func (b *Base) names() map[string]string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make(map[string]string, len(b.list))
	for _, m := range b.list {
		out[m.ID] = m.Name
	}
	return out
}

// Context is the text that goes into the system prompt: the profile and what each material teaches.
func (b *Base) Context() string {
	p := b.Profile()
	materials := b.Materials()

	var sb strings.Builder
	if p != (Profile{}) {
		sb.WriteString("About the student (use this to adapt the lesson; never read it aloud):\n")
		line := func(label, value string) {
			if value != "" {
				fmt.Fprintf(&sb, "- %s: %s\n", label, value)
			}
		}
		line("Has been studying English for", p.StudyTime)
		line("Level (CEFR)", p.Level)
		line("Goal", p.Goal)
		line("Notes from the student (may be in Portuguese)", p.Notes)
	}
	if len(materials) > 0 {
		sb.WriteString("\nMaterials the student has already studied (background, so you know what they have seen; do not keep steering the conversation to these topics):\n")
		for _, m := range materials {
			item := fmt.Sprintf("- %q: %s", m.Name, m.Summary)
			if len(m.Words) > 0 {
				item += " Key words: " + strings.Join(firstN(m.Words, 15), ", ") + "."
			}
			if sb.Len()+len(item) > 3500 {
				sb.WriteString("- (and more)\n")
				break
			}
			sb.WriteString(item + "\n")
		}
	}
	if sb.Len() == 0 {
		return ""
	}
	sb.WriteString("\nBuild on what the student already knows: reuse this vocabulary and grammar, and introduce at most one new thing at a time.")
	return sb.String()
}

// Vocabulary returns up to n studied words, picked at random.
func (b *Base) Vocabulary(n int) []string {
	var all []string
	seen := map[string]bool{}
	for _, m := range b.Materials() {
		for _, p := range m.Words {
			if k := strings.ToLower(p); !seen[k] {
				seen[k] = true
				all = append(all, p)
			}
		}
	}
	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	return firstN(all, n)
}

func (b *Base) vectors(ctx context.Context, texts []string, prefix string) ([][]float32, error) {
	return b.vectorsWith(ctx, texts, prefix, nil)
}

func (b *Base) vectorsWith(ctx context.Context, texts []string, prefix string, done func(done, total int)) ([][]float32, error) {
	if !strings.Contains(b.emb.Model(), "nomic") {
		prefix = "" // only the nomic models use a prefix
	}
	out := make([][]float32, 0, len(texts))
	for i := 0; i < len(texts); i += batch {
		end := min(i+batch, len(texts))
		input := make([]string, 0, end-i)
		for _, t := range texts[i:end] {
			input = append(input, prefix+t)
		}
		vs, err := b.emb.Embed(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("gerando embeddings (%s): %w", b.emb.Model(), err)
		}
		for _, v := range vs {
			out = append(out, normalize(v))
		}
		if done != nil {
			done(len(out), len(texts))
		}
	}
	return out, nil
}

const promptSummary = `You read study materials of a Brazilian student learning English and describe what the student has learned from them.
Reply ONLY with JSON in this exact shape:
{"resumo": "one or two sentences in English listing the grammar topics and themes covered", "palavras": ["up to 30 key English words or expressions taught, most important first"]}`

func (b *Base) summarize(ctx context.Context, name, text string) (string, []string) {
	chunk := text
	if r := []rune(chunk); len(r) > 6000 {
		chunk = string(r[:6000])
	}
	resp, err := b.llm.ChatJSON(ctx, []llm.Message{
		{Role: "system", Content: promptSummary},
		{Role: "user", Content: "File: " + name + "\n\n" + chunk},
	})
	if err != nil {
		return "(sem resumo: " + err.Error() + ")", nil
	}
	var r struct {
		Summary string   `json:"resumo"`
		Words   []string `json:"palavras"`
	}
	if i, j := strings.Index(resp, "{"), strings.LastIndex(resp, "}"); i >= 0 && j > i {
		resp = resp[i : j+1]
	}
	if err := json.Unmarshal([]byte(resp), &r); err != nil || r.Summary == "" {
		return truncate(resp, 400), nil
	}
	var wordList []string
	for _, p := range r.Words {
		if p = strings.TrimSpace(p); p != "" && len(p) <= 40 {
			wordList = append(wordList, p)
		}
	}
	return truncate(strings.TrimSpace(r.Summary), 400), firstN(wordList, 30)
}

func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	n := float32(1 / math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * n
	}
	return out
}

func dot(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var s float32
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
