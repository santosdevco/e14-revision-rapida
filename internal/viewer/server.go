package viewer

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/santosdev/e14-scrapping/internal/store"
)

//go:embed assets/index.html
var assets embed.FS

// Server sirve el visor web local para revisar E14s descargados
type Server struct {
	manifest *store.Manifest
	pdfRoot  string
	port     int
	progress *store.Progress
}

// New crea un Server dado el manifest cargado, la carpeta de PDFs, el puerto y el progreso guardado
func New(manifest *store.Manifest, pdfRoot string, port int, progress *store.Progress) *Server {
	return &Server{
		manifest: manifest,
		pdfRoot:  filepath.Clean(pdfRoot),
		port:     port,
		progress: progress,
	}
}

// Start inicia el servidor HTTP y abre el navegador automáticamente
func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/entries", s.handleEntries)
	mux.HandleFunc("/api/mark", s.handleMark)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/progress", s.handleProgress)
	mux.HandleFunc("/pdf", s.handlePDF)

	addr := fmt.Sprintf(":%d", s.port)
	url := fmt.Sprintf("http://localhost:%d", s.port)

	go func() {
		time.Sleep(400 * time.Millisecond)
		openBrowser(url)
	}()

	fmt.Printf("Visor E14 iniciado → %s\n", url)
	fmt.Printf("Ctrl+C para detener\n\n")

	return http.ListenAndServe(addr, mux)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := assets.ReadFile("assets/index.html")
	if err != nil {
		http.Error(w, "No se pudo cargar la interfaz", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

type entryWithIndex struct {
	*store.Entry
	Index int `json:"index"`
}

func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("estado")
	all := s.manifest.All()

	result := make([]entryWithIndex, 0, len(all))
	for i, e := range all {
		if filter == "" || e.Estado == filter {
			result = append(result, entryWithIndex{Entry: e, Index: i})
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

type statsResponse struct {
	Total        int `json:"total"`
	Pendiente    int `json:"pendiente"`
	OK           int `json:"ok"`
	Sospechoso   int `json:"sospechoso"`
	NoDisponible int `json:"no_disponible"`
	UltimoIdx    int `json:"ultimo_idx"`
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	var resp statsResponse
	for _, e := range s.manifest.All() {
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
	if s.progress != nil {
		resp.UltimoIdx = s.progress.UltimoIdx
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

type markRequest struct {
	IDMesa string `json:"id_mesa"`
	Estado string `json:"estado"`
	Nota   string `json:"nota"`
}

func (s *Server) handleMark(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	var req markRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", http.StatusBadRequest)
		return
	}
	validos := map[string]bool{"ok": true, "sospechoso": true, "pendiente": true, "no_disponible": true}
	if !validos[req.Estado] {
		http.Error(w, "estado inválido", http.StatusBadRequest)
		return
	}
	if err := s.manifest.Mark(req.IDMesa, req.Estado, req.Nota); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type progressRequest struct {
	Idx int `json:"idx"`
}

func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	if s.progress == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ultimo_idx":0}`))
		return
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.progress)
	case http.MethodPost:
		var req progressRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", http.StatusBadRequest)
			return
		}
		_ = s.progress.Save(req.Idx)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "parámetro 'id' requerido", http.StatusBadRequest)
		return
	}

	entry := s.manifest.ByID(id)
	if entry == nil {
		http.NotFound(w, r)
		return
	}

	abs, err := filepath.Abs(entry.ArchivoLocal)
	if err != nil || !strings.HasPrefix(abs, s.pdfRoot) {
		http.Error(w, "Acceso denegado", http.StatusForbidden)
		return
	}

	http.ServeFile(w, r, abs)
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
