package geo

import (
	"encoding/json"
	"strings"
)

// Puesto es un colegio o lugar de votación
type Puesto struct {
	Codigo string
	Nombre string
}

// Zona agrupa puestos dentro de un municipio
type Zona struct {
	Codigo  string
	Nombre  string
	Puestos map[string]*Puesto
}

// Municipio representa un municipio con sus zonas y puestos
type Municipio struct {
	Codigo string
	Nombre string
	Zonas  map[string]*Zona
}

// Departamento agrupa municipios
type Departamento struct {
	Codigo     string
	Nombre     string
	Municipios map[string]*Municipio
}

// Index es la jerarquía geográfica completa parseada del divipole
type Index struct {
	Departamentos map[string]*Departamento
}

// --- tipos raw para parsear el JSON del divipole ---

type rawDivipole struct {
	Departamentos map[string]rawDept `json:"departamentos"`
}

type rawDept struct {
	Nombre     string                  `json:"nombre"`
	Municipios map[string]rawMunicipio `json:"municipios"`
}

type rawMunicipio struct {
	Nombre string            `json:"nombre"`
	Zonas  map[string]rawZona `json:"zonas"`
}

type rawZona struct {
	Nombre  string               `json:"nombre"`
	Puestos map[string]rawPuesto `json:"puestos"`
}

type rawPuesto struct {
	Nombre string `json:"nombre"`
}

// Parse convierte el JSON crudo del divipole en un Index consultable
func Parse(data []byte) (*Index, error) {
	var raw rawDivipole
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	idx := &Index{Departamentos: make(map[string]*Departamento, len(raw.Departamentos))}

	for dCode, rDept := range raw.Departamentos {
		dept := &Departamento{
			Codigo:     dCode,
			Nombre:     rDept.Nombre,
			Municipios: make(map[string]*Municipio, len(rDept.Municipios)),
		}
		for mCode, rMun := range rDept.Municipios {
			mun := &Municipio{
				Codigo: mCode,
				Nombre: rMun.Nombre,
				Zonas:  make(map[string]*Zona, len(rMun.Zonas)),
			}
			for zCode, rZona := range rMun.Zonas {
				zona := &Zona{
					Codigo:  zCode,
					Nombre:  rZona.Nombre,
					Puestos: make(map[string]*Puesto, len(rZona.Puestos)),
				}
				for pCode, rPuesto := range rZona.Puestos {
					zona.Puestos[pCode] = &Puesto{Codigo: pCode, Nombre: rPuesto.Nombre}
				}
				mun.Zonas[zCode] = zona
			}
			dept.Municipios[mCode] = mun
		}
		idx.Departamentos[dCode] = dept
	}

	return idx, nil
}

// FindDept busca un departamento por código exacto o nombre parcial (insensible a mayúsculas y tildes)
func (idx *Index) FindDept(query string) *Departamento {
	q := normalize(query)
	for _, dept := range idx.Departamentos {
		if dept.Codigo == query || strings.Contains(normalize(dept.Nombre), q) {
			return dept
		}
	}
	return nil
}

// FindMunicipio busca un municipio por código exacto o nombre parcial dentro de un departamento
func (idx *Index) FindMunicipio(dept *Departamento, query string) *Municipio {
	q := normalize(query)
	for _, mun := range dept.Municipios {
		if mun.Codigo == query || strings.Contains(normalize(mun.Nombre), q) {
			return mun
		}
	}
	return nil
}

// PuestoNombre retorna el nombre del lugar de votación dado su código completo
func (idx *Index) PuestoNombre(deptCode, munCode, zonaCode, puestoCode string) string {
	dept, ok := idx.Departamentos[deptCode]
	if !ok {
		return ""
	}
	mun, ok := dept.Municipios[munCode]
	if !ok {
		return ""
	}
	zona, ok := mun.Zonas[zonaCode]
	if !ok {
		return ""
	}
	p, ok := zona.Puestos[puestoCode]
	if !ok {
		return ""
	}
	return p.Nombre
}

// normalize convierte a minúsculas y elimina tildes para búsqueda tolerante
func normalize(s string) string {
	s = strings.ToLower(s)
	r := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u",
		"ü", "u", "ñ", "n", "à", "a", "è", "e",
	)
	return r.Replace(s)
}
