package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"

	"github.com/santosdev/e14-scrapping/internal/api"
	"github.com/santosdev/e14-scrapping/internal/downloader"
	"github.com/santosdev/e14-scrapping/internal/geo"
	"github.com/santosdev/e14-scrapping/internal/store"
)

func runDownload(args []string) {
	fs := flag.NewFlagSet("download", flag.ExitOnError)
	flagDept      := fs.String("dept",        "", "Departamento (nombre o código, ej: cauca | 11)")
	flagMun       := fs.String("municipio",   "", "Municipio (nombre o código, ej: popayan | 001)")
	flagDryRun    := fs.Bool("dry-run",       false, "Mostrar info de lotes sin descargar")
	flagOutput    := fs.String("output",      "output", "Directorio base de salida")
	flagWorkers   := fs.Int("workers",        5, "Número de puestos a procesar en paralelo")
	flagLoteSize  := fs.Int("lote-size",      50, "Puestos por lote (0 = un solo lote)")
	flagLoteInicio := fs.Int("lote-inicio",   1, "Primer lote a procesar (1-based)")
	flagLoteFin   := fs.Int("lote-fin",       0, "Último lote a procesar (0 = hasta el final)")
	fs.Parse(args)

	if *flagDept == "" {
		fmt.Fprintln(os.Stderr, "Error: --dept es obligatorio")
		fmt.Fprintln(os.Stderr, "Ejemplo: e14 download --dept cauca --municipio popayan")
		os.Exit(1)
	}

	client := api.New()

	// ── Paso 1: descargar el índice maestro ────────────────────────────────
	fmt.Print("Descargando índice de recursos… ")
	index, err := client.FetchIndex()
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError al obtener index.json: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("OK (%d entradas)\n", len(index))

	// ── Paso 2: descargar divipole para resolver nombres ───────────────────
	divFilename, ok := index["data/esc/v1/divipole/"]
	if !ok {
		fmt.Fprintln(os.Stderr, "Error: ruta del divipole no encontrada en index.json")
		os.Exit(1)
	}

	fmt.Print("Descargando jerarquía geográfica… ")
	divData, err := client.FetchDivipole(divFilename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError al obtener divipole: %v\n", err)
		os.Exit(1)
	}
	geoIdx, err := geo.Parse(divData)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError al parsear divipole: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("OK (%d departamentos)\n", len(geoIdx.Departamentos))

	// ── Paso 3: resolver departamento ──────────────────────────────────────
	dept := geoIdx.FindDept(*flagDept)
	if dept == nil {
		fmt.Fprintf(os.Stderr, "Departamento no encontrado: %q\n", *flagDept)
		fmt.Fprintln(os.Stderr, "Usa `e14 list` para ver los disponibles")
		os.Exit(1)
	}

	// ── Paso 4: resolver municipio (opcional) ──────────────────────────────
	var mun *geo.Municipio
	if *flagMun != "" {
		mun = geoIdx.FindMunicipio(dept, *flagMun)
		if mun == nil {
			fmt.Fprintf(os.Stderr, "Municipio no encontrado: %q en %s\n", *flagMun, dept.Nombre)
			fmt.Fprintf(os.Stderr, "Usa `e14 list --dept %s` para ver los municipios\n", *flagDept)
			os.Exit(1)
		}
	}

	// ── Paso 5: construir y ordenar lista de jobs ──────────────────────────
	// formato clave: "data/esc/v1/actas-documentos/{corp}/{dept}/{mun}/{zona}/{puesto}/mesas/"
	prefix := fmt.Sprintf("data/esc/v1/actas-documentos/001/%s/", dept.Codigo)
	if mun != nil {
		prefix = fmt.Sprintf("data/esc/v1/actas-documentos/001/%s/%s/", dept.Codigo, mun.Codigo)
	}

	esAlcanceDept := mun == nil
	var outputDir string
	if esAlcanceDept {
		outputDir = store.ScopeDir(*flagOutput, dept.Nombre, "")
	} else {
		outputDir = store.ScopeDir(*flagOutput, dept.Nombre, mun.Nombre)
	}

	var jobs []downloader.Job
	for logPath, filename := range index {
		if !strings.HasPrefix(logPath, prefix) || !strings.HasSuffix(logPath, "mesas/") {
			continue
		}
		parts := strings.Split(logPath, "/")
		if len(parts) < 10 {
			continue
		}
		dCode, mCode, zCode, pCode := parts[5], parts[6], parts[7], parts[8]

		munActual := dept.Municipios[mCode]
		munNombre := mCode
		if munActual != nil {
			munNombre = munActual.Nombre
		}

		jobs = append(jobs, downloader.Job{
			LogicalPath:   logPath,
			Filename:      filename,
			DeptCode:      dCode,
			DeptNombre:    dept.Nombre,
			MunCode:       mCode,
			MunNombre:     munNombre,
			ZonaCode:      zCode,
			PuestoCode:    pCode,
			PuestoNombre:  geoIdx.PuestoNombre(dCode, mCode, zCode, pCode),
			PDFDir:        outputDir,
			EsAlcanceDept: esAlcanceDept,
		})
	}

	if len(jobs) == 0 {
		fmt.Println("No se encontraron puestos para el alcance indicado.")
		os.Exit(0)
	}

	// orden determinístico: mun → zona → puesto (para que los lotes sean estables entre ejecuciones)
	sort.Slice(jobs, func(i, j int) bool {
		a, b := jobs[i], jobs[j]
		if a.MunCode != b.MunCode {
			return a.MunCode < b.MunCode
		}
		if a.ZonaCode != b.ZonaCode {
			return a.ZonaCode < b.ZonaCode
		}
		return a.PuestoCode < b.PuestoCode
	})

	// ── Paso 6: calcular lotes ─────────────────────────────────────────────
	loteSize := *flagLoteSize
	if loteSize <= 0 {
		loteSize = len(jobs) // un solo lote con todo
	}

	totalLotes := (len(jobs) + loteSize - 1) / loteSize

	loteInicio := *flagLoteInicio
	loteFin := *flagLoteFin
	if loteFin <= 0 || loteFin > totalLotes {
		loteFin = totalLotes
	}
	if loteInicio < 1 {
		loteInicio = 1
	}
	if loteInicio > totalLotes {
		fmt.Fprintf(os.Stderr, "--lote-inicio %d supera el total de lotes (%d)\n", loteInicio, totalLotes)
		os.Exit(1)
	}

	// jobs a procesar en esta ejecución
	idxInicio := (loteInicio - 1) * loteSize
	idxFin := loteFin * loteSize
	if idxFin > len(jobs) {
		idxFin = len(jobs)
	}
	jobsEjecucion := jobs[idxInicio:idxFin]

	// ── Paso 7: resumen y dry-run ──────────────────────────────────────────
	scopeLabel := dept.Nombre
	if mun != nil {
		scopeLabel = dept.Nombre + " · " + mun.Nombre
	}

	// reconstruir el flag base para el comando de retomar
	baseCmd := fmt.Sprintf("e14 download --dept %q", *flagDept)
	if *flagMun != "" {
		baseCmd += fmt.Sprintf(" --municipio %q", *flagMun)
	}
	if *flagOutput != "output" {
		baseCmd += fmt.Sprintf(" --output %q", *flagOutput)
	}
	if *flagLoteSize != 50 {
		baseCmd += fmt.Sprintf(" --lote-size %d", *flagLoteSize)
	}
	if *flagWorkers != 5 {
		baseCmd += fmt.Sprintf(" --workers %d", *flagWorkers)
	}

	fmt.Println()
	fmt.Println("  ┌──────────────────────────────────────────────────┐")
	fmt.Printf( "  │  Alcance:     %-33s  │\n", scopeLabel)
	fmt.Printf( "  │  Total puestos: %-30d  │\n", len(jobs))
	fmt.Printf( "  │  Lotes:         %-30s  │\n",
		fmt.Sprintf("%d lotes de %d puestos c/u", totalLotes, loteSize))
	fmt.Printf( "  │  Esta ejecución:%-30s  │\n",
		fmt.Sprintf("lotes %d – %d (%d puestos)", loteInicio, loteFin, len(jobsEjecucion)))
	fmt.Printf( "  │  E14 est.:      %-30s  │\n",
		fmt.Sprintf("~%d – %d", len(jobsEjecucion)*5, len(jobsEjecucion)*15))
	fmt.Printf( "  │  Directorio:    %-30s  │\n", truncate(outputDir, 30))
	fmt.Println("  └──────────────────────────────────────────────────┘")

	if *flagDryRun {
		fmt.Println()
		fmt.Println("  Comandos sugeridos para descargar en partes:")
		for l := 1; l <= totalLotes; l += 3 {
			fin := l + 2
			if fin > totalLotes {
				fin = totalLotes
			}
			fmt.Printf("    %s --lote-inicio %d --lote-fin %d\n", baseCmd, l, fin)
		}
		fmt.Println()
		fmt.Printf("  Para todo de una vez:\n    %s\n\n", baseCmd)
		return
	}

	fmt.Println()
	fmt.Print("  ¿Continuar la descarga? [s/N]: ")
	reader := bufio.NewReader(os.Stdin)
	resp, _ := reader.ReadString('\n')
	resp = strings.TrimSpace(strings.ToLower(resp))
	if resp != "s" && resp != "si" && resp != "sí" {
		fmt.Println("Descarga cancelada.")
		return
	}

	// ── Paso 8: preparar directorio y manifest ─────────────────────────────
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "Error creando directorio: %v\n", err)
		os.Exit(1)
	}

	manifestPath := store.ManifestPath(outputDir)
	manifest, err := store.Open(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error abriendo manifest: %v\n", err)
		os.Exit(1)
	}

	// ── Paso 9: descargar lote por lote ───────────────────────────────────
	fmt.Println()

	// contexto cancelable con Ctrl+C; guardamos el último lote completado
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	dl := downloader.New(client, manifest, *flagWorkers)

	var statsTotal downloader.Stats
	ultimoLoteCompletado := loteInicio - 1

	for lote := loteInicio; lote <= loteFin; lote++ {
		ini := (lote - 1 - (loteInicio - 1)) * loteSize
		fin := ini + loteSize
		if fin > len(jobsEjecucion) {
			fin = len(jobsEjecucion)
		}
		lotejobs := jobsEjecucion[ini:fin]

		fmt.Printf("\n  Lote %d/%d (%d puestos)…\n", lote, loteFin, len(lotejobs))

		s, runErr := dl.Run(ctx, lotejobs)
		statsTotal.Nuevos   += s.Nuevos
		statsTotal.Omitidos += s.Omitidos
		statsTotal.Errores  += s.Errores
		statsTotal.Bytes    += s.Bytes

		if runErr != nil || ctx.Err() != nil {
			// interrupción o error: mostrar cómo retomar
			fmt.Printf("\n  ✗ Interrumpido en el lote %d\n", lote)
			fmt.Printf("\n  Para retomar ejecuta:\n    %s --lote-inicio %d\n\n", baseCmd, lote)
			printStats(statsTotal, outputDir)
			return
		}

		fmt.Printf("  ✓ Lote %d completado\n", lote)
		ultimoLoteCompletado = lote
	}

	// ── Resultado final ────────────────────────────────────────────────────
	fmt.Println()
	if ultimoLoteCompletado == loteFin {
		fmt.Printf("  ✓ Todos los lotes completados (%d – %d)\n", loteInicio, loteFin)
	}
	printStats(statsTotal, outputDir)

	fmt.Printf("Para revisar las actas ejecuta:\n  e14 viewer --dir %s\n\n", outputDir)
}

func printStats(s downloader.Stats, dir string) {
	fmt.Printf("  ✓ E14s nuevos:       %d\n", s.Nuevos)
	fmt.Printf("  ✓ Ya existían:       %d\n", s.Omitidos)
	fmt.Printf("  ✓ Errores:           %d\n", s.Errores)
	fmt.Printf("  ✓ Descargados:       %.1f MB\n", float64(s.Bytes)/1e6)
	fmt.Printf("  ✓ Directorio:        %s\n\n", dir)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n+1:]
}
