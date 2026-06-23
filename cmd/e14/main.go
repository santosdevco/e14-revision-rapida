package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		runApp(nil)
		return
	}

	switch os.Args[1] {
	case "download":
		runDownload(os.Args[2:])
	case "viewer":
		runViewer(os.Args[2:])
	case "list":
		runList(os.Args[2:])
	case "app":
		runApp(os.Args[2:])
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Comando desconocido: %q\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`
e14 — Descargador y visor de actas E14, Registraduría Colombia 2026

Uso:
  e14 <comando> [opciones]

Comandos:
  download   Descarga actas E14 al disco
  viewer     Inicia el visor web local para revisar las actas
  list       Lista departamentos y municipios disponibles

Ejemplos:
  e14 list
  e14 list --dept cauca

  e14 download --dept cauca --municipio popayan
  e14 download --dept cauca --dry-run
  e14 download --dept bogota --workers 8 --output ./descargas

  e14 viewer --dir ./descargas/cauca_popayan
  e14 viewer --dir ./descargas/cauca_popayan --port 9090

Atajos de teclado en el visor:
  ← →   Navegar entre actas
  O     Marcar como OK
  S     Marcar como sospechoso
  C     Copiar referencia para compartir

`)
}
