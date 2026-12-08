package conhecimento

import (
	"context"
	"fmt"
	"time"
)

// Armazem é onde o conhecimento fica guardado. Há dois:
//
//   - ArmazemJSON: um arquivo (dados/conhecimento.json), sem nenhum serviço a
//     mais. É o padrão quando o professor roda direto no Mac.
//   - ArmazemPostgres: Postgres com a extensão pgvector, para o Docker e para
//     um servidor. A busca por similaridade acontece dentro do banco.
//
// A Base cuida da regra de negócio (ler arquivos, dividir em trechos, gerar
// embeddings, resumir, escolher os trechos); o Armazem só guarda e busca.
type Armazem interface {
	// Carregar lê o modelo de embeddings, o perfil, os ajustes e a lista de materiais.
	Carregar(ctx context.Context) (Estado, error)
	// TrocarModelo apaga materiais e trechos (vetores de modelos diferentes não
	// se comparam) e passa a usar o modelo novo. O perfil fica.
	TrocarModelo(ctx context.Context, modelo string) error
	SalvarPerfil(ctx context.Context, p Perfil) error
	SalvarAjustes(ctx context.Context, a Ajustes) error
	AdicionarMaterial(ctx context.Context, m Material, trechos []Trecho) error
	RemoverMaterial(ctx context.Context, id string) error
	// Candidatos devolve os n trechos mais parecidos com o vetor (normalizado),
	// do mais parecido para o menos, sem corte nenhum: quem corta é a Base.
	Candidatos(ctx context.Context, vetor []float32, n int) ([]Candidato, error)
	// Trechos devolve todos os trechos com vetor (para importar de um armazém para outro).
	Trechos(ctx context.Context) ([]Trecho, error)
	Close() error
}

// Estado é o que o armazém tem, menos os trechos.
type Estado struct {
	Modelo    string
	Perfil    Perfil
	Ajustes   Ajustes
	Materiais []Material
}

// Trecho é um pedaço de um material com o seu vetor.
type Trecho struct {
	Material string    `json:"m"` // id do material
	Ordem    int       `json:"o"` // posição do trecho dentro do material
	Texto    string    `json:"t"`
	Vetor    []float32 `json:"v"`
}

// Candidato é um trecho encontrado, antes do corte.
type Candidato struct {
	Material string // id do material
	Ordem    int
	Texto    string
	Score    float64 // similaridade de cosseno (1 = igual)
}

// Ajustes são os números da busca, calibrados para um modelo de embeddings
// (cada modelo tem a sua escala de similaridade).
type Ajustes struct {
	Modelo    string    `json:"modelo"`
	Limiar    float64   `json:"limiar"` // similaridade mínima para um trecho valer
	Margem    float64   `json:"margem"` // até quanto abaixo do melhor trecho ainda vale
	Calibrado time.Time `json:"calibrado"`
	Exemplos  int       `json:"exemplos"` // quantos exemplos a calibração usou
	Acerto    float64   `json:"acerto"`   // F0,5 na calibração (0 a 1)
}

// ImportarDoJSON copia o conhecimento do arquivo JSON para outro armazém (o
// Postgres) na primeira vez: só se o destino estiver vazio e o JSON tiver algo.
// Devolve quantos materiais vieram e se houve importação.
func ImportarDoJSON(ctx context.Context, de *ArmazemJSON, para Armazem) (int, bool, error) {
	origem, err := de.Carregar(ctx)
	if err != nil {
		return 0, false, err
	}
	if origem.Perfil == (Perfil{}) && len(origem.Materiais) == 0 {
		return 0, false, nil
	}
	destino, err := para.Carregar(ctx)
	if err != nil {
		return 0, false, err
	}
	if destino.Perfil != (Perfil{}) || len(destino.Materiais) > 0 {
		return 0, false, nil // o banco já tem dados: não mistura
	}
	if err := para.TrocarModelo(ctx, origem.Modelo); err != nil {
		return 0, false, err
	}
	if err := para.SalvarPerfil(ctx, origem.Perfil); err != nil {
		return 0, false, err
	}
	if origem.Ajustes.Limiar > 0 {
		if err := para.SalvarAjustes(ctx, origem.Ajustes); err != nil {
			return 0, false, err
		}
	}
	trechos, err := de.Trechos(ctx)
	if err != nil {
		return 0, false, err
	}
	porMaterial := map[string][]Trecho{}
	for _, t := range trechos {
		porMaterial[t.Material] = append(porMaterial[t.Material], t)
	}
	for _, m := range origem.Materiais {
		if err := para.AdicionarMaterial(ctx, m, porMaterial[m.ID]); err != nil {
			return 0, false, fmt.Errorf("importando %s: %w", m.Nome, err)
		}
	}
	return len(origem.Materiais), true, nil
}
