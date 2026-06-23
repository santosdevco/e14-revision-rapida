package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/santosdev/e14-scrapping/internal/dashboard"
)

func runApp(args []string) {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	flagOutput := fs.String("output", "output", "Directorio base de actas descargadas")
	flagPort := fs.Int("port", 8080, "Puerto HTTP del servidor")
	fs.Parse(args)

	srv := dashboard.New(*flagOutput, *flagPort)
	if err := srv.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Error iniciando dashboard: %v\n", err)
		os.Exit(1)
	}
}
