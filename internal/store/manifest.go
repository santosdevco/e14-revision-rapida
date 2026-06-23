package store

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// Entry representa un E14 descargado en el manifest.jsonl
type Entry struct {
	Dept         string `json:"departamento"`
	DeptNombre   string `json:"nombre_departamento"`
	Mun          string `json:"municipio"`
	MunNombre    string `json:"nombre_municipio"`
	Zona         string `json:"zona"`
	Puesto       string `json:"puesto"`
	PuestoNombre string `json:"nombre_puesto"`
	Mesa         int    `json:"mesa"`
	IDMesa       string `json:"id_mesa"`
	Escrutado    bool   `json:"escrutado"`
	URLOriginal  string `json:"url_original"`
	ArchivoLocal string `json:"archivo_local"`
	// "pendiente" | "ok" | "sospechoso"
	Estado       string `json:"estado"`
	Nota         string `json:"nota,omitempty"`
	DescargadoEn string `json:"descargado_en"`
}

// Manifest gestiona las entradas en el archivo manifest.jsonl
type Manifest struct {
	path    string
	mu      sync.Mutex
	byID    map[string]*Entry // índice rápido por IDMesa
	ordered []*Entry          // orden de inserción para navegación secuencial
}

// Open carga un manifest existente o crea uno vacío si no existe
func Open(path string) (*Manifest, error) {
	m := &Manifest{
		path: path,
		byID: make(map[string]*Entry),
	}

	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// leer línea por línea: formato JSONL (una entrada JSON por línea)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 512*1024), 512*1024)
	for scanner.Scan() {
		var e Entry
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			continue // línea corrupta, ignorar
		}
		m.byID[e.IDMesa] = &e
		m.ordered = append(m.ordered, &e)
	}
	return m, scanner.Err()
}

// IsDownloaded verifica si ya se tiene esta mesa (evita re-descarga)
func (m *Manifest) IsDownloaded(idMesa string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.byID[idMesa]
	return ok
}

// Append agrega una entrada nueva al manifest en memoria y en disco
func (m *Manifest) Append(e *Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if e.DescargadoEn == "" {
		e.DescargadoEn = time.Now().Format(time.RFC3339)
	}
	if e.Estado == "" {
		e.Estado = "pendiente"
	}

	m.byID[e.IDMesa] = e
	m.ordered = append(m.ordered, e)

	// append atómico al archivo JSONL
	f, err := os.OpenFile(m.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return err
}

// ByID retorna una entrada por su IDMesa, nil si no existe
func (m *Manifest) ByID(idMesa string) *Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byID[idMesa]
}

// All retorna todas las entradas en orden de descarga
func (m *Manifest) All() []*Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*Entry, len(m.ordered))
	copy(result, m.ordered)
	return result
}

// Len retorna el total de entradas
func (m *Manifest) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.ordered)
}

// Mark actualiza el estado de una entrada y reescribe el archivo completo
func (m *Manifest) Mark(idMesa, estado, nota string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	e, ok := m.byID[idMesa]
	if !ok {
		return fmt.Errorf("mesa %q no encontrada en el manifest", idMesa)
	}
	e.Estado = estado
	e.Nota = nota

	return m.rewriteLocked()
}

// rewriteLocked escribe todas las entradas al disco (llamar dentro del mutex)
func (m *Manifest) rewriteLocked() error {
	f, err := os.Create(m.path)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	for _, e := range m.ordered {
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	return nil
}
