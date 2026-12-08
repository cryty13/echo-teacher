package server

import (
	"time"

	"github.com/cryty13/echo-teacher/internal/knowledge"
)

// The knowledge package keeps its own JSON names (they are what is stored on
// disk and in the database). These are the shapes the page sees.

type profileDTO struct {
	StudyTime string `json:"studyTime"` // e.g. "2 anos"
	Level     string `json:"level"`     // A1..C2 or empty
	Goal      string `json:"goal"`
	Notes     string `json:"notes"`
}

func toProfileDTO(p knowledge.Profile) profileDTO {
	return profileDTO{StudyTime: p.StudyTime, Level: p.Level, Goal: p.Goal, Notes: p.Notes}
}

func (p profileDTO) profile() knowledge.Profile {
	return knowledge.Profile{StudyTime: p.StudyTime, Level: p.Level, Goal: p.Goal, Notes: p.Notes}
}

type materialDTO struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Summary   string    `json:"summary"`
	Words     []string  `json:"words"`
	Chunks    int       `json:"chunks"`
	CreatedAt time.Time `json:"createdAt"`
}

func toMaterialDTO(m knowledge.Material) materialDTO {
	words := m.Words
	if words == nil {
		words = []string{}
	}
	return materialDTO{ID: m.ID, Name: m.Name, Summary: m.Summary, Words: words, Chunks: m.Chunks, CreatedAt: m.CreatedAt}
}

func toMaterialDTOs(ms []knowledge.Material) []materialDTO {
	out := make([]materialDTO, len(ms))
	for i, m := range ms {
		out[i] = toMaterialDTO(m)
	}
	return out
}
