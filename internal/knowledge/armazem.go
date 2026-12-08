package knowledge

import (
	"context"
	"fmt"
	"time"
)

// Store é onde o conhecimento fica guardado. Há dois:
//
//   - JSONStore: um arquivo (dados/conhecimento.json), sem nenhum serviço a
//     mais. É o padrão quando o professor roda direto no Mac.
//   - PostgresStore: Postgres com a extensão pgvector, para o Docker e para
//     um servidor. A busca por similaridade acontece dentro do banco.
//
// A Base cuida da regra de negócio (ler arquivos, dividir em trechos, gerar
// embeddings, resumir, escolher os trechos); o Armazem só guarda e busca.
type Store interface {
	// Load lê o modelo de embeddings, o perfil, os ajustes e a lista de materiais.
	Load(ctx context.Context) (State, error)
	// SwitchModel apaga materiais e trechos (vetores de modelos diferentes não
	// se comparam) e passa a usar o modelo novo. O perfil fica.
	SwitchModel(ctx context.Context, modelo string) error
	SaveProfile(ctx context.Context, p Profile) error
	SaveTuning(ctx context.Context, a Tuning) error
	AddMaterial(ctx context.Context, m Material, trechos []Chunk) error
	RemoveMaterial(ctx context.Context, id string) error
	// Candidates devolve os n trechos mais parecidos com o vetor (normalizado),
	// do mais parecido para o menos, sem corte nenhum: quem corta é a Base.
	Candidates(ctx context.Context, vetor []float32, n int) ([]Candidate, error)
	// Chunks devolve todos os trechos com vetor (para importar de um armazém para outro).
	Chunks(ctx context.Context) ([]Chunk, error)
	Close() error
}

// State é o que o armazém tem, menos os trechos.
type State struct {
	Model     string
	Profile   Profile
	Tuning    Tuning
	Materials []Material
}

// Chunk é um pedaço de um material com o seu vetor.
type Chunk struct {
	Material string    `json:"m"` // id do material
	Order    int       `json:"o"` // posição do trecho dentro do material
	Text     string    `json:"t"`
	Vector   []float32 `json:"v"`
}

// Candidate é um trecho encontrado, antes do corte.
type Candidate struct {
	Material string // id do material
	Order    int
	Text     string
	Score    float64 // similaridade de cosseno (1 = igual)
}

// Tuning são os números da busca, calibrados para um modelo de embeddings
// (cada modelo tem a sua escala de similaridade).
type Tuning struct {
	Model        string    `json:"modelo"`
	Threshold    float64   `json:"limiar"` // similaridade mínima para um trecho valer
	Margin       float64   `json:"margem"` // até quanto abaixo do melhor trecho ainda vale
	CalibratedAt time.Time `json:"calibrado"`
	Examples     int       `json:"exemplos"` // quantos exemplos a calibração usou
	Accuracy     float64   `json:"acerto"`   // F0,5 na calibração (0 a 1)
}

// ImportFromJSON copia o conhecimento do arquivo JSON para outro armazém (o
// Postgres) na primeira vez: só se o destino estiver vazio e o JSON tiver algo.
// Devolve quantos materiais vieram e se houve importação.
func ImportFromJSON(ctx context.Context, de *JSONStore, para Store) (int, bool, error) {
	origem, err := de.Load(ctx)
	if err != nil {
		return 0, false, err
	}
	if origem.Profile == (Profile{}) && len(origem.Materials) == 0 {
		return 0, false, nil
	}
	destino, err := para.Load(ctx)
	if err != nil {
		return 0, false, err
	}
	if destino.Profile != (Profile{}) || len(destino.Materials) > 0 {
		return 0, false, nil // o banco já tem dados: não mistura
	}
	if err := para.SwitchModel(ctx, origem.Model); err != nil {
		return 0, false, err
	}
	if err := para.SaveProfile(ctx, origem.Profile); err != nil {
		return 0, false, err
	}
	if origem.Tuning.Threshold > 0 {
		if err := para.SaveTuning(ctx, origem.Tuning); err != nil {
			return 0, false, err
		}
	}
	trechos, err := de.Chunks(ctx)
	if err != nil {
		return 0, false, err
	}
	porMaterial := map[string][]Chunk{}
	for _, t := range trechos {
		porMaterial[t.Material] = append(porMaterial[t.Material], t)
	}
	for _, m := range origem.Materials {
		if err := para.AddMaterial(ctx, m, porMaterial[m.ID]); err != nil {
			return 0, false, fmt.Errorf("importando %s: %w", m.Name, err)
		}
	}
	return len(origem.Materials), true, nil
}
