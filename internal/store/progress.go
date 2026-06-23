package store

import (
	"encoding/json"
	"os"
)

// Progress persiste el último cursor visto en el visor entre sesiones.
type Progress struct {
	path      string
	UltimoIdx int `json:"ultimo_idx"`
}

// OpenProgress carga el progreso guardado o devuelve uno vacío si no existe.
func OpenProgress(path string) (*Progress, error) {
	p := &Progress{path: path}
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(data, p)
	return p, nil
}

// Save persiste el índice actual al disco.
func (p *Progress) Save(idx int) error {
	p.UltimoIdx = idx
	data, _ := json.Marshal(p)
	return os.WriteFile(p.path, data, 0o644)
}

// Reset vuelve el cursor al inicio.
func (p *Progress) Reset() error {
	p.UltimoIdx = 0
	return os.WriteFile(p.path, []byte(`{"ultimo_idx":0}`), 0o644)
}
