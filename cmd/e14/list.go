package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/santosdev/e14-scrapping/internal/api"
	"github.com/santosdev/e14-scrapping/internal/geo"
)

func runList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	flagDept := fs.String("dept", "", "Filtrar por departamento para listar sus municipios")
	fs.Parse(args)

	client := api.New()

	fmt.Print("Consultando índice… ")
	index, err := client.FetchIndex()
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		os.Exit(1)
	}

	divFilename := index["data/esc/v1/divipole/"]
	divData, err := client.FetchDivipole(divFilename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		os.Exit(1)
	}
	geoIdx, err := geo.Parse(divData)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("OK")
	fmt.Println()

	// contar puestos por dept/mun desde el índice
	puestosByDeptMun := countPuestos(index)

	if *flagDept == "" {
		// listar todos los departamentos
		listDepts(geoIdx, puestosByDeptMun)
	} else {
		dept := geoIdx.FindDept(*flagDept)
		if dept == nil {
			fmt.Fprintf(os.Stderr, "Departamento no encontrado: %q\n", *flagDept)
			os.Exit(1)
		}
		listMunicipios(dept, puestosByDeptMun)
	}
}

func listDepts(geoIdx *geo.Index, puestosByDeptMun map[string]map[string]int) {
	type row struct {
		codigo  string
		nombre  string
		puestos int
	}
	var rows []row
	for _, dept := range geoIdx.Departamentos {
		total := 0
		for _, n := range puestosByDeptMun[dept.Codigo] {
			total += n
		}
		rows = append(rows, row{dept.Codigo, dept.Nombre, total})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].nombre < rows[j].nombre })

	fmt.Printf("  %-6s %-35s %8s %14s %14s\n", "COD", "DEPARTAMENTO", "PUESTOS", "E14s MÍN", "E14s MÁX")
	fmt.Printf("  %s\n", "─────────────────────────────────────────────────────────────────────────")
	for _, r := range rows {
		fmt.Printf("  %-6s %-35s %8d %14s %14s\n",
			r.codigo, r.nombre, r.puestos,
			fmt.Sprintf("~%d", r.puestos*5),
			fmt.Sprintf("~%d", r.puestos*15),
		)
	}
	fmt.Println()
	fmt.Println("  Tip: e14 list --dept cauca  →  ver municipios de Cauca")
	fmt.Println("       e14 download --dept cauca --municipio popayan")
	fmt.Println()
}

func listMunicipios(dept *geo.Departamento, puestosByDeptMun map[string]map[string]int) {
	type row struct {
		codigo  string
		nombre  string
		puestos int
	}
	var rows []row
	for _, mun := range dept.Municipios {
		n := puestosByDeptMun[dept.Codigo][mun.Codigo]
		rows = append(rows, row{mun.Codigo, mun.Nombre, n})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].nombre < rows[j].nombre })

	fmt.Printf("  Municipios de %s (%s)\n\n", dept.Nombre, dept.Codigo)
	fmt.Printf("  %-6s %-35s %8s %12s %12s\n", "COD", "MUNICIPIO", "PUESTOS", "E14s MÍN", "E14s MÁX")
	fmt.Printf("  %s\n", "────────────────────────────────────────────────────────────────────")
	for _, r := range rows {
		fmt.Printf("  %-6s %-35s %8d %12s %12s\n",
			r.codigo, r.nombre, r.puestos,
			fmt.Sprintf("~%d", r.puestos*5),
			fmt.Sprintf("~%d", r.puestos*15),
		)
	}
	fmt.Println()
	fmt.Printf("  Tip: e14 download --dept %s --municipio <nombre>\n\n", dept.Nombre)
}

// countPuestos cuenta cuántos puestos hay por departamento y municipio usando el índice
func countPuestos(index map[string]string) map[string]map[string]int {
	result := make(map[string]map[string]int)
	for path := range index {
		// formato: data/esc/v1/actas-documentos/001/{dept}/{mun}/{zona}/{puesto}/mesas/
		if len(path) < 50 {
			continue
		}
		parts := splitPath(path)
		if len(parts) < 10 || parts[3] != "actas-documentos" || parts[9] != "mesas" {
			continue
		}
		dept, mun := parts[5], parts[6]
		if result[dept] == nil {
			result[dept] = make(map[string]int)
		}
		result[dept][mun]++
	}
	return result
}

func splitPath(p string) []string {
	var parts []string
	start := 0
	for i, c := range p {
		if c == '/' {
			parts = append(parts, p[start:i])
			start = i + 1
		}
	}
	if start < len(p) {
		parts = append(parts, p[start:])
	}
	return parts
}
