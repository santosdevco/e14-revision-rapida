package dashboard

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/santosdev/e14-scrapping/internal/api"
	"github.com/santosdev/e14-scrapping/internal/downloader"
	"github.com/santosdev/e14-scrapping/internal/geo"
	"github.com/santosdev/e14-scrapping/internal/store"
)

//go:embed assets/app.html
var assets embed.FS

// Server sirve el dashboard completo: navegación geográfica, descarga y visor
type Server struct {
	outputDir string
	port      int

	// geo cache (cargado en primer uso)
	geoMu    sync.Mutex
	geoReady bool
	geoErr   error
	geoIdx   *geo.Index
	rawIndex map[string]string

	// manifest cache por carpeta
	manifestsMu sync.RWMutex
	manifests   map[string]*store.Manifest
	progresses  map[string]*store.Progress

	// descargas activas por clave de carpeta
	dlMu sync.Mutex
	dls  map[string]*dlState
}

type dlState struct {
	mu     sync.Mutex
	Total  int64
	Done   int64
	Estado string // "iniciando" | "descargando" | "completo" | "cancelado" | "error"
	Err    string
	cancel context.CancelFunc
}

func New(outputDir string, port int) *Server {
	return &Server{
		outputDir:  outputDir,
		port:       port,
		manifests:  make(map[string]*store.Manifest),
		progresses: make(map[string]*store.Progress),
		dls:        make(map[string]*dlState),
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /", s.handleIndex)

	// Geo
	mux.HandleFunc("GET /api/geo/departments", s.handleDepartments)
	mux.HandleFunc("GET /api/geo/departments/{code}/municipalities", s.handleMunicipalities)

	// Carpetas descargadas
	mux.HandleFunc("GET /api/folders", s.handleFolders)

	// Descargas
	mux.HandleFunc("POST /api/download", s.handleStartDownload)
	mux.HandleFunc("GET /api/download/status", s.handleDownloadStatus)
	mux.HandleFunc("DELETE /api/download/{key}", s.handleCancelDownload)

	// Visor por carpeta
	mux.HandleFunc("GET /api/v/{folder}/entries", s.handleEntries)
	mux.HandleFunc("GET /api/v/{folder}/stats", s.handleStats)
	mux.HandleFunc("POST /api/v/{folder}/mark", s.handleMark)
	mux.HandleFunc("GET /api/v/{folder}/progress", s.handleProgressGet)
	mux.HandleFunc("POST /api/v/{folder}/progress", s.handleProgressPost)
	mux.HandleFunc("GET /pdf/{folder}", s.handlePDF)

	addr := fmt.Sprintf(":%d", s.port)
	url := fmt.Sprintf("http://localhost:%d", s.port)

	go func() {
		time.Sleep(400 * time.Millisecond)
		openBrowser(url)
	}()

	fmt.Printf("e14 dashboard → %s\n", url)
	fmt.Printf("Ctrl+C para detener\n\n")

	return http.ListenAndServe(addr, mux)
}

// ── índice / SPA ─────────────────────────────────────────────────────────────

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := assets.ReadFile("assets/app.html")
	if err != nil {
		http.Error(w, "No se pudo cargar la interfaz", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

// ── geo helpers ───────────────────────────────────────────────────────────────

func (s *Server) ensureGeo() error {
	s.geoMu.Lock()
	defer s.geoMu.Unlock()
	if s.geoReady {
		return s.geoErr
	}

	// Intentar cargar desde archivos locales primero (no requiere internet)
	divData, errDiv := os.ReadFile("docs/2.divipole.json")
	idxData, errIdx := os.ReadFile("docs/3.index.json")
	if errDiv == nil && errIdx == nil {
		var rawIndex map[string]string
		if err := json.Unmarshal(idxData, &rawIndex); err == nil {
			if geoIdx, err := geo.Parse(divData); err == nil {
				s.rawIndex = rawIndex
				s.geoIdx = geoIdx
				s.geoReady = true
				s.geoErr = nil
				fmt.Println("Datos geográficos cargados desde archivos locales.")
				return nil
			}
		}
	}

	// Fallback: descargar de la red
	fmt.Println("Archivos locales no encontrados, descargando datos geográficos de la red...")
	client := api.New()
	index, err := client.FetchIndex()
	if err != nil {
		s.geoErr = fmt.Errorf("sin conexión o error de red: %w", err)
		s.geoReady = true
		return s.geoErr
	}
	s.rawIndex = index

	divFilename, ok := index["data/esc/v1/divipole/"]
	if !ok {
		s.geoErr = fmt.Errorf("divipole no encontrado en index.json")
		s.geoReady = true
		return s.geoErr
	}
	divData, err = client.FetchDivipole(divFilename)
	if err != nil {
		s.geoErr = fmt.Errorf("error descargando divipole: %w", err)
		s.geoReady = true
		return s.geoErr
	}
	geoIdx, err := geo.Parse(divData)
	if err != nil {
		s.geoErr = fmt.Errorf("error parseando divipole: %w", err)
		s.geoReady = true
		return s.geoErr
	}
	s.geoIdx = geoIdx
	s.geoErr = nil
	s.geoReady = true
	return nil
}

// ── geo endpoints ─────────────────────────────────────────────────────────────

type deptResp struct {
	Code      string `json:"code"`
	Nombre    string `json:"nombre"`
	Municipios int   `json:"municipios"`
	Puestos   int    `json:"puestos"`
}

func (s *Server) handleDepartments(w http.ResponseWriter, r *http.Request) {
	if err := s.ensureGeo(); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	var result []deptResp
	for _, dept := range s.geoIdx.Departamentos {
		puestos := 0
		for _, mun := range dept.Municipios {
			for _, zona := range mun.Zonas {
				puestos += len(zona.Puestos)
			}
		}
		result = append(result, deptResp{
			Code:       dept.Codigo,
			Nombre:     dept.Nombre,
			Municipios: len(dept.Municipios),
			Puestos:    puestos,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Nombre < result[j].Nombre })
	jsonOK(w, result)
}

type muniResp struct {
	Code        string `json:"code"`
	Nombre      string `json:"nombre"`
	Puestos     int    `json:"puestos"`
	FolderKey   string `json:"folder_key"`
	Descargado  bool   `json:"descargado"`
	PctRevisado int    `json:"pct_revisado"`
	Descargando bool   `json:"descargando"`
	PctDescarga int    `json:"pct_descarga"`
}

func (s *Server) handleMunicipalities(w http.ResponseWriter, r *http.Request) {
	if err := s.ensureGeo(); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	code := r.PathValue("code")
	dept, ok := s.geoIdx.Departamentos[code]
	if !ok {
		http.Error(w, "departamento no encontrado", http.StatusNotFound)
		return
	}

	var result []muniResp
	for _, mun := range dept.Municipios {
		puestos := 0
		for _, zona := range mun.Zonas {
			puestos += len(zona.Puestos)
		}
		folderKey := filepath.Base(store.ScopeDir(s.outputDir, dept.Nombre, mun.Nombre))
		mr := muniResp{
			Code:      mun.Codigo,
			Nombre:    mun.Nombre,
			Puestos:   puestos,
			FolderKey: folderKey,
		}
		// verificar si está descargado
		manifestPath := store.ManifestPath(filepath.Join(s.outputDir, folderKey))
		if _, err := os.Stat(manifestPath); err == nil {
			mr.Descargado = true
			if m, err := s.getOrLoadManifest(folderKey); err == nil {
				all := m.All()
				total := len(all)
				if total > 0 {
					revisados := 0
					for _, e := range all {
						if e.Estado != "pendiente" {
							revisados++
						}
					}
					mr.PctRevisado = revisados * 100 / total
				}
			}
		}
		// verificar si hay descarga activa
		s.dlMu.Lock()
		if dl, exists := s.dls[folderKey]; exists {
			dl.mu.Lock()
			if dl.Estado == "descargando" || dl.Estado == "iniciando" {
				mr.Descargando = true
				if dl.Total > 0 {
					mr.PctDescarga = int(dl.Done * 100 / dl.Total)
				}
			}
			dl.mu.Unlock()
		}
		s.dlMu.Unlock()

		result = append(result, mr)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Nombre < result[j].Nombre })
	jsonOK(w, result)
}

// ── folders endpoint ─────────────────────────────────────────────────────────

type folderInfo struct {
	Key          string `json:"key"`
	DeptNombre   string `json:"dept_nombre"`
	MunNombre    string `json:"mun_nombre"`
	Total        int    `json:"total"`
	Pendiente    int    `json:"pendiente"`
	OK           int    `json:"ok"`
	Sospechoso   int    `json:"sospechoso"`
	NoDisponible int    `json:"no_disponible"`
	PctRevisado  int    `json:"pct_revisado"`
	Descargando  bool   `json:"descargando"`
	PctDescarga  int    `json:"pct_descarga"`
}

func (s *Server) handleFolders(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(s.outputDir)
	if err != nil {
		if os.IsNotExist(err) {
			jsonOK(w, []folderInfo{})
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var result []folderInfo
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		key := entry.Name()
		manifestPath := store.ManifestPath(filepath.Join(s.outputDir, key))
		if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
			continue
		}
		m, err := s.getOrLoadManifest(key)
		if err != nil {
			continue
		}

		fi := folderInfo{Key: key}
		all := m.All()
		fi.Total = len(all)
		if fi.Total > 0 {
			fi.DeptNombre = all[0].DeptNombre
			fi.MunNombre = all[0].MunNombre
		}
		for _, e := range all {
			switch e.Estado {
			case "ok":
				fi.OK++
			case "sospechoso":
				fi.Sospechoso++
			case "no_disponible":
				fi.NoDisponible++
			default:
				fi.Pendiente++
			}
		}
		if fi.Total > 0 {
			revisados := fi.OK + fi.Sospechoso + fi.NoDisponible
			fi.PctRevisado = revisados * 100 / fi.Total
		}

		s.dlMu.Lock()
		if dl, exists := s.dls[key]; exists {
			dl.mu.Lock()
			if dl.Estado == "descargando" || dl.Estado == "iniciando" {
				fi.Descargando = true
				if dl.Total > 0 {
					fi.PctDescarga = int(dl.Done * 100 / dl.Total)
				}
			}
			dl.mu.Unlock()
		}
		s.dlMu.Unlock()

		result = append(result, fi)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.DeptNombre != b.DeptNombre {
			return a.DeptNombre < b.DeptNombre
		}
		return a.MunNombre < b.MunNombre
	})
	jsonOK(w, result)
}

// ── download endpoints ────────────────────────────────────────────────────────

type downloadReq struct {
	DeptCode string `json:"dept_code"`
	MunCode  string `json:"mun_code"`
}

func (s *Server) handleStartDownload(w http.ResponseWriter, r *http.Request) {
	var req downloadReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	if err := s.ensureGeo(); err != nil {
		http.Error(w, "datos geográficos no disponibles: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	dept, ok := s.geoIdx.Departamentos[req.DeptCode]
	if !ok {
		http.Error(w, "departamento no encontrado", http.StatusBadRequest)
		return
	}
	mun, ok := dept.Municipios[req.MunCode]
	if !ok {
		http.Error(w, "municipio no encontrado", http.StatusBadRequest)
		return
	}

	outputDir := store.ScopeDir(s.outputDir, dept.Nombre, mun.Nombre)
	folderKey := filepath.Base(outputDir)

	s.dlMu.Lock()
	if dl, exists := s.dls[folderKey]; exists {
		dl.mu.Lock()
		active := dl.Estado == "descargando" || dl.Estado == "iniciando"
		dl.mu.Unlock()
		if active {
			s.dlMu.Unlock()
			http.Error(w, "ya hay una descarga activa para este municipio", http.StatusConflict)
			return
		}
	}

	jobs := s.buildJobs(dept, mun, outputDir)
	ctx, cancel := context.WithCancel(context.Background())
	dl := &dlState{
		Total:  int64(len(jobs)),
		Estado: "iniciando",
		cancel: cancel,
	}
	s.dls[folderKey] = dl
	s.dlMu.Unlock()

	go s.runDownload(ctx, dl, folderKey, outputDir, jobs)

	jsonOK(w, map[string]string{"key": folderKey})
}

type dlStatus struct {
	Key    string `json:"key"`
	Total  int64  `json:"total"`
	Done   int64  `json:"done"`
	Pct    int    `json:"pct"`
	Estado string `json:"estado"`
	Err    string `json:"err,omitempty"`
}

func (s *Server) handleDownloadStatus(w http.ResponseWriter, r *http.Request) {
	s.dlMu.Lock()
	result := make([]dlStatus, 0, len(s.dls))
	for key, dl := range s.dls {
		dl.mu.Lock()
		pct := 0
		if dl.Total > 0 {
			pct = int(dl.Done * 100 / dl.Total)
		}
		result = append(result, dlStatus{
			Key:    key,
			Total:  dl.Total,
			Done:   dl.Done,
			Pct:    pct,
			Estado: dl.Estado,
			Err:    dl.Err,
		})
		dl.mu.Unlock()
	}
	s.dlMu.Unlock()
	jsonOK(w, result)
}

func (s *Server) handleCancelDownload(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	s.dlMu.Lock()
	dl, ok := s.dls[key]
	s.dlMu.Unlock()
	if !ok {
		http.Error(w, "descarga no encontrada", http.StatusNotFound)
		return
	}
	dl.cancel()
	w.WriteHeader(http.StatusNoContent)
}

// buildJobs replica la lógica de cmd/e14/download.go para armar los jobs de descarga
func (s *Server) buildJobs(dept *geo.Departamento, mun *geo.Municipio, outputDir string) []downloader.Job {
	prefix := fmt.Sprintf("data/esc/v1/actas-documentos/001/%s/%s/", dept.Codigo, mun.Codigo)
	var jobs []downloader.Job
	for logPath, filename := range s.rawIndex {
		if !strings.HasPrefix(logPath, prefix) || !strings.HasSuffix(logPath, "mesas/") {
			continue
		}
		parts := strings.Split(logPath, "/")
		if len(parts) < 10 {
			continue
		}
		dCode, mCode, zCode, pCode := parts[5], parts[6], parts[7], parts[8]
		munNombre := mun.Nombre
		jobs = append(jobs, downloader.Job{
			LogicalPath:   logPath,
			Filename:      filename,
			DeptCode:      dCode,
			DeptNombre:    dept.Nombre,
			MunCode:       mCode,
			MunNombre:     munNombre,
			ZonaCode:      zCode,
			PuestoCode:    pCode,
			PuestoNombre:  s.geoIdx.PuestoNombre(dCode, mCode, zCode, pCode),
			PDFDir:        outputDir,
			EsAlcanceDept: false,
		})
	}
	sort.Slice(jobs, func(i, j int) bool {
		a, b := jobs[i], jobs[j]
		if a.ZonaCode != b.ZonaCode {
			return a.ZonaCode < b.ZonaCode
		}
		return a.PuestoCode < b.PuestoCode
	})
	return jobs
}

func (s *Server) runDownload(ctx context.Context, dl *dlState, folderKey, outputDir string, jobs []downloader.Job) {
	dl.mu.Lock()
	dl.Estado = "descargando"
	dl.mu.Unlock()

	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		dl.mu.Lock()
		dl.Estado = "error"
		dl.Err = err.Error()
		dl.mu.Unlock()
		return
	}

	manifest, err := store.Open(store.ManifestPath(outputDir))
	if err != nil {
		dl.mu.Lock()
		dl.Estado = "error"
		dl.Err = err.Error()
		dl.mu.Unlock()
		return
	}

	s.manifestsMu.Lock()
	s.manifests[folderKey] = manifest
	s.manifestsMu.Unlock()

	client := api.New()
	dlr := downloader.New(client, manifest, 2)
	dlr.DelayMs = 500
	dlr.OnProgress = func(done, total int64) {
		dl.mu.Lock()
		dl.Done = done
		dl.Total = total
		dl.mu.Unlock()
	}

	_, runErr := dlr.Run(ctx, jobs)

	dl.mu.Lock()
	if runErr != nil || ctx.Err() != nil {
		dl.Estado = "cancelado"
	} else {
		dl.Estado = "completo"
		dl.Done = dl.Total
	}
	dl.mu.Unlock()
}

// ── visor endpoints (por carpeta) ─────────────────────────────────────────────

func (s *Server) getOrLoadManifest(folder string) (*store.Manifest, error) {
	if strings.ContainsAny(folder, "/\\..") {
		return nil, fmt.Errorf("nombre de carpeta inválido")
	}
	s.manifestsMu.RLock()
	m, ok := s.manifests[folder]
	s.manifestsMu.RUnlock()
	if ok {
		return m, nil
	}
	m, err := store.Open(store.ManifestPath(filepath.Join(s.outputDir, folder)))
	if err != nil {
		return nil, err
	}
	s.manifestsMu.Lock()
	s.manifests[folder] = m
	s.manifestsMu.Unlock()
	return m, nil
}

func (s *Server) getOrLoadProgress(folder string) *store.Progress {
	s.manifestsMu.RLock()
	p, ok := s.progresses[folder]
	s.manifestsMu.RUnlock()
	if ok {
		return p
	}
	progressPath := store.ProgressPath(filepath.Join(s.outputDir, folder))
	p, err := store.OpenProgress(progressPath)
	if err != nil {
		p, _ = store.OpenProgress("")
	}
	s.manifestsMu.Lock()
	s.progresses[folder] = p
	s.manifestsMu.Unlock()
	return p
}

type entryWithIdx struct {
	*store.Entry
	Index int `json:"index"`
}

func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	m, err := s.getOrLoadManifest(folder)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	filter := r.URL.Query().Get("estado")
	all := m.All()
	result := make([]entryWithIdx, 0, len(all))
	for i, e := range all {
		if filter == "" || e.Estado == filter {
			result = append(result, entryWithIdx{Entry: e, Index: i})
		}
	}
	jsonOK(w, result)
}

type statsResp struct {
	Total        int `json:"total"`
	Pendiente    int `json:"pendiente"`
	OK           int `json:"ok"`
	Sospechoso   int `json:"sospechoso"`
	NoDisponible int `json:"no_disponible"`
	UltimoIdx    int `json:"ultimo_idx"`
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	m, err := s.getOrLoadManifest(folder)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	var resp statsResp
	for _, e := range m.All() {
		resp.Total++
		switch e.Estado {
		case "ok":
			resp.OK++
		case "sospechoso":
			resp.Sospechoso++
		case "no_disponible":
			resp.NoDisponible++
		default:
			resp.Pendiente++
		}
	}
	if p := s.getOrLoadProgress(folder); p != nil {
		resp.UltimoIdx = p.UltimoIdx
	}
	jsonOK(w, resp)
}

type markReq struct {
	IDMesa string `json:"id_mesa"`
	Estado string `json:"estado"`
	Nota   string `json:"nota"`
}

func (s *Server) handleMark(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
		return
	}
	folder := r.PathValue("folder")
	m, err := s.getOrLoadManifest(folder)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	var req markReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	validos := map[string]bool{"ok": true, "sospechoso": true, "pendiente": true, "no_disponible": true}
	if !validos[req.Estado] {
		http.Error(w, "estado inválido", http.StatusBadRequest)
		return
	}
	if err := m.Mark(req.IDMesa, req.Estado, req.Nota); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleProgressGet(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	p := s.getOrLoadProgress(folder)
	jsonOK(w, p)
}

func (s *Server) handleProgressPost(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	var req struct {
		Idx int `json:"idx"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	p := s.getOrLoadProgress(folder)
	_ = p.Save(req.Idx)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	folder := r.PathValue("folder")
	if strings.ContainsAny(folder, "/\\..") {
		http.Error(w, "nombre inválido", http.StatusBadRequest)
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "parámetro 'id' requerido", http.StatusBadRequest)
		return
	}
	m, err := s.getOrLoadManifest(folder)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	entry := m.ByID(id)
	if entry == nil || entry.ArchivoLocal == "" {
		http.NotFound(w, r)
		return
	}
	abs, err := filepath.Abs(entry.ArchivoLocal)
	if err != nil {
		http.Error(w, "error de ruta", http.StatusInternalServerError)
		return
	}
	pdfRoot, _ := filepath.Abs(filepath.Join(s.outputDir, folder))
	if !strings.HasPrefix(abs, pdfRoot) {
		http.Error(w, "acceso denegado", http.StatusForbidden)
		return
	}
	http.ServeFile(w, r, abs)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func openBrowser(url string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "linux":
		cmd, args = "xdg-open", []string{url}
	case "darwin":
		cmd, args = "open", []string{url}
	case "windows":
		cmd, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default:
		return
	}
	_ = exec.Command(cmd, args...).Start()
}
