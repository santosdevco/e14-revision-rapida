package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/santosdev/e14-scrapping/internal/store"
	"github.com/santosdev/e14-scrapping/internal/viewer"
)

func runViewer(args []string) {
	fs := flag.NewFlagSet("viewer", flag.ExitOnError)
	flagDir        := fs.String("dir",          "output", "Directorio de la descarga (donde está el manifest.jsonl)")
	flagPort       := fs.Int("port",             8080,    "Puerto del servidor local")
	flagDesdeInicio := fs.Bool("desde-inicio",   false,   "Empezar desde el primer E14, ignorando el progreso guardado")
	fs.Parse(args)

	manifestPath := store.ManifestPath(*flagDir)
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "No se encontró manifest.jsonl en %q\n", *flagDir)
		fmt.Fprintln(os.Stderr, "Asegúrate de haber ejecutado `e14 download` primero")
		os.Exit(1)
	}

	manifest, err := store.Open(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error leyendo manifest: %v\n", err)
		os.Exit(1)
	}

	if manifest.Len() == 0 {
		fmt.Fprintln(os.Stderr, "El manifest está vacío — no hay E14s descargados en ese directorio")
		os.Exit(1)
	}

	pdfRoot, err := filepath.Abs(*flagDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error resolviendo ruta: %v\n", err)
		os.Exit(1)
	}

	progressPath := store.ProgressPath(pdfRoot)
	progress, err := store.OpenProgress(progressPath)
	if err != nil {
		progress = nil // no fatal: el servidor funciona sin progreso guardado
	}

	if *flagDesdeInicio && progress != nil {
		_ = progress.Reset()
	}

	fmt.Printf("\n  %d E14s cargados desde %s\n\n", manifest.Len(), *flagDir)

	srv := viewer.New(manifest, pdfRoot, *flagPort, progress)
	if err := srv.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Error iniciando visor: %v\n", err)
		os.Exit(1)
	}
}
