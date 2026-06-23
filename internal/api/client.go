package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const BaseURL = "https://escrutinios2vueltapresidente2026.registraduria.gov.co"

// Mesa representa una mesa de votación dentro de un puesto
type Mesa struct {
	Digitalizado  int    `json:"digitalizado"`
	Escrutado     bool   `json:"escrutado"`
	IDMesa        string `json:"id_informacion_mesa_corporacion"`
	NombreArchivo string `json:"nombre_archivo"`
	Numero        int    `json:"numero"`
}

// Client realiza peticiones HTTP a la Registraduría
type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{
		http: &http.Client{Timeout: 60 * time.Second},
	}
}

func (c *Client) get(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "e14-audit/1.0")
	req.Header.Set("Referer", BaseURL+"/actas-e14")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

// FetchIndex descarga el directorio maestro de recursos con timestamps
func (c *Client) FetchIndex() (map[string]string, error) {
	data, err := c.get(BaseURL + "/data/index.json")
	if err != nil {
		return nil, err
	}
	var index map[string]string
	return index, json.Unmarshal(data, &index)
}

// FetchDivipole descarga la jerarquía geográfica completa
func (c *Client) FetchDivipole(filename string) ([]byte, error) {
	return c.get(BaseURL + "/data/esc/v1/divipole/" + filename)
}

// FetchMesas descarga la lista de mesas y sus PDFs para un puesto
func (c *Client) FetchMesas(logicalPath, filename string) ([]Mesa, error) {
	url := fmt.Sprintf("%s/%s%s", BaseURL, logicalPath, filename)
	data, err := c.get(url)
	if err != nil {
		return nil, err
	}
	var mesas []Mesa
	return mesas, json.Unmarshal(data, &mesas)
}

// DownloadFile descarga un PDF al disco; retorna (esNuevo, bytes, error)
// Si el archivo ya existe y tiene tamaño > 0, lo omite (resume)
func (c *Client) DownloadFile(remotePath, localPath string) (bool, int64, error) {
	// verificar si ya existe para no volver a descargar
	if info, err := os.Stat(localPath); err == nil && info.Size() > 0 {
		return false, info.Size(), nil
	}

	if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
		return false, 0, err
	}

	req, err := http.NewRequest("GET", BaseURL+remotePath, nil)
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", "e14-audit/1.0")
	req.Header.Set("Referer", BaseURL+"/actas-e14")

	resp, err := c.http.Do(req)
	if err != nil {
		return false, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, 0, fmt.Errorf("HTTP %d: %s", resp.StatusCode, remotePath)
	}

	// escribir a .tmp primero para evitar archivos parciales en caso de error
	tmp := localPath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return false, 0, err
	}

	n, copyErr := io.Copy(f, resp.Body)
	f.Close()

	if copyErr != nil {
		os.Remove(tmp)
		return false, 0, copyErr
	}

	if err := os.Rename(tmp, localPath); err != nil {
		os.Remove(tmp)
		return false, 0, err
	}

	return true, n, nil
}
