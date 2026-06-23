package downloader

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/santosdev/e14-scrapping/internal/api"
	"github.com/santosdev/e14-scrapping/internal/store"
)

// Job describe un puesto de votación a procesar (puede contener varias mesas)
type Job struct {
	LogicalPath  string // ej: "data/esc/v1/actas-documentos/001/11/001/01/01/mesas/"
	Filename     string // ej: "actas_documentos_001_11_001_01_01_mesas_20260621.json"
	DeptCode     string
	DeptNombre   string
	MunCode      string
	MunNombre    string
	ZonaCode     string
	PuestoCode   string
	PuestoNombre string

	// PDFDir es la carpeta destino donde se guardarán los PDFs de este puesto
	PDFDir       string
	// EsAlcanceDept indica si usar subdirectorio por municipio (alcance departamento)
	EsAlcanceDept bool
}

// Stats acumula contadores de la sesión de descarga
type Stats struct {
	Total    int64 // total E14s procesados
	Nuevos   int64 // PDFs descargados por primera vez
	Omitidos int64 // ya existían en disco
	Errores  int64 // fallos de red o escritura
	Bytes    int64 // bytes descargados (solo nuevos)
}

// Downloader ejecuta descargas en paralelo con un pool de workers
type Downloader struct {
	client     *api.Client
	manifest   *store.Manifest
	workers    int
	DelayMs    int                    // pausa entre PDFs en ms; 0 = default 150ms
	OnProgress func(done, total int64) // si está definido, se llama cada 200ms en lugar de imprimir en consola
}

// New crea un Downloader con el número de workers indicado
func New(client *api.Client, manifest *store.Manifest, workers int) *Downloader {
	return &Downloader{client: client, manifest: manifest, workers: workers}
}

// Run procesa todos los jobs con el pool de workers y muestra progreso en consola
func (d *Downloader) Run(ctx context.Context, jobs []Job) (Stats, error) {
	var stats Stats
	total := int64(len(jobs))

	jobCh := make(chan Job, total)
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	var (
		wg        sync.WaitGroup
		processed int64 // puestos terminados
	)

	// goroutine que refresca el progreso cada 200ms
	stopProgress := make(chan struct{})
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopProgress:
				return
			case <-ticker.C:
				p := atomic.LoadInt64(&processed)
				if d.OnProgress != nil {
					d.OnProgress(p, total)
				} else {
					nuevos := atomic.LoadInt64(&stats.Nuevos)
					errs := atomic.LoadInt64(&stats.Errores)
					mb := float64(atomic.LoadInt64(&stats.Bytes)) / 1e6
					fmt.Printf("\r  Puestos: %d/%d · E14s nuevos: %d · %.1f MB descargados · errores: %d   ",
						p, total, nuevos, mb, errs)
				}
			}
		}
	}()

	for i := 0; i < d.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				if ctx.Err() != nil {
					return
				}
				d.processJob(ctx, job, &stats)
				atomic.AddInt64(&processed, 1)
			}
		}()
	}

	wg.Wait()
	close(stopProgress)
	if d.OnProgress != nil {
		d.OnProgress(atomic.LoadInt64(&processed), total)
	} else {
		fmt.Println() // salto de línea al terminar el progreso
	}

	return stats, ctx.Err()
}

// processJob obtiene la lista de mesas de un puesto y descarga cada PDF disponible
func (d *Downloader) processJob(ctx context.Context, job Job, stats *Stats) {
	mesas, err := d.client.FetchMesas(job.LogicalPath, job.Filename)
	if err != nil {
		atomic.AddInt64(&stats.Errores, 1)
		return
	}

	for _, mesa := range mesas {
		if ctx.Err() != nil {
			return
		}

		idMesa := strings.TrimSpace(mesa.IDMesa)

		// mesas sin digitalizar: registrar en manifest para que el visor
		// muestre el inventario completo, pero sin intentar descargar PDF
		if mesa.Digitalizado != 1 || mesa.NombreArchivo == "" {
			if !d.manifest.IsDownloaded(idMesa) {
				_ = d.manifest.Append(&store.Entry{
					Dept:         job.DeptCode,
					DeptNombre:   job.DeptNombre,
					Mun:          job.MunCode,
					MunNombre:    job.MunNombre,
					Zona:         job.ZonaCode,
					Puesto:       job.PuestoCode,
					PuestoNombre: job.PuestoNombre,
					Mesa:         mesa.Numero,
					IDMesa:       idMesa,
					Escrutado:    false,
					URLOriginal:  "",
					ArchivoLocal: "",
					Estado:       "no_disponible",
				})
			}
			continue
		}

		if d.manifest.IsDownloaded(idMesa) {
			atomic.AddInt64(&stats.Omitidos, 1)
			atomic.AddInt64(&stats.Total, 1)
			continue
		}

		var localPath string
		if job.EsAlcanceDept {
			localPath = store.PDFPathDept(job.PDFDir, job.MunNombre, job.ZonaCode, job.PuestoCode, mesa.Numero)
		} else {
			localPath = store.PDFPath(job.PDFDir, job.ZonaCode, job.PuestoCode, mesa.Numero)
		}

		isNew, bytes, dlErr := d.client.DownloadFile(mesa.NombreArchivo, localPath)
		if dlErr != nil {
			atomic.AddInt64(&stats.Errores, 1)
			continue
		}

		entry := &store.Entry{
			Dept:         job.DeptCode,
			DeptNombre:   job.DeptNombre,
			Mun:          job.MunCode,
			MunNombre:    job.MunNombre,
			Zona:         job.ZonaCode,
			Puesto:       job.PuestoCode,
			PuestoNombre: job.PuestoNombre,
			Mesa:         mesa.Numero,
			IDMesa:       idMesa,
			Escrutado:    mesa.Escrutado,
			URLOriginal:  mesa.NombreArchivo,
			ArchivoLocal: localPath,
		}
		// ignorar error de manifest; el PDF ya está en disco
		_ = d.manifest.Append(entry)

		atomic.AddInt64(&stats.Total, 1)
		if isNew {
			atomic.AddInt64(&stats.Nuevos, 1)
			atomic.AddInt64(&stats.Bytes, bytes)
		} else {
			atomic.AddInt64(&stats.Omitidos, 1)
		}

		// pausa cortés entre PDFs para no saturar el servidor público
		delay := time.Duration(d.DelayMs) * time.Millisecond
		if delay <= 0 {
			delay = 150 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
