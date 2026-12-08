package knowledge

import (
	"context"
	"fmt"
	"time"
)

// Store is where the knowledge is kept. There are two:
//
//   - JSONStore: one file (dados/conhecimento.json), with no extra service.
//     It is the default when the teacher runs without a database.
//   - PostgresStore: Postgres with the pgvector extension. The similarity
//     search happens inside the database.
//
// Base holds the logic (read files, split into chunks, build
// embeddings, summarise, choose the chunks); the Store only keeps and searches.
type Store interface {
	// Load reads the embeddings model, the profile, the tuning and the list of materials.
	Load(ctx context.Context) (State, error)
	// SwitchModel erases materials and chunks (vectors of different models cannot
	// be compared) and starts using the new model. The profile stays.
	SwitchModel(ctx context.Context, model string) error
	SaveProfile(ctx context.Context, p Profile) error
	SaveTuning(ctx context.Context, a Tuning) error
	AddMaterial(ctx context.Context, m Material, chunks []Chunk) error
	RemoveMaterial(ctx context.Context, id string) error
	// Candidates returns the n chunks closest to the (normalised) vector,
	// from the closest to the farthest, with no cut at all: the Base does the cutting.
	Candidates(ctx context.Context, vector []float32, n int) ([]Candidate, error)
	// Chunks returns every chunk with its vector (to import from one store into another).
	Chunks(ctx context.Context) ([]Chunk, error)
	Close() error
}

// State is what the store has, except the chunks.
type State struct {
	Model     string
	Profile   Profile
	Tuning    Tuning
	Materials []Material
}

// Chunk is a piece of a material with its vector.
type Chunk struct {
	Material string    `json:"m"` // id of the material
	Order    int       `json:"o"` // position of the chunk inside the material
	Text     string    `json:"t"`
	Vector   []float32 `json:"v"`
}

// Candidate is a chunk that was found, before the cut.
type Candidate struct {
	Material string // id of the material
	Order    int
	Text     string
	Score    float64 // cosine similarity (1 = identical)
}

// Tuning are the search numbers, calibrated for one embeddings model
// (each model has its own similarity scale).
type Tuning struct {
	Model        string    `json:"modelo"`
	Threshold    float64   `json:"limiar"` // minimum similarity for a chunk to count
	Margin       float64   `json:"margem"` // how far below the best chunk still counts
	CalibratedAt time.Time `json:"calibrado"`
	Examples     int       `json:"exemplos"` // how many examples the calibration used
	Accuracy     float64   `json:"acerto"`   // F0.5 in the calibration (0 to 1)
}

// ImportFromJSON copies the knowledge from the JSON file into another store
// (Postgres) the first time: only if the destination is empty and the JSON has something.
// It returns how many materials came and whether anything was imported.
func ImportFromJSON(ctx context.Context, de *JSONStore, para Store) (int, bool, error) {
	source, err := de.Load(ctx)
	if err != nil {
		return 0, false, err
	}
	if source.Profile == (Profile{}) && len(source.Materials) == 0 {
		return 0, false, nil
	}
	dest, err := para.Load(ctx)
	if err != nil {
		return 0, false, err
	}
	if dest.Profile != (Profile{}) || len(dest.Materials) > 0 {
		return 0, false, nil // the database already has data: do not mix
	}
	if err := para.SwitchModel(ctx, source.Model); err != nil {
		return 0, false, err
	}
	if err := para.SaveProfile(ctx, source.Profile); err != nil {
		return 0, false, err
	}
	if source.Tuning.Threshold > 0 {
		if err := para.SaveTuning(ctx, source.Tuning); err != nil {
			return 0, false, err
		}
	}
	chunks, err := de.Chunks(ctx)
	if err != nil {
		return 0, false, err
	}
	perMaterial := map[string][]Chunk{}
	for _, t := range chunks {
		perMaterial[t.Material] = append(perMaterial[t.Material], t)
	}
	for _, m := range source.Materials {
		if err := para.AddMaterial(ctx, m, perMaterial[m.ID]); err != nil {
			return 0, false, fmt.Errorf("importando %s: %w", m.Name, err)
		}
	}
	return len(source.Materials), true, nil
}
