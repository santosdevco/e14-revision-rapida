package store

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ScopeDir calcula el directorio de salida según el alcance de la descarga.
// Si munNombre está vacío (alcance departamento), el directorio es solo el dept
// y los PDFs se organizan en subdirectorios por municipio.
func ScopeDir(base, deptNombre, munNombre string) string {
	if munNombre == "" {
		return filepath.Join(base, slug(deptNombre))
	}
	return filepath.Join(base, slug(deptNombre)+"_"+slug(munNombre))
}

// PDFPath retorna la ruta del PDF para una mesa en descarga de alcance municipio (flat)
// Formato: E14_z{zona}_p{puesto}_m{mesa:03d}.pdf — ordena geográficamente al listar
func PDFPath(scopeDir, zona, puesto string, mesa int) string {
	name := fmt.Sprintf("E14_z%s_p%s_m%03d.pdf", zona, puesto, mesa)
	return filepath.Join(scopeDir, name)
}

// PDFPathDept retorna la ruta del PDF para descargas de alcance departamento
// Agrega un subdirectorio por municipio para no mezclar miles de archivos en uno solo
func PDFPathDept(scopeDir, munNombre, zona, puesto string, mesa int) string {
	name := fmt.Sprintf("E14_z%s_p%s_m%03d.pdf", zona, puesto, mesa)
	return filepath.Join(scopeDir, slug(munNombre), name)
}

// ManifestPath retorna la ruta del archivo manifest.jsonl dentro del directorio de descarga
func ManifestPath(scopeDir string) string {
	return filepath.Join(scopeDir, "manifest.jsonl")
}

// ProgressPath retorna la ruta del archivo de progreso del visor
func ProgressPath(scopeDir string) string {
	return filepath.Join(scopeDir, ".visor-progress.json")
}

// slug convierte un nombre en una cadena válida para nombres de carpeta
func slug(s string) string {
	s = strings.ToLower(s)
	r := strings.NewReplacer(
		" ", "_", "á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u",
		"ñ", "n", "ü", "u", ".", "", "(", "", ")", "", "/", "_",
	)
	return r.Replace(s)
}
