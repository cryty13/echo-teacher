package conhecimento

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ArmazemJSON guarda tudo num arquivo e busca em memória. Para materiais
// pessoais (milhares de trechos) é rápido e não precisa de banco.
type ArmazemJSON struct {
	arquivo string

	mu   sync.RWMutex
	dado arquivoBase
}

type arquivoBase struct {
	Versao    int        `json:"versao"`
	Modelo    string     `json:"modelo"`
	Perfil    Perfil     `json:"perfil"`
	Ajustes   Ajustes    `json:"ajustes"`
	Materiais []Material `json:"materiais"`
	Trechos   []Trecho   `json:"trechos"`
}

// AbrirArmazemJSON abre (ou cria) dados/conhecimento.json.
func AbrirArmazemJSON(dados string) (*ArmazemJSON, error) {
	if err := os.MkdirAll(dados, 0o755); err != nil {
		return nil, err
	}
	a := &ArmazemJSON{arquivo: filepath.Join(dados, "conhecimento.json")}
	a.dado.Versao = 2
	conteudo, err := os.ReadFile(a.arquivo)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return a, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(conteudo, &a.dado); err != nil {
		return nil, fmt.Errorf("%s está corrompido: %w", a.arquivo, err)
	}
	a.dado.Versao = 2
	return a, nil
}

// Arquivo devolve o caminho do arquivo da base.
func (a *ArmazemJSON) Arquivo() string { return a.arquivo }

func (a *ArmazemJSON) Carregar(context.Context) (Estado, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return Estado{
		Modelo:    a.dado.Modelo,
		Perfil:    a.dado.Perfil,
		Ajustes:   a.dado.Ajustes,
		Materiais: append([]Material(nil), a.dado.Materiais...),
	}, nil
}

func (a *ArmazemJSON) TrocarModelo(_ context.Context, modelo string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Modelo = modelo
	a.dado.Materiais, a.dado.Trechos = nil, nil
	return a.salvar()
}

func (a *ArmazemJSON) SalvarPerfil(_ context.Context, p Perfil) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Perfil = p
	return a.salvar()
}

func (a *ArmazemJSON) SalvarAjustes(_ context.Context, aj Ajustes) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Ajustes = aj
	return a.salvar()
}

func (a *ArmazemJSON) AdicionarMaterial(_ context.Context, m Material, trechos []Trecho) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dado.Materiais = append(a.dado.Materiais, m)
	a.dado.Trechos = append(a.dado.Trechos, trechos...)
	return a.salvar()
}

func (a *ArmazemJSON) RemoverMaterial(_ context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	achou := false
	materiais := a.dado.Materiais[:0]
	for _, m := range a.dado.Materiais {
		if m.ID == id {
			achou = true
			continue
		}
		materiais = append(materiais, m)
	}
	if !achou {
		return os.ErrNotExist
	}
	a.dado.Materiais = materiais
	trechos := a.dado.Trechos[:0]
	for _, t := range a.dado.Trechos {
		if t.Material != id {
			trechos = append(trechos, t)
		}
	}
	a.dado.Trechos = trechos
	return a.salvar()
}

func (a *ArmazemJSON) Candidatos(_ context.Context, vetor []float32, n int) ([]Candidato, error) {
	a.mu.RLock()
	out := make([]Candidato, 0, len(a.dado.Trechos))
	for _, t := range a.dado.Trechos {
		out = append(out, Candidato{Material: t.Material, Ordem: t.Ordem, Texto: t.Texto, Score: float64(dot(vetor, t.Vetor))})
	}
	a.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

func (a *ArmazemJSON) Trechos(context.Context) ([]Trecho, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]Trecho(nil), a.dado.Trechos...), nil
}

func (a *ArmazemJSON) Close() error { return nil }

// salvar grava de forma atômica (precisa do lock).
func (a *ArmazemJSON) salvar() error {
	conteudo, err := json.Marshal(a.dado)
	if err != nil {
		return err
	}
	tmp := a.arquivo + ".tmp"
	if err := os.WriteFile(tmp, conteudo, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.arquivo)
}
